package conformance

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
)

// synthetic type-checks in-memory packages (import path → file name → source) in the given order.
func synthetic(t *testing.T, order []string, srcs map[string]map[string]string) []typedFile {
	t.Helper()
	fset := token.NewFileSet()
	done := map[string]*types.Package{}
	std := importer.Default()
	imp := importerFunc(func(path string) (*types.Package, error) {
		if p, ok := done[path]; ok {
			return p, nil
		}
		return std.Import(path)
	})
	var out []typedFile
	for _, path := range order {
		var files []*ast.File
		var rels []string
		for name, src := range srcs[path] {
			f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
			require.NoError(t, err)
			files = append(files, f)
			rels = append(rels, name)
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{},
			Defs: map[*ast.Ident]types.Object{}}
		cfg := types.Config{Importer: imp}
		p, err := cfg.Check(path, fset, files, info)
		require.NoError(t, err)
		done[path] = p
		for i, f := range files {
			out = append(out, typedFile{rel: rels[i], fset: fset, file: f, info: info})
		}
	}
	return out
}

type importerFunc func(string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

func TestTypedRules_fire(t *testing.T) {
	idx := module + "internal/"
	files := synthetic(t, []string{idx + "model", idx + "translate", idx + "link", idx + "lang/golang"},
		map[string]map[string]string{
			idx + "model": {"internal/model/m.go": `package model
type LanguageID uint16
type Color uint8
const (
	ColorInvalid Color = iota
	ColorRed
	ColorBlue
)
type Flags uint8
const (
	FlagA Flags = 1 << iota
	FlagB
)
`},
			idx + "translate": {
				"internal/translate/helper.go": "package translate\nfunc Help() {}\n",
				"internal/translate/walk.go":   "package translate\nfunc Walk() {}\n",
			},
			idx + "link": {"internal/link/l.go": `package link
import "github.com/corbulo-ai/scrinia/internal/model"
func Same(a, b model.LanguageID) bool { return a == b }
func IsFirst(a model.LanguageID) bool { return a == 1 }
func Name(c model.Color) string {
	switch c {
	case model.ColorRed:
		return "red"
	default:
		return ""
	}
}
func Full(c model.Color) string {
	switch c {
	case model.ColorRed, model.ColorBlue:
		return "known"
	}
	return ""
}
func Bits(f model.Flags) bool {
	switch f {
	case model.FlagA:
		return true
	}
	return false
}
`},
			idx + "lang/golang": {"internal/lang/golang/g.go": `package golang
import "github.com/corbulo-ai/scrinia/internal/translate"
func Use() { translate.Help(); translate.Walk() }
`},
		})

	id := checkIdentity(files)
	require.Len(t, id, 1)
	require.Contains(t, id[0], "l.go:4: compares a language or framework identity with a constant")

	ex := checkExhaustive(files)
	require.Len(t, ex, 1, "only the partial switch over an enum; a bit set and a full switch pass")
	require.Contains(t, ex[0], "l.go:6: switch misses ColorBlue")

	h := checkHelperAPI(files)
	require.Len(t, h, 1)
	require.Contains(t, h[0], "uses translate.Walk")
}
