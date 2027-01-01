package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Path answers (query/path.go states the rules): a follow that names its trajectories answers as
// one group per trajectory over its own Section, built by the one group implementation (group.go), and a follow that
// states a claim carries its verdict. Nothing here traverses paths one by one: the trajectories are read off the
// answer's edges, and a verdict's witness is the same traversal again over the answer with its breaks taken out.

// answer is question res's answer: its Section, as a path answer when the question names trajectories (whole: no
// continuation, so a claim is judged).
func (gr *Graph) answer(ctx context.Context, res *Result, whole bool) (*query.Section, error) {
	s, err := gr.Section(ctx, res)
	if err != nil {
		return nil, err
	}
	return gr.pathAnswer(ctx, res, s, whole, false)
}

// pathAnswer is the answer of question res (Section s): s itself, or, for a question naming its trajectories, s with
// one group per trajectory, its result the groups; judge: the answer is a whole answer (no continuation), so a
// question stating a claim carries its verdict; run: it is a Run's whole answer, named by its query (query.RunName),
// so its groups are named without encoding it.
func (gr *Graph) pathAnswer(ctx context.Context, res *Result, s *query.Section, judge, run bool) (*query.Section, error) {
	d := res.Desc
	if d.Trajectories == "" {
		return s, nil
	}
	code := ProductionCode
	if res.TestCode {
		code = WithTestCode
	}
	if end, ok := query.NearestKey(d.Trajectories); ok {
		return gr.nearestAnswer(ctx, res, s, end, code)
	}
	if end, ok := query.PerSourceKey(d.Trajectories); ok {
		return gr.perSourceAnswer(ctx, res, s, end, code)
	}
	sigs, err := gr.aloneSigs(ctx, res, code)
	if err != nil {
		return nil, err
	}
	g, err := query.GroupSpec{By: d.Trajectories}.Normal()
	if err != nil {
		return nil, err
	}
	// the trajectories are the follow's own answer: it keeps the follow's query (its starts, its hash), with the
	// grouping it states
	q := s.Query
	q.Group = &g
	named := ""
	if run {
		if named, err = query.RunName(q); err != nil {
			return nil, err
		}
	}
	out, err := gr.groupWith(ctx, s, g, sigs, named)
	if err != nil {
		return nil, err
	}
	out.Query = q
	if d.Claim == "" || !judge {
		return out, nil
	}
	end, err := query.ClaimEnd(d.Claim)
	if err != nil {
		return nil, err
	}
	groups := map[string][]string{}
	for _, nd := range out.Nodes {
		if nd.Kind != query.NodeGroup {
			continue
		}
		for _, a := range nd.Attrs {
			if a.Name == query.TrajAttrEndNode {
				groups[a.Value] = append(groups[a.Value], nd.ID)
			}
		}
	}
	v, err := gr.judged(ctx, res, s, out, end, groups, d.Assume)
	if err != nil {
		return nil, err
	}
	if d.IfReturns && v.Outcome == query.Unresolved && !slices.Contains(d.Assume, query.AssumeCallsReturn) {
		sure, err := gr.judged(ctx, res, s, out, end, groups, append(slices.Clone(d.Assume), query.AssumeCallsReturn))
		if err != nil {
			return nil, err
		}
		if sure.Outcome != query.Unresolved {
			v.IfReturns = sure
		}
	}
	out.Verdict = v
	return out, nil
}

// judged is the verdict of path question res, whose answer s and its trajectories out are, by groups of their end nodes, under the assumptions assume.
func (gr *Graph) judged(ctx context.Context, res *Result, s, out *query.Section, end string, groups map[string][]string, assume []query.Assumption) (*query.Verdict, error) {
	premise := gr.premise(res, assume)
	mk, _, err := gr.maskOf(s)
	if err != nil {
		return nil, err
	}
	clean, ran, err := gr.cleanEnds(ctx, res, s, mk, end, gr.passed(res, assume))
	if err != nil {
		return nil, err
	}
	v, err := gr.decide(res.Desc.Claim, s, groups, clean, premise, assume)
	if err != nil {
		return nil, err
	}
	v.Assumed = gr.assumedAt(res, s, assume, len(clean) > 0)
	if len(clean) == 0 {
		ran = res // no path decided it alone: a witness's way is the question's own
	}
	if v.Way, err = gr.witnessWay(ran, out, v.Witness); err != nil {
		return nil, err
	}
	if len(v.Witness) > 0 && len(v.Assumed) > 0 {
		// a decided verdict rests on the assumptions at its starts and those its witness paths cross: those alone
		// are listed
		on, err := gr.witnessNodes(ran, s, out, v.Witness, len(clean) > 0)
		if err != nil {
			return nil, err
		}
		v.Assumed = slices.DeleteFunc(v.Assumed, func(a query.AssumedAt) bool { return a.Kind != query.AssumedStart && !on[a.At] })
	}
	return &v, nil
}

