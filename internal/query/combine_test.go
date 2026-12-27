package query

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMinus: a minus b keeps a's results b does not hold, a's nodes but those removed and a's edges between kept
// nodes; it is complete exactly when both are, and otherwise carries both answers' breaks and frontier with the
// nodes they stand at. Neither operand changes.
func TestMinus(t *testing.T) {
	node := func(id string) Node { return Node{ID: id, Attrs: []Attr{}} }
	brk := func(at string) Break {
		return Break{At: at, Kind: "absent", Far: FarNoneStored, FarKey: at, Candidates: []Edge{}}
	}
	answer := func(complete bool, result []string, nodes []string, edges [][2]string, breaks ...Break) *Section {
		s := &Section{Query: Query{Generation: "g"}, Result: result, Complete: complete, Breaks: breaks, Frontier: []Frontier{}}
		for _, n := range nodes {
			s.Nodes = append(s.Nodes, node(n))
		}
		for _, e := range edges {
			s.Edges = append(s.Edges, Edge{From: e[0], To: e[1], Kind: "k", Evidence: Exact})
		}
		return s
	}
	a := func(complete bool, breaks ...Break) *Section {
		return answer(complete, []string{"x", "y", "z"}, []string{"r", "x", "y", "z"}, [][2]string{{"r", "x"}, {"r", "y"}, {"x", "z"}}, breaks...)
	}
	b := func(complete bool, breaks ...Break) *Section {
		return answer(complete, []string{"y", "w"}, []string{"w", "y", "q"}, nil, breaks...)
	}
	for _, tt := range []struct {
		name       string
		a, b       *Section
		complete   bool
		breaksAt   []string
		extraNodes []string
	}{
		{"both complete", a(true), b(true), true, nil, nil},
		{"a incomplete", a(false, brk("x")), b(true), false, []string{"x"}, nil},
		{"b incomplete: its break's node joins", a(true), b(false, brk("q")), false, []string{"q"}, []string{"q"}},
		{"both incomplete, a removed node a break stands at is kept", a(false, brk("y")), b(false, brk("q"), brk("y")), false,
			[]string{"q", "y"}, []string{"q", "y"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ha, err := AnswerHash(tt.a)
			require.NoError(t, err)
			d, err := Combine(AskMinus, tt.a, tt.b)
			require.NoError(t, err)
			require.Equal(t, []string{"x", "z"}, d.Result)
			require.Equal(t, tt.complete, d.Complete)
			var at []string
			for _, br := range d.Breaks {
				at = append(at, br.At)
			}
			require.Equal(t, tt.breaksAt, at)
			var ids []string
			for _, n := range d.Nodes {
				ids = append(ids, n.ID)
			}
			want := append([]string{"r", "x", "z"}, tt.extraNodes...)
			require.ElementsMatch(t, want, ids)
			// only the edges between kept answer nodes: r → x and x → z, not r → y
			require.Equal(t, []Edge{{From: "r", To: "x", Kind: "k", Evidence: Exact}, {From: "x", To: "z", Kind: "k", Evidence: Exact}}, d.Edges)
			require.Equal(t, AskMinus, d.Query.Ask)
			require.Equal(t, ha, d.Query.Of[0])
			require.Equal(t, []string{"x", "y", "z"}, tt.a.Result, "a is unchanged")
		})
	}
	_, err := Combine(AskMinus, a(true), &Section{Query: Query{Generation: "h"}})
	require.ErrorIs(t, err, ErrStale)
	// minus over three: a's results that neither b nor c holds
	c := answer(true, []string{"z"}, []string{"z"}, nil)
	d, err := Combine(AskMinus, a(true), b(true), c)
	require.NoError(t, err)
	require.Equal(t, []string{"x"}, d.Result)
	require.True(t, d.Complete)
}

