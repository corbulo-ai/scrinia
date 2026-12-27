package memgraph_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	irun "github.com/corbulo-ai/scrinia/internal/run"
)

// The name and place predicates gql's finds write (gql/queries.go nameRegex, anyRegex, production; gql/root.go
// functions): a name, its last dotted parts or a * pattern anchored at the end; a path or a prefix of it anchored at
// the start; repository code, production only unless tests.
func gqlName(name string) map[string]any {
	return map[string]any{"of": "callable", "match": "regex", "text": `(^|[/.])` + gqlPattern(name) + `$`}
}

func gqlPattern(name string) string {
	return strings.ReplaceAll(regexp.QuoteMeta(name), `\*`, `[^/]*`)
}

func gqlPath(prefix string) map[string]any {
	return map[string]any{"of": "path", "match": "regex", "text": "^" + regexp.QuoteMeta(prefix)}
}

// gqlFunctions is the find of functions(named, in, tests[, calls]) as gql writes it.
func gqlFunctions(named, in string, tests bool, calls ...string) map[string]any {
	w := map[string]any{"repo": "yes"}
	if !tests {
		w["fileClass"] = []string{"Source"}
	}
	var names []any
	if named != "" {
		names = append(names, gqlName(named))
	}
	if in != "" {
		names = append(names, gqlPath(in))
	}
	switch len(names) {
	case 0:
	case 1:
		w["name"] = names[0]
	default:
		w["name"] = names
	}
	if len(calls) > 0 {
		ps := make([]string, len(calls))
		for i, c := range calls {
			ps[i] = gqlPattern(c)
		}
		w["has"] = []any{map[string]any{"family": "call", "adj": "out", "to": map[string]any{"kinds": []string{"callable"},
			"name": map[string]any{"of": "callable", "match": "regex", "text": `(^|[/.])(` + strings.Join(ps, "|") + `)$`}}}}
	}
	return map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{"callable"}, "when": w}}
}

// namedFinds are the forms of a function's name and place gql's finds read (functions' named, in and calls;
// function's name; implements' declaration and dispatch finds): a last part, dotted parts, a full key, patterns, a
// file, a directory prefix, both at once, and names nothing holds.
var namedFinds = []struct {
	name string
	q    map[string]any
}{
	{"last part", gqlFunctions("F3", "", true)},
	{"dotted parts", gqlFunctions("pkg.F3", "", false)},
	{"full key", gqlFunctions("example.com/m/pkg.F3", "", false)},
	{"a method name", gqlFunctions("Get", "", true)},
	{"type and method", gqlFunctions("T2.Get", "", false)},
	{"prefix pattern", gqlFunctions("F*", "", false)},
	{"suffix pattern", gqlFunctions("*3", "", false)},
	{"inner pattern", gqlFunctions("T*.Get", "", false)},
	{"a library function", gqlFunctions("HasPrefix", "", false)},
	{"a file by its path up to the extension", gqlFunctions("", "pkg/f003.", true)},
	{"a directory", gqlFunctions("", "pkg/", false)},
	{"a test file", gqlFunctions("", "pkg/f_test.", false)},
	{"name in a directory", gqlFunctions("Get", "sub/", true)},
	{"name in another file", gqlFunctions("F3", "sub/x.", false)},
	{"no such name", gqlFunctions("Nothing", "", false)},
	{"callers", gqlFunctions("", "", true, "T1.Get")},
	{"callers in a directory", gqlFunctions("", "pkg/", false, "Get")},
	{"function(name)", map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{"callable"},
		"when": map[string]any{"repo": "yes", "name": gqlName("F3")}}}},
	{"a dispatch node by name", map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{"callable"},
		"when": map[string]any{"repo": "no", "name": gqlName("strings.HasPrefix")}}}},
	{"a declaration by name", map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{"decl"},
		"when": map[string]any{"name": map[string]any{"of": "decl", "match": "regex", "text": `(^|[/.])T3$`}}}}},
	{"operations by their function's name", map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{"value"},
		"when": map[string]any{"repo": "yes", "name": gqlName("F3")}}}},
	// gql/name_match.go: a part of a name, the start of one, a name with its parameter types or without
	{"a part of a name", gqlMatched("callable", "callable", `^([^(]|\([^()]*\)[.:>])*2\.G`)},
	{"a part of no name", gqlMatched("callable", "callable", `^([^(]|\([^()]*\)[.:>])*Nothing`)},
	{"a part of two names", gqlMatched("callable", "callable", `^([^(]|\([^()]*\)[.:>])*2\.G|^([^(]|\([^()]*\)[.:>])*F1`)},
	{"the start of a name", gqlMatched("callable", "callable", `(^|^[a-z+]+:)example\.com/m/s`)},
	{"last parts, with parameter types or without", gqlMatched("callable", "callable", `(^|^[a-z+]+:|[/.])T2\.Get(\(.*\))?$`)},
	{"calls by a part of the callee's name", gqlMatched("value", "callee", `^([^(]|\([^()]*\)[.:>])*asPref`)},
	{"calls by the last parts of the callee's name", gqlMatched("value", "callee", `(^|^[a-z+]+:|[/.])strings\.HasPrefix(\(.*\))?$`)},
	{"a substring", map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{"value"},
		"when": map[string]any{"name": map[string]any{"of": "callee", "match": "substring", "text": "asPref"}}}}},
}

