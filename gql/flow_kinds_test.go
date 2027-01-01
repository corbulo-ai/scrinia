package gql_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// ways has a way out of a block of each of the kinds next, true, false, back, break and return.
const ways = `package m

// Ways leaves a loop where n is found in it.
func Ways(xs []int, n int) int {
	at := 0
	for i := 0; i < len(xs); i++ {
		if xs[i] == n {
			at = i
			break
		}
	}
	return at
}
`

// TestFlow_ofAKindItDoesNotList: a flow with a way of a kind that is not listed says that it is not complete, and at which
// block, whichever kind that is; one that lists all of them is complete.
func TestFlow_ofAKindItDoesNotList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": ways})
	rd := pin.Internal().Reader
	whole, err := gql.FlowListing(ctx, rd, "example.com/m.Ways", gql.FlowEdgeKinds()[:len(gql.FlowEdgeKinds())-1])
	require.NoError(t, err)
	require.True(t, whole.Complete, "%v", whole.Breaks)
	var kinds []string
	for _, e := range whole.Edges {
		if e.Family == "control" && !slices.Contains(kinds, e.EdgeKind) {
			kinds = append(kinds, e.EdgeKind)
		}
	}
	require.Subset(t, kinds, []string{"CNext", "CTrue", "CFalse", "CBack", "CBreak", "CReturn"})
	for _, kind := range kinds {
		listed := slices.DeleteFunc(gql.FlowEdgeKinds(), func(k string) bool { return k == kind || k == query.FlowMayRaise })
		s, err := gql.FlowListing(ctx, rd, "example.com/m.Ways", listed)
		require.NoError(t, err)
		require.False(t, s.Complete, "without %s", kind)
		require.NotEmpty(t, s.Breaks, "without %s", kind)
		for _, b := range s.Breaks {
			require.Equal(t, "not_modelled", b.Kind)
			require.Equal(t, "control leaves it in a way of a kind that a flow does not list", b.Detail)
		}
	}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(ctx, gql.Config{Pin: pin, Session: sess},
		`{ function(name: "example.com/m.Ways") { function { flow { complete gaps { kind } } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var a struct {
		Data struct {
			Function struct {
				Function struct {
					Flow struct {
						Complete bool              `json:"complete"`
						Gaps     []json.RawMessage `json:"gaps"`
					} `json:"flow"`
				} `json:"function"`
			} `json:"function"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &a), out)
	require.True(t, a.Data.Function.Function.Flow.Complete, out)
	require.Empty(t, a.Data.Function.Function.Flow.Gaps, out)
}

// TestFlow_waysOfABlock: the ways of a single block have no place to say that one is missing, so a kind that is not listed
// fails the question; control dependence is no way and is left out.
func TestFlow_waysOfABlock(t *testing.T) {
	t.Parallel()
	of := func(kinds ...string) *query.Section {
		s := &query.Section{Nodes: []query.Node{{ID: "a", Kind: query.NodeBlock}, {ID: "b", Kind: query.NodeBlock}}}
		for _, k := range kinds {
			s.Edges = append(s.Edges, query.Edge{From: "a", To: "b", Family: "control", EdgeKind: k})
		}
		return s
	}
	kinds, err := gql.WaysOf(of("CNext", "CControlDep"))
	require.NoError(t, err)
	require.Equal(t, []string{"CNext"}, kinds)
	_, err = gql.WaysOf(of("CNext", "CElsewhere"))
	require.ErrorContains(t, err, "CElsewhere")
}
