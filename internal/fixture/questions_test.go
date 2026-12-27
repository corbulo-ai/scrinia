package fixture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRender_parityForm: a GraphQL response written by hand renders to the lines the parity form states (the top of
// questions.go): a leaf per line, a list of objects a line per element with its fields as k=v, an empty list "-", a
// list of scalars one sorted line, a place its marker or "?file:line", a function's name its short form, a path's
// rows its marked places in order, and an error its own line.
func TestRender_parityForm(t *testing.T) {
	dir := t.TempDir()
	src := "package main\n\nfunc Target() {} // @target\n\nfunc caller() { // @caller\n\tTarget()\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	p, err := ReadProgram(dir, "go")
	require.NoError(t, err)

	doc, err := p.Document(`{ function(place: "@target") { name } }`)
	require.NoError(t, err)
	require.Equal(t, `{ function(place: "main.go:3") { name } }`, doc)
	_, err = p.Document(`{ function(place: "@nowhere") { name } }`)
	require.ErrorContains(t, err, "no marker @nowhere")

	response := `{"data": {"function": {
		"name": "example.com/parity.Target",
		"callers": {"total": 1, "complete": true, "rows": [{"name": "example.com/parity.caller", "place": "main.go:5"},
			{"name": "example.com/parity.caller", "place": "main.go:5"}]},
		"callees": {"rows": []},
		"tags": ["b", "a", "b"],
		"site": "main.go:6",
		"chain": {"rows": [{"path": {"rows": [{"place": "main.go:5"}, {"place": "main.go:6"}, {"place": "main.go:3"}]}}]}
	}}, "errors": [{"message": "a partial answer"}]}`
	got, err := p.Answer([]byte(response))
	require.NoError(t, err)
	require.Equal(t, []string{
		"error: a partial answer",
		"function.callees.rows: -",
		"function.callers.complete: true",
		"function.callers.rows: name=caller place=@caller",
		"function.callers.total: 1",
		"function.chain.rows: path=@caller>@target",
		"function.name: target",
		"function.site: ?main.go:6",
		"function.tags: [a,b]",
	}, got)

	var data any
	require.NoError(t, json.Unmarshal([]byte(`{"a": null}`), &data))
	require.Equal(t, []string{"a: null"}, p.Render(data))
	require.Equal(t, "", FirstDifference([]string{"x", "y"}, []string{"y", "x", "x"}))
	require.Equal(t, `missing "y"`, FirstDifference([]string{"x", "y"}, []string{"x"}))
	require.Equal(t, `extra "z"`, FirstDifference([]string{"x"}, []string{"x", "z"}))
}

// TestRender_valueIdentity: a value's identity is an id of one generation, so the parity form shows it as the places
// of the answer's rows that hold it: two rows with one identity show the same places, a row alone its own, a null
// stays null, and a row with no place adds none.
func TestRender_valueIdentity(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := "package main\n\nfunc f(n int) int {\n\tg(n) // @u1\n\tg(n) // @u2\n\tn = 2\n\treturn n // @u3\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	p, err := ReadProgram(dir, "go")
	require.NoError(t, err)
	response := `{"data": {"ops": {"rows": [
		{"place": "main.go:4", "valueIdentity": "f#value0"},
		{"place": "main.go:5", "valueIdentity": "f#value0"},
		{"place": "main.go:7", "valueIdentity": "f#value6"},
		{"place": "main.go:6", "valueIdentity": null},
		{"valueIdentity": "f#value9"}
	]}}}`
	got, err := p.Answer([]byte(response))
	require.NoError(t, err)
	require.Equal(t, []string{
		"ops.rows: place=?main.go:6 valueIdentity=null",
		"ops.rows: place=@u1 valueIdentity=[@u1,@u2]",
		"ops.rows: place=@u2 valueIdentity=[@u1,@u2]",
		"ops.rows: place=@u3 valueIdentity=[@u3]",
		"ops.rows: valueIdentity=-",
	}, got)
}

// TestReadQuestions: a question's document, its neutral answer and a language's override; a question with no
// answer is an error, not a test failure.
func TestReadQuestions(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "questions.txt")
	require.NoError(t, os.WriteFile(file, []byte("a comment\n? q1\n{ a }\n=>\na: 1\n# why rust differs\n=>.rust\na: 2\n"), 0o644))
	qs, err := ReadQuestions(file)
	require.NoError(t, err)
	require.Len(t, qs, 1)
	require.Equal(t, "q1", qs[0].ID)
	require.Equal(t, "{ a }", qs[0].Doc)
	require.Equal(t, []string{"a: 1"}, qs[0].Expected("go"))
	require.Equal(t, []string{"a: 2"}, qs[0].Expected("rust"))

	require.NoError(t, os.WriteFile(file, []byte("? q1\n{ a }\n"), 0o644))
	_, err = ReadQuestions(file)
	require.ErrorContains(t, err, "has no answer")
	require.NoError(t, os.WriteFile(file, []byte("? q1\n{ a }\n=>.cobol\na: 1\n"), 0o644))
	_, err = ReadQuestions(file)
	require.ErrorContains(t, err, `no language "cobol"`)
}
