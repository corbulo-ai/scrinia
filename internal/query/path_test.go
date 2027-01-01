package query

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// pathSection is a hand-built answer: its nodes (a "g…" id is a group), its edges in the question's direction, its
// starts and results.
func pathSection(edges [][2]string, starts, result []string, nodes ...string) *Section {
	s := &Section{Query: Query{Starts: starts}, Result: result, Complete: true}
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			k := NodeValue
			if id[0] == 'g' {
				k = NodeGroup
			}
			s.Nodes = append(s.Nodes, Node{ID: id, Kind: k})
		}
	}
	for _, n := range nodes {
		add(n)
	}
	for _, e := range edges {
		add(e[0])
		add(e[1])
		fam := ""
		if e[0][0] == 'g' {
			fam = FamilyMember
		}
		s.Edges = append(s.Edges, Edge{From: e[0], To: e[1], Family: fam})
	}
	for _, n := range starts {
		add(n)
	}
	return s
}

// Trajectory is one trajectory of an answer: its end, its start (by start-end only, else ""), and its members, the
// ids of the nodes on its paths in the answer's node order (start and end included).
type Trajectory struct {
	Start, End string
	Members    []string
}

// Trajectories are answer s's trajectories by key by (GroupEnd or GroupStartEnd), in no particular order: for each
// end a start reaches, the nodes on the answer's paths from the starts (or from the one start) to it. The starts are
// the answer's Query.Starts; group nodes and their edges play no part. Every trajectory's members are listed: an
// answer read for its trajectories' ends alone reads them from a TrailIndex, which lists one end's members only
// when asked.
func Trajectories(s *Section, by string) ([]Trajectory, error) {
	x, err := NewTrailIndex(s, by)
	if err != nil {
		return nil, err
	}
	out := make([]Trajectory, 0, len(x.Ends))
	for _, t := range x.Ends {
		out = append(out, Trajectory{Start: t.Start, End: t.End, Members: x.members(t)})
	}
	return out, nil
}

func trajectoryRows(ts []Trajectory) map[string][]string {
	out := map[string][]string{}
	for _, t := range ts {
		m := slices.Clone(t.Members)
		slices.Sort(m)
		out[t.Start+">"+t.End] = m
	}
	return out
}

// TestTrajectories: the union of the paths to each end, never one path per path. s branches to a and b, which meet at
// c (a result), which goes on to d; s also goes to e. d and e are leaves; x is a node no start reaches (a far key);
// the group g and its member edge play no part.
func TestTrajectories(t *testing.T) {
	s := pathSection([][2]string{{"s", "a"}, {"s", "b"}, {"a", "c"}, {"b", "c"}, {"c", "d"}, {"s", "e"}, {"g", "c"}},
		[]string{"s"}, []string{"c"}, "x")
	ts, err := Trajectories(s, GroupEnd)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{
		">c": {"a", "b", "c", "s"},
		">d": {"a", "b", "c", "d", "s"},
		">e": {"e", "s"},
	}, trajectoryRows(ts))

	// a loop: s → a → b → a, b → t. The union holds the loop once.
	s = pathSection([][2]string{{"s", "a"}, {"a", "b"}, {"b", "a"}, {"b", "t"}}, []string{"s"}, nil)
	ts, err = Trajectories(s, GroupEnd)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{">t": {"a", "b", "s", "t"}}, trajectoryRows(ts))

	// two starts meeting at one end: by end one trajectory, by start and end one per start
	s = pathSection([][2]string{{"s1", "a"}, {"a", "t"}, {"s2", "t"}}, []string{"s1", "s2"}, nil)
	ts, err = Trajectories(s, GroupEnd)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{">t": {"a", "s1", "s2", "t"}}, trajectoryRows(ts))
	ts, err = Trajectories(s, GroupStartEnd)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"s1>t": {"a", "s1", "t"}, "s2>t": {"s2", "t"}}, trajectoryRows(ts))

	// a start that takes no step is a trajectory of its own (a leaf)
	ts, err = Trajectories(pathSection(nil, []string{"s"}, nil), GroupEnd)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{">s": {"s"}}, trajectoryRows(ts))

	_, err = Trajectories(s, "file")
	requireRefused(t, err)
	bad := pathSection([][2]string{{"s", "a"}}, []string{"s"}, nil)
	bad.Edges = append(bad.Edges, Edge{From: "a", To: "nowhere"})
	_, err = Trajectories(bad, GroupEnd)
	requireRefused(t, err)
	_, err = Trajectories(pathSection(nil, []string{"s"}, nil), GroupEnd)
	require.NoError(t, err)
	unknown := pathSection(nil, nil, nil, "a")
	unknown.Query.Starts = []string{"s"}
	_, err = Trajectories(unknown, GroupEnd)
	requireRefused(t, err)
}

