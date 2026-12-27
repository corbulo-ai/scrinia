package run

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// The bound of a project cache holds while runs write it, not only at a run's close: a cache grew to 46 GB
// against an 8 GiB bound while one run wrote it, and a run killed before its close left it there.
//
// Every run of the process that writes a project cache shares one space for it (spaces, by the cache's root): the
// cache's size, measured once when the first of them opens it and counted on every write after, and the live runs
// whose entries it keeps. Opening a space trims the cache to its bound before any run writes, so what a run that
// never reached its close left over the bound goes at its project's next run start. A write that would pass the bound
// first evicts the entries no live run uses, least recently used first; what it cannot make room for is:
//
//   - a unit's output or failure (pinned): written all the same. The run reads it back (a later unit's Cached, the
//     generation's unit-output table at publish: Executor.EachOutput), so refusing it would fail the run; the cache
//     is over its bound only by the outputs the live runs hold, and the report states it.
//   - a Publish sub-unit's output (pinned): a blob a unit settles for the run's publication (store.SettleBlob: its
//     parts, export data, derived and across facts), which reads it back from the cache when the store lacks it.
//     Refused, it was lost: publication re-ran the unit, whose blob was refused again, and the run failed (a part
//     still lost after re-running its unit: AWS's 936 resolve units, every attempt).
//   - any other sub-unit's output (not pinned): not cached. It is read only when its unit runs again, which then
//     recomputes it: the bound holds and no unit fails.
//
// A run's close releases its entries and trims the cache to its bound again, its own entries included (least recent
// first): what is left is what the next run reuses.
//
// The size is the process's count: a write of another process sharing the cache (index-build beside a worker) is
// seen at the next walk, when a write passes the bound or a space is opened. A walk sets the size from the disk.

// spaces are the open spaces of the process, by cache root.
var spaces = struct {
	mu sync.Mutex
	m  map[string]*space
}{m: map[string]*space{}}

// space is one project cache as the runs of the process writing it share it.
type space struct {
	root string
	refs int // the runs holding it (spaces.mu)

	mu       sync.Mutex
	bound    int64
	seeded   bool  // walked once: size counts from the disk
	size     int64 // bytes of the cache's files
	inflight int64 // bytes reserved by writes not yet renamed into place
	users    []*cache
	// exhausted: the last eviction found nothing more it may evict. Until a run releases its entries or an entry no
	// run pins is written, a write passing the bound evicts nothing (no walk per write of a run whose own outputs
	// fill the bound).
	exhausted bool
	evicted   int // entries evicted while runs wrote (reported by the closing run)
	refused   int // sub-unit outputs not cached: no room under the bound
}

// spaceOf returns the space of root, taking a reference; release gives it back.
func spaceOf(root string) *space {
	spaces.mu.Lock()
	defer spaces.mu.Unlock()
	s, ok := spaces.m[root]
	if !ok {
		s = &space{root: root}
		spaces.m[root] = s
	}
	s.refs++
	return s
}

// dropSpace gives back a reference to s; the last one forgets it.
func dropSpace(s *space) {
	spaces.mu.Lock()
	defer spaces.mu.Unlock()
	s.refs--
	if s.refs == 0 {
		delete(spaces.m, s.root)
	}
}

// openSpace attaches c to its root's space under bound and, when it is the first, measures the cache and trims it to
// the bound (what a run killed before its close left over it), removing the temporary files of writes no process
// finished. It returns what the trim removed.
func openSpace(c *cache, bound int64) (CacheEviction, error) {
	if bound <= 0 {
		return CacheEviction{}, fmt.Errorf("opening cache %s: bound %d", c.root, bound)
	}
	s := spaceOf(c.root)
	ev, err := s.attach(c, bound)
	if err != nil {
		dropSpace(s)
		return CacheEviction{}, err
	}
	c.space = s
	return ev, nil
}

// attach adds c to the space's live runs (seeding and trimming the space when it is the first).
func (s *space) attach(c *cache, bound int64) (CacheEviction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.users) == 0 || bound < s.bound {
		s.bound = bound
	}
	var ev CacheEviction
	if !s.seeded {
		before, after, n, err := s.evictLocked(s.bound, true)
		if err != nil {
			return CacheEviction{}, err
		}
		s.seeded = true
		ev = CacheEviction{BytesBefore: before, BytesAfter: after, Evicted: n}
	}
	s.users = append(s.users, c)
	return ev, nil
}

