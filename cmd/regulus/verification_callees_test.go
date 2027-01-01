package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

type gqlRows[T any] struct {
	Total    int  `json:"total"`
	Complete bool `json:"complete"`
	Rows     []T  `json:"rows"`
}

// languageReader reads the graph of a program in the language.
func languageReader(t *testing.T, language string, files map[string]string) query.Reader {
	t.Helper()
	by := heldfixture.Hold
	switch language {
	case "java":
		by = heldfixture.HoldJava
	case "ruby":
		by = heldfixture.HoldRuby
	}
	return by(t, files).Reader
}

func newSession(t *testing.T) *gql.Session {
	t.Helper()
	s, err := gql.OpenSession("")
	require.NoError(t, err)
	return s
}

// askGQL answers doc on rd in session s and decodes its data into v; the answer must hold no errors.
func askGQL(ctx context.Context, t *testing.T, rd query.Reader, s *gql.Session, doc string, v any) {
	t.Helper()
	out, err := gql.Run(ctx, gql.Config{Reader: rd, Session: s}, doc, gql.JSON)
	require.NoError(t, err, out)
	var res struct {
		Data   json.RawMessage `json:"data"`
		Errors []any           `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &res), out)
	require.Empty(t, res.Errors, out)
	require.NoError(t, json.Unmarshal(res.Data, v), out)
}

type calleeRow struct {
	ID       string          `json:"id"`
	Place    string          `json:"place"`
	Op       string          `json:"op"`
	Complete bool            `json:"calleeComplete"`
	Callee   []calleeOfARow  `json:"callee"`
	Gaps     []gqlCalleeGaps `json:"calleeGaps"`
}

type calleeOfARow struct {
	Name  string  `json:"name"`
	Place *string `json:"place"`
	Key   *string `json:"stableKey"`
	Class *string `json:"fileClass"`
}

type gqlCalleeGaps struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Read   string `json:"read"`
}

func calleeRows(ctx context.Context, t *testing.T, rd query.Reader, s *gql.Session, args string) map[string]calleeRow {
	t.Helper()
	var v struct {
		Ops struct {
			Total int         `json:"total"`
			Rows  []calleeRow `json:"rows"`
		} `json:"ops"`
	}
	askGQL(ctx, t, rd, s, `{ ops(`+args+`) { total rows(first: 1000000) { id place op calleeComplete callee { name place stableKey fileClass } calleeGaps { kind reason read } } } }`, &v)
	require.Len(t, v.Ops.Rows, v.Ops.Total)
	out := map[string]calleeRow{}
	for _, r := range v.Ops.Rows {
		out[r.ID] = r
	}
	return out
}

// calleesTogether: what an operation can run, or is made of, is the same whether it is asked with every other operation
// or only with those of its kind, where no call stands beside the operation that makes what it calls.
func calleesTogether(ctx context.Context, t *testing.T, rd query.Reader) map[string]calleeRow {
	t.Helper()
	const all = `tests: true`
	together := calleeRows(ctx, t, rd, newSession(t), all)
	kinds := map[string]bool{}
	for _, r := range together {
		if len(r.Callee) > 0 || !r.Complete {
			kinds[r.Op] = true
		}
	}
	for kind := range kinds {
		for id, alone := range calleeRows(ctx, t, rd, newSession(t), all+`, op: [`+kind+`]`) {
			require.Equal(t, alone, together[id], "%s at %s, asked with its kind alone and with every operation", kind, alone.Place)
		}
	}
	return together
}