// TestDecide: the envelope's verdict on a path answer. A clean end decides, whatever stands elsewhere (its paths cross
// no break); no end named decides the other way only on the whole answer, with no frontier and no break but a
// premise (here: a no_rule at the start s, a call's own callee). Any other break, a start's open dispatch included,
// or a frontier leaves it unresolved, with its reasons.
func TestDecide(t *testing.T) {
	named := func(s *Section, id, end string) *Section {
		for i := range s.Nodes {
			if s.Nodes[i].ID == id {
				s.Nodes[i].Attrs = append(s.Nodes[i].Attrs, Attr{Name: "end", Value: end})
			}
		}
		return s
	}
	answer := func() *Section {
		return pathSection([][2]string{{"s", "a"}, {"a", "t"}, {"s", "u"}}, []string{"s"}, nil)
	}
	groups := map[string][]string{"t": {"g2"}, "u": {"g1"}}
	broken := func(s *Section, at string) *Section {
		s.Breaks = append(s.Breaks, Break{At: at, Kind: "no_rule"})
		s.Complete = false
		return s
	}
	dispatch := func(s *Section, at string) *Section {
		s.Breaks = append(s.Breaks, Break{At: at, Kind: "open_dispatch"})
		s.Complete = false
		return s
	}
	premise := func(b Break) bool { return b.At == "s" && b.Kind == "no_rule" }

	tests := []struct {
		name    string
		claim   Claim
		s       *Section
		clean   []string
		outcome string
		witness []string
		reasons []string
	}{
		{"some-path: a clean target", ClaimSomePath, named(answer(), "t", EndTarget), []string{"t"}, Holds, []string{"g2"}, []string{}},
		{"some-path: complete, no target", ClaimSomePath, answer(), nil, Refuted, []string{}, []string{}},
		{"some-path: a target reached only across a break", ClaimSomePath, broken(named(answer(), "t", EndTarget), "a"), nil,
			Unresolved, []string{}, []string{"no_rule at a"}},
		{"some-path: no target, a break on the way", ClaimSomePath, broken(answer(), "a"), nil, Unresolved, []string{},
			[]string{"no_rule at a"}},
		{"some-path: a target across a break, and a clean one", ClaimSomePath, broken(named(named(answer(), "t", EndTarget), "u", EndTarget), "a"),
			[]string{"u"}, Holds, []string{"g1"}, []string{}},
		{"every-path: a clean escape", ClaimEveryPath, named(answer(), "u", EndEscape), []string{"u"}, Refuted, []string{"g1"}, []string{}},
		{"every-path: complete, no escape", ClaimEveryPath, answer(), nil, Holds, []string{"g1", "g2"}, []string{}},
		{"every-path: only the start's premise breaks", ClaimEveryPath, broken(answer(), "s"), nil, Holds, []string{"g1", "g2"}, []string{}},
		{"every-path: a clean escape, the start's premise break", ClaimEveryPath, broken(named(answer(), "u", EndEscape), "s"), []string{"u"},
			Refuted, []string{"g1"}, []string{}},
		{"some-path: whole but for the start's premise, no target", ClaimSomePath, broken(answer(), "s"), nil, Refuted, []string{}, []string{}},
		{"every-path: an open dispatch at the start is on the paths", ClaimEveryPath, dispatch(answer(), "s"), nil, Unresolved,
			[]string{}, []string{"open_dispatch at s"}},
		{"every-path: the start's premise and a break on the way", ClaimEveryPath, broken(broken(answer(), "s"), "a"), nil, Unresolved,
			[]string{}, []string{"no_rule at a"}},
		{"every-path: an escape across a break", ClaimEveryPath, broken(named(answer(), "t", EndEscape), "a"), nil, Unresolved,
			[]string{}, []string{"no_rule at a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, err := Decide(tt.claim, tt.s, groups, tt.clean, premise)
			require.NoError(t, err)
			require.Equal(t, Verdict{Claim: tt.claim, Outcome: tt.outcome, Witness: tt.witness, Reasons: tt.reasons}, v)
		})
	}

	s := answer()
	s.Frontier = []Frontier{{At: "a"}}
	s.Complete = false
	v, err := Decide(ClaimEveryPath, s, groups, nil, premise)
	require.NoError(t, err)
	require.Equal(t, Unresolved, v.Outcome, "a frontier leaves it open")
	require.Equal(t, []string{"frontier at a"}, v.Reasons)
	v, err = Decide(ClaimSomePath, named(s, "t", EndTarget), groups, []string{"t"}, premise)
	require.NoError(t, err)
	require.Equal(t, Holds, v.Outcome, "a clean target decides beside a frontier elsewhere")

	// complete, a target named, none clean: a defect, never an unresolved verdict with no reason
	_, err = Decide(ClaimSomePath, named(answer(), "t", EndTarget), groups, nil, premise)
	require.Error(t, err)
	_, err = Decide("all-paths", answer(), groups, nil, premise)
	requireRefused(t, err)
}

