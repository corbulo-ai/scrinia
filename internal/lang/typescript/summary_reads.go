package typescript

import (
	"context"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
)

// The run-time files the summaries read. The summaries share one state and are made one at a time (summarizer.mu), but most
// of their time is the reading of files, which needs none of it: a unit reads the file its summary begins with before it
// takes the lock. So the files are read side by side by the units of the summary pass, whose width is the run's, each file
// once for all of them and for every configuration, and what a unit holds while it reads is what it is charged
// (SummaryHeap). A file that a summary only finds on its way is read under the lock.

// fileReads are the run-time files read, or being read.
type fileReads struct {
	mu sync.Mutex
	by map[string]*fileRead
}

// fileRead is a run-time file as every configuration reads it, once done is closed: parsed once, for its header and its code,
// and bound. A bundle may hold a whole program (wrangler's cli.js: 14.7 MB).
type fileRead struct {
	done chan struct{}
	data []byte
	h    *header
	s    *syntax
	b    *bindings
	gone bool  // its content could not be read
	err  error // it does not parse, or a panic of its reading (*capacity.PanicError)
	left bool  // the one that read it was cancelled: it is not among the files any more
}

// read is the file at path, whose content open gives, read by the first that asks for it; the others wait. A reading that ctx
// ended is forgotten, and ctx's error returned.
func (r *fileReads) read(ctx context.Context, l *Language, path string, open func() ([]byte, error)) (*fileRead, error) {
	for {
		r.mu.Lock()
		f, ok := r.by[path]
		if !ok {
			f = &fileRead{done: make(chan struct{})}
			r.by[path] = f
		}
		r.mu.Unlock()
		if ok {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-f.done:
			}
			if !f.left {
				return f, nil
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			continue
		}
		f.err = capacity.Recover(func() error {
			var err error
			if f.data, err = open(); err != nil {
				f.gone = true
				return nil
			}
			d, _, _ := dialectOf(path)
			if f.h, f.s, err = l.readBoth(ctx, d, f.data); err != nil {
				return err
			}
			f.b = bindFile(f.s)
			return nil
		})
		err := ctx.Err()
		if err != nil {
			r.mu.Lock()
			delete(r.by, path)
			r.mu.Unlock()
			f.left = true
		}
		close(f.done)
		return f, err
	}
}

// exportAt is a name an entry of a package exports a declaration under.
type exportAt struct{ entry, name string }

// declaredAs are the names the entries export the declaration name of declaration file pkg under, by both, in the order of the
// entries and their names.
func (w *runtimeWorld) declaredAs() map[[2]string][]exportAt {
	out := map[[2]string][]exportAt{}
	for _, entry := range w.entries() {
		sf := w.z.surfaces[entry]
		if sf == nil {
			continue
		}
		for _, name := range sf.sortedNames() {
			if t := sf.names[name]; t.outcome == exExact && t.sym.Recv == "" {
				k := [2]string{t.sym.Pkg, t.sym.Name}
				out[k] = append(out[k], exportAt{entry, name})
			}
		}
	}
	return out
}

// first is the run-time file that the summary of c begins with ("": it reads none).
func (w *runtimeWorld) first(c lang.LibraryCallable) string {
	path := c.Pkg
	if isDeclarationFile(c.Pkg) {
		path = ""
		for _, x := range w.exports[[2]string{c.Pkg, topName(c)}] {
			if rts := w.pairs[x.entry]; len(rts) > 0 {
				path = rts[0]
				break
			}
		}
	}
	if w.p.m.lib.files[path] == nil || isDeclarationFile(path) {
		return ""
	}
	return path
}

// readFirst reads the file that the summary of c begins with, before the summary takes the lock.
func (s *steps) readFirst(ctx context.Context, z *summarizer, c lang.LibraryCallable) error {
	w := s.world(z)
	z.mu.Lock() // what a resolution under the lock adds to the libraries is not read beside it
	path := w.first(c)
	open := w.p.m.lib.opener(path)
	z.mu.Unlock()
	if path == "" {
		return nil
	}
	_, err := w.reads.read(ctx, w.rp.lang, path, open)
	return err
}

// world is the run-time reading of the run's summaries, begun on first use.
func (s *steps) world(z *summarizer) *runtimeWorld {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.rt == nil {
		z.rt = newRuntimeWorld(s.plan, z)
	}
	return z.rt
}

// SummaryHeap is what the summary of c holds while it reads its first file (lang.LibrarySummaryHeap): the parse of it, of
// which the units that need the same file hold one between them, each charged as if it were its own.
func (s *steps) SummaryHeap(c lang.LibraryCallable) int64 {
	z := s.sum
	if z == nil {
		return 0
	}
	w := s.world(z)
	z.mu.Lock()
	defer z.mu.Unlock()
	path := w.first(c)
	if path == "" {
		return 0
	}
	return s.plan.parseUnit(path, w.p.m.lib.size(path)).Cost
}
