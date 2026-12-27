package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamMemberOf is a field's declaration → the declaration of the type declaring it (its file fragment's Decls.Parent):
// the type whose whole values a store or a load moves with the field (link's AuxEveryMember rows end on the type).
// A load join over the stored declaration rows; a type no link row names has no node, and none is made for it.
const FamMemberOf graphaccess.Family = 88

func init() {
	Families = append(Families, FamMemberOf)
	familyNames[FamMemberOf] = "member-of"
	familyDecls[FamMemberOf] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindDecl, KindDecl}}}
}

// holdMemberOf keeps the member-of row of field declaration node n, row x of fragment f of unit u.
func (gr *Graph) holdMemberOf(n, u uint32, f *model.FileFragment, x model.DeclIx) {
	par := f.Decls.Parent[x]
	if par == model.NoDecl || int(par) >= len(f.Decls.Kind) || f.Decls.Kind[par] != model.DeclTypeDecl {
		return
	}
	if t, ok := gr.Decls[DeclKey{Unit: u, Key: f.Decls.Key[par], Plane: KindDecl}]; ok {
		gr.memberOf = append(gr.memberOf, row{from: n, to: t, fam: FamMemberOf})
	}
}
