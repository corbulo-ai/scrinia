package memgraph

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// chains is a program of n source contracts, each on top of its own chain of depth library bases, and as many library
// contracts nothing of the repository uses.
func chains(n, depth int) *Graph {
	gr := &Graph{basesOf: map[string]basedType{}}
	base := func(name string) []query.UnseenMember { return []query.UnseenMember{{Package: "lib", Base: name}} }
	for c := range n {
		gr.basesOf[fmt.Sprintf("src.C%d", c)] = basedType{class: model.CodeClassSource, bases: base(fmt.Sprintf("B%d_0", c))}
		for d := range depth {
			t := basedType{class: model.CodeClassVendored}
			if d+1 < depth {
				t.bases = base(fmt.Sprintf("B%d_%d", c, d+1))
			}
			gr.basesOf[fmt.Sprintf("lib.B%d_%d", c, d)] = t
		}
		gr.basesOf[fmt.Sprintf("lib.Mock%d", c)] = basedType{class: model.CodeClassVendored, bases: base(fmt.Sprintf("B%d_0", c))}
	}
	return gr
}

// The bases of the repository's types are every base of their chains and nothing beside them; a mock of the library on
// the same base is none. Contracts and depth doubled each double the work, not more.
func TestOwnBases(t *testing.T) {
	gr := chains(3, 4)
	gr.holdOwnBases()
	require.Len(t, gr.ownBases, 12)
	require.True(t, gr.ownBases["lib.B2_3"])
	require.False(t, gr.ownBases["lib.Mock2"])

	// a base that is not held, and types that are bases of one another, end
	gr = &Graph{basesOf: map[string]basedType{
		"src.A": {class: model.CodeClassSource, bases: []query.UnseenMember{{Package: "lib", Base: "X"}, {Package: "gone", Base: "Y"}}},
		"lib.X": {class: model.CodeClassVendored, bases: []query.UnseenMember{{Package: "lib", Base: "Z"}}},
		"lib.Z": {class: model.CodeClassVendored, bases: []query.UnseenMember{{Package: "lib", Base: "X"}}},
	}}
	gr.holdOwnBases()
	require.Equal(t, map[string]bool{"lib.X": true, "lib.Z": true}, gr.ownBases)

	allocs := func(n, depth int) float64 {
		gr := chains(n, depth)
		return testing.AllocsPerRun(5, gr.holdOwnBases)
	}
	one := allocs(200, 20)
	for _, two := range []float64{allocs(400, 20), allocs(200, 40)} {
		require.Less(t, two, 2.5*one)
	}
}
