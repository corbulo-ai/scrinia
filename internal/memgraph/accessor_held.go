package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// The accessor-set attributes (link's FieldAccessorSets, held at load by accessorFlags): on a field's or package
// variable's declaration node,
//   - writers: its writer set, "Closed" (every write is a stored link row) or the stored reason it is open
//     (OutsideCode, NoPointsTo, UnsafeAccess, Reflection, UncheckedType, InternalFailure);
//   - readers: its reader set, likewise.
//
// Link stores a set for every field and package variable of a unit whose accessor unit ran, accessed or not; a
// declaration of a unit whose accessor sets are absent (its accessor unit failed alone) holds no value: the attribute
// is not known there (an absent break with the stored failure reason). A declaration outside the repository has no
// set: code outside declares it, and neither attribute is carried there.
func init() {
	side := func(i int) *heldAttr {
		name := [2]string{"writers", "readers"}[i]
		return &heldAttr{Name: name, Carriers: kinds(KindDecl), Vocab: subtypesVocab, Reasons: true,
			Valid: func(v uint32) bool { return v == setClosed || model.Reason(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if s, ok := gr.accessSets[n]; ok && gr.Kinds[n] == KindDecl {
					visit(s[i])
				}
			},
			Has: func(gr *Graph, n uint32) bool {
				_, set := gr.accessSets[n]
				_, absent := gr.accessAbsent[n]
				return set || absent
			},
			Unknown: func(gr *Graph, n uint32) model.Reason { return gr.accessAbsent[n] }}
	}
	registerAttrs(side(0), side(1))
}

// setValue is an accessor set's attribute value: setClosed for an exact or closed set, else the reason it is open.
func setValue(c model.Completeness, r model.Reason) uint32 {
	if c == model.CompletenessExact || c == model.CompletenessClosedSet {
		return setClosed
	}
	return uint32(r)
}

// accessed reports whether declaration node n is a field or a package variable of the repository: what an accessor
// set is stored for.
func (gr *Graph) accessed(n uint32) bool {
	d, ok := gr.Decl(n)
	return ok && gr.Kinds[n] == KindDecl && d.Unit != model.NoIndex && d.Sub == 0
}
