package typescript

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// memSource is a checkout in memory: the declaration files a stub or Standard build translates.
type memSource map[string][]byte

func (m memSource) Read(p string) ([]byte, error) {
	b, ok := m[p]
	if !ok {
		return nil, fmt.Errorf("no file %s in the checkout", p)
	}
	return b, nil
}

func (memSource) Exists(string) bool { return false }

// memUnit is a resolve unit run in process with no cache: it runs every sub-unit's work and keeps its output.
type memUnit struct {
	mu   sync.Mutex
	id   run.UnitID
	outs map[run.UnitID][]byte
	errs []string
}

func (u *memUnit) ID() run.UnitID { return u.id }

// Profile is nil: a unit run in process outside a run has no run to state its phases to.
func (u *memUnit) Profile() *run.Profile { return nil }

func (u *memUnit) Charge(capacity.LimitID, int64) bool         { return true }
func (u *memUnit) LimitHit(capacity.LimitID, run.LimitOutcome) {}
func (u *memUnit) Cached(model.Stage, run.Key) (out []byte, ok bool, err error) {
	return nil, false, nil
}

// Wrote is refused: an in-memory run writes into no store, so a work function reporting a write is a defect here.
func (u *memUnit) Wrote(c run.Counter, _ int64) error {
	return fmt.Errorf("%s: an in-memory unit writes into no store (%s)", u.id.Name, c.Label(""))
}

// Grow is refused: an in-memory run has no step fan-out, so there is no ledger to grow on.
func (u *memUnit) Grow(context.Context, int64) error {
	return fmt.Errorf("%s: an in-memory unit has no memory ledger to grow on", u.id.Name)
}

// Shrink is refused as Grow is.
func (u *memUnit) Shrink(int64) error {
	return fmt.Errorf("%s: an in-memory unit has no memory ledger to shrink", u.id.Name)
}

// SubReuse is Sub: an in-memory run keeps no cache, so there is no cached output for holds to judge.
func (u *memUnit) SubReuse(id run.UnitID, key run.Key, _ func([]byte) (bool, error), work func() ([]byte, error)) (run.Result, error) {
	return u.Sub(id, key, work)
}

func (u *memUnit) Sub(id run.UnitID, key run.Key, work func() ([]byte, error)) (run.Result, error) {
	var out []byte
	err := capacity.Recover(func() error {
		var err error
		out, err = work()
		return err
	})
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil {
		u.errs = append(u.errs, id.Name+": "+err.Error())
		return run.Result{ID: id, Key: key, State: run.StateFailed, Err: &run.UnitError{Class: run.ClassInternal, Message: err.Error()}}, nil
	}
	u.outs[id] = out
	return run.Result{ID: id, Key: key, State: run.StateDone, Output: out}, nil
}

// memRun is what running the language over an in-memory checkout produced.
type memRun struct {
	plan      *plan
	units     [][]byte          // each resolve unit's output, by plan unit
	fragments map[string][]byte // each owned file's declaration fragment, by path
}

// memFiles classifies the checkout's files as the census would.
func (l *Language) memFiles(src memSource) ([]lang.File, error) {
	paths := make([]string, 0, len(src))
	for p := range src {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var out []lang.File
	for _, p := range paths {
		if !l.Claims(p) {
			return nil, fmt.Errorf("%s is no file of the language", p)
		}
		c, err := l.Classify(p, src[p], src)
		if err != nil {
			return nil, fmt.Errorf("classifying %s: %w", p, err)
		}
		out = append(out, lang.File{Path: p, Size: int64(len(src[p])), Content: sha256.Sum256(src[p]), Class: c.Class, Role: c.Role})
	}
	return out, nil
}

// memPlan parses every file and plans resolution: the resolutions, the import graph and the resolve step (no unit
// runs yet).
func (l *Language) memPlan(ctx context.Context, src memSource) (*plan, run.Step, error) {
	files, err := l.memFiles(src)
	if err != nil {
		return nil, run.Step{}, err
	}
	lim, err := capacity.Effective(4<<30, 2)
	if err != nil {
		return nil, run.Step{}, fmt.Errorf("capacity: %w", err)
	}
	st := &steps{lang: l}
	ps := st.Parse(files, src, lim)
	parsed := make([]run.Result, len(ps.Units))
	for i, s := range ps.Units {
		out, err := s.Work(ctx, nil, nil)
		if err != nil {
			return nil, run.Step{}, fmt.Errorf("parsing %s: %w", s.ID.Name, err)
		}
		parsed[i] = run.Result{ID: s.ID, State: run.StateDone, Output: out}
	}
	rs, err := st.Resolve(ctx, files, parsed, src, lim)
	if err != nil {
		return nil, run.Step{}, fmt.Errorf("planning: %w", err)
	}
	for i, msg := range st.plan.failed {
		if msg != "" {
			return nil, run.Step{}, fmt.Errorf("%s does not parse: %s", files[i].Path, msg)
		}
	}
	return st.plan, rs, nil
}

// memTranslate runs every resolve unit after its dependencies and keeps the outputs. A failed unit or sub-unit is an
// error: a stub is all of its package or nothing.
func (l *Language) memTranslate(ctx context.Context, src memSource) (*memRun, error) {
	p, rs, err := l.memPlan(ctx, src)
	if err != nil {
		return nil, err
	}
	r := &memRun{plan: p, units: make([][]byte, len(rs.Units)), fragments: map[string][]byte{}}
	done := make([]bool, len(rs.Units))
	var settle func(i int) error
	settle = func(i int) error {
		if done[i] {
			return nil
		}
		s := rs.Units[i]
		var deps []run.Result
		for _, d := range s.Deps {
			if err := settle(d); err != nil {
				return err
			}
			deps = append(deps, run.Result{ID: rs.Units[d].ID, State: run.StateDone, Output: r.units[d]})
		}
		u := &memUnit{id: s.ID, outs: map[run.UnitID][]byte{}}
		out, err := s.Work(ctx, u, deps)
		if err != nil {
			return fmt.Errorf("translating %s: %w", s.ID.Name, err)
		}
		if len(u.errs) > 0 {
			return fmt.Errorf("translating %s: %s", s.ID.Name, strings.Join(u.errs, "; "))
		}
		r.units[i], done[i] = out, true
		for id, b := range u.outs {
			if id.Kind == run.UnitFile {
				r.fragments[fragmentPath(id.Name)] = b
			}
		}
		return nil
	}
	for i := range rs.Units {
		if err := settle(i); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// fragmentPath is the file a declaration fragment's sub-unit name names ("path [configuration]").
func fragmentPath(name string) string {
	if i := strings.LastIndex(name, " ["); i >= 0 {
		return name[:i]
	}
	return name
}
