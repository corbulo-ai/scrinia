package conformance

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// counterSteps are the packages whose counters the pipeline reduces: they count by typed run.Counter ids.
var counterSteps = []string{"internal/pipeline", "internal/link", "internal/derive"}

// TestNoSubstringCounters: no counter is steered by a substring of its label. In the counting steps, no
// strings.Contains, HasPrefix or HasSuffix takes a string literal (typed counters).
func TestNoSubstringCounters(t *testing.T) {
	root := backendRoot(t)
	var bad []string
	for _, f := range readTree(t) {
		if f.test || !hasPrefixAny(f.dir, counterSteps) {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, filepath.Join(root, f.rel), nil, 0)
		require.NoError(t, err)
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "strings" ||
				(sel.Sel.Name != "Contains" && sel.Sel.Name != "HasPrefix" && sel.Sel.Name != "HasSuffix") {
				return true
			}
			for _, a := range call.Args {
				if lit, ok := a.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					bad = append(bad, f.rel+":"+itoa(fset.Position(call.Pos()).Line)+": strings."+sel.Sel.Name+" on "+lit.Value)
				}
			}
			return true
		})
	}
	require.Empty(t, bad, "counters steered by a substring: count by a typed run.Counter")
}
