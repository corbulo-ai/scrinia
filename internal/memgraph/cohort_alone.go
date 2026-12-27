package memgraph

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A cohort's starts, each keyed as the walk from that start alone keys it (query.GroupCohort). One walk from every
// start is not every start's walk: its answer is the union of what the starts reach, and a start's reach over the
// union's edges crosses what only another start's walk takes — a test it reaches where the walk stops (a test is
// run on its own) but which, being a start, the walk went on from; a node it reaches in one lane (a function value
// it calls) whose edges in another lane (the same operation reached as one of its function's own, whose next hop is
// the function) another start took. So the walk records, while it runs, the facts each fact reaches and what each
// records (its edges, its ends, its breaks), and a start's key is read from the facts reachable from its own: what
// its own walk would have expanded, every fact once for all starts (facts.go of a sub-query's tabulation is the
// same idea). A return of a question that matches sites is its caller's fact's (the caller's site entered the
// callee; another caller's does not lead there).
//
// Two things make a fact's expansion depend on the starts beside it, and a start reaching one is walked alone: an
// indirect call resolved by the sites its entry was entered through (indirect_edges.go: pending), and the basic-type
// gate, set only when every start is a composite value (typegate.go).

// factGraph is a run's record of its facts for a cohort.
type factGraph struct {
	ids   map[factKey]uint32
	node  []uint32
	out   [][]uint32    // the facts each fact's expansion reached
	edges [][][2]uint32 // the answer edges (from, to) each fact's expansion recorded
	ends  [][]endAt     // the ends each fact's expansion named
	brk   [][]uint32    // the nodes of the breaks each fact's expansion recorded
	// nodeBrk are the breaks recorded where a node is first reached (classBreaks), by that node: any walk reaching
	// the node records them
	nodeBrk map[uint32][]uint32
	runBrk  []uint32 // breaks the run records outside any fact (every start's)
	pend    map[uint32]bool
	// closed are the nodes the run went no further from because nothing more comes there (an entry memory node whose
	// value the other ways state, a call proven to give none, a memory node whose end is named at the read or where a read's other-code chain ends): no break, and no end a cohort-every key counts
	closed  map[uint32]bool
	cur     uint32 // the fact being expanded; noFact before the first
	class   bool   // the breaks being recorded are node class's (classBreaks at node classAt)
	classAt uint32
	starts  []uint32 // each start's fact, in the run's start order
	// scratch is sig's working sets, cleared and reused by every start's signature (a cohort of a million facts'
	// reach allocated four maps per start: 23 GB for question 30 on a large project)
	scratch *sigScratch
}

// sigScratch is the sets one signature reads, kept across the starts of a question.
type sigScratch struct {
	facts          []uint32
	reached, left  map[uint32]bool
	broken, runBrk map[uint32]bool
	names          map[uint32][]string
}

type endAt struct {
	node uint32
	name string
	// start: named at a start's own fact by an end stated past (EndRule.Past): it holds only for a walk that reaches
	// that fact in a step
	start bool
}

func newFactGraph() *factGraph {
	return &factGraph{ids: map[factKey]uint32{}, nodeBrk: map[uint32][]uint32{}, pend: map[uint32]bool{}, closed: map[uint32]bool{}, cur: noFact}
}

// recordsCohort reports whether a run of d from starts records its facts: a follow keyed by cohort from more than
// one start (one start's walk is its own) or stating its nodes' starts apart (Desc.StartsApart), or by cohort-every (read off
// the record alone: closed), or by its starts' nearest trajectories (read off the record).
func recordsCohort(d *Desc, starts int) bool {
	_, cohort := query.CohortKey(d.Trajectories)
	_, nearest := query.NearestKey(d.Trajectories)
	_, perSource := query.PerSourceKey(d.Trajectories)
	_, every := query.CohortEvery(d.Trajectories)
	return d.Ask == query.AskFollow && ((cohort || d.StartsApart) && starts > 1 || every || nearest || perSource)
}

// reach is fact k's id, made when new; the fact being expanded reaches it.
func (fg *factGraph) reach(k factKey) uint32 {
	id, ok := fg.ids[k]
	if !ok {
		id = uint32(len(fg.node))
		fg.ids[k] = id
		fg.node = append(fg.node, k.node)
		fg.out, fg.edges, fg.ends, fg.brk = append(fg.out, nil), append(fg.edges, nil), append(fg.ends, nil), append(fg.brk, nil)
	}
	if fg.cur != noFact {
		fg.out[fg.cur] = append(fg.out[fg.cur], id)
	}
	return id
}

