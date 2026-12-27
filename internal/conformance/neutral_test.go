package conformance

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// neutralDirs are the shared packages that read a language's facts and never its names.
var neutralDirs = []string{"internal/link", "internal/derive", "internal/store", "internal/pipeline",
	"internal/run", "internal/walk", "internal/graphaccess", "internal/memgraph", "internal/translate", "internal/capacity", "internal/kit"}

// languageNames are string literals that name one language's runner, entry points, predeclared types, closure
// naming, package rule or one framework's request methods.
var languageNames = map[string]bool{"Test": true, "Benchmark": true, "Fuzz": true, "Example": true, "main": true,
	"init": true, "error": true, ".func": true, "internal": true, "GET": true, "HEAD": true, "POST": true, "PUT": true,
	"PATCH": true, "DELETE": true, "OPTIONS": true, "CONNECT": true, "TRACE": true}

// nameSplitters split or test a name by a separator.
var nameSplitters = map[string]bool{"Cut": true, "CutPrefix": true, "CutSuffix": true, "HasPrefix": true,
	"HasSuffix": true, "Index": true, "LastIndex": true, "Split": true, "SplitN": true}

// neutralExceptions are the sites the rule does not hold yet, each with its reason; each fails the test once its
// site is gone.
var neutralExceptions = map[string]string{
	"internal/run/unit.go \"internal\"": "the name of the internal failure class, not a package rule",
}

// TestSharedCodeIsLanguageNeutral: shared code tests no language's names: no string literal of
// languageNames, and no strings.Cut, HasPrefix or a like call splitting a name at a "." literal.
func TestSharedCodeIsLanguageNeutral(t *testing.T) {
	root := backendRoot(t)
	found := map[string]bool{}
	var bad []string
	for _, f := range readTree(t) {
		if f.test || !hasPrefixAny(f.dir, neutralDirs) {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, filepath.Join(root, f.rel), nil, 0)
		require.NoError(t, err)
		report := func(n ast.Node, site string) {
			if _, ok := neutralExceptions[f.rel+" "+site]; ok {
				found[f.rel+" "+site] = true
				return
			}
			bad = append(bad, f.rel+":"+itoa(fset.Position(n.Pos()).Line)+": "+site)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				if v, err := strconv.Unquote(x.Value); x.Kind == token.STRING && err == nil && languageNames[v] {
					report(x, x.Value)
				}
			case *ast.CallExpr:
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "strings" || !nameSplitters[sel.Sel.Name] {
					return true
				}
				for _, a := range x.Args {
					if lit, ok := a.(*ast.BasicLit); ok && lit.Value == `"."` {
						report(x, "strings."+sel.Sel.Name+" "+lit.Value)
					}
				}
			}
			return true
		})
	}
	sort.Strings(bad)
	require.Empty(t, bad, "language names in shared code: read the language's facts instead")
	for site := range neutralExceptions {
		require.True(t, found[site], "exception %q names no site any more: delete it", site)
	}
}
