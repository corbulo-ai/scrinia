package gql_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

var linesFiles = map[string]string{
	"go.mod": "module app\n\ngo 1.22\n",
	"app.go": `package app

import "net/http"

// Slack answers at slack.com.
func Post(path string) error {
	_, err := http.Get("https://slack.com/api/" + path)
	return err
}

func Caller() { _ = Post("x") }

func Quiet() {
	// nothing for slack.com here
}
`,
	"app_test.go":     "package app\n\nconst host = \"slack.com\"\n",
	"README.md":       "Ask slack.com.\n",
	"image.png":       "\x89PNG\x00slack.com\n",
	".env":            "HOST=slack.com\n",
	"deploy/app.yaml": "host: slack.com\npassword: hunter2slack.com\nkey:\n  private_key: |\n    -----BEGIN PRIVATE KEY-----\n    slack.com\n    -----END PRIVATE KEY-----\nlast: slack.com\n",
}

type linesAnswer struct {
	Data struct {
		SourceLines *struct {
			Answer   string
			Total    int
			Complete bool
			Gaps     []struct{ Place, Read string }
			Rows     []struct {
				Place, Source string
				Comment       *bool
				Checked       bool
				Function      *struct{ Name string }
				Ops           struct{ Rows []struct{ Op string } }
			}
		}
		Ops       struct{ Rows []struct{ Place, Op string } }
		Functions struct {
			Rows []struct {
				Name    string
				Callers struct {
					Rows []struct{ Owner struct{ Name string } }
				}
			}
		}
	}
	Errors []struct{ Message string }
}

// linesAsker answers documents of one session over linesFiles, with the checkout they are in.
func linesAsker(t *testing.T, bound time.Duration) (ask func(ctx context.Context, doc string) (linesAnswer, string), dir string) {
	t.Helper()
	h := heldfixture.Hold(t, linesFiles)
	dir = t.TempDir()
	for name, text := range linesFiles {
		p := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(text), 0o600))
	}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	roles, err := gql.NewCallRoleTable(nil, withheld.Options{{Programs: []string{"forge"}, Flags: []string{"--private-key"}}})
	require.NoError(t, err)
	return func(ctx context.Context, doc string) (got linesAnswer, out string) {
		t.Helper()
		out, err := gql.Run(ctx, gql.Config{Reader: h.Reader, Session: sess, Checkout: dir, CallRoles: roles, Bound: bound, RefuseAbsent: true}, doc, gql.JSON)
		if out == "" {
			require.NoError(t, err)
		}
		require.NoError(t, json.Unmarshal([]byte(out), &got), out)
		return got, out
	}, dir
}

