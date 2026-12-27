package memgraph

import "github.com/corbulo-ai/scrinia/internal/graphaccess"

// FamMember is a class → each of its members: a value class → each op of it (AcrossValueClasses), the
// ops of one callable that compute one value in one activation, the class node one of the callable's own (basis
// value); and a similarity layer class → each member callable or op (similarity.go), the class node owned by no
// callable.
const FamMember graphaccess.Family = 78

func init() {
	Families = append(Families, FamMember)
	familyNames[FamMember] = "member"
	familyDecls[FamMember] = famDecl{Fanout: HubOnce, Pairs: []pair{{KindClass, KindValue}, {KindClass, KindCallable}}}
}

// classRows appends callable f's member rows: per stored value class, its node → the value of each member op.
func classRows(ur *unitRows, f *fnInfo) {
	ur.clock.mark(FamMember)
	vc := &f.x.Values
	for c, sp := range vc.Members {
		for _, op := range vc.Member[sp.Off : sp.Off+sp.N] {
			ur.add(row{from: f.off[9] + uint32(c), to: f.value(uint32(op)), fam: FamMember})
		}
	}
}