// decide is query.Decide, and where that leaves the claim open what the whole answer says of it (query.Whole).
func (gr *Graph) decide(c query.Claim, s *query.Section, groups map[string][]string, clean []string, premise func(query.Break) bool, assume []query.Assumption) (query.Verdict, error) {
	v, err := query.Decide(c, s, groups, clean, premise)
	if err != nil || v.Outcome != query.Unresolved {
		return v, err
	}
	outcome, modules, err := query.Whole(c, s, premise, outsideReturns(assume))
	switch {
	case err != nil || outcome == "":
		return v, err
	case len(modules) > 0:
		v.Here, v.OtherModules = outcome, modules
		return v, nil
	}
	return query.Decide(c, s, groups, clean, func(query.Break) bool { return true })
}

// outsideReturns reports whether the asker takes calls into code outside to return.
func outsideReturns(assume []query.Assumption) bool {
	return slices.Contains(assume, query.AssumeOutsideReturns) || slices.Contains(assume, query.AssumeCallsReturn)
}

// witnessWay is the way run ran took to the end of the first of witness, trajectory groups of path answer out
// (query.Verdict Way).
func (gr *Graph) witnessWay(ran *Result, out *query.Section, witness []string) ([]string, error) {
	if len(witness) == 0 {
		return nil, nil
	}
	n, err := gr.trailEndNode(out, witness[0])
	if err != nil {
		return nil, err
	}
	way, _ := ran.routes.way(n)
	return gr.nodeIDs(way), nil
}

// witnessNodes are the nodes on the paths witness names, trajectory groups of path answer out, whose paths s holds: of
// a verdict one path decides (one) the way run ran took to each end; else, and where that way is not told, every node
// on a path of s to it, which leaves none out.
func (gr *Graph) witnessNodes(ran *Result, s, out *query.Section, witness []string, one bool) (map[string]bool, error) {
	on := map[string]bool{}
	var x *query.TrailIndex
	for _, g := range witness {
		if one {
			n, err := gr.trailEndNode(out, g)
			if err != nil {
				return nil, err
			}
			if way, told := ran.routes.way(n); told {
				for _, m := range way {
					on[gr.NodeID(m)] = true
				}
				continue
			}
		}
		t, ok := query.TrailOf(out, g)
		if !ok {
			return nil, fmt.Errorf("memgraph: witness %s of a path answer is no trajectory of it", g)
		}
		if x == nil {
			var err error
			if x, err = query.NewTrailIndex(s, t.By); err != nil {
				return nil, err
			}
		}
		ms, err := x.Members(t)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			on[m] = true
		}
	}
	return on, nil
}

// trailEndNode is the node trajectory group g of path answer out ends at.
func (gr *Graph) trailEndNode(out *query.Section, g string) (uint32, error) {
	t, ok := query.TrailOf(out, g)
	if !ok {
		return 0, fmt.Errorf("memgraph: witness %s of a path answer is no trajectory of it", g)
	}
	return gr.NodeOf(t.End)
}

