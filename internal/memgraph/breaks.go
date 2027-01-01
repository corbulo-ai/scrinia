package memgraph

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// reasonAt is node n's own stored reason: a value's across gap row, opaque record or open dispatch node's reason; an
// open-dispatch call's own openness when its dispatch node stores no reason; otherwise a parameter's (or any node's
// of a callable) caller set's. A call's dispatch is the call's own: the caller set of the function holding the call
// says nothing of which callee the call runs.
func (gr *Graph) reasonAt(n uint32) model.Reason {
	if gr.Kinds[n] == KindValue && gr.Why[n] != model.ReasonInvalid {
		return gr.Why[n]
	}
	if gr.Kinds[n] == KindValue && gr.Flags[n]&FlagOpenDispatch != 0 {
		return model.ReasonOpenDispatch // an open-dispatch call with no stored gap row: the flag is the reason
	}
	if gr.Kinds[n] == KindCallable && gr.onlyImporters(n) {
		return model.ReasonOutsideCode // all callers that the repository has are named (library_calls.go); of its code this says nothing
	}
	if c := gr.Owner[n]; c != model.NoIndex {
		return gr.callerReason(c)
	}
	return model.ReasonInvalid
}

// absentReason is why value n's facts are absent: its callable's stored derive or across status reason; Invalid when n is not absent.
func (gr *Graph) absentReason(n uint32) model.Reason {
	if gr.Kinds[n] != KindValue || gr.Flags[n]&FlagAbsent == 0 {
		return model.ReasonInvalid
	}
	f := gr.fns[gr.Owner[n]]
	if f.d.Head.Status != model.DeriveComplete {
		return f.d.Head.Reason
	}
	return f.x.Head.Reason
}

// farKeyOf is the node break rule br's far side is about, at break node n, its steps over the
// dispatch candidates code runs.
func (gr *Graph) farKeyOf(n uint32, br *BreakRule, code Code) (uint32, error) {
	switch br.FarKey.Mode {
	case FarSelf:
		return n, nil
	case FarOwner:
		if c := gr.Owner[n]; c != model.NoIndex {
			return c, nil
		}
		if gr.Kinds[n] == KindCallable {
			return n, nil
		}
		return 0, fmt.Errorf("memgraph: break %s at %s: the node has no callable for its far key", br.Kind, gr.NodeID(n))
	case FarDef:
		return gr.writeValue(n), nil // a node defined at no op is its own far key: what it stands for is not known
	case FarSteps:
		cur := []uint32{n}
		for i := range br.FarKey.Steps {
			cur = gr.stepAll(cur, &br.FarKey.Steps[i], code)
		}
		if len(cur) == 0 {
			return 0, fmt.Errorf("memgraph: break %s at %s: its far key steps reach no node", br.Kind, gr.NodeID(n))
		}
		return slices.Min(cur), nil
	case FarInvalid:
	}
	return 0, fmt.Errorf("memgraph: break %s: far key mode %d is not known", br.Kind, br.FarKey.Mode)
}

// stepAll is the nodes candidate step cs reaches from the nodes cur, each once, in reach order, over the dispatch
// candidates code runs (candidateRuns).
func (gr *Graph) stepAll(cur []uint32, cs *CandidateStep, code Code) []uint32 {
	var next []uint32
	seen := map[uint32]bool{}
	for _, x := range cur {
		gr.eachEdgeOf(cs.Adj, cs.Fam, &cs.Edge, x, func(a *Adj, k uint32) {
			if m := a.To[k]; candidateRuns(a, k, code) && a.HoldsEdge(&cs.Edge, k) && gr.Holds(&cs.To, m) && !seen[m] {
				seen[m] = true
				next = append(next, m)
			}
		})
	}
	return next
}

// edgeReason is the stored Reason of node n's first edge, in adjacency order, that break br's first step from n
// takes (BreakRule.FromEdge): its far key's first step, else its first candidate step.
func (gr *Graph) edgeReason(n uint32, br *BreakRule, code Code) model.Reason {
	var cs *CandidateStep
	switch {
	case br.FarKey.Mode == FarSteps:
		cs = &br.FarKey.Steps[0]
	case len(br.Candidates) > 0:
		cs = &br.Candidates[0]
	default:
		return model.ReasonInvalid
	}
	why, found := model.ReasonInvalid, false
	gr.eachEdgeOf(cs.Adj, cs.Fam, &cs.Edge, n, func(a *Adj, k uint32) {
		if !found && candidateRuns(a, k, code) && a.HoldsEdge(&cs.Edge, k) && gr.Holds(&cs.To, a.To[k]) {
			why, found = a.Reason[k], true
		}
	})
	if found && why == model.ReasonInvalid && gr.otherVersion(n) {
		return model.ReasonStubVersion // what the library calls back is known of the version read
	}
	return why
}

