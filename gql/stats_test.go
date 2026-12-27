package gql_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
)

// collect keeps the events a document's own queries report (held.ObserveQueries).
type collect struct {
	mu     sync.Mutex
	events []held.Event
}

func (c *collect) Emit(e held.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, e)
}

// TestRun_statsAndOwnQueries: a document's stats name its operation and root fields and count the rows its answer
// lists (two functions, then the one caller: three rows), and the queries it ran report to the sink its context
// carries, each naming the generation read and what it visited (answered) or placed (placed).
func TestRun_statsAndOwnQueries(t *testing.T) {
	pin := pinned(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"m.go":   "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n\n// G calls F.\nfunc G() int { return F(1) }\n",
	})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	var stats gql.Stats
	own := &collect{}
	ctx := held.ObserveQueries(context.Background(), own)
	out, err := gql.Run(ctx, gql.Config{Pin: pin, Session: sess, Stats: &stats},
		`query Who { all: functions(named: "*") { rows { name } } callers: functions(calls: ["example.com/m.F"]) { rows { name } } }`, gql.JSON)
	require.NoError(t, err, out)
	require.Equal(t, gql.Stats{Operation: "Who", Fields: []string{"functions", "functions"}, Rows: 3}, stats)

	own.mu.Lock()
	defer own.mu.Unlock()
	answered := 0
	for _, e := range own.events {
		require.Contains(t, []indexer.EventKind{indexer.EventQueryAnswered, indexer.EventQueryProgress, indexer.EventQueryPlaced}, e.Kind,
			"only query events reach a work's own sink")
		if e.Kind == indexer.EventQueryPlaced {
			require.Equal(t, pin.Generation().Manifest, e.Query.Generation)
		}
		if e.Kind == indexer.EventQueryAnswered {
			answered++
			require.Equal(t, pin.Generation().Manifest, e.Query.Generation)
			require.NotEmpty(t, e.Query.Name)
			require.Empty(t, e.Query.Err)
		}
	}
	require.Positive(t, answered, "the document's queries are reported to its own sink")
}

// TestRun_statsOfAnInvalidDocument: a document that does not validate names no operation and answered nothing.
func TestRun_statsOfAnInvalidDocument(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": "package m\n\nfunc F() {}\n"})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	var stats gql.Stats
	_, err = gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, Stats: &stats}, `{ nope }`, gql.JSON)
	require.ErrorIs(t, err, gql.ErrInvalid)
	require.Equal(t, gql.Stats{}, stats)
}
