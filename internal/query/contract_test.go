package query

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// flowAnswer is a flow answer written by hand: blocks numbered from the entry (0), the exit join "exit", and the
// control rows given, each from, kind and to, a successor's position after its kind ("CTrue:0").
func flowAnswer(t *testing.T, blocks int, rows ...[3]string) *Section {
	t.Helper()
	s := &Section{Query: Query{Generation: "g"}, Complete: true, Breaks: []Break{}, Frontier: []Frontier{}}
	for i := range blocks {
		id := strconv.Itoa(i)
		s.Nodes = append(s.Nodes, Node{ID: id, Kind: NodeBlock, Attrs: []Attr{{Name: "blockIx", Value: id}}})
		s.Result = append(s.Result, id)
	}
	s.Nodes = append(s.Nodes, Node{ID: "exit", Kind: NodeBlock, Attrs: []Attr{}})
	s.Result = append(s.Result, "exit")
	for _, r := range rows {
		e := Edge{From: r[0], To: r[2], Kind: "flows to", Family: flowControl, EdgeKind: r[1], Evidence: Exact}
		if kind, at, ok := strings.Cut(r[1], ":"); ok {
			slot, err := strconv.ParseUint(at, 10, 32)
			require.NoError(t, err)
			e.EdgeKind, e.Slot, e.HasSlot = kind, uint32(slot), true
		}
		s.Edges = append(s.Edges, e)
	}
	return s
}

// keptAnswer is an answer whose results are ids: the blocks a contraction keeps beside those holding a kept operation.
func keptAnswer(ids ...string) *Section {
	s := &Section{Query: Query{Generation: "g"}, Complete: true, Result: ids, Breaks: []Break{}, Frontier: []Frontier{}}
	for _, id := range ids {
		s.Nodes = append(s.Nodes, Node{ID: id, Kind: NodeBlock, Attrs: []Attr{}})
	}
	return s
}

// ways are the contracted edges of answer s, each "from kind to [decisions]".
func ways(s *Section) []string {
	var out []string
	for _, e := range s.Edges {
		if e.Family == FlowContracted {
			out = append(out, e.From+" "+e.EdgeKind+" "+e.To+" ["+e.Crossed+"]")
		}
	}
	return out
}

// TestContract_endsBehindOneDecision: block 0 tests one thing; its true side is block 1, which returns, and its false
// side block 2, which returns too. With nothing kept the two returns are one end (the exit join) reached by both sides
// of the decision: one way, without it. With the two returning blocks kept, each is the end of its own way and the way
// carries the side it took; each kept block's way to the exit join follows.
func TestContract_endsBehindOneDecision(t *testing.T) {
	t.Parallel()
	flow := func() *Section {
		return flowAnswer(t, 3, [3]string{"0", "CTrue:0", "1"}, [3]string{"0", "CFalse:1", "2"}, [3]string{"1", "CReturn", "exit"},
			[3]string{"2", "CReturn", "exit"})
	}
	none, err := Contract(flow(), keptAnswer())
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"0 CReturn exit []"}, ways(none))
	require.Equal(t, []string{"0", "exit"}, none.Result)

	ends, err := Contract(flow(), keptAnswer("1", "2"))
	require.NoError(t, err)
	require.ElementsMatch(t, []string{
		"0 CNext 1 [0 CTrue 0]",
		"0 CNext 2 [0 CFalse 1]",
		"1 CReturn exit []",
		"2 CReturn exit []",
	}, ways(ends))
	require.Equal(t, []string{"0", "1", "2", "exit"}, ends.Result)
	require.True(t, ends.Complete)
	require.NotEqual(t, none.Query.Hash, ends.Query.Hash, "two contractions of one flow are two answers")
}

// TestContract_oneEndBehindBothSides: block 0's two sides (blocks 1 and 2) meet at block 3, which returns. Block 3
// kept is one end reached by both sides: one way to it, without the decision. With block 1 kept as well the true
// side's way stops there, so the two sides stay two ways.
func TestContract_oneEndBehindBothSides(t *testing.T) {
	t.Parallel()
	flow := func() *Section {
		return flowAnswer(t, 4, [3]string{"0", "CTrue:0", "1"}, [3]string{"0", "CFalse:1", "2"}, [3]string{"1", "CNext:0", "3"},
			[3]string{"2", "CNext:0", "3"}, [3]string{"3", "CReturn", "exit"})
	}
	end, err := Contract(flow(), keptAnswer("3"))
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"0 CNext 3 []", "3 CReturn exit []"}, ways(end))

	both, err := Contract(flow(), keptAnswer("1", "3"))
	require.NoError(t, err)
	require.ElementsMatch(t, []string{
		"0 CNext 1 [0 CTrue 0]",
		"0 CNext 3 [0 CFalse 1]",
		"1 CNext 3 []",
		"3 CReturn exit []",
	}, ways(both))
}
