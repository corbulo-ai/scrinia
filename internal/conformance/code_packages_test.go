package conformance

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

// notStageCode are the packages of this module a stage's code version leaves out (codeversion.OfPackages), each with
// its reason; every other package a stage imports, directly or not, is code its units run and is in its version.
var notStageCode = map[string]string{
	"fanout":               "how a unit's parts are run beside each other, never what they give",
	"internal/model":       "the stored model: a model change redoes no unit",
	"internal/store":       "the stored format: a format change redoes no unit",
	"internal/run":         "the runtime that schedules units, not their work",
	"internal/capacity":    "the limits: a unit's key holds the values of the limits it reads",
	"internal/boundary":    "the events a run emits",
	"internal/config":      "the run's configuration",
	"internal/codeversion": "the version itself",
	"internal/catalog":     "the catalogue: a unit's key holds the rules it looked up, subpackages included",
}

func isStageCode(rel string) bool {
	if thirdParty(rel) {
		return false // a stage versions its grammar by the grammar's fingerprint
	}
	for p := range notStageCode {
		if rel == p || (p == "internal/catalog" && strings.HasPrefix(rel, p+"/")) {
			return false
		}
	}
	return true
}

// TestCodePackagesCoverTheImports: a stage that versions its units by the code they run (a package with
// code_packages.go) lists exactly its own package and every package of this module it imports, directly or not,
// but notStageCode; each listed with that package's own sources. Before, Python's, Java's and Ruby's versions held
// their own package alone: a change to the kit they translate through (kit/front, kit/lower, kit/ctree) redid none
// of their units, and their stored outputs of the earlier kit were reused.
func TestCodePackagesCoverTheImports(t *testing.T) {
	root := backendRoot(t)
	var stages []string
	require.NoError(t, filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == "third_party") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "code_packages.go" {
			rel, err := filepath.Rel(root, filepath.Dir(p))
			if err != nil {
				return err
			}
			stages = append(stages, filepath.ToSlash(rel))
		}
		return nil
	}))
	for _, want := range []string{"internal/lang/python", "internal/lang/java", "internal/lang/ruby", "internal/lang/golang",
		"internal/lang/typescript", "internal/lang/rust", "internal/lang/c", "internal/lang/cpp", "internal/lang/cfamily",
		"internal/lang/solidity", "internal/lang/dotenv", "internal/lang/dockerfile", "internal/lang/jsonfile", "internal/lang/procfile", "internal/lang/shellscript", "internal/lang/sqlfile", "internal/lang/tomlfile", "internal/lang/unitfile", "internal/lang/yaml", "internal/derive", "internal/derive/across",
		"internal/link", "internal/memgraph", "internal/datadoc"} {
		require.Contains(t, stages, want, "a stage that keys units by its code lists the code it runs")
	}
	patterns := make([]string, len(stages))
	for i, s := range stages {
		patterns[i] = "./" + s
	}
	pkgs, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps, Dir: root}, patterns...)
	require.NoError(t, err)
	byPath := map[string]*packages.Package{}
	for _, p := range pkgs {
		byPath[p.PkgPath] = p
	}
	var problems []string
	for _, s := range stages {
		p := byPath[module+s]
		require.NotNil(t, p, s)
		want := []string{s}
		seen := map[string]bool{}
		var visit func(*packages.Package)
		visit = func(q *packages.Package) {
			for path, imp := range q.Imports {
				if seen[path] || !strings.HasPrefix(path, module) {
					continue
				}
				seen[path] = true
				if rel := strings.TrimPrefix(path, module); isStageCode(rel) {
					want = append(want, rel)
				}
				visit(imp)
			}
		}
		visit(p)
		slices.Sort(want)
		got, errs := listedCodePackages(t, root, s)
		problems = append(problems, errs...)
		slices.Sort(got)
		if !slices.Equal(want, got) {
			problems = append(problems, fmt.Sprintf("%s lists %v, runs %v", s, got, want))
		}
	}
	require.Empty(t, problems)
}

// listedCodePackages reads what stage s's code_packages.go lists: the codePackages variable's initialiser and the
// CodeSources function's body. An entry is a codeversion.Package literal or a map entry (a literal key, or an index
// assignment), with ownSource for s itself or <pkg>.CodeSource() of the package at that path; a call of another
// package's CodePackages() or CodeSources() lists what that package's code_packages.go lists. A problem is an entry
// whose source is not its path's own.
func listedCodePackages(t *testing.T, root, s string) (paths, problems []string) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(root, s, "code_packages.go"), nil, 0)
	require.NoError(t, err)
	imports := map[string]string{} // local name -> path relative to the module
	for _, im := range f.Imports {
		path, err := strconv.Unquote(im.Path.Value)
		require.NoError(t, err)
		name := path[strings.LastIndex(path, "/")+1:]
		if im.Name != nil {
			name = im.Name.Name
		}
		imports[name] = strings.TrimPrefix(path, module)
	}
	entry := func(keyExpr, source ast.Expr) {
		lit, ok := keyExpr.(*ast.BasicLit)
		if !ok {
			return
		}
		path, err := strconv.Unquote(lit.Value)
		require.NoError(t, err)
		paths = append(paths, path)
		switch x := source.(type) {
		case *ast.Ident:
			if x.Name != "ownSource" || path != s {
				problems = append(problems, fmt.Sprintf("%s: %s is listed with %s", s, path, x.Name))
			}
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			var id *ast.Ident
			if ok {
				id, ok = sel.X.(*ast.Ident)
			}
			if !ok || sel.Sel.Name != "CodeSource" || imports[id.Name] != path {
				problems = append(problems, fmt.Sprintf("%s: %s is not listed with its own CodeSource()", s, path))
			}
		default:
			problems = append(problems, fmt.Sprintf("%s: %s is listed with %T", s, path, source))
		}
	}
	visit := func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			var path, source ast.Expr
			for _, e := range x.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Path" {
					path = kv.Value
				} else if ok && k.Name == "Source" {
					source = kv.Value
				} else if _, ok := kv.Key.(*ast.BasicLit); ok {
					entry(kv.Key, kv.Value) // a map entry
				}
			}
			if path != nil {
				entry(path, source)
			}
		case *ast.AssignStmt:
			if ix, ok := x.Lhs[0].(*ast.IndexExpr); ok && len(x.Rhs) == 1 {
				entry(ix.Index, x.Rhs[0])
			}
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "CodePackages" || sel.Sel.Name == "CodeSources") {
				if id, ok := sel.X.(*ast.Ident); ok && imports[id.Name] != "" {
					more, probs := listedCodePackages(t, root, imports[id.Name])
					paths, problems = append(paths, more...), append(problems, probs...)
				}
			}
		}
		return true
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				if vs, ok := sp.(*ast.ValueSpec); ok && len(vs.Names) == 1 && vs.Names[0].Name == "codePackages" {
					for _, v := range vs.Values {
						ast.Inspect(v, visit)
					}
				}
			}
		case *ast.FuncDecl:
			if d.Name.Name == "CodeSources" {
				ast.Inspect(d.Body, visit)
			}
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths), problems
}
