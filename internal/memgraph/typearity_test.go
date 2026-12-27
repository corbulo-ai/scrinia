package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestTypeArities: a declaration's arity is its signature's, or, for an alias, the arity of the declaration it names,
// however long the chain; a chain ending in a library name, a shared key or a circular alias resolves none.
func TestTypeArities(t *testing.T) {
	t.Parallel()
	sig := arity{params: 2, required: 1}
	gr := &Graph{typeByKey: map[string]uint32{"p.H0": 0, "p.Shared": noType, "p.C1": 20, "p.C2": 21}}
	under := map[uint32]underlying{0: {ar: sig}, 30: {named: "lib.F"}, 31: {named: "p.Shared"}, 20: {named: "p.C2"}, 21: {named: "p.C1"}}
	// H1 … H9, each an alias of the one before
	for i := uint32(1); i < 10; i++ {
		gr.typeByKey["p.H"+string(rune('0'+i))] = i
		under[i] = underlying{named: "p.H" + string(rune('0'+i-1))}
	}
	gr.typeUnderlyings(under)
	for i := uint32(0); i < 10; i++ {
		a, ok := gr.typeArity[i]
		require.True(t, ok, "H%d", i)
		require.Equal(t, sig, a, "H%d", i)
	}
	for _, n := range []uint32{20, 21, 30, 31} {
		_, ok := gr.typeArity[n]
		require.False(t, ok, "declaration %d", n)
	}
}

// TestTypeBasics: a defined type or an alias is built on the basic type its underlying type is, or on the one of the
// defined type or alias it names, however long the chain. A declaration that is neither (a struct, an enumeration)
// is built on none, and so is one that reaches a basic type through such a declaration; a chain ending in a library
// name, a shared key, a signature or a circular alias resolves none.
func TestTypeBasics(t *testing.T) {
	t.Parallel()
	i32 := basicType{kind: model.BasicInt, bits: 32}
	gr := &Graph{typeByKey: map[string]uint32{
		"p.Level": 0, "p.Grade": 1, "p.Same": 2, "p.Enum": 10, "p.OverEnum": 11, "p.Shared": noType, "p.C1": 20, "p.C2": 21, "p.Handler": 40,
	}}
	under := map[uint32]underlying{
		0:  {basic: i32, transparent: true},         // type Level int32
		1:  {named: "p.Level", transparent: true},   // type Grade Level
		2:  {named: "p.Grade", transparent: true},   // type Same = Grade
		10: {basic: i32},                            // an enumeration stored over an integer
		11: {named: "p.Enum", transparent: true},    // an alias of the enumeration
		20: {named: "p.C2", transparent: true},      // a circular alias
		21: {named: "p.C1", transparent: true},      //
		30: {named: "lib.T", transparent: true},     // an alias of a library type
		31: {named: "p.Shared", transparent: true},  // an alias of a name two declarations share
		40: {ar: arity{params: 1, required: 1}},     // a function signature
		41: {named: "p.Handler", transparent: true}, // an alias of it
	}
	gr.typeUnderlyings(under)
	for _, n := range []uint32{0, 1, 2} {
		bt, ok := gr.typeBasic[n]
		require.True(t, ok, "declaration %d", n)
		require.Equal(t, i32, bt, "declaration %d", n)
	}
	for _, n := range []uint32{10, 11, 20, 21, 30, 31, 40, 41} {
		_, ok := gr.typeBasic[n]
		require.False(t, ok, "declaration %d", n)
	}
	_, ok := gr.typeArity[41]
	require.True(t, ok, "the alias of a signature keeps its arity")
	_, ok = gr.typeArity[0]
	require.False(t, ok, "a number is no signature")
}
