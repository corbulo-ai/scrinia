package cellbind

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// siblings reports whether objects am and sm are interior objects reached by one key from parent sets sharing a
// member: the same cell of one object, named twice where one op's base set held more members (a forced interior),
// so they may be one object.
func (ix *Index) siblings(am, sm uint32) bool {
	o := &ix.x.Objects
	if o.Kind[am] != model.ObjInterior || o.Kind[sm] != model.ObjInterior || o.KeyKind[am] != o.KeyKind[sm] || o.Key[am] != o.Key[sm] {
		return false
	}
	pa, ps := o.Parent[am], o.Parent[sm]
	if pa == model.SetID(model.NoIndex) || ps == model.SetID(model.NoIndex) {
		return false
	}
	for _, x := range ix.membersOf(pa) {
		ix.count(1)
		if slices.Contains(ix.membersOf(ps), x) {
			return true
		}
	}
	return false
}

// named reports whether foreign object m may be an object this function names otherwise (MayName's holdsNamed): not
// a package variable (one object, named by itself), not a fresh library result (made at its call), not an interior
// object (it is its parents' cell: it may be another object only where a parent may, which its parents' holdings say).
func named(x *model.AcrossFacts, m uint32) bool {
	k := x.Objects.Kind[m]
	return k != model.ObjGlobal && k != model.ObjInterior && x.Objects.Flags[m]&model.ObjFresh == 0
}
