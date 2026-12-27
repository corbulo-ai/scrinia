package golang

import (
	"go/token"
	"go/types"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// notProduced are go/ast node types the parser never produces for a file (TR1): ast.Package is the deprecated
// directory container of ast.NewPackage.
var notProduced = map[string]bool{"Package": true}

// TestEveryASTNodeHasARow reads go/ast's node types from the standard-library artifact (the export data the
// translator itself is checked against) and requires every one to be named by a construct-table row (TR1).
func TestEveryASTNodeHasARow(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	data, ok := l.std.Lookup("linux/amd64", "go/ast")
	require.True(t, ok)
	pkg, err := readExport(token.NewFileSet(), map[string]*types.Package{}, "go/ast", data)
	require.NoError(t, err)
	node := pkg.Scope().Lookup("Node").Type().Underlying().(*types.Interface)
	named := map[string]bool{}
	for _, r := range table {
		for _, n := range strings.Split(r.Node, ",") {
			named[n] = true
		}
	}
	var missing, nodes []string
	for _, name := range pkg.Scope().Names() {
		tn, ok := pkg.Scope().Lookup(name).(*types.TypeName)
		if !ok || !tn.Exported() {
			continue
		}
		if _, isStruct := tn.Type().Underlying().(*types.Struct); !isStruct || !types.Implements(types.NewPointer(tn.Type()), node) {
			continue
		}
		nodes = append(nodes, name)
		if !named[name] && !notProduced[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	require.NotEmpty(t, nodes)
	require.Empty(t, missing, "go/ast node types without a construct-table row")
}