// cleanEnds are the nodes of answer s (mk: its nodes and edges, which are res's) named by end a path reaches crossing no break: question res's traversal run
// again from its starts over s's nodes and edges with every edge leaving a node where s states a break taken out
// (on.go's mask), so each end it names is reached by a matched-site path of the answer that passes no break. A path
// may reach a node with a break (a target that is a library call with no rule is reached all the same); it may not go
// on from one, unless every break there is a premise (a start's own callee: the paths are those after it returns).
// An escape where a break stands is no clean escape: what follows it is not known (a caller outside the stored set
// may still pass the barrier). The second result is that run, whose record tells the way to each end.
func (gr *Graph) cleanEnds(ctx context.Context, res *Result, s *query.Section, mk *mask, end string, premise func(query.Break) bool) ([]string, *Result, error) {
	broken := map[string]bool{}
	unruled := map[string]bool{}    // nodes whose every break is a library call's missing or incomplete rule
	openCalled := map[string]bool{} // nodes whose every break is their callable's open caller set
	for _, b := range s.Breaks {
		if premise(b) {
			continue
		}
		if !broken[b.At] {
			unruled[b.At], openCalled[b.At] = b.Kind == breakNoRule, b.Kind == breakOpenCallers
		} else {
			unruled[b.At] = unruled[b.At] && b.Kind == breakNoRule
			openCalled[b.At] = openCalled[b.At] && b.Kind == breakOpenCallers
		}
		broken[b.At] = true
	}
	for _, e := range res.pathEdges() {
		if from := gr.NodeID(e.From); !broken[from] || unruled[from] && e.Fam == FamCallbackEntry || openCalled[from] {
			// two breaks a path may go on from. A library call's invocation of a function value its rule states:
			// whatever else the callee's code does, the rule says it runs the function, so a path into it passes no
			// unknown. A stored row leaving a callable whose caller set is open (a return to a stored caller's
			// continuation, a library callback's return to the call): that caller calls the function, so the path is
			// one that runs; the open caller set adds callers, it takes none away (an escape there stays unclean)
			continue
		}
		delete(mk.edges, maskEdgeOf(e))
	}
	code := ProductionCode
	if res.TestCode {
		code = WithTestCode
	}
	again, err := gr.runOn(ctx, res.Desc, res.Starts, code, mk)
	if err != nil {
		return nil, nil, err
	}
	var out []string
	for n, names := range again.Ends {
		if id := gr.NodeID(n); slices.Contains(names, end) && (end != query.EndEscape || !broken[id]) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out, again, nil
}

// breakNoRule is the break kind of a call whose callee's code the index has no rule, or no complete rule, of.
const breakNoRule = "no_rule"

// breakOpenCallers is the break kind of a return from the start's callable whose caller set is open (common.json
// cflow-return-breaks).
const breakOpenCallers = "open_caller_set"

// trajectoryGroups are answer s's trajectories by key by (query.Trajectories), each as a grouping: keyed by its end
// (and start) node, its attributes the end's end names, whether a break of s stands at one of its nodes, and its end
// and start node ids.
func (gr *Graph) trajectoryGroups(s *query.Section, by string) (map[string]*grouping, error) {
	x, err := query.NewTrailIndex(s, by)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*query.Node, len(s.Nodes))
	for i := range s.Nodes {
		byID[s.Nodes[i].ID] = &s.Nodes[i]
	}
	broken := map[string]bool{}
	for _, b := range s.Breaks {
		broken[b.At] = true
	}
	crosses, counts := x.Crosses(broken), x.Counts()
	node := func(id string) (uint32, error) {
		n, err := gr.NodeOf(id)
		if err != nil {
			return 0, query.Refuse(query.UnknownSubject, fmt.Errorf("the earlier answer: %w", err))
		}
		return n, nil
	}
	out := map[string]*grouping{}
	for j, t := range x.Ends {
		en, err := node(t.End)
		if err != nil {
			return nil, err
		}
		// a trail: its members are listed only when a consumer reads them (query.Trail)
		count := uint64(counts[j])
		gp := &grouping{key: groupKey{id: t.End, text: byID[t.End].Name, node: en, hasNode: true}, count: &count,
			trail: &query.Trail{By: by, Start: t.Start, End: t.End},
			attrs: []query.Attr{{Name: query.TrajAttrEndNode, Value: t.End},
				{Name: query.TrajAttrCrossesBreak, Value: yesNoName(crosses[j])}}}
		for _, a := range byID[t.End].Attrs {
			if a.Name == "end" {
				gp.attrs = append(gp.attrs, query.Attr{Name: query.TrajAttrEnd, Value: a.Value})
			}
		}
		if by == query.GroupStartEnd {
			gp.key.id, gp.key.text = t.Start+">"+t.End, byID[t.Start].Name+" → "+byID[t.End].Name
			gp.attrs = append(gp.attrs, query.Attr{Name: query.TrajAttrStartNode, Value: t.Start})
			if t.Start != t.End {
				sn, err := node(t.Start)
				if err != nil {
					return nil, err
				}
				gp.also = []uint32{sn}
			}
		}
		out[gp.key.id] = gp
	}
	return out, nil
}

