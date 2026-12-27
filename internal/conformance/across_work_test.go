package conformance

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAcrossLoopsCharge: every loop of derive across charges the work counter of its unit toward the AcrossWork
// fuse: a statement of the loop's body is a call Add on a work counter
// (an identifier or a field named w). A loop over a fixed-size composite literal (a constant-size enum) is exempt.
func TestAcrossLoopsCharge(t *testing.T) {
	root := backendRoot(t)
	var bad []string
	for _, f := range readTree(t) {
		if f.test || f.dir != "internal/derive/across" {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, filepath.Join(root, f.rel), nil, 0)
		require.NoError(t, err)
		ast.Inspect(file, func(n ast.Node) bool {
			var body *ast.BlockStmt
			switch l := n.(type) {
			case *ast.ForStmt:
				body = l.Body
			case *ast.RangeStmt:
				if _, fixed := l.X.(*ast.CompositeLit); fixed {
					return true
				}
				body = l.Body
			default:
				return true
			}
			if !charges(body) {
				bad = append(bad, fmt.Sprintf("%s:%d", f.rel, fset.Position(n.Pos()).Line))
			}
			return true
		})
	}
	sort.Strings(bad)
	require.Empty(t, bad, "loops of derive across that charge no work (%d)", len(bad))
}

// charges reports whether a statement of body is a call Add on a work counter.
func charges(body *ast.BlockStmt) bool {
	for _, s := range body.List {
		es, ok := s.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := es.X.(*ast.CallExpr)
		if !ok {
			continue
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Add" {
			continue
		}
		switch x := sel.X.(type) {
		case *ast.Ident:
			if x.Name == "w" {
				return true
			}
		case *ast.SelectorExpr:
			if x.Sel.Name == "w" {
				return true
			}
		}
	}
	return false
}