// gqlMatched is the find of the nodes of a kind whose name of the source given matches text.
func gqlMatched(kind, of, text string) map[string]any {
	return map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{kind},
		"when": map[string]any{"name": map[string]any{"of": of, "match": "regex", "text": text}}}}
}

// TestPlacedNames_answerTheScan: every form of a name or place gql's finds read answers, from the key indexes, what
// testing every node of the generation answers.
func TestPlacedNames_answerTheScan(t *testing.T) {
	h, _ := heldfixture.HoldArchive(t, placedNamesArchive(8))
	require.Empty(t, h.Failed)
	for _, f := range namedFinds {
		t.Run(f.name, func(t *testing.T) {
			placed, _ := namedAnswer(t, h, f.q)
			restore := memgraph.ScanEveryStart()
			scanned, _ := namedAnswer(t, h, f.q)
			restore()
			require.Equal(t, scanned, placed)
		})
	}
	one, _ := namedAnswer(t, h, namedFinds[0].q)
	require.Equal(t, []string{"example.com/m/pkg.F3"}, resultNames(one))
	gets, _ := namedAnswer(t, h, namedFinds[12].q)
	require.Equal(t, []string{"example.com/m/sub.Get"}, resultNames(gets))
	for _, f := range namedFinds[len(namedFinds)-8:] {
		got, _ := namedAnswer(t, h, f.q)
		require.Equal(t, f.name == "a part of no name", len(got.Result) == 0, f.name)
	}
}

// resultNames are the names of s's results.
func resultNames(s *query.Section) []string {
	byID := map[string]string{}
	for _, n := range s.Nodes {
		byID[n.ID] = n.Name
	}
	var out []string
	for _, id := range s.Result {
		out = append(out, byID[id])
	}
	return out
}

// TestPlacedNames_oneRowFlatInCallables: a one-row lookup by name and file tests its few candidates, never every node:
// doubling the functions of the generation leaves the nodes its find tests the same.
func TestPlacedNames_oneRowFlatInCallables(t *testing.T) {
	t.Parallel()
	q := gqlFunctions("F3", "pkg/f003.", true)
	tested := func(n int) int64 {
		h, _ := heldfixture.HoldArchive(t, placedNamesArchive(n))
		s, tested := namedAnswer(t, h, q)
		require.Equal(t, []string{"example.com/m/pkg.F3"}, resultNames(s))
		return tested
	}
	small, large := tested(8), tested(16)
	require.Positive(t, small)
	require.Equal(t, small, large, "nodes the find tested: %d on 8 files, %d on 16", small, large)
}

// placedNamesArchive is the fixture of n files (testdata/held/placed-names-<n>.txtar: 8 or 16).
func placedNamesArchive(n int) string {
	return filepath.Join("testdata", "held", fmt.Sprintf("placed-names-%d.txtar", n))
}

// namedAnswer is find q's answer on h (its query left out: two asks differ by name alone) and the nodes it tested.
func namedAnswer(t *testing.T, h *heldfixture.Held, q map[string]any) (*query.Section, int64) {
	t.Helper()
	p := irun.NewProfile(func() time.Time { return time.Time{} }) // the count alone is read
	h.Graph.UseProfile(p)
	defer h.Graph.UseProfile(nil)
	text, err := json.Marshal(q)
	require.NoError(t, err)
	s, err := h.Reader.Run(context.Background(), query.Written{Text: text})
	require.NoError(t, err)
	var tested int64
	for _, l := range p.Lines(model.StageInvalid, "") {
		if strings.HasSuffix(l.Label, "start nodes tested") {
			tested += l.N
		}
	}
	s.Query = query.Query{}
	return s, tested
}