// cohortGroups are answer s's starts grouped by signature (query.GroupCohort): the sorted, distinct names of the
// ends a start reaches over the answer's edges (each end name an end node carries, CohortNone for an end that carries
// none) and CohortIncomplete when it reaches a node where a break of the answer stands, joined by "+". Every start is
// in exactly one group. One forward reach per start over the answer's own edges: what its start–end trajectories
// would end at, without building them (a trajectory's members are not needed to key a start).
//
// focus, when not "", keys each start by that end name alone (query.GroupCohortFocus): the name when the start
// reaches a node carrying it, else CohortIncomplete when it reaches a break, else CohortNone.
//
// sigs, when set, are the starts' signatures as each start's walk alone gives them (aloneSigs, the run's own record
// of its facts): they are read in place of a reach over the answer's edges, which crosses what only another start's
// walk took.
func (gr *Graph) cohortGroups(s *query.Section, by string, sigs map[string]map[string]bool) (map[string]*grouping, error) {
	if len(s.Query.Starts) == 0 {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("group: cohort groups a follow's starts by what "+
			"their paths reach: the earlier answer (%s) has no starts", s.Query.Ask))
	}
	if sigs != nil {
		out := map[string]*grouping{}
		for _, st := range s.Query.Starts {
			sig, ok := sigs[st]
			if !ok {
				return nil, fmt.Errorf("memgraph: cohort: start %s has no signature of its own walk", st)
			}
			k := cohortKey(sig, by)
			gp := out[k]
			if gp == nil {
				gp = &grouping{key: groupKey{id: k, text: k}}
				out[k] = gp
			}
			gp.members = append(gp.members, st)
		}
		return out, nil
	}
	ix := make(map[string]int, len(s.Nodes))
	local := make([]bool, len(s.Nodes))
	for i := range s.Nodes {
		ix[s.Nodes[i].ID] = i
		local[i] = s.Nodes[i].Kind == query.NodeGroup
	}
	fwd := make([][]int, len(s.Nodes))
	for _, e := range s.Edges {
		a, okA := ix[e.From]
		b, okB := ix[e.To]
		if !okA || !okB {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("cohort: edge %s → %s names a node the answer "+
				"does not hold", e.From, e.To))
		}
		if !local[a] && !local[b] {
			fwd[a] = append(fwd[a], b)
		}
	}
	result := map[string]bool{}
	for _, id := range s.Result {
		result[id] = true
	}
	broken := make([]bool, len(s.Nodes))
	for _, b := range s.Breaks {
		if i, ok := ix[b.At]; ok && !b.Said {
			broken[i] = true
		}
	}
	// what reaching node i adds to a signature: its end names, or none for an unnamed end (a result or a leaf)
	parts := make([][]string, len(s.Nodes))
	for i := range s.Nodes {
		if local[i] {
			continue
		}
		for _, a := range s.Nodes[i].Attrs {
			if a.Name == "end" {
				parts[i] = append(parts[i], a.Value)
			}
		}
		parts[i] = everyPart(parts[i], by)
		if len(parts[i]) == 0 && (result[s.Nodes[i].ID] || len(fwd[i]) == 0) {
			parts[i] = []string{query.CohortNone}
		}
		if broken[i] {
			parts[i] = append(parts[i], query.CohortIncomplete)
		}
	}
	out := map[string]*grouping{}
	seen := make([]int, len(s.Nodes)) // the start (1-based) that last reached a node
	for n, st := range s.Query.Starts {
		i0, ok := ix[st]
		if !ok {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("cohort: start %s is no node of the answer", st))
		}
		sig := map[string]bool{}
		queue := []int{i0}
		seen[i0] = n + 1
		for len(queue) > 0 {
			i := queue[0]
			queue = queue[1:]
			for _, p := range parts[i] {
				sig[p] = true
			}
			for _, j := range fwd[i] {
				if seen[j] != n+1 {
					seen[j] = n + 1
					queue = append(queue, j)
				}
			}
		}
		k := cohortKey(sig, by)
		gp := out[k]
		if gp == nil {
			gp = &grouping{key: groupKey{id: k, text: k}}
			out[k] = gp
		}
		gp.members = append(gp.members, st)
	}
	return out, nil
}

