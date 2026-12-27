package python

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestConstructibleAlongTheMRO: a library class's construction is established by the first class of its MRO
// defining __init__ or __new__ (Python's own __mro__ of the classes):
//   - Both(Mixin, Base): Both, Mixin, Base: Base's __init__, defined once: constructible;
//   - Made(Mixin, Maker): Made, Mixin, Maker: Maker's __new__ builds the instance itself: not;
//   - Ext(Mixin, dict): Mixin, then dict, a builtin the run does not read, which may define either: not;
//   - Bare(Mixin, Plain): Bare, Mixin, Plain, all read, none defines either: constructible.
//
// The first-base walk stopped at a class of several bases, so Both and Bare were not constructible.
func TestConstructibleAlongTheMRO(t *testing.T) {
	m := &module{name: "lib", lib: &libModule{}}
	u := &unit{classes: map[string]*class{}}
	add := func(qn string, methods []string, bases []string, libBases ...string) {
		c := &class{qn: qn, mod: m, node: &Node{}, bases: append(bases, libBases...), libBases: libBases, resolved: true,
			methods: map[string]*Node{}, defs: map[string]int{}, open: len(bases)+len(libBases) > 1 || len(libBases) > 0}
		for _, n := range methods {
			c.methods[n], c.defs[n] = &Node{}, 1
		}
		u.classes[qn] = c
	}
	add("lib.Base", []string{"__init__"}, nil)
	add("lib.Maker", []string{"__new__"}, nil)
	add("lib.Mixin", []string{"helper"}, nil)
	add("lib.Plain", nil, nil)
	add("lib.Both", nil, []string{"lib.Mixin", "lib.Base"})
	add("lib.Made", nil, []string{"lib.Mixin", "lib.Maker"})
	add("lib.Ext", nil, []string{"lib.Mixin"}, "dict")
	add("lib.Bare", nil, []string{"lib.Mixin", "lib.Plain"})
	got := map[string]bool{}
	for _, qn := range []string{"lib.Both", "lib.Made", "lib.Ext", "lib.Bare"} {
		got[qn] = u.constructible(qn)
	}
	require.Equal(t, map[string]bool{"lib.Both": true, "lib.Made": false, "lib.Ext": false, "lib.Bare": true}, got)
}
