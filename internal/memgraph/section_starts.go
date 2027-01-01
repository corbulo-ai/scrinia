package memgraph

import (
	"cmp"
	"context"
	"maps"
	mathbits "math/bits"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// tagStarts states, on each node of answer s asked from two or more starts, the starts that reach it over the
// question's result edges (query.Node.Starts): what the answer from that start alone holds, which a consumer
// splitting an answer by start reads instead of re-reading the edges from each start. It reads the run's result
// (res), not the placed answer, so an answer that leaves out its paths (ResultsOnly) tags its nodes as
// the whole answer does. One read for its groups or their members (GroupsOnly, MembersOnly) has no tags: nobody splits it by start,
// and from every function of a large program they are more than all else of it.
//
// Each (node, start) pair is reached once and propagated along the node's out-edges once, so work is the result's
// edges times the starts reaching their source and memory is the pairs reached: what the tags themselves hold. A
// bit set of every start per node held nodes times starts bits whatever reached them: a one-hop read from 10^5 starts
// (a detector's operands of every field write) held gigabytes for tags of a few starts per node, and the detector
// runs that asked it took the graph service past its memory limit (a large project, 2026-12-10).
//
// The tags are part of the answer, so they are charged to the unit meter ctx carries with its nodes (answerCharge).
func (gr *Graph) tagStarts(ctx context.Context, res *Result, s *query.Section) error {
	if s == nil || len(s.Query.Starts) < 2 || res.Desc.StartsAsOne || res.untagged || res.sources != nil { // a kept lane's nodes are of every question's starts
		return nil
	}
	startIx := make(map[string]int, len(s.Query.Starts))
	for k, id := range s.Query.Starts {
		startIx[id] = k
	}
	startOf := func(n uint32) (int, bool) {
		k, ok := startIx[gr.NodeID(n)]
		return k, ok
	}
	var tags map[uint32][]int
	if res.Desc.StartsApart && res.facts != nil {
		var err error
		var rest []int
		if tags, rest, err = gr.factTags(ctx, res, startOf); err != nil {
			return err
		}
		for _, k := range rest {
			s.Breaks = append(s.Breaks, query.Break{At: s.Query.Starts[k], Kind: "not_stated", Reason: model.ReasonBudget.String(),
				Detail: query.StartNotApart, Paths: 1, Candidates: []query.Edge{}})
			s.Complete = false
		}
		if len(rest) > 0 {
			query.Order(s)
		}
	} else {
		tags = startTags(res, startOf)
	}
	byID := make(map[string][]int, len(tags))
	for n, ks := range tags {
		byID[gr.NodeID(n)] = ks
	}
	ch := chargeAnswer(ctx, s)
	for i := range s.Nodes {
		if s.Nodes[i].Kind == query.NodeGroup {
			continue
		}
		s.Nodes[i].Starts = append(s.Nodes[i].Starts, byID[s.Nodes[i].ID]...)
		if ch == nil {
			continue
		}
		if err := ch.add(ctx, int64(len(s.Nodes[i].Starts))*strconv.IntSize/8); err != nil {
			return err
		}
	}
	return ch.flush(ctx)
}

// startTags are, per node of res reached from a start, the starts that reach it over res's edges, ascending: k is
// the start of node n when startOf(n) says so. The starts are followed one at a time in ascending order, so a node's
// tags end with the start being followed once it is reached from it: that last tag is the visited mark, and each
// (node, start) pair is reached once and propagated once with no set of the pairs beside the tags.
func startTags(res *Result, startOf func(n uint32) (int, bool)) map[uint32][]int {
	next := map[uint32][]uint32{}
	for _, e := range res.Edges {
		next[e.From] = append(next[e.From], e.To)
	}
	type start struct {
		n uint32
		k int
	}
	var starts []start
	for _, n := range res.Starts {
		if k, ok := startOf(n); ok {
			starts = append(starts, start{n, k})
		}
	}
	slices.SortStableFunc(starts, func(a, b start) int { return a.k - b.k })
	tags := map[uint32][]int{}
	var stack []uint32
	reach := func(n uint32, k int) {
		if ks := tags[n]; len(ks) == 0 || ks[len(ks)-1] != k {
			tags[n] = append(ks, k)
			stack = append(stack, n)
		}
	}
	for _, st := range starts {
		reach(st.n, st.k)
		for len(stack) > 0 {
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, m := range next[n] {
				reach(m, st.k)
			}
		}
	}
	return tags
}

// factTags are startTags read off the facts the run recorded (cohort_alone.go) instead of the answer's edges: two
// starts whose trails pass through one node (the parameter of a helper both call, one state of memory) are told apart
// after it, since a return belongs to the call that entered and a cell to the write it carries. A node's tags are the
// starts whose own run reaches it.
//
// The facts' components are read top-down, 64 starts at a time (one word per component), so the work is the recorded
// steps times the blocks of 64 starts and the memory one word per component beside the tags. The blocks run one after
// another: each is one pass over arrays the run holds, a small part of the run that recorded them.
//
// A start's facts depend on the starts beside it only at a pending fact (an indirect call resolved by the sites its
// entry was entered through) another start reaches too: such a start is run alone, as a cohort's is. Its own run reaches
// no fact the shared run did not reach from it, so what it costs is known before it runs. The starts run alone, the
// cheapest first, together reach no more facts than the shared run did: telling the starts apart never costs more
// than finding them. The others (rest) keep the tags of the shared run, which are more than their own runs give.
func (gr *Graph) factTags(ctx context.Context, res *Result, startOf func(n uint32) (int, bool)) (tags map[uint32][]int, rest []int, err error) {
	fg := res.facts
	at := map[int]uint32{} // per start number: its place in res.Starts
	for i, n := range res.Starts {
		if k, ok := startOf(n); ok {
			at[k] = uint32(i)
		}
	}
	order := slices.Sorted(maps.Keys(at))
	cs := sccsOf(len(fg.node), func(v uint32, visit func(w uint32)) {
		for _, w := range fg.out[v] {
			visit(w)
		}
	})
	tags = map[uint32][]int{}
	size := map[int]int{} // per start: the facts the shared run reached from it
	alone := map[int]bool{}
	comp := make([]uint64, len(cs.members))
	pending := make(map[uint32]uint64, len(fg.pend)) // per component of a pending fact: the block's starts there
	shared := map[uint32]int{}                       // per such component: how many starts reach it
	var blocks []map[uint32]uint64
	for lo := 0; lo < len(order); lo += 64 {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		clear(comp)
		for b, k := range order[lo:min(lo+64, len(order))] {
			comp[cs.comp[fg.starts[at[k]]]] |= 1 << b
		}
		clear(pending)
		for f := range fg.pend {
			pending[cs.comp[f]] = 0
		}
		nodes := map[uint32]uint64{}
		for c := len(comp) - 1; c >= 0; c-- { // top-down: every component reaching c is done before it
			bits := comp[c]
			if bits == 0 {
				continue
			}
			for _, s := range cs.succs[c] {
				comp[s] |= bits
			}
			if _, ok := pending[uint32(c)]; ok {
				pending[uint32(c)] = bits
				shared[uint32(c)] += mathbits.OnesCount64(bits)
			}
			for left := bits; left != 0; left &= left - 1 {
				size[order[lo+mathbits.TrailingZeros64(left)]] += len(cs.members[c])
			}
			for _, f := range cs.members[c] {
				nodes[fg.node[f]] |= bits
				for _, e := range fg.edges[f] {
					nodes[e[0]], nodes[e[1]] = nodes[e[0]]|bits, nodes[e[1]]|bits
				}
			}
		}
		blocks = append(blocks, maps.Clone(pending))
		for n, bits := range nodes {
			for ; bits != 0; bits &= bits - 1 {
				tags[n] = append(tags[n], order[lo+mathbits.TrailingZeros64(bits)])
			}
		}
	}
	for b, p := range blocks {
		for c, bits := range p {
			for ; shared[c] > 1 && bits != 0; bits &= bits - 1 {
				alone[order[b*64+mathbits.TrailingZeros64(bits)]] = true
			}
		}
	}
	code := ProductionCode
	if res.TestCode {
		code = WithTestCode
	}
	byCost := slices.SortedFunc(maps.Keys(alone), func(a, b int) int { return cmp.Or(size[a]-size[b], a-b) })
	spent, ran := 0, 0
	seen := make([]uint32, len(fg.node)) // the start (1-based, in byCost) that last reached a fact
	for i, k := range byCost {
		if spent += size[k]; spent > len(fg.node) {
			rest = append(rest, byCost[i:]...)
			break
		}
		one, err := gr.runAlone(ctx, res, res.Starts[at[k]], code)
		if err != nil {
			return nil, nil, err
		}
		ran++
		reached := map[uint32]bool{}
		one.facts.eachNode(one.facts.starts[0], 1, make([]uint32, len(one.facts.node)), func(n uint32) { reached[n] = true })
		fg.eachNode(fg.starts[at[k]], uint32(i+1), seen, func(n uint32) {
			if reached[n] {
				return
			}
			if j, ok := slices.BinarySearch(tags[n], k); ok {
				tags[n] = slices.Delete(tags[n], j, j+1)
			}
		})
	}
	gr.prof.Count("starts run alone for their tags", int64(ran))
	gr.prof.Count("starts left with the shared run's tags", int64(len(rest)))
	slices.Sort(rest)
	return tags, rest, nil
}

// eachNode visits the nodes of the facts reachable from fact start, and of the edges they recorded; a node may be
// visited again. stamp marks the facts in seen.
func (fg *factGraph) eachNode(start, stamp uint32, seen []uint32, visit func(n uint32)) {
	facts := []uint32{start}
	seen[start] = stamp
	for len(facts) > 0 {
		f := facts[len(facts)-1]
		facts = facts[:len(facts)-1]
		visit(fg.node[f])
		for _, e := range fg.edges[f] {
			visit(e[0])
			visit(e[1])
		}
		for _, g := range fg.out[f] {
			if seen[g] != stamp {
				seen[g] = stamp
				facts = append(facts, g)
			}
		}
	}
}