func (fg *factGraph) edge(e ResEdge) {
	if fg.cur != noFact {
		fg.edges[fg.cur] = append(fg.edges[fg.cur], [2]uint32{e.From, e.To})
	}
}

func (fg *factGraph) end(n uint32, name string) {
	if fg.cur != noFact {
		fg.ends[fg.cur] = append(fg.ends[fg.cur], endAt{node: n, name: name})
	}
}

// endAtStart records an end stated past at the start fact being expanded (EndRule.Past).
func (fg *factGraph) endAtStart(n uint32, name string) {
	if fg.cur != noFact {
		fg.ends[fg.cur] = append(fg.ends[fg.cur], endAt{node: n, name: name, start: true})
	}
}

func (fg *factGraph) broke(at uint32) {
	switch {
	case fg.class:
		fg.nodeBrk[fg.classAt] = append(fg.nodeBrk[fg.classAt], at)
	case fg.cur != noFact:
		fg.brk[fg.cur] = append(fg.brk[fg.cur], at)
	default:
		fg.runBrk = append(fg.runBrk, at)
	}
}

// aloneSigs are the cohort signatures of question res's starts, by start node id, each the one its own walk gives
// (cohortGroups reads them in place of its reach over the answer's edges). A start whose facts depend on the starts
// beside it is walked alone. nil when the run recorded no facts.
func (gr *Graph) aloneSigs(ctx context.Context, res *Result, code Code) (map[string]map[string]bool, error) {
	fg := res.facts
	if fg == nil {
		return nil, nil
	}
	gate := gr.composite(res.Starts)
	out := make(map[string]map[string]bool, len(res.Starts))
	var focused []focusBits
	if focus, ok := query.CohortKey(res.Desc.Trajectories); ok && focus != "" {
		focused = fg.focusReach(res.Desc, focus)
	}
	seen := make([]uint32, len(fg.node)) // the start (1-based) that last reached a fact
	for i, s := range res.Starts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id := gr.NodeID(s)
		if _, done := out[id]; done {
			continue
		}
		var sig map[string]bool
		ok := false
		if focused != nil {
			sig, ok = focused[fg.starts[i]].sig(res.Desc, len(fg.starts))
		} else {
			sig, ok = fg.sig(res.Desc, fg.starts[i], uint32(i+1), seen)
		}
		if !ok || gr.composite([]uint32{s}) != gate {
			one, err := gr.runAlone(ctx, res, s, code)
			if err != nil {
				return nil, err
			}
			sig, _ = one.facts.sig(res.Desc, one.facts.starts[0], 1, make([]uint32, len(one.facts.node)))
		}
		out[id] = sig
	}
	return out, nil
}

// runRecorded is runOn recording its facts for a cohort whatever its starts.
func (gr *Graph) runRecorded(ctx context.Context, d *Desc, starts []uint32, code Code, mk *mask) (*Result, error) {
	return gr.runRec(ctx, d, starts, code, mk, recordFacts, nil)
}

// classBreaksOf records the class breaks of node n, first reached (classBreaks), a cohort's record holding them by n.
func (r *run) classBreaksOf(n uint32) {
	if r.fg != nil {
		r.fg.class, r.fg.classAt = true, n
		defer func() { r.fg.class = false }()
	}
	r.classBreaks(n)
}

// runAlone is question res's run from start s alone, its facts recorded.
func (gr *Graph) runAlone(ctx context.Context, res *Result, s uint32, code Code) (*Result, error) {
	var mk *mask
	if res.on != nil {
		mk = res.on.mask
	}
	one, err := gr.runRecorded(ctx, res.Desc, []uint32{s}, code, mk)
	if err != nil {
		return nil, err
	}
	keepEnds(res.Desc, one)
	return one, nil
}

// focusBits are what a fact's reach holds that a focused cohort key reads (cohortKey with a focus): an end of the
// focus name, a break, a pending fact.
type focusBits uint8

const (
	focusEnd focusBits = 1 << iota
	focusBroken
	focusPending
	focusOther // an end that is not the focus: read by a cohort-every key alone
)