// premise is question res's test of a break the verdict reads as no break on its paths (query.Decide): a no_rule break
// at a start that is a call, about that call (query.Premise) — the library code the call runs with no rule is the
// start's own: whether it returns, raises or calls back, the claim reads the paths after it returns; an outside-only
// open dispatch at such a start (query.StartAssumed), an assumption always listed (assumedAt); and, when the asker
// assumes it (AssumeOutsideReturns), an outside-only call anywhere. Any other break at a start is on the paths (an
// open dispatch's known candidates run after the start, where cflow enters them).
func (gr *Graph) premise(res *Result, assume []query.Assumption) func(query.Break) bool {
	starts := gr.callStarts(res)
	assumed := slices.Contains(assume, query.AssumeOutsideReturns) || slices.Contains(assume, query.AssumeCallsReturn)
	return func(b query.Break) bool {
		return query.Premise(starts, b) || query.StartAssumed(starts, b) || assumed && query.OutsideOnly(b)
	}
}

// passed is premise for the one path that decides the claim: under AssumeCallsReturn a path to a target goes on after a call whose callee is
// not known too. That no path reaches one is never decided so, as such a call may run the target.
func (gr *Graph) passed(res *Result, assume []query.Assumption) func(query.Break) bool {
	premise := gr.premise(res, assume)
	if res.Desc.Claim == query.ClaimEveryPath || !slices.Contains(assume, query.AssumeCallsReturn) {
		return premise
	}
	return func(b query.Break) bool { return premise(b) || query.OwnCall(b) }
}

// callStarts are the node ids of question res's starts that are calls.
func (gr *Graph) callStarts(res *Result) []string {
	var starts []string
	for _, n := range res.Starts {
		if gr.Kinds[n] == KindValue && (gr.Op[n] == model.OpCall || gr.Op[n] == model.OpOpaqueCall) {
			starts = append(starts, gr.NodeID(n))
		}
	}
	return starts
}

// assumedAt are the assumptions answer s's breaks were read as premises by, sorted by node: each outside-only open
// dispatch at a call start (AssumedStart), and, when question res states AssumeOutsideReturns, each other outside-only
// call; with AssumeCallsReturn, where one path decided it (one), each other call whose callee is not known too. The verdict lists them.
func (gr *Graph) assumedAt(res *Result, s *query.Section, assume []query.Assumption, one bool) []query.AssumedAt {
	starts := gr.callStarts(res)
	returns := slices.Contains(assume, query.AssumeCallsReturn)
	stated := returns || slices.Contains(assume, query.AssumeOutsideReturns)
	kind := query.AssumeOutsideReturns
	if returns {
		kind = query.AssumeCallsReturn
	}
	returns = returns && one && res.Desc.Claim != query.ClaimEveryPath
	var out []query.AssumedAt
	for _, b := range s.Breaks {
		switch {
		case query.StartAssumed(starts, b):
			out = append(out, query.AssumedAt{At: b.At, Kind: query.AssumedStart})
		case (stated && (query.OutsideOnly(b) || b.RestOutside && !b.Followed) || returns && query.OwnCall(b)) && !query.Premise(starts, b):
			out = append(out, query.AssumedAt{At: b.At, Kind: kind})
		}
	}
	slices.SortFunc(out, func(x, y query.AssumedAt) int {
		if x.At != y.At {
			return strings.Compare(x.At, y.At)
		}
		return strings.Compare(string(x.Kind), string(y.Kind))
	})
	return slices.Compact(out)
}
