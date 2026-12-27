package gql_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/scope"
)

// TestScope_anUnreadTreeSaysSo: the checkout is read under a scope that names third_party/ third-party code and
// docs/ not code. Their files are not read, and the generation says so wherever it is asked:
//
//   - every file answers with what the scope says it is, the entry that decided it and why it is not indexed; an
//     unread file keeps its class, size and digest and has no unit;
//   - functions under third_party/ are not "none": the answer is incomplete, with a gap naming the entry;
//   - the repository's functions as a whole are complete: third-party code is not the repository's.
func TestScope_anUnreadTreeSaysSo(t *testing.T) {
	files := map[string]string{
		"go.mod":               "module example.com/m\n\ngo 1.22\n",
		"m.go":                 "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n",
		"third_party/lib/l.go": "package lib\n\n// G returns n.\nfunc G(n int) int { return n }\n",
		"docs/sample.go":       "package sample\n\nfunc S() {}\n",
	}
	sc := scope.Scope{Repositories: []scope.Repository{{
		Components: []scope.Component{{Path: ".", Language: "go"}},
		Excluded: []scope.Entry{
			{Pattern: "third_party/", Kind: scope.KindThirdParty, Origin: scope.OriginDefault},
			{Pattern: "docs/", Kind: scope.KindNotCode, Origin: scope.OriginDetection, Component: "."},
		},
	}}}
	pin := pinnedUnder(t, files, &sc)
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	ask := func(doc string, into any) {
		t.Helper()
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		var answer struct {
			Data   json.RawMessage   `json:"data"`
			Errors []json.RawMessage `json:"errors"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
		require.Empty(t, answer.Errors, out)
		require.NoError(t, json.Unmarshal(answer.Data, into), out)
	}

	type file struct {
		Path       string  `json:"path"`
		Class      *string `json:"class"`
		Scope      *string `json:"scope"`
		ScopeEntry *string `json:"scopeEntry"`
		Skip       string  `json:"skip"`
		Size       *int    `json:"size"`
		Digest     *string `json:"digest"`
		Unit       *string `json:"unit"`
	}
	var all struct {
		Files struct {
			Complete bool   `json:"complete"`
			Rows     []file `json:"rows"`
		} `json:"files"`
	}
	ask(`{ files { complete rows { path class scope scopeEntry skip size digest unit } } }`, &all)
	require.True(t, all.Files.Complete)
	got := map[string]file{}
	for _, f := range all.Files.Rows {
		got[f.Path] = f
	}
	str := func(s string) *string { return &s }
	lib := got["third_party/lib/l.go"]
	require.Equal(t, str("Vendored"), lib.Class)
	require.Equal(t, str("ThirdParty"), lib.Scope)
	require.Equal(t, str("third_party/"), lib.ScopeEntry)
	require.Equal(t, "ScopeThirdParty", lib.Skip)
	require.Equal(t, len(files["third_party/lib/l.go"]), *lib.Size)
	require.NotNil(t, lib.Digest, "an unread file is still identified by its content")
	require.Nil(t, lib.Unit)
	doc := got["docs/sample.go"]
	require.Equal(t, str("Source"), doc.Class)
	require.Equal(t, str("NotCode"), doc.Scope)
	require.Equal(t, str("docs/"), doc.ScopeEntry)
	require.Equal(t, "ScopeNotCode", doc.Skip)
	own := got["m.go"]
	require.Equal(t, str("None"), own.Scope)
	require.Nil(t, own.ScopeEntry)
	require.Equal(t, "Indexed", own.Skip)
	require.NotNil(t, own.Unit)

	var third struct {
		Files struct {
			Total int `json:"total"`
		} `json:"files"`
	}
	ask(`{ files(scope: ThirdParty) { total } }`, &third)
	require.Equal(t, 1, third.Files.Total)

	type list struct {
		Total    int  `json:"total"`
		Complete bool `json:"complete"`
		Gaps     []struct {
			Kind   string `json:"kind"`
			Reason string `json:"reason"`
			Read   string `json:"read"`
		} `json:"gaps"`
	}
	var under, whole, mine struct {
		Functions list `json:"functions"`
	}
	ask(`{ functions(in: "third_party/") { total complete gaps { kind reason read } } }`, &under)
	require.Equal(t, 0, under.Functions.Total)
	require.False(t, under.Functions.Complete, "an unread tree is not an empty one")
	require.Len(t, under.Functions.Gaps, 1)
	require.Equal(t, "absent", under.Functions.Gaps[0].Kind)
	require.Equal(t, "ScopeNotRead", under.Functions.Gaps[0].Reason)
	require.Contains(t, under.Functions.Gaps[0].Read, "third_party/")

	ask(`{ functions { total complete gaps { kind reason read } } }`, &whole)
	require.Equal(t, 1, whole.Functions.Total)
	require.True(t, whole.Functions.Complete, "third-party code is not the repository's: its functions are not missing from it")
	ask(`{ functions(in: "m.go") { total complete gaps { kind reason read } } }`, &mine)
	require.Equal(t, 1, mine.Functions.Total)
	require.True(t, mine.Functions.Complete)
}

// TestScope_aRepositoryNamedByItsRootIsWhole: in a project's checkout every repository is a directory named after it
// (the product's generations: m/, n/), and a consumer names the repository it asks about by that root. The root is the
// repository as a whole, so what its scope withheld is no part of the answer: functions(in: "m/") is complete, as
// functions with no place is. A place inside the repository that holds the withheld tree still says it was not read,
// and a second repository's withheld tree is not the first one's gap.
func TestScope_aRepositoryNamedByItsRootIsWhole(t *testing.T) {
	files := map[string]string{
		"m/go.mod":         "module example.com/m\n\ngo 1.22\n",
		"m/m.go":           "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n",
		"m/docs/sample.go": "package sample\n\nfunc S() {}\n",
		"n/go.mod":         "module example.com/n\n\ngo 1.22\n",
		"n/n.go":           "package n\n\n// G returns n.\nfunc G(n int) int { return n }\n",
		"n/docs/other.go":  "package other\n\nfunc O() {}\n",
	}
	notCode := func() []scope.Entry {
		return []scope.Entry{{Pattern: "docs/", Kind: scope.KindNotCode, Origin: scope.OriginDetection, Component: "."}}
	}
	sc := scope.Scope{Repositories: []scope.Repository{
		{Name: "m", Components: []scope.Component{{Path: ".", Language: "go"}}, Excluded: notCode()},
		{Name: "n", Components: []scope.Component{{Path: ".", Language: "go"}}, Excluded: notCode()},
	}}
	pin := pinnedUnder(t, files, &sc)
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	type list struct {
		Total    int  `json:"total"`
		Complete bool `json:"complete"`
		Gaps     []struct {
			Reason string `json:"reason"`
			Read   string `json:"read"`
		} `json:"gaps"`
	}
	ask := func(doc string) list {
		t.Helper()
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		var answer struct {
			Data struct {
				Functions list `json:"functions"`
			} `json:"data"`
			Errors []json.RawMessage `json:"errors"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
		require.Empty(t, answer.Errors, out)
		return answer.Data.Functions
	}

	m := ask(`{ functions(in: "m/") { total complete gaps { reason read } } }`)
	require.Equal(t, 1, m.Total)
	require.True(t, m.Complete, "the repository named by its root is the repository as a whole: %+v", m.Gaps)
	require.Empty(t, m.Gaps)

	docs := ask(`{ functions(in: "m/docs/") { total complete gaps { reason read } } }`)
	require.Equal(t, 0, docs.Total)
	require.False(t, docs.Complete, "a withheld tree asked about by its own place is not an empty one")
	require.Len(t, docs.Gaps, 1)
	require.Equal(t, "ScopeNotRead", docs.Gaps[0].Reason)
	require.Contains(t, docs.Gaps[0].Read, "m: docs/")

	all := ask(`{ functions { total complete gaps { reason read } } }`)
	require.Equal(t, 2, all.Total)
	require.True(t, all.Complete)
}

// TestScope_theRepositoryAsAWholeUnderItsName: in a project checkout each repository is read under its name ("app/"),
// and the analysis lanes ask for a repository's functions with in: "app/". That place is the repository as a whole,
// of which what the scope names not code is no part: the answer is complete. A place inside it that holds an unread
// tree still says so. (uuidjs/uuid: examples/ is not code, and functions(in: "uuid/") answered incomplete, which
// failed the checklist, LLM health and test-quality lanes.)
func TestScope_theRepositoryAsAWholeUnderItsName(t *testing.T) {
	files := map[string]string{
		"app/go.mod":               "module example.com/m\n\ngo 1.22\n",
		"app/m.go":                 "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n",
		"app/examples/demo/d.go":   "package demo\n\nfunc D() {}\n",
		"app/examples/demo/go.mod": "module example.com/demo\n\ngo 1.22\n",
	}
	sc := scope.Scope{Repositories: []scope.Repository{{
		Name:       "app",
		Components: []scope.Component{{Path: ".", Language: "go"}},
		Excluded:   []scope.Entry{{Pattern: "examples/", Kind: scope.KindNotCode, Origin: scope.OriginDetection, Component: "."}},
	}}}
	pin := pinnedUnder(t, files, &sc)
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	type list struct {
		Total    int  `json:"total"`
		Complete bool `json:"complete"`
		Gaps     []struct {
			Reason string `json:"reason"`
		} `json:"gaps"`
	}
	ask := func(doc string) list {
		t.Helper()
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		var answer struct {
			Data struct {
				Functions list `json:"functions"`
			} `json:"data"`
			Errors []json.RawMessage `json:"errors"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
		require.Empty(t, answer.Errors, out)
		return answer.Data.Functions
	}
	whole := ask(`{ functions(in: "app/") { total complete gaps { reason } } }`)
	require.Equal(t, 1, whole.Total)
	require.True(t, whole.Complete, "what the scope names not code is no part of the repository: %+v", whole.Gaps)
	require.Empty(t, whole.Gaps)
	under := ask(`{ functions(in: "app/examples/") { total complete gaps { reason } } }`)
	require.False(t, under.Complete, "an unread tree is not an empty one")
	require.Len(t, under.Gaps, 1)
	require.Equal(t, "ScopeNotRead", under.Gaps[0].Reason)
}
