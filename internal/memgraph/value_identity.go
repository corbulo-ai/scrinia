package memgraph

import (
	"sort"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamIdentity is the node a use of a local's identity is → the use, in the direction FamMember
// is stored (a class → its members): the definition's value class node, or the derived value the chain of uses ends
// at, from derive across's stored use identities (model.AcrossValueClasses.Uses). A view made when a question steps
// it, never held. Against the stored direction: a use → its identity node.
const FamIdentity graphaccess.Family = 145

func init() {
	Families = append(Families, FamIdentity)
	familyNames[FamIdentity] = "identity"
	familyDecls[FamIdentity] = famDecl{Fanout: PerNode, Pairs: []pair{{KindClass, KindValue}, {KindValue, KindValue}}, UnitLocal: true}
	// valueClass (on a value) is the value's identity in one activation of its callable, as a key: the class it is a
	// member of, else (a plain use) the identity stored for it, else its own. Two values of one callable with one key
	// compute one value wherever both have run. The key is the callable's key and the class's or the value's index:
	// stable for a generation. A callable whose across facts are absent holds none.
	registerAttrs(&heldAttr{Name: "valueClass", Carriers: kinds(KindValue), Key: func(gr *Graph, n uint32) (string, bool) {
		return gr.valueClassKey(n)
	}})
}

// useIdentity is the identity node of value n when n is a plain use with a stored identity: a class node or a value.
func (gr *Graph) useIdentity(n uint32) (uint32, bool) {
	if gr.Kinds[n] != KindValue {
		return 0, false
	}
	f, ok := gr.fnAt(n)
	if !ok || f.x == nil {
		return 0, false
	}
	vc := &f.x.Values
	i := n - f.off[0]
	k := sort.Search(len(vc.Uses), func(j int) bool { return uint32(vc.Uses[j]) >= i })
	if k >= len(vc.Uses) || uint32(vc.Uses[k]) != i {
		return 0, false
	}
	if c := vc.UseClass[k]; c != model.NoIndex {
		return f.off[9] + c, true
	}
	return f.value(vc.UseRep[k]), true
}

// identityEdges calls visit with each FamIdentity edge at node n (value_identity.go's doc).
func (gr *Graph) identityEdges(reverse bool, n uint32, visit func(a *Adj, k uint32)) {
	v := Adj{rev: reverse}
	if reverse {
		if t, ok := gr.useIdentity(n); ok {
			v.To = append(v.To, t)
		}
	} else if f, ok := gr.fnAt(n); ok && f.x != nil {
		vc := &f.x.Values
		for k, u := range vc.Uses {
			t := f.value(vc.UseRep[k])
			if c := vc.UseClass[k]; c != model.NoIndex {
				t = f.off[9] + c
			}
			if t == n {
				v.To = append(v.To, f.value(uint32(u)))
			}
		}
	}
	m := len(v.To)
	v.Fam, v.Kind = make([]graphaccess.Family, m), make([]model.EdgeKind, m)
	for i := range v.Fam {
		v.Fam[i] = FamIdentity
	}
	v.Compl, v.Reason, v.Flag, v.Slot, v.Aux = make([]model.Completeness, m), make([]model.Reason, m), make([]uint8, m), make([]uint32, m), make([]uint32, m)
	for k := range v.To {
		visit(&v, uint32(k))
	}
}

// valueClassKey is value n's valueClass key.
func (gr *Graph) valueClassKey(n uint32) (string, bool) {
	if gr.Kinds[n] != KindValue || len(gr.Rev.Off) <= int(n)+1 {
		return "", false // no value, or the stored rows are not held yet
	}
	f, ok := gr.fnAt(n)
	if !ok || f.x == nil {
		return "", false
	}
	key, ok := gr.keys[gr.Owner[n]]
	if !ok {
		return "", false
	}
	if t, ok := gr.useIdentity(n); ok {
		n = t
	}
	if gr.Kinds[n] == KindClass {
		return key + "#class" + strconv.FormatUint(uint64(n-f.off[9]), 10), true
	}
	classes := uint32(len(f.x.Values.Members))
	class := model.NoIndex
	gr.Rev.Edges(n, FamMember, func(k uint32) {
		if t := gr.Rev.To[k]; t >= f.off[9] && t < f.off[9]+classes {
			class = t - f.off[9]
		}
	})
	if class != model.NoIndex {
		return key + "#class" + strconv.FormatUint(uint64(class), 10), true
	}
	return key + "#value" + strconv.FormatUint(uint64(n-f.off[0]), 10), true
}
