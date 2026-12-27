package conformance

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

const modelPath = module + "internal/model"

// typedFile is one parsed and type-checked file of the index.
type typedFile struct {
	rel  string
	fset *token.FileSet
	file *ast.File
	info *types.Info
}

var (
	typedOnce  sync.Once
	typedFiles []typedFile
	typedModel *types.Package
	typedErr   []string
)

// loadTyped type-checks every package of the index, test files included, once per test binary.
func loadTyped(t *testing.T) ([]typedFile, *types.Package) {
	t.Helper()
	root := backendRoot(t)
	typedOnce.Do(func() {
		cfg := &packages.Config{
			Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
				packages.NeedTypesInfo,
			Dir:   root,
			Tests: true,
		}
		pkgs, err := packages.Load(cfg, "./internal/...", "./cmd/...",
			"./indexer/...", "./held/...", "./gql/...", "./libfetch/...")
		if err != nil {
			typedErr = append(typedErr, err.Error())
			return
		}
		seen := map[string]bool{}
		for _, p := range pkgs {
			for _, e := range p.Errors {
				typedErr = append(typedErr, e.Error())
			}
			if p.PkgPath == modelPath && p.Types != nil {
				typedModel = p.Types
			}
			for _, f := range p.Syntax {
				name := p.Fset.Position(f.Pos()).Filename
				if seen[name] || !strings.HasPrefix(name, root+string(filepath.Separator)) {
					continue
				}
				seen[name] = true
				rel, err := filepath.Rel(root, name)
				if err != nil {
					typedErr = append(typedErr, err.Error())
					continue
				}
				if strings.HasPrefix(filepath.ToSlash(rel), repofileDir+"/") || thirdParty(filepath.ToSlash(rel)) {
					continue // the tests' helper (repofileDir) and foreign code
				}
				typedFiles = append(typedFiles, typedFile{rel: filepath.ToSlash(rel), fset: p.Fset, file: f, info: p.TypesInfo})
			}
		}
		sort.Slice(typedFiles, func(i, j int) bool { return typedFiles[i].rel < typedFiles[j].rel })
	})
	require.Empty(t, typedErr)
	require.NotNil(t, typedModel)
	return typedFiles, typedModel
}

func roleOfFile(rel string) role {
	r, _, _ := classify(filepath.ToSlash(filepath.Dir(rel)))
	return r
}

func position(f typedFile, n ast.Node) string {
	p := f.fset.Position(n.Pos())
	return f.rel + ":" + itoa(p.Line)
}

func itoa(i int) string { return sprintf("%d", i) }

// isModelType reports whether t is the named model type name.
func isModelType(t types.Type, name string) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == modelPath && n.Obj().Name() == name
}

// checkIdentity reports comparisons and switches of language or framework identities against constants in shared
// code (R2): only a language or catalogue package knows its own identity value. Comparing two identities (a
// lookup) is allowed.
func checkIdentity(files []typedFile) []string {
	var out []string
	identity := func(t types.Type) bool {
		return t != nil && (isModelType(t, "LanguageID") || isModelType(t, "FrameworkID"))
	}
	for _, f := range files {
		if !sharedRoles[roleOfFile(f.rel)] {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BinaryExpr:
				constant := func(e ast.Expr) bool { tv, ok := f.info.Types[e]; return ok && tv.Value != nil }
				if (n.Op == token.EQL || n.Op == token.NEQ) && (identity(f.info.TypeOf(n.X)) || identity(f.info.TypeOf(n.Y))) &&
					(constant(n.X) || constant(n.Y)) {
					out = append(out, position(f, n)+": compares a language or framework identity with a constant")
				}
			case *ast.SwitchStmt:
				if n.Tag != nil && identity(f.info.TypeOf(n.Tag)) {
					out = append(out, position(f, n)+": switches on a language or framework identity")
				}
			}
			return true
		})
	}
	return out
}

// enumConstants returns the constants of the model enum named by t (zero value …Invalid), without Invalid; nil if
// t is not a model enum.
func enumConstants(t types.Type) []*types.Const {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path() != modelPath {
		return nil
	}
	scope := n.Obj().Pkg().Scope()
	var out []*types.Const
	isEnum := false
	for _, name := range scope.Names() {
		c, ok := scope.Lookup(name).(*types.Const)
		if !ok || !types.Identical(c.Type(), n) {
			continue
		}
		if strings.HasSuffix(name, "Invalid") && constant.Compare(c.Val(), token.EQL, constant.MakeInt64(0)) {
			isEnum = true
			continue
		}
		if strings.HasPrefix(name, "No") && len(name) > 2 && name[2] >= 'A' && name[2] <= 'Z' {
			continue
		}
		out = append(out, c)
	}
	if !isEnum {
		return nil
	}
	return out
}

// checkExhaustive reports switches over a model enum that do not list every value (R3). A default clause does not
// replace listing the values.
func checkExhaustive(files []typedFile) []string {
	var out []string
	for _, f := range files {
		ast.Inspect(f.file, func(n ast.Node) bool {
			sw, ok := n.(*ast.SwitchStmt)
			if !ok || sw.Tag == nil {
				return true
			}
			consts := enumConstants(f.info.TypeOf(sw.Tag))
			if consts == nil {
				return true
			}
			listed := map[string]bool{}
			for _, s := range sw.Body.List {
				for _, e := range s.(*ast.CaseClause).List {
					if tv, ok := f.info.Types[e]; ok && tv.Value != nil {
						listed[tv.Value.ExactString()] = true
					}
				}
			}
			var missing []string
			for _, c := range consts {
				if !listed[c.Val().ExactString()] {
					missing = append(missing, c.Name())
				}
			}
			if len(missing) > 0 {
				out = append(out, position(f, sw)+": switch misses "+strings.Join(missing, ", "))
			}
			return true
		})
	}
	return out
}

// checkHelperAPI reports uses, in language and catalogue packages, of translate identifiers not declared in
// translate's helper files (translate/helper*.go).
func checkHelperAPI(files []typedFile) []string {
	var out []string
	translatePath := module + "internal/translate"
	for _, f := range files {
		r := roleOfFile(f.rel)
		if r != roleLangPkg && r != roleCatPkg {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			obj := f.info.Uses[sel.Sel]
			if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != translatePath {
				return true
			}
			if pos := f.fset.Position(obj.Pos()); !strings.HasPrefix(filepath.Base(pos.Filename), "helper") {
				out = append(out, position(f, sel)+": uses translate."+obj.Name()+", which is not in the helper API")
			}
			return true
		})
	}
	return out
}

func TestTypedRules(t *testing.T) {
	files, _ := loadTyped(t)
	require.Empty(t, checkIdentity(files), "R2: identity comparisons in shared code")
	require.Empty(t, checkExhaustive(files), "R3: non-exhaustive switches over model enums")
	require.Empty(t, checkHelperAPI(files), "R1: translate used beyond its helper API")
}