// combineFixture builds the answers of the intersect and union tests: each a result list over nodes of the same
// names, with optional breaks; edges r → each result.
func combineFixture(complete bool, result []string, breaks ...Break) *Section {
	s := &Section{Query: Query{Generation: "g"}, Result: result, Complete: complete, Breaks: breaks, Frontier: []Frontier{},
		Nodes: []Node{{ID: "r", Attrs: []Attr{}}}}
	for _, id := range result {
		s.Nodes = append(s.Nodes, Node{ID: id, Attrs: []Attr{{Name: "from", Value: result[0]}}})
		s.Edges = append(s.Edges, Edge{From: "r", To: id, Kind: "k", Evidence: Exact})
	}
	return s
}

// TestIntersectUnion: the results, nodes, edges and completeness of intersect and union (the rule in combine.go),
// with the breaks of every input carried when incomplete.
func TestIntersectUnion(t *testing.T) {
	brk := func(at string) Break {
		return Break{At: at, Kind: "absent", Far: FarNoneStored, FarKey: at, Candidates: []Edge{}}
	}
	ids := func(s *Section) []string {
		var out []string
		for _, n := range s.Nodes {
			out = append(out, n.ID)
		}
		return out
	}
	for _, tt := range []struct {
		name         string
		op           Ask
		ins          []*Section
		result       []string
		complete     bool
		breaks       int
		nodes        []string
		mergedAttrsY int // how many attributes the node y holds: the union over the inputs holding it (one per distinct value)
	}{
		{"intersect, both complete", AskIntersect, []*Section{combineFixture(true, []string{"x", "y"}), combineFixture(true, []string{"y", "z"})},
			[]string{"y"}, true, 0, []string{"r", "y"}, 2},
		{"union, both complete", AskUnion, []*Section{combineFixture(true, []string{"x", "y"}), combineFixture(true, []string{"y", "z"})},
			[]string{"x", "y", "z"}, true, 0, []string{"r", "x", "y", "z"}, 2},
		{"union, one incomplete", AskUnion, []*Section{combineFixture(true, []string{"x"}), combineFixture(false, []string{"z"}, brk("z"))},
			[]string{"x", "z"}, false, 1, []string{"r", "x", "z"}, 0},
		// the incomplete input might reach z, so z might be in the intersection: incomplete
		{"intersect, incomplete input could add a result", AskIntersect,
			[]*Section{combineFixture(true, []string{"x", "z"}), combineFixture(false, []string{"x", "y"}, brk("y"))},
			[]string{"x"}, false, 1, []string{"r", "x", "y"}, 1},
		// every result of the complete input is in the incomplete one: the intersection is exactly x, whatever more
		// the incomplete input reaches
		{"intersect, complete input contained", AskIntersect,
			[]*Section{combineFixture(true, []string{"x"}), combineFixture(false, []string{"x", "y"}, brk("y"))},
			[]string{"x"}, true, 0, []string{"r", "x"}, 0},
		{"intersect, none complete", AskIntersect,
			[]*Section{combineFixture(false, []string{"x"}, brk("x")), combineFixture(false, []string{"x"}, brk("r"))},
			[]string{"x"}, false, 2, []string{"r", "x"}, 0},
		{"intersect of three", AskIntersect,
			[]*Section{combineFixture(true, []string{"x", "y"}), combineFixture(true, []string{"y", "z"}), combineFixture(true, []string{"y"})},
			[]string{"y"}, true, 0, []string{"r", "y"}, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before, err := AnswerHash(tt.ins[0])
			require.NoError(t, err)
			s, err := Combine(tt.op, tt.ins...)
			require.NoError(t, err)
			require.Equal(t, tt.result, s.Result)
			require.Equal(t, tt.complete, s.Complete)
			require.Len(t, s.Breaks, tt.breaks)
			require.Equal(t, tt.nodes, ids(s))
			require.Equal(t, tt.op, s.Query.Ask)
			require.Len(t, s.Query.Of, len(tt.ins))
			require.Equal(t, before, s.Query.Of[0])
			for _, n := range s.Nodes {
				if n.ID == "y" {
					require.Len(t, n.Attrs, tt.mergedAttrsY)
				}
			}
			for _, e := range s.Edges {
				require.Equal(t, "r", e.From)
			}
			after, err := AnswerHash(tt.ins[0])
			require.NoError(t, err)
			require.Equal(t, before, after, "an input is unchanged")
		})
	}
	// the control: an answer with itself is itself
	x := combineFixture(true, []string{"x", "y"})
	for _, op := range []Ask{AskIntersect, AskUnion} {
		s, err := Combine(op, x, x)
		require.NoError(t, err)
		require.Equal(t, x.Result, s.Result)
		require.Equal(t, x.Nodes, s.Nodes)
		require.Equal(t, x.Edges, s.Edges)
		require.True(t, s.Complete)
	}
	// refusals: one answer, an unknown operation, another generation (stale), two different groups under one id
	_, err := Combine(AskIntersect, x)
	var r *Refusal
	require.ErrorAs(t, err, &r)
	require.Equal(t, InvalidArguments, r.Code)
	_, err = Combine(AskFind, x, x)
	require.ErrorAs(t, err, &r)
	_, err = Combine(AskUnion, x, &Section{Query: Query{Generation: "h"}})
	require.ErrorIs(t, err, ErrStale)
	// groups of two group answers are two nodes (their ids name the answer), never refused; one group is one node
	grp := func(id, key string) *Section {
		return &Section{Query: Query{Generation: "g"}, Result: []string{id}, Complete: true, Nodes: []Node{{ID: id,
			Kind: NodeGroup, Name: "file " + key, Attrs: []Attr{{Name: GroupAttrBy, Value: "file"}, {Name: GroupAttrKey, Value: key}}}}}
	}
	s, err := Combine(AskUnion, grp("grp1:aa:1", "x"), grp("grp1:bb:1", "x"))
	require.NoError(t, err)
	require.Equal(t, []string{"grp1:aa:1", "grp1:bb:1"}, s.Result)
	// an answer with itself: its hops left out are not counted twice
	left := grp("grp1:aa:1", "x")
	left.TestCodeLeftOut = 2
	s, err = Combine(AskUnion, left, left)
	require.NoError(t, err)
	require.Equal(t, 2, s.TestCodeLeftOut)
	s, err = Combine(AskUnion, grp("grp1:aa:1", "x"), grp("grp1:aa:1", "x"))
	require.NoError(t, err)
	require.Equal(t, []string{"grp1:aa:1"}, s.Result)
}

