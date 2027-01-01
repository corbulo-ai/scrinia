package link

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// uncached is a unit whose run settled nothing: its parts are read from the store.
type uncached struct{ run.Unit }

func (uncached) Cached(model.Stage, run.Key) ([]byte, bool, error) { return nil, false, nil }

// watchedSource counts the blobs open, and calls before at each opening.
type watchedSource struct {
	store.Source
	before func(a store.Addr)
	opened *atomic.Int64
}

func (s watchedSource) Open(ctx context.Context, project string, a store.Addr) (*store.Mapped, error) {
	if s.before != nil {
		s.before(a)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.opened.Add(1)
	return s.Source.Open(ctx, project, a)
}

// partedUnit stores a unit of n body parts, each of one file with one function.
func partedUnit(t *testing.T, rd store.Reader, n int) *store.Unit {
	t.Helper()
	u := &store.Unit{Name: "program"}
	in := model.NewInterner(&u.Rec.Strings)
	for i := range n {
		var f model.FileFragment
		f.Decls.Key, f.Decls.Kind = []model.KeyHash{digest([]byte(fmt.Sprint(i)))}, []model.DeclKind{model.DeclCallable}
		f.Decls.Sub = []uint8{uint8(model.CallableFunction)}
		f.Callables.Decl = []model.DeclIx{0}
		b := store.NewBuilder(store.KindFragment, store.NewStamps(0))
		require.NoError(t, b.Add(store.SecFile, uint32(i), 0, &f))
		require.NoError(t, b.Add(store.SecBody, uint32(i), 0, &model.Body{}))
		data, err := b.Bytes()
		require.NoError(t, err)
		a, _, err := putBlob(t.Context(), rd, data)
		require.NoError(t, err)
		p, c := &u.Rec.Parts, &u.Rec.Callables
		p.Addr, p.Key, p.Size = append(p.Addr, a), append(p.Key, store.Addr{}), append(p.Size, uint64(len(data)))
		c.File, c.Row, c.Name = append(c.File, uint32(i)), append(c.Row, 0), append(c.Name, in.Intern(fmt.Sprintf("f%d", i)))
	}
	return u
}

func bodyInput(t *testing.T, rd store.Reader, width int) Input {
	t.Helper()
	lim, err := capacity.Effective(1<<30, width)
	require.NoError(t, err)
	return Input{Reader: rd, Limits: lim}
}

// TestAllBodies_widths: the functions of a unit come in the order of its parts, whatever number of them is read at once.
func TestAllBodies_widths(t *testing.T) {
	rd := testReader(t)
	u := partedUnit(t, rd, 40)
	for _, width := range []int{1, 4, 16} {
		fns, parts, release, err := allBodies(t.Context(), uncached{}, bodyInput(t, rd, width), u)
		require.NoError(t, err)
		require.Len(t, fns, 40)
		require.Len(t, parts, 40)
		for i, f := range fns {
			require.Equal(t, fmt.Sprintf("f%d", i), f.name, "at width %d", width)
			require.Equal(t, uint32(i), f.part)
			require.Same(t, f, parts[i].bodies[0])
		}
		require.NoError(t, release())
	}
}

// TestAllBodies_stops: a cancelled run and a panic of a reading end the unit with their own error, with no part left held: the
// store's pins close (testReader).
func TestAllBodies_stops(t *testing.T) {
	rd := testReader(t)
	u := partedUnit(t, rd, 40)
	for _, width := range []int{1, 8} {
		ctx, cancel := context.WithCancel(t.Context())
		var opened atomic.Int64
		at := rd
		at.Source = watchedSource{Source: rd.Source, opened: &opened, before: func(a store.Addr) {
			if a == u.Rec.Parts.Addr[5] {
				cancel()
			}
		}}
		_, _, _, err := allBodies(ctx, uncached{}, bodyInput(t, at, width), u)
		require.ErrorIs(t, err, context.Canceled)
		require.Less(t, opened.Load(), int64(40), "a cancelled unit does not read every part")

		at.Source = watchedSource{Source: rd.Source, opened: &opened, before: func(a store.Addr) {
			if a == u.Rec.Parts.Addr[5] {
				panic("reader broke")
			}
		}}
		_, _, _, err = allBodies(t.Context(), uncached{}, bodyInput(t, at, width), u)
		var pe *capacity.PanicError
		require.ErrorAs(t, err, &pe)
		require.Equal(t, "reader broke", pe.Value)
	}
}

// TestLookup_exportKept: a symbol asked for again is found where it was, one that is not exported is not, and its neighbours in
// the table are not taken for it.
func TestLookup_exportKept(t *testing.T) {
	r := &store.RepoRecord{}
	in := model.NewInterner(&r.Strings)
	e := &r.Exports
	for _, x := range []string{"a", "b", "b", "d"} {
		e.Path, e.Recv, e.Name = append(e.Path, in.Intern("p")), append(e.Recv, in.Intern("")), append(e.Name, in.Intern(x))
		e.Key, e.Kind = append(e.Key, digest([]byte(x), []byte{byte(len(e.Key))})), append(e.Kind, model.DeclCallable)
		e.Sub, e.Ord, e.Unit = append(e.Sub, 0), append(e.Ord, 0), append(e.Unit, 0)
	}
	r.Units.Path, r.Units.Kind = []model.StrIx{in.Intern("p")}, []model.LinkUnitKind{model.LinkUnitRepo}
	lk := newLookup(r)
	for range 2 {
		for name, want := range map[string][]int{"a": {0}, "b": {1, 2}, "c": nil, "d": {3}, "e": nil} {
			var rows []int
			for _, x := range lk.resolve(nil, sym{kind: model.SymFunction, pkg: "p", name: name}) {
				rows = append(rows, x.row)
			}
			require.Equal(t, want, rows, name)
		}
	}
}
