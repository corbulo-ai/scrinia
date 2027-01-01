package gql_test

import (
	"cmp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/gql/keycalls"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestCallee_newerGo: a project of a newer Go than the one the library was read at calls the same functions: Go keeps a function of its
// library under its name and with its type. So the callee of such a call is known whether a rule states what it does (time.Now) or none
// does (Request.Context), and the call is complete as in a project of the version read. A later version than any there is is no
// different: no list of versions is asked.
func TestCallee_newerGo(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"1.22", "1.26.12", "1.27.5", "1.99"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo " + version + "\n", "a.go": `package m

import (
	"io"
	"net/http"
	"strings"
	"time"
)

func F(r *http.Request, c io.Closer) any {
	var b strings.Builder
	b.WriteString("x")
	_ = c.Close
	return []any{time.Now(), r.Context(), b.String()}
}
`})
			var got struct {
				Ops struct {
					Rows []struct {
						Callee         []struct{ Name string }
						CalleeComplete bool
						CalleeGaps     []struct{ Reason, Read string }
					}
				}
			}
			askGQL(t.Context(), t, rd, newSession(t), `{ ops(op: [Call]) { rows { callee { name } calleeComplete calleeGaps { reason read } } } }`, &got)
			complete := map[string]bool{}
			for _, r := range got.Ops.Rows {
				require.Len(t, r.Callee, 1)
				complete[r.Callee[0].Name] = r.CalleeComplete
				require.Empty(t, r.CalleeGaps, r.Callee[0].Name)
			}
			require.Equal(t, map[string]bool{"strings.Builder.WriteString": true, "time.Now": true, "net/http.Request.Context": true, "strings.Builder.String": true}, complete)
		})
	}
}

// TestOverview_otherVersions: that a library was read at another version than the program has is said once for the library, with both
// versions and how many calls go to it: the calls of functions a rule describes, and of those none does. A program of the version read,
// or of an earlier one, has no such row.
func TestOverview_otherVersions(t *testing.T) {
	t.Parallel()
	ask := func(version string) string {
		cfg := gql.Config{Session: newSession(t), Pin: pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo " + version + "\n", "m.go": `package m

import (
	"net/http"
	"time"
)

func F(r *http.Request) any {
	time.Sleep(time.Second)
	own()
	return []any{time.Now(), time.Now(), r.Context()}
}

func own() {}
`})}
		var err error
		cfg.CallRoles, err = keycalls.Table()
		require.NoError(t, err)
		out, err := gql.Run(t.Context(), cfg, `{ overview { otherVersions { library read has calls } } }`, gql.JSON)
		require.NoError(t, err)
		return out
	}
	require.JSONEq(t, `{"data":{"overview":{"otherVersions":[{"library":"std","read":["go1.25.7"],"has":["1.99"],"calls":4}]}}}`, ask("1.99"))
	require.JSONEq(t, `{"data":{"overview":{"otherVersions":[]}}}`, ask("1.22"))
}

// TestOtherVersion_whereItIsUsed: a call of a library that was read at another version than the program has names its callee and is
// complete as to that, for which function runs is settled by name and type. What the function does is known of the version read
// alone: whoever asks for it is told both versions, at the row, asked or not, and a list chosen by it and a way of a value through the
// call are not complete for it. At the version read nothing of that is said, and Go's own library, read at another version in both
// programs, never says it.
func TestOtherVersion_whereItIsUsed(t *testing.T) {
	t.Parallel()
	sources := map[string]string{"github.com/google/uuid": "package uuid\n\nfunc NewString() string\n", "github.com/decred/base58": "package base58\n\nfunc Decode(b string) []byte\n"}
	read := map[string]string{"github.com/google/uuid": "v1.6.0", "github.com/decred/base58": "v1.0.3"}
	ask := func(version, doc string) string { // version "": each library at the version read
		mod, sum, libs := "module example.com/m\n\ngo 1.99\n", "", map[string]string{}
		for module, source := range sources {
			v := cmp.Or(version, read[module])
			dir := "go/" + module + "/@v/" + v + "/"
			libs[dir+"go.mod"], libs[dir+"lib.go"], libs[dir+"VERIFIED"] = "module "+module+"\n\ngo 1.22\n", source, "h1:"+module+"=\n"
			mod, sum = mod+"require "+module+" "+v+"\n", sum+module+" "+v+" h1:"+module+"=\n"+module+" "+v+"/go.mod h1:mod=\n"
		}
		h := heldfixture.HoldLibraries(t, map[string]string{"go.mod": mod, "go.sum": sum, "m.go": `package m

import (
	"os"

	"github.com/decred/base58"
	"github.com/google/uuid"
)

func F(s string) []byte {
	os.Remove("a")
	sink(os.Getenv("HOME"))
	take(uuid.NewString())
	return base58.Decode(s)
}

func sink(s string) {}
func take(s string) {}
`}, libs)
		require.Empty(t, h.Failed)
		table, err := keycalls.Table()
		require.NoError(t, err)
		out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: newSession(t), CallRoles: table}, doc, gql.JSON)
		require.NoError(t, err)
		return out
	}
	const other = `{"library":"github.com/google/uuid","read":["v1.6.0"],"has":["v1.9.0"]}`
	const text = `what a call of github.com/google/uuid does is known of v1.6.0, and the program has v1.9.0`

	// which function runs: complete in both
	callee := `{ ops(op: [Call], callee: ["github.com/google/uuid.NewString"]) { complete rows { calleeComplete callee { name } } } }`
	for _, version := range []string{"", "v1.9.0"} {
		require.JSONEq(t, `{"data":{"ops":{"complete":true,"rows":[{"calleeComplete":true,"callee":[{"name":"github.com/google/uuid.NewString"}]}]}}}`, ask(version, callee))
	}
	// what it does: said at the row, and by the list chosen by it
	effect := `{ ops(effect: [RandomRead]) { complete gaps { reason place read } rows { effect } } }`
	require.JSONEq(t, `{"data":{"ops":{"complete":true,"gaps":[],"rows":[{"effect":["RandomRead"]}]}}}`, ask("", effect))
	require.JSONEq(t, `{"data":{"ops":{"complete":false,"gaps":[{"reason":"StubVersion","place":"m.go:13","read":"1 row: `+text+`"}],"rows":[{"effect":["RandomRead"],"otherVersion":`+other+`}]}}}`, ask("v1.9.0", effect))
	// where a value goes through it
	origins := `{ ops(op: [Call], callee: ["take"]) { rows { origins(argument: 0) { complete gaps { reason place read } } } } }`
	require.NotContains(t, ask("", origins), "StubVersion")
	require.Contains(t, ask("v1.9.0", origins), `{"reason":"StubVersion","place":"m.go:13","read":"`+text+`"}`)
	reach := `{ functions(named: "F") { rows { ops(op: [Param]) { rows { reach { complete gaps { reason place read } } } } } } }`
	require.NotContains(t, ask("", reach), "StubVersion")
	require.Contains(t, ask("v1.9.0", reach), `{"reason":"StubVersion","place":"m.go:14","read":"what a call of github.com/decred/base58 does is known of v1.0.3, and the program has v1.9.0"}`)
	// Go's own library
	require.JSONEq(t, `{"data":{"ops":{"complete":true,"gaps":[],"rows":[{"effect":["File"],"otherVersion":null}]}}}`,
		ask("v1.9.0", `{ ops(effect: [File]) { complete gaps { reason } rows { effect otherVersion { library } } } }`))
	require.NotContains(t, ask("v1.9.0", `{ ops(callee: ["sink"]) { rows { origins(argument: 0) { complete gaps { reason read } } } } }`), "StubVersion")
}
