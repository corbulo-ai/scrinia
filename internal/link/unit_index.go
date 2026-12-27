package link

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// unitIndex is the link stage's index of its units (canonical order): their identities by position and the position
// of an identity, through the unit table's one index (store.UnitTable.Row).
type unitIndex struct {
	units []store.Unit
	t     *store.UnitTable
	s     *model.Strings
}

func newUnitIndex(units []store.Unit) *unitIndex {
	t, s := store.IdentityTable(units)
	return &unitIndex{units: units, t: t, s: s}
}

// row returns the position of repository unit id; ok false for another kind or an unpublished unit.
func (x *unitIndex) row(id unitID) (int, bool) {
	if id.kind != model.LinkUnitRepo {
		return 0, false
	}
	r, ok := x.t.Row(x.s, id.path, id.config, id.variant, id.dir)
	return int(r), ok
}

// id is the identity of the unit at position p.
func (x *unitIndex) id(p int) unitID {
	t := x.t
	return unitID{path: x.s.At(t.ImportPath[p]), config: x.s.At(t.Config[p]), variant: x.s.At(t.Variant[p]), dir: x.s.At(t.Dir[p]),
		kind: model.LinkUnitRepo}
}

// ids are the identities of every unit, by position.
func (x *unitIndex) ids() []unitID {
	out := make([]unitID, len(x.units))
	for p := range out {
		out[p] = x.id(p)
	}
	return out
}

// imports are, per unit, the positions of the published units its imports name.
func (x *unitIndex) imports() [][]int {
	out := make([][]int, len(x.units))
	for i, u := range x.units {
		out[i], _ = u.Imports(x.t, x.s)
	}
	return out
}
