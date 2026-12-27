package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
)

// A method of an interface literal is named by the one package-level alias of its package that names the literal
// (go/types gives the method the literal itself as receiver, pointer-identical to the alias's type): its symbol's
// receiver is the alias and its match key stays the literal's. A literal with no alias, or with two names (an alias
// of the alias), has no receiver: one of two names would be a guess. Control: a declared interface's method is
// named by the interface.
func TestLiteralMethodNamedByItsAlias(t *testing.T) {
	const src = `package kv

type KVStore = interface{ Set(k, v []byte) error }

type Pair = interface{ Get() int }
type PairToo = Pair

type Named interface{ Put() }

var Bare interface{ Del() }

func useAlias(s KVStore) error { return s.Set(nil, nil) }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "kv.go", src, 0)
	require.NoError(t, err)
	pkg, err := (&types.Config{}).Check("example.org/kv", fset, []*ast.File{f}, nil)
	require.NoError(t, err)
	u := &unitTrans{u: &unit{importPath: "example.org/kv", pkgID: "example.org/kv"}, pkg: pkg, localOwner: map[*types.TypeName]string{}}
	method := func(typ, name string) *types.Func {
		obj, _, _ := types.LookupFieldOrMethod(pkg.Scope().Lookup(typ).Type(), false, pkg, name)
		require.NotNil(t, obj, "%s.%s", typ, name)
		return obj.(*types.Func)
	}
	tests := []struct {
		name        string
		fn          *types.Func
		recv, match string
	}{
		{"one alias names the literal", method("KVStore", "Set"), "KVStore", "Set"},
		{"an alias of the alias: two names", method("Pair", "Get"), "", "Get"},
		{"no alias", method("Bare", "Del"), "", "Del"},
		{"a declared interface (control)", method("Named", "Put"), "Named", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := u.objSym(tt.fn)
			require.Equal(t, tt.recv, s.Recv)
			require.Equal(t, tt.match, s.Match)
		})
	}
}