// reserve makes room for a write of n bytes to path: it evicts what no live run uses while the write would pass the
// bound, then reserves the bytes. ok is false when the write is not to be made: a sub-unit's output (pin false) with
// no room left. A pinned write is always made.
func (s *space) reserve(n int64, pin bool) (ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.size+s.inflight+n > s.bound && !s.exhausted {
		// Evict below the bound by an eighth of it: a walk costs the cache's entries, so one walk makes room for at
		// least an eighth of the bound's bytes of writes.
		target := max(s.bound-n-s.bound/8, 0)
		_, _, evicted, err := s.evictLocked(target, false)
		if err != nil {
			return false, err
		}
		s.evicted += evicted
		s.exhausted = s.size+s.inflight+n > s.bound
	}
	if s.size+s.inflight+n > s.bound && !pin {
		s.refused++
		return false, nil
	}
	s.inflight += n
	return true, nil
}

// commit ends a write reserve made room for: written, its n bytes are the cache's, less the old bytes of an entry it
// replaced.
func (s *space) commit(n, old int64, written, pin bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inflight -= n
	if written {
		s.size += n - old
		if !pin {
			s.exhausted = false // an entry no run pins: the next eviction may take it
		}
	}
}

// close detaches c, then trims the cache to its bound keeping only the other live runs' entries. It returns the
// cache's size after, and the entries evicted while c's runs wrote and at this trim.
func (s *space) close(c *cache) (size int64, evicted, refused int, err error) {
	defer dropSpace(s)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, u := range s.users {
		if u == c {
			s.users = append(s.users[:i], s.users[i+1:]...)
			break
		}
	}
	s.exhausted = false
	_, size, n, err := s.evictLocked(s.bound, false)
	evicted, refused = s.evicted+n, s.refused
	s.evicted, s.refused = 0, 0
	return size, evicted, refused, err
}

// pinned reports whether a live run uses the entry at p.
func (s *space) pinned(p string) bool {
	for _, u := range s.users {
		if u.pinned(p) {
			return true
		}
	}
	return false
}

// evictLocked measures the cache and deletes its files no live run uses, least recently used first (modification
// time, set on every read and write; ties by path), until it holds at most target bytes; it sets the size from the
// disk. A temporary file is a write in flight (its bytes are reserved), except at the first walk (stale): then it is
// counted and evicted first. It returns the size before and after, and the files removed.
func (s *space) evictLocked(target int64, stale bool) (before, size int64, evicted int, err error) {
	var files []cacheFile
	err = filepath.WalkDir(s.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !stale && strings.HasPrefix(d.Name(), ".tmp-") {
			return nil
		}
		f, ok, err := cacheFileAt(p, d)
		if ok {
			if stale && strings.HasPrefix(d.Name(), ".tmp-") {
				f.used = -1 // an unfinished write: first to go
			}
			files = append(files, f)
			size += f.size
		}
		return err
	})
	if err != nil {
		return 0, 0, 0, fmt.Errorf("measuring cache %s: %w", s.root, err)
	}
	before = size
	sort.Slice(files, func(i, j int) bool {
		if files[i].used != files[j].used {
			return files[i].used < files[j].used
		}
		return files[i].path < files[j].path
	})
	for _, f := range files {
		if size+s.inflight <= target {
			break
		}
		if s.pinned(f.path) {
			continue
		}
		if err := os.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) { // gone: another process evicted it
			s.size = size
			return before, size, evicted, fmt.Errorf("evicting %s: %w", f.path, err)
		}
		size -= f.size
		evicted++
	}
	s.size = size
	return before, size, evicted, nil
}

// evictSpace is EvictCache through the space of root when a run of the process holds it (its runs' entries kept),
// ok false when none does.
func evictSpace(root string, bound int64) (ev CacheEviction, ok bool, err error) {
	spaces.mu.Lock()
	s, ok := spaces.m[root]
	if ok {
		s.refs++
	}
	spaces.mu.Unlock()
	if !ok {
		return CacheEviction{}, false, nil
	}
	defer dropSpace(s)
	s.mu.Lock()
	defer s.mu.Unlock()
	before, after, n, err := s.evictLocked(bound, false)
	return CacheEviction{BytesBefore: before, BytesAfter: after, Evicted: n}, true, err
}
