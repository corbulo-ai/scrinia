// Package langtest is the in-process translate harness every language package's tests share: it runs a
// language's parse and resolve steps (with translation) over files in memory, every sub-unit run with no cache,
// reads what each resolve unit stored as a reader of the store does, and states a body's construct-row answers as
// facts anchored at source spans (RowFacts). It is imported by test files only.
package langtest

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Src is a checkout in memory (lang.Source and lang.Tree).
type Src map[string][]byte

// Read returns the file at p.
func (m Src) Read(p string) ([]byte, error) {
	b, ok := m[p]
	if !ok {
		return nil, fmt.Errorf("no file %s: %w", p, fs.ErrNotExist)
	}
	return b, nil
}

// Exists reports no file: the harness checkout has no tree beyond its files.
func (Src) Exists(string) bool { return false }

// LimitHit is one limit a unit reported reaching.
type LimitHit struct {
	Limit   capacity.LimitID
	Outcome run.LimitOutcome
}

// subUnit records the sub-units a unit settles, running each one's work (no cache).
type subUnit struct {
	mu    sync.Mutex
	id    run.UnitID
	outs  map[run.UnitID][]byte
	errs  []string
	hits  []LimitHit
	wrote run.Counts
}

func (u *subUnit) ID() run.UnitID { return u.id }

// Profile is nil: the harness runs a unit outside a run, which has no ledger or report to state its phases to.
func (u *subUnit) Profile() *run.Profile { return nil }

func (u *subUnit) Charge(capacity.LimitID, int64) bool { return true }
func (u *subUnit) LimitHit(l capacity.LimitID, o run.LimitOutcome) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.hits = append(u.hits, LimitHit{l, o})
}
func (u *subUnit) Cached(model.Stage, run.Key) (out []byte, ok bool, err error) {
	return nil, false, nil
}

// Wrote records what the unit's work wrote, as a run's unit does.
func (u *subUnit) Wrote(c run.Counter, n int64) error {
	if !c.Written() {
		return fmt.Errorf("%s counts no write of the run", c.Label(""))
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.wrote == nil {
		u.wrote = run.Counts{}
	}
	u.wrote.Add(c, "", n)
	return nil
}

// Grow is refused: the harness runs a language's units outside any step's fan-out, so there is no ledger to grow on.
func (u *subUnit) Grow(context.Context, int64) error {
	return fmt.Errorf("%s: a harness unit has no memory ledger to grow on", u.id.Name)
}

// Shrink is refused as Grow is.
func (u *subUnit) Shrink(int64) error {
	return fmt.Errorf("%s: a harness unit has no memory ledger to shrink", u.id.Name)
}

// SubReuse is Sub: the harness keeps no cache, so there is no cached output for holds to judge.
func (u *subUnit) SubReuse(id run.UnitID, key run.Key, _ func([]byte) (bool, error), work func() ([]byte, error)) (run.Result, error) {
	return u.Sub(id, key, work)
}

func (u *subUnit) Sub(id run.UnitID, key run.Key, work func() ([]byte, error)) (run.Result, error) {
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
		ue := &run.UnitError{Class: run.ClassInternal, Message: err.Error()}
		errors.As(err, &ue)
		return run.Result{ID: id, Key: key, State: run.StateFailed, Err: ue}, nil
	}
	u.outs[id] = out
	return run.Result{ID: id, Key: key, State: run.StateDone, Output: out}, nil
}

// BodyOrigin is a body's file and the file offset its sites count from.
type BodyOrigin struct {
	Path  string
	Start uint32
}

// Translated is what translating a checkout produced; R is the language's decoded resolve record.
type Translated[R any] struct {
	Bodies map[string]*model.Body         // by callable name
	Origin map[string]BodyOrigin          // by callable name: where its body's sites count from
	Files  map[string]*model.FileFragment // by path
	Units  []*model.UnitFragment
	Parts  [][]byte          // the part blobs settled
	Recs   []R               // every resolve unit's record, in the order the units settled
	Outs   map[string][]byte // every resolve unit's output, by unit name
	Errs   []string          // the failed sub-units: "name: error"
	Hits   []LimitHit        // the limits the units reported reaching
}

// Translate runs l's parse and resolve (with translation) over files, every resolve unit after its dependencies,
// decoding each resolve unit's output with decode.
func Translate[R any](t testing.TB, l lang.Language, files map[string]string, decode func([]byte) (R, error)) *Translated[R] {
	t.Helper()
	return TranslateBeside(t, l, files, nil, decode)
}

// TranslateBeside is Translate over a checkout that also holds others: files of the checkout the language does not
// claim (a package.json it reads a version from), readable but not given to it as files.
func TranslateBeside[R any](t testing.TB, l lang.Language, files, others map[string]string, decode func([]byte) (R, error)) *Translated[R] {
	t.Helper()
	return TranslateAt(t, l, files, others, 2, decode)
}

// TranslateAt is TranslateBeside at run width w: what a language fans out inside its steps runs at most w at once.
func TranslateAt[R any](t testing.TB, l lang.Language, files, others map[string]string, w int, decode func([]byte) (R, error)) *Translated[R] {
	t.Helper()
	src := Src{}
	for p, b := range others {
		src[p] = []byte(b)
	}
	var lf []lang.File
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		b := []byte(files[p])
		src[p] = b
		c, err := l.Classify(p, b, src)
		require.NoError(t, err)
		lf = append(lf, lang.File{Path: p, Size: int64(len(b)), Content: sha256.Sum256(b), Class: c.Class, Role: c.Role})
	}
	lim, err := capacity.Effective(4<<30, w)
	require.NoError(t, err)
	st := l.Steps()
	ctx := context.Background()
	ps := st.Parse(lf, src, lim)
	parsed := make([]run.Result, len(ps.Units))
	for i, s := range ps.Units {
		out, err := s.Work(ctx, nil, nil)
		require.NoError(t, err)
		parsed[i] = run.Result{ID: s.ID, State: run.StateDone, Output: out}
	}
	rs, err := st.Resolve(ctx, lf, parsed, src, lim)
	require.NoError(t, err)
	res := make([]*run.Result, len(rs.Units))
	out := &Translated[R]{Bodies: map[string]*model.Body{}, Origin: map[string]BodyOrigin{}, Files: map[string]*model.FileFragment{},
		Outs: map[string][]byte{}}
	var settle func(i int)
	settle = func(i int) {
		if res[i] != nil {
			return
		}
		s := rs.Units[i]
		var deps []run.Result
		for _, d := range s.Deps {
			settle(d)
			deps = append(deps, *res[d])
		}
		u := &subUnit{id: s.ID, outs: map[run.UnitID][]byte{}}
		b, err := s.Work(ctx, u, deps)
		require.NoError(t, err, s.ID.Name)
		res[i] = &run.Result{ID: s.ID, State: run.StateDone, Output: b}
		rec, err := decode(b)
		require.NoError(t, err)
		out.Recs = append(out.Recs, rec)
		out.Outs[s.ID.Name] = b
		out.Errs = append(out.Errs, u.errs...)
		out.Hits = append(out.Hits, u.hits...)
		out.collect(t, b, u.outs)
	}
	for i := range rs.Units {
		settle(i)
	}
	return out
}