// TestGroupSpecNormal: the defaults (over result, order count, descending by count and ascending by key) and the
// refusals of a spec no reader could answer.
func TestGroupSpecNormal(t *testing.T) {
	for _, tt := range []struct {
		in, want GroupSpec
		refused  bool
	}{
		{in: GroupSpec{By: "file"}, want: GroupSpec{By: "file", Over: "result", Order: "count", Direction: "desc"}},
		{in: GroupSpec{By: "file", Order: "key"}, want: GroupSpec{By: "file", Over: "result", Order: "key", Direction: "asc"}},
		{in: GroupSpec{By: "file", Over: "nodes", Order: "key", Direction: "desc"}, want: GroupSpec{By: "file", Over: "nodes", Order: "key", Direction: "desc"}},
		{in: GroupSpec{}, refused: true},
		{in: GroupSpec{By: "a b"}, refused: true},
		{in: GroupSpec{By: "file", Over: "edges"}, refused: true},
		{in: GroupSpec{By: "file", Order: "size"}, refused: true},
		{in: GroupSpec{By: "file", Direction: "up"}, refused: true},
	} {
		got, err := tt.in.Normal()
		if tt.refused {
			var r *Refusal
			require.ErrorAs(t, err, &r, "%+v", tt.in)
			require.Equal(t, InvalidArguments, r.Code)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, tt.want, got)
	}
}