// sig is the signature keyed as sigOf's would be under the focus (cohortKey reads only the focus, then
// CohortIncomplete); ok is false where the start must be walked alone (a pending fact reachable, other starts).
func (b focusBits) sig(d *Desc, starts int) (map[string]bool, bool) {
	if b&focusPending != 0 && starts > 1 {
		return nil, false
	}
	focus, _ := query.CohortKey(d.Trajectories)
	if _, every := query.CohortEvery(d.Trajectories); every {
		out := map[string]bool{}
		for bit, part := range map[focusBits]string{focusEnd: focus, focusBroken: query.CohortIncomplete, focusOther: query.CohortNone} {
			if b&bit != 0 {
				out[part] = true
			}
		}
		return out, true
	}
	switch {
	case b&focusEnd != 0:
		return map[string]bool{focus: true}, true
	case b&focusBroken != 0:
		return map[string]bool{query.CohortIncomplete: true}, true
	}
	return map[string]bool{query.CohortNone: true}, true
}

// focusReach is, per fact, the focusBits of every fact it reaches, from one pass over the facts' components
// (sccsOf, bottom-up): a focused cohort's key is whether a start's reach holds an end of the focus name, else a
// break. Per start, sig's walk costs its whole reach, which is quadratic in the starts (testedBy walks from every
// test of the repository). The bits equal what sigOf decides where every end and break a fact records stands at a
// node the fact itself reaches (its node, or an end of an edge it recorded); where one does not, or the ends kept
// (keepEnds) could drop the focus, focusReach is nil and the starts are keyed by sig.
func (fg *factGraph) focusReach(d *Desc, focus string) []focusBits {
	if len(d.KeepEnds) > 0 && !slices.Contains(d.KeepEnds, focus) {
		return nil
	}
	runBrk := make(map[uint32]bool, len(fg.runBrk))
	for _, at := range fg.runBrk {
		runBrk[at] = true
	}
	_, every := query.CohortEvery(d.Trajectories)
	local := make([]focusBits, len(fg.node))
	touch := map[uint32]bool{}
	for f := range fg.node {
		clear(touch)
		touch[fg.node[f]] = true
		for _, e := range fg.edges[f] {
			touch[e[0]], touch[e[1]] = true, true
		}
		for n := range touch {
			if runBrk[n] {
				local[f] |= focusBroken
			}
		}
		if every && fg.endsElsewhere(uint32(f), focus) {
			local[f] |= focusOther
		}
		for _, en := range fg.ends[f] {
			if en.name != focus {
				if every && !touch[en.node] {
					return nil
				}
				continue
			}
			if !touch[en.node] {
				return nil
			}
			local[f] |= focusEnd
		}
		for _, at := range fg.brk[f] {
			if !touch[at] {
				return nil
			}
			local[f] |= focusBroken
		}
		for _, at := range fg.nodeBrk[fg.node[f]] {
			if !touch[at] {
				return nil
			}
			local[f] |= focusBroken
		}
		if fg.pend[uint32(f)] {
			local[f] |= focusPending
		}
	}
	cs := sccsOf(len(fg.node), func(v uint32, visit func(w uint32)) {
		for _, w := range fg.out[v] {
			visit(w)
		}
	})
	comp := make([]focusBits, len(cs.members))
	for c, members := range cs.members { // bottom-up: every component a component reaches is done before it
		var b focusBits
		for _, f := range members {
			b |= local[f]
		}
		for _, s := range cs.succs[c] {
			b |= comp[s]
		}
		comp[c] = b
	}
	out := make([]focusBits, len(fg.node))
	for f := range out {
		out[f] = comp[cs.comp[f]]
	}
	return out
}

// endsElsewhere reports whether fact f's expansion ends at a node that does not carry end focus: a node it names other
// ends of, or one it names no end of and goes on from by no edge.
func (fg *factGraph) endsElsewhere(f uint32, focus string) bool {
	at := map[uint32]bool{} // the nodes ends are named of: whether focus is among them
	for _, en := range fg.ends[f] {
		at[en.node] = at[en.node] || en.name == focus
	}
	expanded := map[uint32]bool{} // the nodes of the facts it reaches: each says of itself whether it ends
	for _, g := range fg.out[f] {
		expanded[fg.node[g]] = true
	}
	left := map[uint32]bool{} // the nodes an edge it recorded leaves: a hop may pass a node that is no fact of its own
	for _, e := range fg.edges[f] {
		left[e[0]] = true
	}
	last := []uint32{fg.node[f]}
	for _, e := range fg.edges[f] {
		if !expanded[e[1]] {
			last = append(last, e[1])
		}
	}
	for _, focused := range at {
		if !focused {
			return true
		}
	}
	return slices.ContainsFunc(last, func(n uint32) bool {
		_, named := at[n]
		return !named && !left[n] && !fg.closed[n]
	})
}

