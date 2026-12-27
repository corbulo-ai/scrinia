package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// overviewFinds counts the finds a document runs over the whole generation (a written find takes no start node).
type overviewFinds struct {
	query.Reader
	finds int
}

func (c *overviewFinds) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	if strings.Contains(string(w.Text), `"ask":"find"`) {
		c.finds++
	}
	return c.Reader.Run(ctx, w)
}

// indexFiles are n files, each with a function E<i> indexing a slice (IndexRange) and dividing (DivideByZero).
func indexFiles(n int) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}
	for i := range n {
		files[fmt.Sprintf("e%d.go", i)] = fmt.Sprintf(`package m

// E%[1]d reads xs at i and divides by d.
func E%[1]d(xs []int, i, d int) int { return xs[i] / d }
`, i)
	}
	return files
}

// TestOverview_onePass: the overview counts its effects and panics from one find of the operations carrying them and
// one engine group per attribute, never a find per value (about 30 whole-graph finds, 45 s of CPU a call), and lists
// every function holding a kind (a paged list stating its total), never the top 3 alone: a panic kind in 5
// functions states 5 and pages all of them.
func TestOverview_onePass(t *testing.T) {
	t.Parallel()
	pin := pinned(t, indexFiles(5))
	ask := func(doc string) (int, string) {
		rd := &overviewFinds{Reader: pin.Internal().Reader}
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		require.NotContains(t, out, `"errors"`, out)
		return rd.finds, out
	}
	// the production functions, the languages and entry groups read that one find; the effects and the panics one each
	finds, out := ask(`{ overview { functions entries { kind count } effects { effect count } panics { panic count } } }`)
	require.LessOrEqual(t, finds, 3, "finds over the generation: %d\n%s", finds, out)
	_, out = ask(`{ overview { functions complete gaps { kind } effects { effect count } panics { panic count functions { total complete rows(first: 2) { name } } } } }`)

	var answer struct {
		Data struct {
			Overview struct {
				Functions int  `json:"functions"`
				Complete  bool `json:"complete"`
				Panics    []struct {
					Panic     string `json:"panic"`
					Count     int    `json:"count"`
					Functions struct {
						Total    int  `json:"total"`
						Complete bool `json:"complete"`
						Rows     []struct {
							Name string `json:"name"`
						} `json:"rows"`
					} `json:"functions"`
				} `json:"panics"`
			} `json:"overview"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	ov := answer.Data.Overview
	require.Equal(t, 5, ov.Functions, out)
	require.True(t, ov.Complete, out)
	kinds := map[string]bool{}
	for _, p := range ov.Panics {
		kinds[p.Panic] = true
		if p.Panic != "IndexRange" && p.Panic != "DivideByZero" {
			continue
		}
		require.Equal(t, 5, p.Count, "%s operations: %s", p.Panic, out)
		require.Equal(t, 5, p.Functions.Total, "%s functions: %s", p.Panic, out)
		require.True(t, p.Functions.Complete, out)
		require.Len(t, p.Functions.Rows, 2, out)
	}
	require.True(t, kinds["IndexRange"] && kinds["DivideByZero"], out)

	// the rest of a kind's functions are its list's next pages: every function, each once
	sess2, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err = gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess2},
		`{ overview { panics { panic functions { rows(first: 100) { name } } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var all struct {
		Data struct {
			Overview struct {
				Panics []struct {
					Panic     string `json:"panic"`
					Functions struct {
						Rows []struct {
							Name string `json:"name"`
						} `json:"rows"`
					} `json:"functions"`
				} `json:"panics"`
			} `json:"overview"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &all), out)
	for _, p := range all.Data.Overview.Panics {
		if p.Panic != "IndexRange" {
			continue
		}
		var names []string
		for _, r := range p.Functions.Rows {
			names = append(names, r.Name)
		}
		require.ElementsMatch(t, []string{"example.com/m.E0", "example.com/m.E1", "example.com/m.E2", "example.com/m.E3", "example.com/m.E4"}, names, out)
	}
}

// openFinds is a reader whose finds over the whole generation each answer one break more, at their first result: a
// unit the generation does not hold, as an absent unit leaves a find incomplete.
type openFinds struct{ query.Reader }

func (r openFinds) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	s, err := r.Reader.Run(ctx, w)
	if err != nil || !strings.Contains(string(w.Text), `"ask":"find"`) || len(s.Result) == 0 {
		return s, err
	}
	s.Complete = false
	s.Breaks = append(s.Breaks, query.Break{At: s.Result[0], Kind: "absent", Reason: "RecordAbsent", Detail: "a unit's records are absent"})
	return s, nil
}

// TestOverview_gapsOnce: the overview is incomplete where an answer its numbers come from is, and states each gap
// once, though the functions, their languages and their entry kinds all read the one find holding it.
func TestOverview_gapsOnce(t *testing.T) {
	t.Parallel()
	pin := pinned(t, indexFiles(5))
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: openFinds{pin.Internal().Reader}, Session: sess},
		`{ overview { complete gaps { kind reason place at } } }`, gql.JSON)
	require.NoError(t, err, out)
	require.NotContains(t, out, `"errors"`, out)
	var answer struct {
		Data struct {
			Overview struct {
				Complete bool `json:"complete"`
				Gaps     []struct {
					Kind  string `json:"kind"`
					Place string `json:"place"`
					At    string `json:"at"`
				} `json:"gaps"`
			} `json:"overview"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.False(t, answer.Data.Overview.Complete, out)
	seen := map[string]int{}
	for _, g := range answer.Data.Overview.Gaps {
		seen[g.Kind+" "+g.Place+" "+g.At]++
	}
	for k, n := range seen {
		require.Equal(t, 1, n, "gap %s stated %d times: %s", k, n, out)
	}
	// the functions' find at E3, the panicking operations' find at E3's index read (no operation carries an effect)
	require.Len(t, seen, 2, out)

	// the overview document's text says its counts are lower bounds, with the gaps
	sess, err = gql.OpenSession("")
	require.NoError(t, err)
	text, err := gql.Run(context.Background(), gql.Config{Reader: openFinds{pin.Internal().Reader}, Session: sess},
		gql.OverviewDocument, gql.Text)
	require.NoError(t, err, text)
	require.Contains(t, text, "incomplete: the counts below are lower bounds", text)
	require.Equal(t, 2, strings.Count(text, "gap: "), text)
}
