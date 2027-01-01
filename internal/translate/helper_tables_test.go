package translate

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestTables_oneRowEach: a type and a literal are one row whenever they are asked for, and another wherever one thing of them
// differs.
func TestTables_oneRowEach(t *testing.T) {
	types, lits := 0, 0
	tb := &tables{str: func(string) model.StrIx { return 0 }, types: map[string]model.TypeIx{}, lits: map[litKey]model.LitIx{},
		addT: func(model.TypeSpec) model.TypeIx { types++; return model.TypeIx(types) },
		addL: func(model.LitKind, uint64, model.StrIx) model.LitIx { lits++; return model.LitIx(lits) }}
	member := func(kind model.MemberKind, name model.StrIx, ty model.TypeIx, tag model.StrIx, flags model.MemberFlags) []model.MemberSpec {
		return []model.MemberSpec{{Kind: kind, Name: name, Type: ty, Tag: tag, Flags: flags}}
	}
	base := model.TypeSpec{Kind: model.TypeNamed, Elem: model.NoType, Key: model.NoType, Sym: 1, Len: -1}
	with := func(change func(*model.TypeSpec)) model.TypeSpec { s := base; change(&s); return s }
	all := []model.TypeSpec{base,
		with(func(s *model.TypeSpec) { s.Kind = model.TypeFunc }), with(func(s *model.TypeSpec) { s.Basic = 2 }),
		with(func(s *model.TypeSpec) { s.Bits = 300 }), with(func(s *model.TypeSpec) { s.Flags = 1 }),
		with(func(s *model.TypeSpec) { s.Elem = 1 }), with(func(s *model.TypeSpec) { s.Key = 1 }),
		with(func(s *model.TypeSpec) { s.Sym = 128 }), with(func(s *model.TypeSpec) { s.Len = 1 }),
		with(func(s *model.TypeSpec) { s.Kind, s.Lit = model.TypeLiteral, 1 }), with(func(s *model.TypeSpec) { s.Kind, s.Lit = model.TypeLiteral, 2 }),
		with(func(s *model.TypeSpec) { s.Members = member(1, 1, 1, 1, 0) }), with(func(s *model.TypeSpec) { s.Members = member(2, 1, 1, 1, 0) }),
		with(func(s *model.TypeSpec) { s.Members = member(1, 200, 1, 1, 0) }), with(func(s *model.TypeSpec) { s.Members = member(1, 1, 200, 1, 0) }),
		with(func(s *model.TypeSpec) { s.Members = member(1, 1, 1, 200, 0) }), with(func(s *model.TypeSpec) { s.Members = member(1, 1, 1, 1, 1) }),
		with(func(s *model.TypeSpec) { s.Members = append(member(1, 1, 1, 1, 0), member(1, 1, 1, 1, 0)...) }),
	}
	for range 2 {
		for i, s := range all {
			require.Equal(t, model.TypeIx(i+1), tb.typ(s), "type %d", i)
		}
		for i, l := range []litKey{{model.LitInt, 1, ""}, {model.LitInt, 2, ""}, {model.LitInt, 1, "1"}, {model.LitString, 1, ""}} {
			require.Equal(t, model.LitIx(i+1), tb.lit(l.kind, l.bits, l.text), "literal %d", i)
		}
	}
}
