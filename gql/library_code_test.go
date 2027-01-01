package gql_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// withLibrary is a program that uses a library whose declarations are held, and that has a store, a lock, a route and a loop of its own.
var withLibrary = map[string]string{
	"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire github.com/gin-gonic/gin v1.10.0\n",
	"go.sum": "github.com/gin-gonic/gin v1.10.0 h1:nTuyha1TYqgedzytsKYqna+DfLos46nTv2ygFy86HFU=\n",
	"m.go": `package m

import "github.com/gin-gonic/gin"

func Serve() {
	r := gin.New()
	r.GET("/", func(c *gin.Context) { c.String(200, "x") })
	r.Run()
}
`,
}

// answersComplete are the lists in data (the answer of doc) that say they are complete, by their path.
func answersComplete(data any, path string) []string {
	var out []string
	switch v := data.(type) {
	case map[string]any:
		if v["complete"] == true {
			out = append(out, path)
		}
		for k, x := range v {
			out = append(out, answersComplete(x, path+"."+k)...)
		}
	case []any:
		for _, x := range v {
			out = append(out, answersComplete(x, path)...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// dataOf is the data of doc's answer; one part of it may be refused.
func dataOf(t *testing.T, rd query.Reader, doc string) any {
	t.Helper()
	roles, err := gql.NewCallRoleTable(nil, withheld.Options{{Programs: []string{"forge"}, Flags: []string{"--private-key"}}})
	require.NoError(t, err)
	out, err := gql.Run(t.Context(), gql.Config{Reader: rd, Session: newSession(t), CallRoles: roles.WithManagerFiles([]string{".npmrc"}, []string{"package.json"}, nil)}, doc, gql.JSON)
	require.NoError(t, err, "%s: %s", doc, out)
	var answer struct{ Data any }
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	return answer.Data
}

// listsOf are the fields of type name whose answer says whether it is complete, each as it is asked: with the arguments it needs.
func listsOf(t *testing.T, schema *ast.Schema, name string) map[string]*ast.FieldDefinition {
	t.Helper()
	out := map[string]*ast.FieldDefinition{}
	for _, f := range schema.Types[name].Fields {
		if of := schema.Types[f.Type.Name()]; f.Type.Elem == nil && of.Kind == ast.Object && of.Fields.ForName("complete") != nil {
			out[f.Name] = f
		}
	}
	return out
}

// TestNoListIsCompleteOfALibrary: a library's code is not in the graph but for its declarations. No list of the schema says "complete" when
// it is asked of a library's place, or of what is inside a library's function.
func TestNoListIsCompleteOfALibrary(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", withLibrary)
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	require.NoError(t, err)
	var files struct {
		Files struct{ Rows []struct{ Path string } }
	}
	askGQL(t.Context(), t, rd, newSession(t), `{ files(origin: Library) { rows(first: 100) { path } } }`, &files)
	require.NotEmpty(t, files.Files.Rows)
	lib := files.Files.Rows[0].Path
	require.True(t, strings.HasPrefix(lib, "@lib/"), lib)
	n := 0
	for name, f := range listsOf(t, schema, schema.Query.Name) {
		if f.Arguments.ForName("in") == nil {
			continue
		}
		n++
		doc := fmt.Sprintf(`{ %s(in: %q) { complete } }`, name, lib)
		assert.Empty(t, answersComplete(dataOf(t, rd, doc), ""), doc)
	}
	require.Greater(t, n, 15, "the lists of the query that take a place")
	for _, doc := range []string{
		fmt.Sprintf(`{ at(place: "%s:12") { total complete } }`, lib),
		`{ functions(named: "gin.New", match: EndsWith) { total complete } }`,
		`{ ops(owner: "gin.New", match: EndsWith) { total complete } }`,
		`{ conditions(owner: "gin.New", match: EndsWith) { total complete } }`,
		`{ regions(owner: "gin.New", match: EndsWith) { total complete } }`,
		`{ loops(owner: "gin.New", match: EndsWith) { total complete } }`,
	} {
		assert.Empty(t, answersComplete(dataOf(t, rd, doc), ""), doc)
	}
	// the lists on a row that is a library's own function, field or type, but those that its declaration states whole and those that are of
	// the repository by what they say (the literals beside a constant, the objects its variables are given)
	declared := map[string][]string{"Field": {"types", "literals"}, "Type": {"fields", "inherits", "embeds", "implements", "ancestors", "presets"}}
	for typ, rows := range map[string]string{
		"Function": `ops(callee: ["gin.New"], op: [Call]) { rows { callee { %s } } }`,
		"Type":     `types(named: "gin.Engine") { rows(first: 3) { %s } }`,
		"Field":    `fields(of: "gin.Engine") { rows(first: 3) { %s } }`,
	} {
		for name, f := range listsOf(t, schema, typ) {
			if slices.Contains(declared[typ], name) {
				continue
			}
			args := ""
			if name == "reachedByInput" {
				args = "(source: [Body])"
			}
			doc := "{ " + fmt.Sprintf(rows, name+args+" { complete }") + " }"
			assert.Empty(t, answersComplete(dataOf(t, rd, doc), ""), "%s of a library's %s: %s", f.Name, typ, doc)
		}
	}
	// what is asked of the repository is as before
	require.Equal(t, []string{".conditions", ".functions", ".loops"}, answersComplete(dataOf(t, rd,
		`{ functions(in: "m.go") { complete } loops(owner: "m.Serve") { complete } conditions(in: "m.go") { complete } }`), ""))
}

// TestFunctionsOfALibraryByName: a function that a library has is not "none, complete" when it is asked by name: called here or not, by its
// package too. Of two modules in one graph both are read, and their functions are rows.
func TestFunctionsOfALibraryByName(t *testing.T) {
	t.Parallel()
	files := maps.Clone(withLibrary)
	delete(files, "go.mod")
	delete(files, "go.sum")
	for name, text := range map[string]string{
		"app/go.mod": withLibrary["go.mod"] + "\nrequire example.com/tools v0.0.0\n\nreplace example.com/tools => ../tools\n", "app/go.sum": withLibrary["go.sum"],
		"app/m.go":     withLibrary["m.go"],
		"app/run.go":   "package m\n\nimport \"example.com/tools/work\"\n\nfunc Run() { work.Do() }\n",
		"tools/go.mod": "module example.com/tools\n\ngo 1.22\n", "tools/work/work.go": "package work\n\nfunc Do() { more() }\n\nfunc more() {}\n",
	} {
		files[name] = text
	}
	delete(files, "m.go")
	rd := languageReader(t, "go", files)
	type list struct {
		Total    int
		Complete bool
		Gaps     []struct{ Reason, At, Read string }
	}
	of := func(doc string) list {
		t.Helper()
		var got struct{ Functions list }
		askGQL(t.Context(), t, rd, newSession(t), doc, &got)
		return got.Functions
	}
	for _, name := range []string{"gin-gonic/gin", "gin.New", "gin.Engine.NoRoute", "gin.nothingHasThis"} {
		got := of(fmt.Sprintf(`{ functions(named: %q) { total complete gaps { reason at read } } }`, name))
		require.Zero(t, got.Total, name)
		require.False(t, got.Complete, name)
		require.Equal(t, "LibraryBodyNotImported", got.Gaps[0].Reason, name)
		require.Contains(t, got.Gaps[0].At, "gin-gonic/gin", name)
	}
	for name, total := range map[string]int{"work.Do": 1, "example.com/tools/work": 2, "tools/work.more": 1, "nobodyHasThis": 0} {
		got := of(fmt.Sprintf(`{ functions(named: %q) { total complete gaps { reason at read } } }`, name))
		require.Equal(t, total, got.Total, name)
		require.True(t, got.Complete, "%s: %+v", name, got.Gaps)
	}
}

// TestSubtypes_ofAnInterface: the types of the repository that fit its interface are listed, and that a library's type may fit is a gap: here
// gin.Engine does.
func TestSubtypes_ofAnInterface(t *testing.T) {
	t.Parallel()
	files := maps.Clone(withLibrary)
	files["run.go"] = "package m\n\ntype Runner interface{ Run(addr ...string) error }\n\ntype Own struct{}\n\nfunc (Own) Run(addr ...string) error { return nil }\n"
	var got struct {
		Types struct {
			Rows []struct {
				Subtypes struct {
					Complete bool
					Rows     []struct{ Name string }
				}
			}
		}
	}
	askGQL(t.Context(), t, languageReader(t, "go", files), newSession(t), `{ types(named: "m.Runner", match: EndsWith) { rows { subtypes { complete rows { name } } } } }`, &got)
	require.Equal(t, "example.com/m.Own", got.Types.Rows[0].Subtypes.Rows[0].Name)
	require.False(t, got.Types.Rows[0].Subtypes.Complete)
}