// otherVersion reports whether value n calls a function of a library that was read at another version than the program has, not of the
// language's own.
func (gr *Graph) otherVersion(n uint32) (other bool) {
	if gr.Kinds[n] != KindValue {
		return false
	}
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		other = other || gr.restsOnOtherVersion(e)
	})
	return other
}

// restsOnOtherVersion reports whether forward edge e is such a call's.
func (gr *Graph) restsOnOtherVersion(e uint32) bool {
	return callKinds[gr.Fwd.Kind[e]] && gr.Fwd.Kind[e] != model.EdgeKCallback &&
		gr.Fwd.Aux[e]&(model.AuxCreation|model.AuxVersionAssumed|model.AuxOwnLibrary) == model.AuxVersionAssumed
}

// candidates are the far side of break rule br at node n: its candidate steps applied in order from the far key,
// over the dispatch candidates code runs.
func (gr *Graph) candidates(n, far uint32, br *BreakRule, code Code) []ResEdge {
	if len(br.Candidates) == 0 {
		return nil
	}
	cur := []uint32{far}
	for i := range br.Candidates[:len(br.Candidates)-1] {
		cur = gr.stepAll(cur, &br.Candidates[i], code)
	}
	last := &br.Candidates[len(br.Candidates)-1]
	var out []ResEdge
	for _, m := range gr.stepAll(cur, last, code) {
		out = append(out, ResEdge{From: n, To: m, Via: last.Via, Candidate: true})
	}
	return out
}

// breakDetail is the detail of break rule br with candidates cands: the rule's own, and, where the candidates are
// fallback nodes (the rule's last candidate step is the fallback-of family), each node's selecting rule in words.
// Such a break carries the open marker, never the values it selects: they are asked from the node (the
// could-arrive question), so the detail says what the node stands for.
// A rule that states none takes what the language wrote of the value the break is at (opaqueStated).
func (gr *Graph) breakDetail(n uint32, br *BreakRule, cands []ResEdge) string {
	if said := gr.calledByLibrary[n]; said != "" && br.Kind == breakOpenCallers {
		return said
	}
	if br.Kind == breakOpenCallers && br.Detail == "" {
		c := n
		if gr.Kinds[n] != KindCallable {
			c = gr.Owner[n]
		}
		if c != model.NoIndex {
			if way := gr.handedOut(c); way != "" {
				return way
			}
			if way, ok := gr.libraryCalls(c); ok {
				return way
			}
		}
	}
	if br.Detail == printedDetail || gr.onlyPrints(n, cands) {
		return gr.printed[n].text()
	}
	for _, c := range cands {
		if said := gr.behindLibrary[c.To]; said != "" && gr.calls(n, c.To) {
			return said
		}
	}
	if br.Detail == "" && len(cands) == 0 {
		return gr.opaqueStated(n)
	}
	if len(br.Candidates) == 0 || br.Candidates[len(br.Candidates)-1].Fam != FamFallbackOf {
		return br.Detail
	}
	d := br.Detail
	for _, c := range cands {
		if d != "" {
			d += "; "
		}
		d += gr.fallbackRule(c.To) + " (" + gr.fallbackName(c.To) + ": the values are not listed, could-arrive asked from the node lists them)"
	}
	return d
}

// opaqueStated is the name the language gave the opaque value n when the value is no declaration's (SymUnknown): what
// to look for to know it ("-ldflags -X example.com/m.version", a Go variable the linker may set). Empty: none.
func (gr *Graph) opaqueStated(n uint32) string {
	f, i, ok := gr.opOf(n)
	if !ok || f.b.Ops.Kind[i] != model.OpOpaqueValue {
		return ""
	}
	r := uint32(f.b.Ops.A[i])
	if r >= uint32(len(f.b.Opaques.Sym)) {
		return ""
	}
	if s := f.b.Opaques.Sym[r]; s != model.NoSym && f.b.Syms.Kind[s] == model.SymUnknown {
		return f.b.Strings.At(f.b.Syms.Name[s])
	}
	return ""
}

