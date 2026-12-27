package cfamily

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOverloadsOfEachGroupNumbersItsOwn: one function met under two names (ns::eq where its inline namespace is
// omitted, ns::v1::eq where a unit printed it) is in two overload groups. Each group numbers its own members, so
// every member of a group has its own ordinal, whatever order the groups are visited in: v1's eq(int, int) is 0
// among ns::eq's {v1 eq(int, int), v2 eq(int, int)} and 0 among ns::v1::eq's {eq(int, int), eq(int, long)}, v2's is
// 1 (@1), and v1's eq(int, long) is 1. One entry per callable gave the later group's ordinal to both, in map order.
func TestOverloadsOfEachGroupNumbersItsOwn(t *testing.T) {
	fn := func(q, usr, sig string) *Decl {
		return &Decl{Decl: "Function", File: "h.hpp", Self: &Ref{Name: "eq", Q: q, USR: usr, Sig: sig}}
	}
	v1ii := "c:@N@ns@N@v1@F@eq#I#I#"
	decls := []*Decl{
		fn("ns::eq", v1ii, "(int, int)"),
		fn("ns::eq", "c:@N@ns@N@v2@F@eq#I#I#", "(int, int)"),
		fn("ns::v1::eq", v1ii, "(int, int)"),
		fn("ns::v1::eq", "c:@N@ns@N@v1@F@eq#I#L#", "(int, long)"),
	}
	for range 50 { // map order varies run to run: every visit gives the same numbers
		ov := overloadsOf(decls)
		var got []overload
		for _, d := range decls {
			o, ok := ov.of(d.Self)
			require.True(t, ok)
			got = append(got, o)
		}
		require.Equal(t, []overload{
			{ord: 0, key: "eq(int, int)"},
			{ord: 1, key: "eq(int, int)@1", again: "@1"},
			{ord: 0, key: "eq(int, int)"},
			{ord: 1, key: "eq(int, long)"},
		}, got)
	}
}
