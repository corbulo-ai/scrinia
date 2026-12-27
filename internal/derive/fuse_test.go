package derive

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// derivedHeads reads the derived heads of a derive part's output, by body row.
func derivedHeads(t *testing.T, u *fakeUnit, out []byte) map[uint32]model.DerivedHead {
	t.Helper()
	rec, err := Counts(out)
	require.NoError(t, err)
	blob, ok := u.cached[run.Key(rec.Head.Key)]
	require.True(t, ok)
	b, err := store.Parse(blob)
	require.NoError(t, err)
	heads := map[uint32]model.DerivedHead{}
	for i, e := range b.Entries() {
		if e.Kind == store.SecDerived {
			var d model.Derived
			require.NoError(t, b.View(i, store.SecDerived, &d))
			heads[e.Key] = d.Head
		}
	}
	return heads
}

// The MaxDeriveWork fuse is a defect of the index: a function group past it fails its sub-unit alone
// (internal, Budget), its bodies' derived facts read Absent with the reason and the limit, and the trip is reported
// as a fuse defect; the other groups of the part derive.
func TestDeriveFuseIsDefect(t *testing.T) {
	saved := maxWork
	defer func() { maxWork = saved }()
	small, big := chainBody(t, 2, false), chainBody(t, 400, true)
	ds := mustGroup(t, []Input{{Body: small}}, 1<<40, 0)
	maxWork = uint64(ds[0].Head.Work) * 4 // the small group fits, the big one does not
	part := partOf(t, []*model.Body{small, big})
	u := &fakeUnit{cached: map[run.Key][]byte{run.Key(store.AddrOf(part)): part}}
	v, err := Version()
	require.NoError(t, err)
	pb, err := store.Parse(part)
	require.NoError(t, err)
	out, err := derivePart(u, "u", 0, pb, v, facts{})
	require.NoError(t, err)
	heads := derivedHeads(t, u, out)
	require.Equal(t, model.DeriveComplete, heads[0].Status)
	require.Equal(t, model.DeriveAbsent, heads[1].Status)
	require.Equal(t, model.ReasonBudget, heads[1].Reason)
	require.Equal(t, uint8(capacity.MaxDeriveWork), heads[1].Limit)
	require.Len(t, u.failed, 1, "only the big group's sub-unit fails")
	require.Equal(t, run.ClassInternal, u.failed[0].Err.Class)
	require.Equal(t, model.ReasonBudget, u.failed[0].Err.Reason)
	require.Equal(t, []capacity.LimitID{capacity.MaxDeriveWork}, u.fuses)
}

// The NoReturnWork fuse is a defect of the index: a never-returns unit whose solve passes it fails alone (internal,
// Budget; its callers' calls into it then have an unknown status), reported as a fuse defect; a unit within it is
// solved under the same fuse.
func TestNoReturnFuseIsDefect(t *testing.T) {
	saved := noReturnWork
	defer func() { noReturnWork = saved }()
	noReturnWork = 3 // each callable examined charges at least one unit
	v, err := Version()
	require.NoError(t, err)
	unitOf := func(name string, n int) (store.Unit, *fakeUnit) {
		bodies := make([]*model.Body, n)
		for i := range bodies {
			bodies[i] = chainBody(t, 1, false)
		}
		part := partOf(t, bodies)
		a := store.AddrOf(part)
		var su store.Unit
		su.Name = name
		in := model.NewInterner(&su.Rec.Strings)
		su.Rec.Head = store.UnitHead{ImportPath: in.Intern("example.com/" + name), Config: in.Intern(""), Variant: in.Intern(""),
			Name: in.Intern(name), Dir: in.Intern(name)}
		su.Rec.Parts.Addr, su.Rec.Parts.Key, su.Rec.Parts.Size = []store.Addr{a}, []store.Addr{a}, []uint64{uint64(len(part))}
		c := &su.Rec.Callables
		for i := range bodies {
			c.Name, c.File, c.Row = append(c.Name, in.Intern(fmt.Sprintf("f%d", i))), append(c.File, 0), append(c.Row, uint32(i))
			c.Part, c.Line = append(c.Part, 0), append(c.Line, 1)
		}
		return su, &fakeUnit{cached: map[run.Key][]byte{run.Key(a): part}}
	}
	pass := func(su store.Unit, u *fakeUnit) error {
		_, err := groupPass(context.Background(), u, []store.Unit{su}, store.Reader{}, NoReturn{}, Ruled{}, [][]imported{nil},
			[][]int{nil}, []map[model.KeyHash]model.Reason{{}}, v)
		return err
	}
	big, bu := unitOf("big", 8)
	err = pass(big, bu)
	var ue *run.UnitError
	require.ErrorAs(t, err, &ue)
	require.Equal(t, run.ClassInternal, ue.Class, ue.Message)
	require.Equal(t, model.ReasonBudget, ue.Reason, ue.Message)
	require.Equal(t, []capacity.LimitID{capacity.NoReturnWork}, bu.fuses)
	small, su := unitOf("small", 1)
	require.NoError(t, pass(small, su))
	require.Empty(t, su.fuses)
}