// TestSourceLines: every line of a text that the index lists is found, with its function and whether it is a comment; what may hold a secret
// is never told, found or not; and the answer leads on to the operations and the functions.
func TestSourceLines(t *testing.T) {
	ask, dir := linesAsker(t, 0)
	got, out := ask(t.Context(), `{ sourceLines(text: "slack.com") { answer total complete gaps { place read } rows(first: 100) { place source comment checked function { name } ops { rows { op } } } } }`)
	l := got.Data.SourceLines
	require.NotNil(t, l, out)
	type row struct {
		place, function string
		comment         string
		checked         bool
	}
	var rows []row
	for _, r := range l.Rows {
		x := row{place: r.Place, comment: "unknown", checked: r.Checked}
		if r.Function != nil {
			x.function = r.Function.Name
		}
		if r.Comment != nil {
			x.comment = map[bool]string{true: "yes", false: "no"}[*r.Comment]
		}
		rows = append(rows, x)
	}
	require.Equal(t, []row{{"README.md:1", "", "unknown", false}, {"app.go:5", "", "yes", true}, {"app.go:7", "app.Post", "no", true}, {"app.go:14", "app.Quiet", "yes", true},
		{"deploy/app.yaml:1", "", "unknown", true}, {"deploy/app.yaml:8", "", "unknown", true}}, rows)
	require.Equal(t, 6, l.Total)
	require.NotEmpty(t, l.Rows[2].Ops.Rows)
	require.Empty(t, l.Rows[3].Ops.Rows)
	require.NotContains(t, out, "hunter2")
	told := map[string]string{}
	for _, g := range l.Gaps {
		told[g.Place] = g.Read
	}
	require.Len(t, told, 4)
	require.Contains(t, told["deploy/app.yaml:1"], "a value which code uses as a secret is not told if it is found")
	require.Contains(t, told[".env:0"], "an environment file")
	require.Contains(t, told["deploy/app.yaml:0"], "may hold a secret")
	require.Contains(t, told["app_test.go:3"], "1 lines in test files: tests: true lists them")
	require.False(t, l.Complete)

	// a line that declares a constant leads on by it; and how much was searched
	got2, out := ask(t.Context(), `{ sourceLines(text: "slack.com", tests: true, in: "app") { searched rows { place declares { name readers { total } } } } }`)
	require.Contains(t, out, `{"place":"app_test.go:3","declares":[{"name":"app.host","readers":{"total":0}}]}`)
	require.Contains(t, out, `{"place":"app.go:7","declares":[]}`)
	require.Contains(t, out, `"searched":"2 files were searched whole"`)
	require.NotNil(t, got2.Data.SourceLines)
	_, out = ask(t.Context(), `{ sourceLines(text: "slack.com") { searched } }`)
	require.Contains(t, out, `"searched":"3 files were searched whole, and 1 but for 5 lines that may hold a secret; 1 were not searched (gaps)"`)

	// from the text to who reaches it
	got, out = ask(t.Context(), `{ ops(within: "`+l.Answer+`", op: [Call]) { rows { place op } } functions(within: "`+l.Answer+`") { rows { name callers { rows { owner { name } } } } } }`)
	require.Len(t, got.Data.Ops.Rows, 1, out)
	require.Equal(t, "app.go:7", got.Data.Ops.Rows[0].Place)
	require.Len(t, got.Data.Functions.Rows, 2, out)
	require.Equal(t, "app.Post", got.Data.Functions.Rows[0].Name)
	require.Equal(t, "app.Caller", got.Data.Functions.Rows[0].Callers.Rows[0].Owner.Name)
	require.Equal(t, "app.Quiet", got.Data.Functions.Rows[1].Name)

	// what the gaps say of secrets is the same for a text that only they hold and for one that is nowhere
	told2 := func(text string) string {
		_, out := ask(t.Context(), `{ sourceLines(text: "`+text+`") { total complete gaps { place read } } }`)
		return out
	}
	require.Equal(t, told2("nowhere at all"), told2("hunter2"))
	require.Equal(t, told2("nowhere at all"), told2("HOST="))

	for doc, want := range map[string][]string{
		`regex: "^// .*com\\.$"`:                            {"app.go:5"},
		`regex: "^ask", ignoreCase: true`:                   {"README.md:1"},
		`text: ["func Post", "func Quiet"]`:                 {"app.go:6", "app.go:13"},
		`text: "slack.com", in: "app_test.go"`:              {},
		`text: "slack.com", in: "app_test.go", tests: true`: {"app_test.go:3"},
		`text: "slack.com", language: "go"`:                 {"app.go:5", "app.go:7", "app.go:14"},
	} {
		got, out := ask(t.Context(), `{ sourceLines(`+doc+`) { rows { place } } }`)
		require.NotNil(t, got.Data.SourceLines, out)
		places := []string{}
		for _, r := range got.Data.SourceLines.Rows {
			places = append(places, r.Place)
		}
		require.Equal(t, want, places, doc)
	}
	for doc, says := range map[string]string{
		``: "takes text or regex", `text: "a", regex: "b"`: "takes text or regex", `text: ""`: "is in every line", `regex: "(?=a)"`: "RE2",
		`regex: "((a{1000}){1000}){1000}"`: "RE2", `text: "a\nb"`: "is in no line",
	} {
		_, out := ask(t.Context(), strings.ReplaceAll(`{ sourceLines(`+doc+`) { total } }`, "()", ""))
		require.Contains(t, out, says, doc)
	}

	// a page after the first, and its total
	got, _ = ask(t.Context(), `{ sourceLines(text: "slack.com") { total rows(first: 2, after: "4") { place } } }`)
	require.Len(t, got.Data.SourceLines.Rows, 2)
	require.Equal(t, 6, got.Data.SourceLines.Total)

	// a file that changed since, and one that went
	require.NoError(t, os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app // slack.com\n"), 0o600))
	require.NoError(t, os.Remove(filepath.Join(dir, "README.md")))
	got, out = ask(t.Context(), `{ sourceLines(text: "slack.com") { total complete gaps { place read } rows { place } } }`)
	require.Equal(t, 2, got.Data.SourceLines.Total, out)
	require.Contains(t, out, "app.go: it changed since the index was made")
	require.Contains(t, out, "README.md: it is not in the checkout any more")
}

// TestSourceLines_ends: a question whose time is over ends with what says so, whatever its expression.
func TestSourceLines_ends(t *testing.T) {
	ask, dir := linesAsker(t, 100*time.Millisecond)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte(strings.Repeat(strings.Repeat("a", 2000)+"\n", 20000)), 0o600))
	start := time.Now()
	_, out := ask(t.Context(), `{ sourceLines(regex: "(a*)*(a|aa)*(x+x+)+y") { total } }`)
	require.Less(t, time.Since(start), 20*time.Second)
	require.Contains(t, out, `"stopped"`)
	require.NotContains(t, out, `"total"`)
}

// TestSourceLines_usedAsSecret: a value that nothing but the code tells to be a secret is not told, and the answer for it is the one for a
// text that is nowhere.
func TestSourceLines_usedAsSecret(t *testing.T) {
	files := map[string]string{"go.mod": "module app\n\ngo 1.22\n",
		"app.go":      "package app\n\nimport (\n\t\"encoding/hex\"\n\t\"os\"\n)\n\nfunc Sign() ([]byte, error) { return hex.DecodeString(os.Getenv(\"SIGNER\")) }\n",
		"values.yaml": "SIGNER: plainword\nOTHER: otherword\n"}
	h := heldfixture.Hold(t, files)
	dir := t.TempDir()
	for name, text := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	roles, err := gql.NewCallRoleTable([]gql.CallRoleEntry{{Key: "encoding/hex.DecodeString", Role: "credential", Kind: "secret_key", Args: []int{0}, Why: "a test"}},
		withheld.Options{{Programs: []string{"forge"}, Flags: []string{"--private-key"}}})
	require.NoError(t, err)
	ask := func(text string) string {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: sess, Checkout: dir, CallRoles: roles},
			`{ sourceLines(text: "`+text+`") { total complete gaps { place read } rows { place source } } }`, gql.JSON)
		require.NoError(t, err)
		return out
	}
	require.Contains(t, ask("otherword"), `"place":"values.yaml:2"`)
	require.Contains(t, ask("nowhere"), "a value which code uses as a secret is not told if it is found")
	require.Equal(t, ask("nowhere"), ask("plainword"))
}
