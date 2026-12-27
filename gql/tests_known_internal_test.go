package gql

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// testsReader answers every query on generation gen with no rows, complete (a generation with no tests), unless its
// context has ended; it counts the queries it was asked.
type testsReader struct {
	query.Reader
	gen  string
	runs int
}

func (r *testsReader) Run(ctx context.Context, _ query.Written) (*query.Section, error) {
	r.runs++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &query.Section{Query: query.Query{Ask: query.AskFind, Generation: r.gen}, Nodes: []query.Node{}, Edges: []query.Edge{},
		Result: []string{}, Complete: true}, nil
}

// TestTestsKnown_decidedOncePerGeneration: whether every test's calls are known is decided by the first document
// asking it on a generation and read by later documents without a query; a decision a document's ended context cut
// short is not kept, so the next document decides it.
func TestTestsKnown_decidedOncePerGeneration(t *testing.T) {
	t.Parallel()
	gen := t.Name() // a generation of this test alone in the process-wide memo
	rd := &testsReader{gen: gen}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := newRunner(rd, nil).testsKnown(cancelled, gen)
	require.ErrorIs(t, err, context.Canceled)

	known, err := newRunner(rd, nil).testsKnown(context.Background(), gen)
	require.NoError(t, err)
	require.True(t, known, "a generation with no tests: no test's calls are open")
	asked := rd.runs

	known, err = newRunner(rd, nil).testsKnown(context.Background(), gen)
	require.NoError(t, err)
	require.True(t, known)
	require.Equal(t, asked, rd.runs, "a later document reads the decision without a query")

	_, err = newRunner(rd, nil).testsKnown(context.Background(), "")
	require.Error(t, err, "an answer naming no generation is refused, never decided")
}
