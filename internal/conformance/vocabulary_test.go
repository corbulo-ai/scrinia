package conformance

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/require"
)

// baselineVocabulary is the language and framework names no shared package may contain in a string literal or an
// identifier. Language and catalogue packages add their own through an exported Vocabulary variable. Words that
// are also ordinary English (echo, mux, fiber, express, spring) are left out: the import rule and the identity
// rule are the real enforcement, and this scan only catches the plain spellings.
var baselineVocabulary = []string{
	"go", "golang", "typescript", "javascript", "python", "java", "kotlin", "csharp", "dotnet", "rust", "solidity",
	"clang", "cpp", "ruby", "php",
	"gin", "gonic", "gorilla", "labstack", "gofiber", "chi", "cosmos", "gorm", "sqlx", "django", "flask", "fastapi",
	"nestjs", "nextjs", "rails", "laravel", "symfony", "axum", "actix", "openzeppelin",
}

// words splits an identifier or a string into lower-case words: on non-alphanumerics, and between a lower-case
// letter or digit and an upper-case letter.
func words(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1])):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return out
}

// checkVocabulary reports vocabulary words in the string literals and the declared identifiers of a shared
// package's file. Identifiers the file only uses (an imported package's method) are other packages' names.
func checkVocabulary(rel string, f *ast.File, vocab map[string]bool) []string {
	var out []string
	hit := func(what, text string) {
		for _, w := range words(text) {
			if vocab[w] {
				out = append(out, sprintf("%s: %s %q contains %q", rel, what, text, w))
				return
			}
		}
	}
	declared := func(ids ...*ast.Ident) {
		for _, id := range ids {
			if id != nil {
				hit("identifier", id.Name)
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BasicLit:
			if n.Kind == token.STRING {
				if s, err := strconv.Unquote(n.Value); err == nil {
					hit("string", s)
				}
			}
		case *ast.FuncDecl:
			declared(n.Name)
		case *ast.TypeSpec:
			declared(n.Name)
		case *ast.ValueSpec:
			declared(n.Names...)
		case *ast.Field:
			declared(n.Names...)
		case *ast.ImportSpec:
			return false
		}
		return true
	})
	return out
}

// declaredVocabulary reads the Vocabulary string-slice variables of language and catalogue packages.
func declaredVocabulary(t *testing.T, files []goFile) []string {
	t.Helper()
	var out []string
	fset := token.NewFileSet()
	for _, gf := range files {
		r := roleOfFile(gf.rel)
		if (r != roleLangPkg && r != roleCatPkg) || gf.test {
			continue
		}
		f, err := parser.ParseFile(fset, backendRoot(t)+"/"+gf.rel, nil, 0)
		require.NoError(t, err)
		ast.Inspect(f, func(n ast.Node) bool {
			vs, ok := n.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || vs.Names[0].Name != "Vocabulary" || len(vs.Values) != 1 {
				return true
			}
			if cl, ok := vs.Values[0].(*ast.CompositeLit); ok {
				for _, e := range cl.Elts {
					if bl, ok := e.(*ast.BasicLit); ok && bl.Kind == token.STRING {
						s, err := strconv.Unquote(bl.Value)
						require.NoError(t, err)
						out = append(out, strings.ToLower(s))
					}
				}
			}
			return false
		})
	}
	return out
}

func TestVocabulary(t *testing.T) {
	files := readTree(t)
	vocab := map[string]bool{}
	for _, w := range append(baselineVocabulary, declaredVocabulary(t, files)...) {
		require.GreaterOrEqual(t, len(w), 2, "vocabulary word %q is too short to match safely", w)
		vocab[w] = true
	}
	fset := token.NewFileSet()
	var found []string
	for _, gf := range files {
		if !sharedRoles[roleOfFile(gf.rel)] {
			continue
		}
		f, err := parser.ParseFile(fset, backendRoot(t)+"/"+gf.rel, nil, 0)
		require.NoError(t, err)
		found = append(found, checkVocabulary(gf.rel, f, vocab)...)
	}
	require.Empty(t, found)
}

func TestVocabulary_fire(t *testing.T) {
	vocab := map[string]bool{"go": true, "gin": true}
	src := `package link
var a = "github.com/gin-gonic/gin"
func isGoFile() {}
func use() { x.Go() }
var fine = "a gopher's goto" // gopher and goto are other words
`
	f, err := parser.ParseFile(token.NewFileSet(), "l.go", src, 0)
	require.NoError(t, err)
	got := checkVocabulary("l.go", f, vocab)
	require.Len(t, got, 2)
	require.Contains(t, got[0], `contains "gin"`)
	require.Contains(t, got[1], `"isGoFile" contains "go"`)
	require.Equal(t, []string{"is", "go", "file"}, words("isGoFile"))
	require.Equal(t, []string{"httproute", "v2"}, words("HTTPRoute_v2"))
}
