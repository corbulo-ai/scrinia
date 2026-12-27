package gql_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// walkCounter counts the nodes of the answers to the tests' calls follow (stopAtBreak) the reader makes.
type walkCounter struct {
	query.Reader
	walks, nodes int
}

func (c *walkCounter) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	s, err := c.Reader.Run(ctx, w)
	if s != nil && strings.Contains(string(w.Text), `"stopAtBreak":true`) {
		c.walks++
		c.nodes += len(s.Nodes)
	}
	return s, err
}

// TestTestsKnown_decisionFlatInWhatTestsReach: whether every test's calls are known is read from the tests' calls
// follow for its completeness alone, so the answer it makes holds the nodes its breaks stand at, not the callees of
// every test it had queued when it stopped at its first break: doubling the tests and the functions they call leaves
// the nodes that answer holds the same, and the decision (not known: the tests call through open dispatches) too.
func TestTestsKnown_decisionFlatInWhatTestsReach(t *testing.T) {
	t.Parallel()
	decide := func(n int) (testedByAnswer, int) {
		files := openDispatchFiles(n)
		// a generation of this test's own: the decision is kept per generation in the process
		files["decision.go"] = "package m\n\n// Decided is this test's own.\nfunc Decided() int { return 2 }\n"
		pin := pinned(t, files)
		rd := &walkCounter{Reader: pin.Internal().Reader}
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		doc := `{ function(name: "example.com/m.Target") { function { testedBy { total complete gaps { kind place } rows(first: 100) { name } } } } }`
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		require.Equal(t, 1, rd.walks, "the decision is made by the first document on a generation")
		var a testedByAnswer
		require.NoError(t, json.Unmarshal([]byte(out), &a), out)
		return a, rd.nodes
	}
	small, smallNodes := decide(8)
	large, largeNodes := decide(16)
	for _, a := range []testedByAnswer{small, large} {
		tb := a.Data.Function.Function.TestedBy
		require.Equal(t, 1, tb.Total)
		require.False(t, tb.Complete, "the tests call through open dispatches: their calls are not all known")
	}
	require.Positive(t, smallNodes, "the answer holds the nodes its break stands at")
	require.Equal(t, smallNodes, largeNodes, "nodes of the tests' calls follow: %d on 8 tests reaching open dispatches, %d on 16",
		smallNodes, largeNodes)
}
