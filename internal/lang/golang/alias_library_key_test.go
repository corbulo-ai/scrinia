package golang

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
)

// mapImporter resolves the fixture's own packages and the standard library.
type mapImporter map[string]*types.Package

func (m mapImporter) Import(path string) (*types.Package, error) {
	if p, ok := m[path]; ok {
		return p, nil
	}
	return importer.Default().Import(path)
}

// A library that re-exports its internal package's types by alias (go.temporal.io/sdk: workflow.Selector =
// internal.Selector, testsuite.TestWorkflowEnvironment = internal.TestWorkflowEnvironment) has its methods called by
// the declaring package's key: a call through the alias names <lib>/internal.T#M, the key the hunted rules use. A
// function the re-exporting package declares itself (workflow.ExecuteActivity, which calls internal's) keeps its own
// package: control.
func TestAliasedLibraryMethodKeysOnDeclaringPackage(t *testing.T) {
	sources := []struct{ path, src string }{
		{"example.org/sdk/internal", `package internal

type TestWorkflowEnvironment struct{ n int }

func (e *TestWorkflowEnvironment) OnActivity(a any) {}

type Selector interface{ AddFuture(f any) Selector }

type Future interface{ Get(v any) error }

func ExecuteActivity(a any) Future { return nil }
`},
		{"example.org/sdk/testsuite", `package testsuite

import "example.org/sdk/internal"

type TestWorkflowEnvironment = internal.TestWorkflowEnvironment
`},
		{"example.org/sdk/workflow", `package workflow

import "example.org/sdk/internal"

type (
	Selector = internal.Selector
	Future   = internal.Future
)

func ExecuteActivity(a any) Future { return internal.ExecuteActivity(a) }
`},
		{"example.org/app", `package app

import (
	"example.org/sdk/testsuite"
	"example.org/sdk/workflow"
)

func Run(env *testsuite.TestWorkflowEnvironment, s workflow.Selector) {
	env.OnActivity(nil)
	s.AddFuture(nil)
	_ = workflow.ExecuteActivity(nil).Get(nil)
}
`},
	}
	fset := token.NewFileSet()
	imp := mapImporter{}
	var app *types.Package
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	for _, s := range sources {
		f, err := parser.ParseFile(fset, s.path+".go", s.src, 0)
		require.NoError(t, err)
		p, err := (&types.Config{Importer: imp}).Check(s.path, fset, []*ast.File{f}, info)
		require.NoError(t, err, s.path)
		imp[s.path] = p
		app = p
	}
	u := &unitTrans{u: &unit{importPath: app.Path(), pkgID: app.Path()}, pkg: app, localOwner: map[*types.TypeName]string{}}
	called := map[string]string{} // the call's selector text -> the callee's key
	for sel, selection := range info.Selections {
		s := u.objSym(selection.Obj())
		called[sel.Sel.Name] = s.Pkg + "." + s.Recv + "#" + s.Name
	}
	for id, obj := range info.Uses {
		if fn, ok := obj.(*types.Func); ok && fn.Signature().Recv() == nil && id.Name == "ExecuteActivity" && fn.Pkg().Path() == "example.org/sdk/workflow" {
			s := u.objSym(fn)
			called["workflow.ExecuteActivity"] = s.Pkg + "." + s.Recv + "#" + s.Name
		}
	}
	require.Equal(t, "example.org/sdk/internal.TestWorkflowEnvironment#OnActivity", called["OnActivity"])
	require.Equal(t, "example.org/sdk/internal.Selector#AddFuture", called["AddFuture"])
	require.Equal(t, "example.org/sdk/internal.Future#Get", called["Get"])
	require.Equal(t, "example.org/sdk/workflow.#ExecuteActivity", called["workflow.ExecuteActivity"])
}
