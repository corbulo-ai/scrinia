package golang

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Every declaration other code names by key has its own stable key (Identity): same-named fields of two
// types, an embedded field and the type it embeds, a local interface's method and a package interface's, blank
// type names and blank fields, and a type name declared again in another block of one function. Translating the
// package passes the refusal of shared keys (translate.CheckDeclKeys).
func TestDeclKeysDistinct(t *testing.T) {
	t.Parallel()
	o := translateAll(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.25\n",
		"p/p.go": `package p

type a struct{ n int }

type b struct{ n int }

type t struct{ k int }

type holder struct {
	t
	_ int
	_ string
}

type I interface{ m() }

type _ int

type _ string

func f() int {
	type I interface{ m() }
	var i I
	_ = i
	{
		type x struct{ n int }
		_ = x{}
	}
	{
		type x struct{ n int }
		_ = x{}
	}
	return 0
}
`})
	f := o.files["p/p.go"]
	require.NotNil(t, f)
	seen := map[model.KeyHash]int{}
	named := 0
	for i, k := range f.Decls.Kind {
		switch k {
		case model.DeclCallable, model.DeclField, model.DeclVariable, model.DeclTypeDecl:
			prev, dup := seen[f.Decls.Key[i]]
			require.False(t, dup, "declarations %d and %d share a key", prev, i)
			seen[f.Decls.Key[i]] = i
			named++
		case model.DeclInvalid, model.DeclImport, model.DeclTypeParam, model.DeclParam, model.DeclResult, model.DeclNamespace,
			model.DeclVariant, model.DeclBase:
		}
	}
	// a, a.n, b, b.n, t, t.k, holder, holder.t, two blank fields, I, I.m, two blank types, f, f's I, I.m,
	// two x, two x.n
	require.Equal(t, 21, named)
}