// Result is a run's answer, in node numbers: the Section builder names it.
type Result struct {
	Desc   *Desc
	Starts []uint32
	Nodes  []uint32 // reached nodes, in first-reached order
	Edges  []ResEdge
	// Crossings are, for a question that matches sites (Desc.MatchSites), the call sites each Push and Pop edge of
	// Edges was taken through: the path constraint the traversal kept, so a reader of the answer can walk it path by
	// path with its sites matched (a Pop leaves a callee only through the site that entered it) and tell one calling
	// context of the start's callable from another (a Pop with no entered site: the call site of a caller)
	Crossings map[ResEdge]*Crossing
	Ends      map[uint32][]string     // end node → its "name: detail" texts
	EndAttrs  map[uint32][]query.Attr // end node → its ends' typed attributes ("<end>.<attribute>")
	Breaks    []ResBreak
	Frontier  []ResFrontier
	Expanded  int // facts expanded
	Scanned   int // edge rows scanned
	Entries   int // callee entries (summaries)
	// TestCode is set when the question reads test code (RunCode WithTestCode); otherwise TestCodeLeftOut counts
	// the hops from production into test code it left out
	TestCode        bool
	TestCodeLeftOut int
	// UndecidedLeftOut counts, for a find asked for its matches only (Desc.MatchesOnly), the nodes it left out where
	// its start predicate is undecided: they are no match and carry no break, and the answer is not complete
	UndecidedLeftOut int
	// ByName are the nodes a name predicate decided (held_names.go): each carries basis "name" in the Section.
	ByName map[uint32]bool
	// on is the earlier answer the question ran on (on.go); nil: the whole held graph
	on *onAnswer
	// work is the run's work (run.work): its edge rows scanned with its sub-queries'
	work int64
	// facts is the run's record of its facts, for a cohort (cohort_alone.go); nil: none
	facts *factGraph
	// sources is what each start reaches, where the question's kept lane was read (kept.go); nil: read off facts
	sources []*sourceEnds
	// untagged: the answer is not to say which starts reach its nodes (query.Written GroupsOnly)
	untagged bool
	// routes is the run's record of how each fact was first reached (route_log.go); nil: not asked for
	routes *routeLog
	// storedTaken, byIdentity and refused are how the question decided its dispatches with no callee query
	// (irun.QueryAnswered: run.stored, objects.go)
	storedTaken, byIdentity, refused int
}

// ResEdge is one followed edge: its nodes in the question's direction, the via of the rule that took it (for
// display), and the held graph's own edge it is: its family, for a call-layer or link row its edge kind, and
// Against when the question walked it against its stored direction (the stored edge is To → From). A break's
// candidate is no held edge taken: it names none of these.
type ResEdge struct {
	From, To  uint32
	Via       string
	Fam       graphaccess.Family
	Kind      model.EdgeKind
	Against   bool
	Candidate bool
	Made      bool // made by the question: an indirect call's resolution (indirect_edges.go), no stored row
	// Slot is the stored row's operand position, when HasSlot: a family whose slot is one (famDecl SlotInAnswer)
	Slot    uint32
	HasSlot bool
	// Part is the stored row's place among the value parts of a text (AcrossLibrary.Part), when HasPart; Template:
	// the row's operand is the text's format (a family whose rows carry one: famDecl PartInAnswer)
	Part     uint32
	HasPart  bool
	Template bool
	// Form names the stored row's Aux, where its family names it (famDecl AuxInAnswer)
	Form string
	// Creation: the stored row is a creation row (model.AuxCreation): the function value is made there, not called
	Creation bool
}

