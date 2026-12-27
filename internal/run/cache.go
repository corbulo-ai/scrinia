package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// newCache is the project cache at root.
func newCache(root string, clock Clock) *cache {
	return &cache{root: root, clock: clock, touched: map[string]bool{}, settled: map[StageKey]bool{}, subs: map[StageKey]bool{},
		holds: map[StageKey][][32]byte{}}
}

// cache is the content-addressed store of unit results of one project: Cache/<project>/<stage>/<key[:2]>/<key>.
// An entry is written to a temporary file in its directory, synced, and renamed into place, so a reader sees a
// whole entry or none.
type cache struct {
	root  string
	clock Clock // sets an entry's modification time when it is read, the recency eviction orders by
	// space bounds the cache while the run writes it (cache_space.go); nil for a run that writes nothing (plan,
	// explain): its writes are then unbounded
	space   *space
	mu      sync.Mutex
	touched map[string]bool // entries this run reads or writes, a sub-unit's written output aside (eviction keeps them while it runs)
	// settled are the entries of this run's units, read or written: the outputs a generation's unit-output table
	// lists (Executor.EachOutput). A sub-unit's output is none: it is read only when its unit runs again, and a unit
	// that runs again on another node redoes its sub-units (storing every sub-unit's output stored the generation's
	// bodies a second time, 1.8 GB on a large Go project)
	settled map[StageKey]bool
	// subs are the entries of this run's kept sub-units (settleSub), read or written: those of whole-generation units
	// (the publication runs' per-unit portions) and of units marked Spec.SubsKept (a front kit's program unit: a
	// file's emit, declarations and bodies). Either unit runs again on nearly every change, a pull request head's
	// included, so its sub-units are its reuse: a main-line generation's table lists them apart
	// (Executor.EachSubOutput, store.UnitSubOutputsName), and a run whose cache lacks them (another node, an evicted
	// cache: Sentry's main run evicted 1,068,509 entries under an 8 GiB bound) reads them from its base instead of
	// redoing them. Other sub-units are none: a unit whose key is unchanged is reused whole, never visiting
	// them. A kept sub-unit's written entry is pinned (put), so the bound evicts none before the table lists it; one
	// read through the base is pinned by its read; subsLost counts any the table still missed
	subs     map[StageKey]bool
	subsLost atomic.Int64
	// holds are the blobs a settled output names that its reuse reads (Spec.Holds), by its step and key
	holds map[StageKey][][32]byte
	// base, when set, answers a key the cache does not hold from an earlier generation's stored outputs (UseBase);
	// fromBase counts the outputs it gave
	base     Base
	fromBase atomic.Int64
}

// StageKey names one unit result: its step and its key.
type StageKey struct {
	Stage model.Stage
	Key   Key
}

// Base is a source of unit outputs beside the run cache: an earlier generation's stored outputs by step and key. An
// output it gives is the one the unit of that key settled to; a key it does not hold is ok false.
type Base interface {
	Output(stage model.Stage, key Key) (output []byte, ok bool, err error)
}

func (c *cache) touch(p string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.touched[p] = true
}

// pinned reports whether the run uses the entry at p (eviction keeps it).
func (c *cache) pinned(p string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.touched[p]
}

// settle records that a unit of the run settled to the entry under key (read or written), and the blobs its output
// names that its reuse reads (none for a failure).
func (c *cache) settle(stage model.Stage, k Key, holds [][32]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settled[StageKey{stage, k}] = true
	if len(holds) > 0 {
		c.holds[StageKey{stage, k}] = holds
	}
}

// settleSub records that a sub-unit of a whole-generation unit settled to an output under key (read or written), one
// the generation's unit-output table lists apart (subs).
func (c *cache) settleSub(stage model.Stage, k Key) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.subs[StageKey{stage, k}] = true
}

const (
	entryOutput  byte = 'O' // the rest of the file is the output
	entryFailure byte = 'F' // the rest of the file is a JSON-encoded UnitError
)

// outputHeader is the tag of an output entry padded to 8 bytes, so the output starts 8-aligned in the buffer it is
// read into: stored outputs are blobs whose sections are viewed in place.
const outputHeader = 8

type entry struct {
	output  []byte
	failure *UnitError
}

func (c *cache) path(stage model.Stage, k Key) string {
	s := k.String()
	return filepath.Join(c.root, stage.String(), s[:2], s)
}