// TestOutsideOnly: a call into code outside is taken to return where the asker says so. That the call may run the function
// asked, or another one (nothing is stored past its node), is another matter, and no such call.
func TestOutsideOnly(t *testing.T) {
	node := []Edge{{Kind: DispatchNode}}
	for _, tt := range []struct {
		name string
		b    Break
		want bool
	}{
		{"a call with no rule", Break{At: "a", FarKey: "a", Kind: "no_rule", Far: FarCandidates}, true},
		{"a dispatch no stored callee answers", Break{At: "a", FarKey: "a", Kind: "open_dispatch", Far: FarCandidates, Candidates: node}, true},
		{"a dispatch with a stored callee", Break{At: "a", FarKey: "a", Kind: "open_dispatch", Far: FarCandidates,
			Candidates: append(node, Edge{Kind: "dispatch candidate"})}, false},
		{"about another node", Break{At: "a", FarKey: "b", Kind: "no_rule", Far: FarCandidates}, false},
		{"whether the call runs what is asked is not decided", Break{At: "a", FarKey: "a", Kind: "open_dispatch", Far: FarNoneStored}, false},
		{"a call with no rule, whose effect is what is asked", Break{At: "a", FarKey: "a", Kind: "no_rule", Far: FarNoneStored}, true},
	} {
		require.Equal(t, tt.want, OutsideOnly(tt.b), tt.name)
	}
}

// TestGroupSpecTrajectory: a trajectory key groups the answer's nodes; over result is refused for it.
func TestGroupSpecTrajectory(t *testing.T) {
	for _, by := range []string{GroupEnd, GroupStartEnd} {
		g, err := GroupSpec{By: by}.Normal()
		require.NoError(t, err)
		require.Equal(t, GroupOverNodes, g.Over)
		_, err = GroupSpec{By: by, Over: GroupOverResult}.Normal()
		requireRefused(t, err)
	}
}

func requireRefused(t *testing.T, err error) {
	t.Helper()
	var r *Refusal
	require.ErrorAs(t, err, &r)
	require.Equal(t, InvalidArguments, r.Code)
}
