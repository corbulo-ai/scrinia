package gql_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

const lockFile = `package m

import "sync"

type S struct {
	a, b, c sync.Mutex
	n    int
}

// Both takes c and gives it back, then b, all under a.
func (s *S) Both() {
	s.a.Lock()
	defer s.a.Unlock()
	s.c.Lock()
	s.c.Unlock()
	s.inner()
}

func (s *S) inner() {
	s.b.Lock()
	s.n++
	s.b.Unlock()
}

func (s *S) One() {
	s.b.Lock()
	s.b.Unlock()
	s.c.Lock()
	s.c.Unlock()
}
`

func hinted(t *testing.T, cfg gql.Config, doc string) (hints []string, data map[string]json.RawMessage) {
	t.Helper()
	cfg.Hints = true
	out, err := gql.Run(context.Background(), cfg, doc, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data       map[string]json.RawMessage
		Errors     []any
		Extensions struct{ Hints []string }
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer))
	require.Empty(t, answer.Errors, out)
	return answer.Extensions.Hints, answer.Data
}

// TestHints: a question that asks something else than it seems to, or shows less than there is, is told so, once for each field; one that
// has all of it is told nothing.
func TestHints(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": lockFile})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	cfg := gql.Config{Pin: pin, Session: sess}
	const locks = `{ ops(effect: [LockAcquire]) { total complete `
	for name, c := range map[string]struct {
		doc  string
		want []string
	}{
		"any release ends the way": {locks + `then(effect: [LockAcquire], claim: SomePath, before: {effect: [LockRelease]}) { key count } } }`,
			[]string{"same: Subject"}},
		"any release is enough": {locks + `rows { then(effect: [LockRelease], claim: EveryPath) { result } } } }`, []string{"same: Subject"}},
		"held locks at a call":  {locks + `rows { place heldLocks { takenAt { place } } } } }`, []string{"heldAtEntry"}},
		"a page":                {locks + `rows(first: 2) { place } } }`, []string{"rows(first: 5)"}},
		"a page of a group": {locks + `then(effect: [LockAcquire], claim: SomePath, before: {effect: [LockRelease], same: Subject}) { key count rows(first: 0) { place } } } }`,
			[]string{"0 of 1 rows under Holds"}},
		"nothing asked of the list": {`{ ops(effect: [LockAcquire]) { rows { place } } }`, []string{"`total` and `complete`"}},
		"all of it":                 {locks + `rows { place } } }`, nil},
	} {
		got, _ := hinted(t, cfg, c.doc)
		require.Len(t, got, len(c.want), "%s: %v", name, got)
		for i, w := range c.want {
			require.Contains(t, got[i], w, name)
		}
	}
}