// get returns the entry under key, or ok false when there is none.
func (c *cache) get(stage model.Stage, k Key) (entry, bool, error) {
	p := c.path(stage, k)
	// kept from here on: an eviction making room for another write either removed it before (not found: the unit
	// runs) or sees it in use, so an output read here is still there when the run publishes it (EachOutput)
	c.touch(p)
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return c.getBase(stage, k)
	}
	if err != nil {
		return entry{}, false, fmt.Errorf("reading cache entry %s: %w", p, err)
	}
	if now := c.clock.Now(); !now.IsZero() {
		if err := os.Chtimes(p, now, now); err != nil {
			return entry{}, false, fmt.Errorf("marking cache entry %s used: %w", p, err)
		}
	}
	if len(b) == 0 {
		return entry{}, false, fmt.Errorf("cache entry %s is empty", p)
	}
	switch b[0] {
	case entryOutput:
		if len(b) < outputHeader {
			return entry{}, false, fmt.Errorf("cache entry %s is truncated", p)
		}
		return entry{output: b[outputHeader:]}, true, nil
	case entryFailure:
		var ue UnitError
		if err := json.Unmarshal(b[1:], &ue); err != nil {
			return entry{}, false, fmt.Errorf("decoding cached failure %s: %w", p, err)
		}
		return entry{failure: &ue}, true, nil
	}
	return entry{}, false, fmt.Errorf("cache entry %s has unknown tag %q", p, b[0])
}

// getBase is the base's output under key, written into the cache as the unit's own would be; ok false when there is
// no base or it holds no output of that key (a failure is never stored there: the unit runs again).
func (c *cache) getBase(stage model.Stage, k Key) (entry, bool, error) {
	if c.base == nil {
		return entry{}, false, nil
	}
	out, ok, err := c.base.Output(stage, k)
	if err != nil || !ok {
		return entry{}, false, err
	}
	if err := c.put(stage, k, out, nil, true); err != nil {
		return entry{}, false, err
	}
	c.fromBase.Add(1)
	return entry{output: out}, true, nil
}

// put stores an output (failure nil) or a failure under key, within the space's bound (cache_space.go). pin: the run
// reads the entry back (a unit's; a sub-unit's is read only when its unit runs again, and with no room under the
// bound it is not cached).
func (c *cache) put(stage model.Stage, k Key, output []byte, failure *UnitError, pin bool) error {
	var body []byte
	if failure != nil {
		enc, err := json.Marshal(failure)
		if err != nil {
			return fmt.Errorf("encoding failure: %w", err)
		}
		body = append([]byte{entryFailure}, enc...)
	} else {
		body = append(append(make([]byte, 0, outputHeader+len(output)), entryOutput, 0, 0, 0, 0, 0, 0, 0), output...)
	}
	p := c.path(stage, k)
	c.mu.Lock()
	if pin {
		c.touched[p] = true // kept from before it is written: no eviction takes it between its rename and settle
	} else {
		delete(c.touched, p) // the read that missed it kept it; a sub-unit's output is the cache's alone
	}
	c.mu.Unlock()
	if c.space == nil {
		return writeAtomic(p, body)
	}
	n := int64(len(body))
	ok, err := c.space.reserve(n, pin)
	if err != nil || !ok {
		return err
	}
	var old int64 // the entry it replaces (a failure retried, another run's write of the same key)
	if info, err := os.Lstat(p); err == nil {
		old = info.Size()
	}
	err = writeAtomic(p, body)
	c.space.commit(n, old, err == nil, pin)
	return err
}

// writeAtomic writes data to path through a synced temporary file in the same directory and a rename.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("creating temporary file in %s: %w", dir, err)
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		return errors.Join(fmt.Errorf("writing %s: %w", tmp, err), os.Remove(tmp))
	}
	if err := os.Rename(tmp, path); err != nil {
		return errors.Join(fmt.Errorf("renaming %s: %w", tmp, err), os.Remove(tmp))
	}
	return nil
}

// cacheFile is one file of the cache as eviction measures it.
type cacheFile struct {
	path string
	size int64
	used int64
}

// cacheFileAt is the cache file at p (ok false for a directory, or a file gone since the directory was read: another
// run sharing the cache renamed its write into place or evicted it).
func cacheFileAt(p string, d fs.DirEntry) (cacheFile, bool, error) {
	if d.IsDir() {
		return cacheFile{}, false, nil
	}
	info, err := d.Info()
	if errors.Is(err, fs.ErrNotExist) {
		return cacheFile{}, false, nil
	}
	if err != nil {
		return cacheFile{}, false, err
	}
	return cacheFile{p, info.Size(), info.ModTime().UnixNano()}, true, nil
}

// CacheEviction is what evicting a project cache removed.
type CacheEviction struct {
	BytesBefore, BytesAfter int64
	Evicted                 int
}

// EvictCache evicts the project cache at root down to bound bytes, least recently used entries first: the node's
// disk sweep's eviction of a project that is not being indexed. When a run of the process writes the cache, its
// entries are kept and the eviction goes through its space (cache_space.go); otherwise an entry a run of another
// process reads meanwhile is gone for it and recomputed.
func EvictCache(root string, bound int64) (CacheEviction, error) {
	if bound < 0 {
		return CacheEviction{}, fmt.Errorf("evicting cache %s: negative bound %d", root, bound)
	}
	if ev, ok, err := evictSpace(root, bound); ok {
		return ev, err
	}
	s := &space{root: root}
	before, after, evicted, err := s.evictLocked(bound, false)
	return CacheEviction{BytesBefore: before, BytesAfter: after, Evicted: evicted}, err
}
