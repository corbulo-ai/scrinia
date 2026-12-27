package rust

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// memoUnit is a body translation over a crate c of n types T0…Tn-1, each with an impl of the crate's trait Tr and
// of std's Deref (to T0): the shape of an iterator-heavy crate, where every method call probes the same receiver
// type's impls again.
func memoUnit(n int) *bx {
	deref := entry{crate: "core", path: "ops::deref::Deref"}
	e := &env{traits: map[string]*traitRec{"Tr": {}}, byTrait: map[string][]*implRec{}, bounds: map[string][]*rt{}, crate: "c"}
	for i := range n {
		pat := memoType(i)
		e.byTrait["c::Tr"] = append(e.byTrait["c::Tr"], &implRec{pat: pat, owner: pat.sym.Name, crate: "c", trait: "Tr", tid: traitID{"c", "Tr"}})
		e.byTrait[traitID{deref.crate, deref.path}.key()] = append(e.byTrait[traitID{deref.crate, deref.path}.key()],
			&implRec{pat: pat, owner: pat.sym.Name, crate: "c", trait: "Deref", tid: traitID{deref.crate, deref.path}})
	}
	return &bx{typer: &typer{unitID: "c"}, e: e,
		us: &unitShapes{set: &shapeSet{items: map[string]entry{"ops::Deref": deref}}, envs: map[string]*env{}}}
}

func memoType(i int) *rt {
	return &rt{kind: model.TypeNamed, sym: &translate.SymSpec{Kind: model.SymType, Pkg: "c", Name: fmt.Sprintf("T%d", i)}}
}

// A body asking n times whether its receiver type implements a trait, and n times for its Deref impl, matches the
// crate's impls against that type once per (type, trait), not once per ask: the impls matched grow linearly when the
// crate's impls and the body's asks double together (counted work, never time).
func TestImplLookupGrowsLinearly(t *testing.T) {
	t.Parallel()
	work := func(n int) int {
		x := memoUnit(n)
		last := memoType(n - 1) // the impl matched last: every ask that is not memoised scans all n
		blanket := &implRec{}   // the blanket impl whose bounds ask, as blanketMet asks
		for range n {
			ok, known := x.implements(memoType(n-1), traitID{"c", "Tr"}, map[*implRec]bool{blanket: true})
			require.True(t, ok)
			require.True(t, known)
			r, _, found := x.implFor("ops::Deref", last)
			require.True(t, found)
			require.Equal(t, "T"+fmt.Sprint(n-1), r.owner)
		}
		ok, _ := x.implements(memoType(n), traitID{"c", "Tr"}, map[*implRec]bool{blanket: true})
		require.False(t, ok, "a type with no impl")
		return x.probes
	}
	for _, n := range []int{16, 32, 64} {
		require.LessOrEqual(t, float64(work(2*n)), 2.2*float64(work(n)), "impls matched at n=%d vs %d", 2*n, n)
	}
}