// sig is the cohort signature of the facts reachable from fact start (stamp marks them in seen): the end names, kept
// as d keeps them (keepEnds), of each node its edges reach, CohortNone for a node with none that it leaves by no
// edge, CohortIncomplete for a node where a break of its stands — what cohortGroups reads off the answer of that
// start's walk alone. ok is false when a fact reachable is pending (its indirect edges are its entry's sites') and
// the run had other starts: the walk is then not the start's alone.
func (fg *factGraph) sig(d *Desc, start, stamp uint32, seen []uint32) (map[string]bool, bool) {
	sc := fg.sigScratch()
	sc.facts = append(sc.facts[:0], start)
	facts := sc.facts
	defer func() { sc.facts = facts[:0] }()
	seen[start] = stamp
	for k := 0; k < len(facts); k++ {
		f := facts[k]
		if fg.pend[f] && len(fg.starts) > 1 {
			return nil, false
		}
		for _, g := range fg.out[f] {
			if seen[g] != stamp {
				seen[g] = stamp
				facts = append(facts, g)
			}
		}
	}
	return fg.sigOf(d, start, facts), true
}

// sigOf is the cohort signature of the facts reached from fact start (facts): cohortGroups' signature of the answer
// they make.
func (fg *factGraph) sigOf(d *Desc, start uint32, facts []uint32) map[string]bool {
	sc := fg.sigScratch()
	reached, left, names, broken := sc.reached, sc.left, sc.names, sc.broken
	clear(reached)
	clear(left)
	clear(names)
	clear(broken)
	reached[fg.node[start]] = true
	for at := range sc.runBrk {
		broken[at] = true
	}
	for _, f := range facts {
		reached[fg.node[f]] = true
		for _, at := range fg.nodeBrk[fg.node[f]] {
			broken[at] = true
		}
		for _, e := range fg.edges[f] {
			reached[e[0]], reached[e[1]], left[e[0]] = true, true, true
		}
		for _, en := range fg.ends[f] {
			names[en.node] = appendOnce(names[en.node], en.name)
		}
		for _, at := range fg.brk[f] {
			broken[at] = true
		}
	}
	if len(d.KeepEnds) > 0 {
		for n, ns := range names {
			if !slices.ContainsFunc(ns, func(e string) bool { return slices.Contains(d.KeepEnds, e) }) {
				delete(names, n)
			}
		}
	}
	sig := map[string]bool{}
	_, every := query.CohortEvery(d.Trajectories)
	for n := range reached {
		for _, p := range everyPart(names[n], d.Trajectories) {
			sig[p] = true
		}
		if len(names[n]) == 0 && !left[n] && (!every || !fg.closed[n]) {
			sig[query.CohortNone] = true
		}
		if broken[n] {
			sig[query.CohortIncomplete] = true
		}
	}
	return sig
}

// sigScratch is fg's signature working sets, made on first use.
func (fg *factGraph) sigScratch() *sigScratch {
	if fg.scratch == nil {
		sc := &sigScratch{reached: map[uint32]bool{}, left: map[uint32]bool{}, broken: map[uint32]bool{},
			runBrk: make(map[uint32]bool, len(fg.runBrk)), names: map[uint32][]string{}}
		for _, at := range fg.runBrk {
			sc.runBrk[at] = true
		}
		fg.scratch = sc
	}
	return fg.scratch
}

// everyPart is what a node carrying the end names adds to a signature keyed by by: a cohort-every key's own end alone
// where it is among them (the node is such an end, whatever else it is), else the names.
func everyPart(names []string, by string) []string {
	if end, ok := query.CohortEvery(by); ok && slices.Contains(names, end) {
		return []string{end}
	}
	return names
}

// cohortKey is a start's group key from its signature for the key by: its sorted parts joined by "+"; with a focus, the
// focus when it holds it, else CohortIncomplete when it holds that, else CohortNone; for a cohort-every key, the end when
// it holds nothing else.
func cohortKey(sig map[string]bool, by string) string {
	focus, _ := query.CohortKey(by)
	if focus == "" {
		return strings.Join(slices.Sorted(maps.Keys(sig)), "+")
	}
	if _, every := query.CohortEvery(by); every && (len(sig) != 1 || !sig[focus]) {
		if sig[query.CohortIncomplete] {
			return query.CohortIncomplete
		}
		return query.CohortNone
	}
	switch {
	case sig[focus]:
		return focus
	case sig[query.CohortIncomplete]:
		return query.CohortIncomplete
	}
	return query.CohortNone
}
