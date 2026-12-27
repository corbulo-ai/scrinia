package model

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

// Two literal types of one base key apart by their values; two literal rows of one value key as one type, and a
// row of another kind keys as before (its key reads no literal).
func TestTypeKeysLiteralTypes(t *testing.T) {
	b := NewSurfaceBuilder()
	num := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicFloat, Bits: 64, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1, Lit: NoLit})
	lit := func(v float64) TypeIx {
		l := b.AddLit(LitFloat, math.Float64bits(v), NoStr)
		return b.AddType(TypeSpec{Kind: TypeLiteral, Elem: num, Key: NoType, Sym: NoSym, Len: -1, Lit: l})
	}
	one, minusTwo, oneAgain := lit(1), lit(-2), lit(1)
	s := b.Finish()
	keys := NewTypeKeys(&s.Syms, &s.Types, &s.TypeMembers, &s.Strings, &s.Lits)
	tests := []struct {
		name string
		a, b TypeIx
		same bool
	}{
		{name: "1 and -2 are two types", a: one, b: minusTwo, same: false},
		{name: "1 twice is one type", a: one, b: oneAgain, same: true},
		{name: "a literal type is not its base", a: one, b: num, same: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.same, keys.Key(tt.a) == keys.Key(tt.b))
		})
	}
	// a base type's key does not depend on the literal table
	without := NewTypeKeys(&s.Syms, &s.Types, &s.TypeMembers, &s.Strings, &Lits{})
	require.Equal(t, keys.Key(num), without.Key(num))
}