// stored is e with what stored edge k of adjacency a states beyond its ends: its operand position, where its
// family's slot is one; its place in a text, where its family's rows carry one; the name of its Aux, where its
// family names it; and whether it is a creation row.
func (e ResEdge) stored(a *Adj, k uint32) ResEdge {
	if familyDecl(e.Fam).SlotInAnswer {
		e.Slot, e.HasSlot = a.Slot[k], true
	}
	if familyDecl(e.Fam).PartInAnswer {
		e.Part, e.HasPart = a.Aux[k]&auxPartMask, a.Aux[k]&auxPlaced != 0
		e.Template = a.Aux[k]&auxTemplate != 0
	}
	if name := familyDecl(e.Fam).AuxInAnswer; name != nil {
		e.Form = name(a.Kind[k], a.Aux[k])
	}
	// only a family whose Aux holds call bits states a creation: a made memory-follow row (cell-call, cell-caller,
	// cell-segment) has kind EdgeKStatic and the carried cell's id in Aux, whose bit 3 would read as AuxCreation
	e.Creation = familyDecl(e.Fam).AuxBits["Creation"] == model.AuxCreation && callKinds[a.Kind[k]] &&
		callFlags(a.Kind[k], a.Aux[k])&model.AuxCreation != 0
	return e
}

// Crossing is how a Push or Pop edge of an answer crosses calls: Pop (a step from a callee to its caller: a result
// edge's other side, a parameter to the argument) or Push (from a caller into a callee), and the call sites (call
// value nodes) it was taken through, ascending.
type Crossing struct {
	Pop   bool
	Sites []uint32
}

// crossed records that answer edge e was taken through call site site, as a Pop or a Push.
func (res *Result) crossed(e ResEdge, pop bool, site uint32) {
	if res.Crossings == nil {
		res.Crossings = map[ResEdge]*Crossing{}
	}
	c := res.Crossings[e]
	if c == nil {
		c = &Crossing{Pop: pop}
		res.Crossings[e] = c
	}
	i, found := slices.BinarySearch(c.Sites, site)
	if !found {
		c.Sites = slices.Insert(c.Sites, i, site)
	}
}

// ResBreak is one break at a node.
type ResBreak struct {
	At         uint32
	Kind       string
	Reason     model.Reason
	Detail     string
	Paths      int
	Candidates []ResEdge
	Far        uint32 // the far key: the one node the far side is about
	NoneStored bool   // the generation stores nothing past Far
	// Said: the break is stated and decides nothing: a question whose sub-query meets it goes by what is known, and says on what that rests
	Said      bool
	LinesLost int // query.Break.LinesLost
	// Unruled are the writes that may have changed what Read reads since its function was called (none: the break is
	// of another kind); the answer's detail states them (unruledText)
	Unruled openWrites
	Read    uint32
}

// breakID tells a question's breaks apart (brkKey).
type breakID struct {
	at, far   uint32
	reason    model.Reason
	none      bool
	kind, sub string
}

// brkKey records break b at its node, once per (node, kind, sub, reason, far side): sub discriminates a call's break
// per key. Two rules of one kind at one node that state different reasons or far keys are two breaks; rules that
// agree on those are one break, holding every candidate either names.
func (r *run) brkKey(sub string, b ResBreak) {
	if r.tabulating() {
		f := &r.log.facts[r.log.src]
		if !b.Said {
			f.brk, f.why, f.kind = true, leastReason(f.why, b.Reason), f.kind.least(brkKind{kindOfBreak(b), b.Reason})
		}
		if b.Kind == "no_stored_hop" || b.Said {
			// a whole question's tabulation answers from its own breaks (wholeLog.broke); no question takes its defects
			if i := r.log.defect(b); r.subTabulation() && !slices.Contains(f.defects, i) {
				f.defects = append(f.defects, i)
			}
		}
		if r.wholeTabulation() {
			r.log.whole.broke(r.log.src, b)
		}
		if r.relationTabulation() {
			r.log.rel.add(r.log.src, relItem{brk: true, node: b.At, text: b.Kind, reason: b.Reason})
		}
		return
	}
	if r.fg != nil && !b.Said {
		r.fg.broke(b.At)
	}
	key := breakID{at: b.At, far: b.Far, reason: b.Reason, none: b.NoneStored, kind: b.Kind, sub: sub}
	if r.keeps != nil {
		i, ok := r.breaks[key]
		if !ok {
			i = len(r.res.Breaks)
		}
		r.keeps.broke(i, sub)
	}
	if m := r.memo; m != nil && m.recording {
		i, ok := r.breaks[key]
		if !ok {
			i = len(r.res.Breaks)
		}
		m.brk = append(m.brk, uint32(i))
	}
	if i, ok := r.breaks[key]; ok {
		have := &r.res.Breaks[i]
		have.Paths++
		for _, c := range b.Candidates {
			at := slices.IndexFunc(have.Candidates, func(h ResEdge) bool { return h.To == c.To && h.Via == c.Via })
			switch {
			case at < 0:
				have.Candidates = append(have.Candidates, c)
			case c.From < have.Candidates[at].From:
				have.Candidates[at] = c // met from several places: the first by number, whichever the follow came to first
			}
		}
		return
	}
	r.breaks[key] = len(r.res.Breaks)
	b.Paths = 1
	r.res.Breaks = append(r.res.Breaks, b)
	if r.routes != nil {
		r.routes.stop(len(r.res.Breaks)-1, b.At)
	}
}