// TestThenOfAList_text: a text answer shows the groups of then, and of any list field under a name of its own, with what was assumed.
func TestThenOfAList_text(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": lockFile})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `{ ops(effect: [LockAcquire]) {
		nested: then(effect: [LockAcquire], claim: SomePath, before: {effect: [LockRelease], same: Subject}, assume: [OutsideReturns]) { key count exact rows { place reached ends } }
		owners: groups(by: owner) { key count }
		called: cohorts(along: Guards, target: {callee: "S.One"}) { key count } } }`, gql.Text)
	require.NoError(t, err)
	require.Regexp(t, `nested Holds: 1 .*assumed: OutsideReturns\n\s+- m.go:12.*\n\s+reached at m.go:(14|20)`, out)
	require.Regexp(t, `(?s)reaches m.go:14.*reaches m.go:20`, out, "every lock taken under it, not the first alone")
	require.Regexp(t, `(?m)^\s+by .*S\.One 2`, out)
	require.Regexp(t, `(?m)^\s+called incomplete: 5`, out)
	require.NotContains(t, out, "hint:")
}

// TestVerdict_witness: a verdict shows as many ends as are asked, and says how many there are.
func TestVerdict_witness(t *testing.T) {
	t.Parallel()
	body := "package m\n\nimport \"os\"\n\nfunc F(n int) {\n\tos.Getwd()\n"
	for range 7 {
		body += "\tif n > 1 {\n\t\tos.Remove(\"a\")\n\t\treturn\n\t}\n"
	}
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": body + "}\n"})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	hints, data := hinted(t, gql.Config{Pin: pin, Session: sess}, `{ ops(callee: ["os.Getwd"]) { total complete rows {
		few: then(callee: ["os.Remove"], claim: SomePath) { witness witnessTotal }
		all: then(callee: ["os.Remove"], claim: SomePath) { witness(first: 100) } } } }`)
	var ops struct {
		Rows []struct {
			Few struct {
				Witness      []string
				WitnessTotal int
			}
			All struct{ Witness []string }
		}
	}
	require.NoError(t, json.Unmarshal(data["ops"], &ops))
	require.Len(t, ops.Rows[0].Few.Witness, 5)
	require.Equal(t, 7, ops.Rows[0].Few.WitnessTotal)
	require.Len(t, ops.Rows[0].All.Witness, 7)
	require.Len(t, hints, 1)
	require.Contains(t, hints[0], "witness(first: 100)")
}

// TestText_rowsAsked: a text answer shows all the rows asked for, however many.
func TestText_rowsAsked(t *testing.T) {
	t.Parallel()
	body := "package m\n\nimport \"os\"\n\nfunc F() {\n"
	for range 60 {
		body += "\tos.Getwd()\n"
	}
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": body + "}\n"})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	for doc, want := range map[string]int{`{ ops(callee: ["os.Getwd"]) { rows(first: 100) { place } } }`: 60, `{ ops(callee: ["os.Getwd"]) { rows { place } } }`: 20} {
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, doc, gql.Text)
		require.NoError(t, err)
		require.Equal(t, want, strings.Count(out, "  m.go:"), out)
	}
}

// TestThenOfAList_assume: the groups with an assumption hold the rows whose own verdicts are the group's, and name the assumption unasked.
func TestThenOfAList_assume(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "sync"

var a, b sync.Mutex

func F(call func()) { a.Lock(); call(); a.Unlock() }

func G() { a.Lock(); b.Lock(); b.Unlock(); a.Unlock() }
`})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	const then = `then(effect: [LockAcquire], claim: SomePath, before: {effect: [LockRelease], same: Subject}, assume: [OutsideReturns])`
	_, data := hinted(t, gql.Config{Pin: pin, Session: sess}, `{ ops(effect: [LockAcquire]) { total complete `+then+` { key gaps { reason place } rows(first: 10) { place gaps { reason place } } } rows { place `+then+` { result } } } }`)
	var ops struct {
		Then []struct {
			Key     string
			Assumed []string
			Gaps    []struct{ Reason, Place string }
			Rows    []struct {
				Place string
				Gaps  []struct{ Reason, Place string }
			}
		}
		Rows []struct {
			Place string
			Then  struct{ Result string }
		}
	}
	require.NoError(t, json.Unmarshal(data["ops"], &ops))
	grouped, single := map[string][]string{}, map[string][]string{}
	for _, g := range ops.Then {
		require.Equal(t, []string{"OutsideReturns"}, g.Assumed)
		for _, r := range g.Rows {
			grouped[g.Key] = append(grouped[g.Key], r.Place)
			if g.Key == "Unresolved" {
				require.NotEmpty(t, r.Gaps, "an undecided row says what leaves it so")
				require.Subset(t, g.Gaps, r.Gaps, "the list's gaps are those of its undecided rows")
			}
		}
	}
	for _, r := range ops.Rows {
		single[r.Then.Result] = append(single[r.Then.Result], r.Place)
	}
	require.NotEmpty(t, single["Holds"])
	require.NotEmpty(t, single["Unresolved"])
	require.Len(t, grouped, len(single))
	for k := range single {
		require.ElementsMatch(t, single[k], grouped[k], k)
	}
}

// TestSearchSchema: every word must be found, and a name comes before a description.
func TestSearchSchema(t *testing.T) {
	t.Parallel()
	found, err := gql.SearchSchema("held", "Lock")
	require.NoError(t, err)
	var names []string
	for _, f := range found {
		names = append(names, f.Name)
	}
	require.Contains(t, names, "Op.heldLocks")
	require.Contains(t, names, "Function.heldAtEntry")
	found, err = gql.SearchSchema("assume")
	require.NoError(t, err)
	require.Contains(t, found[0].Name, "assume")
	found, err = gql.SearchSchema("zebra")
	require.NoError(t, err)
	require.Empty(t, found)
}
