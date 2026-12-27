package memgraph

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// inheritances is a program of n deployable contracts of the repository, each with bases library bases of its own, each
// of these the first of a chain of depth library types, every type with the function f and one of its own.
func inheritances(n, bases, depth int) (*Graph, *ownCodePass) {
	gr := &Graph{basesOf: map[string]basedType{}, keys: map[uint32]string{}, classOf: map[uint32]model.CodeClass{}}
	slots := map[uint32]model.KeyHash{}
	add := func(pkg, name string, class model.CodeClass, bs ...string) {
		t := basedType{class: class}
		for _, b := range bs {
			t.bases = append(t.bases, query.UnseenMember{Package: "lib", Base: b})
		}
		gr.basesOf[pkg+"."+name] = t
		for i, f := range []string{"f", "own" + name} {
			c := uint32(len(gr.Kinds))
			gr.Kinds = append(gr.Kinds, KindCallable)
			gr.keys[c], gr.classOf[c] = pkg+"."+name+"."+f, class
			slots[c] = model.KeyHash{1, byte(i), byte(c), byte(c >> 8), byte(c >> 16)}
			if f == "f" {
				slots[c] = model.KeyHash{2}
			}
		}
	}
	for c := range n {
		var bs []string
		for b := range bases {
			bs = append(bs, fmt.Sprintf("B%d_%d_0", c, b))
			for d := range depth {
				var next []string
				if d+1 < depth {
					next = []string{fmt.Sprintf("B%d_%d_%d", c, b, d+1)}
				}
				add("lib", fmt.Sprintf("B%d_%d_%d", c, b, d), model.CodeClassVendored, next...)
			}
		}
		add("src", fmt.Sprintf("C%d", c), model.CodeClassSource, bs...)
	}
	gr.Rev.Off = make([]uint32, len(gr.Kinds)+1)
	p := newOwnCodePass(gr)
	for c := range p.slots {
		p.slots[c] = slots[c]
	}
	return gr, p
}

// What each contract has from its bases is every function of theirs it does not replace: each type's own function, and
// f of none of them, for the contract has its own. The contracts, their bases, or the depth of these doubled: the work
// doubles, not more.
func TestInherited_growth(t *testing.T) {
	gr, p := inheritances(3, 2, 4)
	for key, line := range p.lines {
		p.contract(key, line)
	}
	require.Len(t, gr.inherited, 3*2*4)
	for c, offered := range gr.inherited {
		require.True(t, offered)
		require.Contains(t, gr.keys[c], ".own")
	}

	allocs := func(n, bases, depth int) float64 {
		gr, _ := inheritances(n, bases, depth)
		return testing.AllocsPerRun(3, func() {
			p := newOwnCodePass(gr)
			for key, line := range p.lines {
				p.contract(key, line)
			}
		})
	}
	one := allocs(50, 4, 8)
	for _, two := range []float64{allocs(100, 4, 8), allocs(50, 8, 8), allocs(50, 4, 16)} {
		require.Less(t, two, 2.5*one)
	}
}

// BenchmarkInherited is a held graph of 1,000 contracts of 4 bases, each of these 8 types deep.
func BenchmarkInherited(b *testing.B) {
	for _, depth := range []int{8, 16} {
		b.Run(fmt.Sprint(depth), func(b *testing.B) {
			gr, full := inheritances(1000, 4, depth)
			b.ReportAllocs()
			for b.Loop() {
				p := newOwnCodePass(gr)
				p.slots = full.slots
				for key, line := range p.lines {
					p.contract(key, line)
				}
			}
		})
	}
}
