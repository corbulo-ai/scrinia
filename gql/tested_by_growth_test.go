package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// openDispatchFiles is a region and n open dispatches outside it. Target is exported (code outside the repository
// may call it: its caller set is open), Region calls it and TestRegion calls Region. Each Apply<i> is exported and
// calls the function value it is given (an indirect call no stored row closes: an open dispatch), and TestApply<i>
// calls it, so the repository's tests reach n open dispatches, none of them on a path to Target.
func openDispatchFiles(n int) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"region.go": `package m

// Target answers one.
func Target() int { return 1 }

// Region calls Target.
func Region() int { return Target() + 1 }
`,
		"region_test.go": `package m

import "testing"

func TestRegion(t *testing.T) {
	if Region() != 2 {
		t.Fatal("not two")
	}
}
`}
	for i := range n {
		files[fmt.Sprintf("apply%03d.go", i)] = fmt.Sprintf(`package m

// Apply%[1]d calls fn.
func Apply%[1]d(fn func() int) int { return fn() + %[1]d }
`, i)
		files[fmt.Sprintf("apply%03d_test.go", i)] = fmt.Sprintf(`package m

import "testing"

func TestApply%[1]d(t *testing.T) {
	if Apply%[1]d(func() int { return 0 }) != %[1]d {
		t.Fatal("wrong")
	}
}
`, i)
	}
	return files
}

// nodeCounter counts the nodes of the answers the reader makes for a document.
type nodeCounter struct {
	query.Reader
	nodes int
}

func (c *nodeCounter) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	s, err := c.Reader.Run(ctx, w)
	if s != nil {
		c.nodes += len(s.Nodes)
	}
	return s, err
}

func (c *nodeCounter) On(ctx context.Context, e *query.Section, w query.Written) (*query.Section, error) {
	s, err := c.Reader.On(ctx, e, w)
	if s != nil {
		c.nodes += len(s.Nodes)
	}
	return s, err
}

type testedByAnswer struct {
	Data struct {
		Function struct {
			Function struct {
				TestedBy struct {
					Total    int  `json:"total"`
					Complete bool `json:"complete"`
					Gaps     []struct {
						Kind  string `json:"kind"`
						Place string `json:"place"`
					} `json:"gaps"`
					Rows []struct {
						Name string `json:"name"`
					} `json:"rows"`
				} `json:"testedBy"`
			} `json:"function"`
		} `json:"function"`
	} `json:"data"`
}

// testedByOfTarget asks Target's tests twice on pin, each in a document of its own, and answers the second answer and
// the nodes the reader made for it: the second document is what every later question about a function costs.
func testedByOfTarget(t *testing.T, pin *held.Pin) (testedByAnswer, int) {
	t.Helper()
	doc := `{ function(name: "example.com/m.Target") { function { testedBy { total complete gaps { kind place } rows(first: 100) { name } } } } }`
	var a testedByAnswer
	var nodes int
	for range 2 {
		rd := &nodeCounter{Reader: pin.Internal().Reader}
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		require.NotContains(t, out, `"errors"`, out)
		a = testedByAnswer{}
		require.NoError(t, json.Unmarshal([]byte(out), &a), out)
		nodes = rd.nodes
	}
	return a, nodes
}

// TestTestedBy_flatInOpenDispatchesElsewhere: a function whose caller set is open answers its tests from its
// own callers, and where the repository's tests reach an open dispatch its gaps are where the question about the
// function stops (its open caller set), not every open dispatch the tests reach. Doubling the open dispatches outside
// the region leaves the nodes a question makes, its gaps and its rows the same: TestRegion, incomplete, at Target.
func TestTestedBy_flatInOpenDispatchesElsewhere(t *testing.T) {
	t.Parallel()
	small, smallNodes := testedByOfTarget(t, pinned(t, openDispatchFiles(8)))
	large, largeNodes := testedByOfTarget(t, pinned(t, openDispatchFiles(16)))
	for _, a := range []testedByAnswer{small, large} {
		tb := a.Data.Function.Function.TestedBy
		require.Equal(t, 1, tb.Total)
		require.Equal(t, "example.com/m.TestRegion", tb.Rows[0].Name)
		require.False(t, tb.Complete, "code outside the repository may call Target, and the tests' calls are not all known")
		require.NotEmpty(t, tb.Gaps)
		for _, g := range tb.Gaps {
			require.NotEqual(t, "open_dispatch", g.Kind, "an open dispatch no path to Target crosses is no gap of its tests: %+v", tb.Gaps)
		}
	}
	require.Equal(t, small.Data.Function.Function.TestedBy.Gaps, large.Data.Function.Function.TestedBy.Gaps,
		"gaps on 8 open dispatches elsewhere and on 16")
	require.Equal(t, smallNodes, largeNodes, "nodes a question makes: %d on 8 open dispatches elsewhere, %d on 16", smallNodes, largeNodes)
}