func appendOnce(xs []string, x string) []string {
	for _, y := range xs {
		if y == x {
			return xs
		}
	}
	return append(xs, x)
}

// FarKeyMode is where a break's far key is, from the break node.
type FarKeyMode uint8

// Far key modes.
const (
	FarInvalid FarKeyMode = iota // zero value: a break rule states its far key
	FarSelf                      // the break node itself
	FarOwner                     // the break node's callable
	FarDef                       // the op a memory node is defined at (the call of an other-code node)
	FarSteps                     // the first node (in id order) the steps reach from the break node
)

// FarKey is a break rule's far key.
type FarKey struct {
	Mode  FarKeyMode
	Steps []CandidateStep
}

// breakReason is break rule br's reason at node n with far key far: its stored source's (the node's, its first
// step's edge, its entry's, its far key's, its absent facts'), else the rule's stated reason.
func (gr *Graph) breakReason(n, far uint32, br *BreakRule, code Code) model.Reason {
	src := model.ReasonInvalid
	switch {
	case br.FromNode:
		src = gr.reasonAt(n)
	case br.FromEdge:
		src = gr.edgeReason(n, br, code)
	case br.FromFar:
		src = gr.reasonAt(far)
	case br.FromAbsent:
		src = gr.absentReason(n)
	case br.FromAttr != nil:
		src = gr.attrReason(br.FromAttr, n)
	}
	if src != model.ReasonInvalid {
		return src
	}
	return br.Reason
}

// attrReason is the reason reason-valued attribute h holds at node n: why its set is open; ReasonInvalid where the set
// is closed or n holds no value.
func (gr *Graph) attrReason(h *heldAttr, n uint32) model.Reason {
	m, ok := gr.attrAt(h, n)
	if !ok {
		return model.ReasonInvalid
	}
	r := model.ReasonInvalid
	h.Each(gr, m, func(v uint32) {
		if r == model.ReasonInvalid && v != setClosed {
			r = model.Reason(v)
		}
	})
	return r
}

// sectionBreak is break b as a Section states it: its node and far key by id, its candidates with their handles.
func (gr *Graph) sectionBreak(b ResBreak) query.Break {
	at := gr.NodeID(b.At)
	far := query.FarCandidates
	if b.NoneStored {
		far = query.FarNoneStored
	}
	qb := query.Break{At: at, Kind: b.Kind, Reason: b.Reason.String(), Detail: b.Detail, Paths: b.Paths, Far: far,
		FarKey: gr.NodeID(b.Far), Candidates: []query.Edge{}, OtherModules: gr.otherModules(b), Followed: gr.allFollowed(b), RestOutside: gr.restOutside(b), Said: b.Said, LinesLost: b.LinesLost}
	for _, c := range b.Candidates {
		// a candidate is on the break's far side: the trajectory did not reach it, so it is no node of the
		// Section; it carries its handle instead. Of a step against the stored direction (a parameter back
		// to an argument) the far side is the end the edge starts at
		to := c.To
		if to == b.At {
			to = c.From
		}
		qb.Candidates = append(qb.Candidates, query.Edge{From: at, To: gr.NodeID(to), Kind: c.Via,
			Evidence: query.Candidate, Handle: gr.handle(to).String(), Outside: gr.outsideFunction(to)})
	}
	return qb
}

// outsideFunction reports whether node n is a function of code outside the graph, by its own name: no dispatch node, which stands for
// whatever its candidates are.
func (gr *Graph) outsideFunction(n uint32) bool {
	return gr.Kinds[n] == KindCallable && !gr.Fn(n) && n < uint32(len(gr.cl.Nodes.Kind)) && gr.cl.Nodes.Kind[n] == model.LinkUnitLibrary
}
