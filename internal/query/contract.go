package query

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// AskContract is a function's flow reduced to the blocks a question keeps: those holding the operations it names and
// those it names themselves (Contract).
const AskContract Ask = "contract"

// Crossed is one decision a contracted flow edge passes: the branching block, the side it leaves by (its successor
// edge's kind: CTrue, CFalse, CSelectArm, CDefault) and that successor's position. A condition id with its polarity.
type Crossed struct {
	Block string `json:"block"`
	Side  string `json:"side"`
	Slot  uint32 `json:"slot"`
}

// CrossedText writes decisions as an edge's Crossed: each "block side slot", joined by ";".
func CrossedText(xs []Crossed) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = x.Block + " " + x.Side + " " + strconv.FormatUint(uint64(x.Slot), 10)
	}
	return strings.Join(parts, ";")
}

// ParseCrossed reads an edge's Crossed (CrossedText); text it did not write is an error.
func ParseCrossed(s string) ([]Crossed, error) {
	if s == "" {
		return nil, nil
	}
	var out []Crossed
	for _, p := range strings.Split(s, ";") {
		f := strings.Fields(p)
		if len(f) != 3 {
			return nil, fmt.Errorf("crossed %q: no block, side and slot", p)
		}
		n, err := strconv.ParseUint(f[2], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("crossed %q: slot: %w", p, err)
		}
		out = append(out, Crossed{Block: f[0], Side: f[1], Slot: uint32(n)})
	}
	return out, nil
}

// The edge families and the kinds of their rows a flow answer holds (gql's flow question: memgraph's control, in-block,
// pred, pred-operand and try families).
const (
	flowControl     = "control"
	flowInBlock     = "in-block"
	flowPred        = "pred"
	flowPredOperand = "pred-operand"
	flowTry         = "try"
	// FlowContracted is the family of a contracted answer's own edges: one path of the flow between two kept blocks
	// (or a kept block and an end of the function) through blocks the question does not keep.
	FlowContracted = "contracted"
)

// sideKinds are the successor kinds that leave a decision by one of its sides.
var sideKinds = []string{"CTrue", "CFalse", "CSelectArm", "CDefault"}

// successorKinds are the stored successor kinds (Body.Succs).
var successorKinds = []string{"CNext", "CTrue", "CFalse", "CDefault", "CBack", "CBreak", "CContinue", "CGoto", "CFallthrough", "CSelectArm"}

// Contract reduces flow, a function's flow answer (its blocks the result; its control, in-block, pred, pred-operand and
// try edges), to the blocks that hold an operation of keep's result or are of keep's result themselves (a block a
// question keeps whatever it holds: one that leaves the function, one that branches), the flow's entry block and the
// function's ends, contracting the blocks between: each answer edge of family FlowContracted is one way from a kept block to the next
// kept block or end that passes no other kept block, carrying the decisions it passes in path order (Edge.Crossed),
// its EdgeKind how it ends: CReturn, CPanic, CExit or CRecover where its last step is one, CBack where it goes back
// to a loop's header or round a loop to a kept block of it, CNext where it reaches the next kept block otherwise (the sides it took are its decisions). A deferred call (the target of a cleanup or recover row) is kept where it
// runs: at each exit whose cleanup rows name it, not at its registration.
//
// The successors a contraction steps are the stored successors, a return's way to the exit join (CReturn), a raise's
// to its catcher or out of the function (CPanic, to the function), a cut at a call that does not return (CExit, to the
// call), a recovery's way to the block control resumes in (try's resumes row) and a protected block's may-raise way to
// its catcher (RaiseEdges; a candidate). A cycle of blocks none of which is
// kept is a stutter: the way round it repeats no kept operation, so the contraction passes it once (a way from a loop's
// header back to that header is not stepped). A kept block inside a loop whose header is not kept goes round: its way
// back to the header goes on from there, to the kept blocks the loop runs again (CBack, the loop's condition among its
// decisions) and out of the loop by its exit (the kind of the way's end). Two ways to one end whose decisions differ only by the two sides of
// one decision are one way, without that decision (both sides lead there). The answer keeps the kept blocks' ops
// (in-block), their cleanup rows, and the passed decisions' conditions (pred, pred-operand) with their nodes; it is
// complete as the flow is, with the flow's breaks and frontier.
//
// The ways from a kept block are the routes to the next kept blocks, so their number is the routes': through n tests
// in a row whose sides no merge joins, 2^n. With every branching block kept a way crosses one decision at most and
// the answer has a way per side of each branching block and per kept block: it grows with the blocks.
func Contract(flow, keep *Section) (*Section, error) {
	flow, err := Materialized(flow)
	if err != nil {
		return nil, err
	}
	if keep, err = Materialized(keep); err != nil {
		return nil, err
	}
	if flow.Query.Generation != keep.Query.Generation {
		return nil, fmt.Errorf("%w: contract of answers of generations %s and %s", ErrStale, flow.Query.Generation, keep.Query.Generation)
	}
	fh, err := AnswerHash(flow)
	if err != nil {
		return nil, err
	}
	kh, err := AnswerHash(keep)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(string(AskContract) + "\x00" + fh + "\x00" + kh))
	out := &Section{Query: Query{Ask: AskContract, Name: string(AskContract), Hash: hex.EncodeToString(sum[:]), Starts: []string{},
		Generation: flow.Query.Generation, Of: []string{fh, kh}}, Nodes: []Node{}, Edges: []Edge{}, Result: []string{},
		Breaks: slices.Clone(flow.Breaks), Frontier: slices.Clone(flow.Frontier), Complete: flow.Complete && keep.Complete,
		TestCodeLeftOut: flow.TestCodeLeftOut}
	if !keep.Complete {
		out.Breaks = append(out.Breaks, keep.Breaks...)
		out.Frontier = append(out.Frontier, keep.Frontier...)
	}
	c := newContraction(flow, keep)
	if c.entry == "" {
		return nil, Refuse(InvalidArguments, fmt.Errorf("contract takes a function's flow answer: it holds no entry block"))
	}
	c.run()
	c.emit(out)
	return out, nil
}

// FlowMayRaise is the kind of a flow edge no row stores: from a block a protected region covers to the region's
// catcher (its try row), where an operation of the block may raise (MayRaise). The raise goes there; that it happens
// is not known, so the edge is a candidate.
const FlowMayRaise = "MayRaise"

// MayRaise reports whether op node n may raise: a call (its callee may), an await, or an operation the generation
// states implicit panics of (mayPanic).
func MayRaise(n *Node) bool {
	switch nodeAttr(n, "op") {
	case "Call", "OpaqueCall", "Await":
		return true
	}
	return nodeAttr(n, "mayPanic") != ""
}

// RaiseEdges are flow's may-raise edges (FlowMayRaise): one from each block holding an op that may raise to the
// catcher its try row names, Evidence candidate.
func RaiseEdges(flow *Section) []Edge {
	byID := make(map[string]*Node, len(flow.Nodes))
	for i := range flow.Nodes {
		byID[flow.Nodes[i].ID] = &flow.Nodes[i]
	}
	raises := map[string]bool{}
	for _, e := range flow.Edges {
		if e.Family == flowInBlock {
			if n, ok := byID[e.To]; ok && MayRaise(n) {
				raises[e.From] = true
			}
		}
	}
	var out []Edge
	for _, e := range flow.Edges {
		if e.Family == flowTry && (e.Form == "handler" || e.Form == "finally") && raises[e.From] {
			out = append(out, Edge{From: e.From, To: e.To, Kind: "may raise", Family: flowTry, EdgeKind: FlowMayRaise, Made: true,
				Evidence: Candidate})
		}
	}
	return out
}

// flowStep is one step of a contraction: to a block, or to an end of the function.
type flowStep struct {
	to    string
	kind  string
	cross *Crossed
	cand  bool
	edge  Edge // the flow's own edge (its id ends, its kind)
}

// way is one contracted path from where it starts to an end it reaches: its decisions are a list of the contraction's
// shared decision cells (path), so ways through one block share the suffix they take from there (no copy per way).
type way struct {
	to   string
	kind string
	path int32 // the first decision's cell; noPath for none
	cand bool
}

// noPath is the empty decision list.
const noPath int32 = -1

// cell is one decision of a shared decision list: the decision and the cell of the rest.
type cell struct {
	x    Crossed
	rest int32
}

// wayKey is a way without its evidence: two ways of one key are one way, a candidate if either is.
type wayKey struct {
	to, kind string
	path     int32
}

type contraction struct {
	flow    *Section
	byID    map[string]*Node
	blocks  []string // the flow's blocks, in result order
	isBlock map[string]bool
	entry   string
	steps   map[string][]flowStep // block → its successor steps
	kept    map[string]bool       // the kept blocks and ends
	memo    map[string][]way
	back    map[[2]string]bool         // retreating edges (from, to) found from the entry
	ways    map[string][]way           // kept block → its contracted ways out
	loops   map[string]map[string]bool // loop header → the blocks of its loop (loopOf)
	preds   map[string][]string        // block → the blocks stepping to it (loopOf; made on first use)
	// cells are the decision lists' cells, each (decision, rest) once (interned), so equal lists are equal cells
	cells  []cell
	cellOf map[cell]int32
}

func newContraction(flow, keep *Section) *contraction {
	c := &contraction{flow: flow, byID: map[string]*Node{}, isBlock: map[string]bool{}, steps: map[string][]flowStep{},
		kept: map[string]bool{}, memo: map[string][]way{}, back: map[[2]string]bool{}, ways: map[string][]way{}, cellOf: map[cell]int32{},
		loops: map[string]map[string]bool{}}
	for i := range flow.Nodes {
		c.byID[flow.Nodes[i].ID] = &flow.Nodes[i]
	}
	for _, id := range flow.Result {
		if n, ok := c.byID[id]; ok && n.Kind == NodeBlock {
			c.blocks = append(c.blocks, id)
			c.isBlock[id] = true
			if nodeAttr(n, "blockIx") == "0" {
				c.entry = id
			}
		}
	}
	kept := map[string]bool{}
	for _, id := range keep.Result {
		kept[id] = true
		if c.isBlock[id] {
			c.kept[id] = true // a block the question keeps itself, whatever it holds
		}
	}
	deferred := map[string]bool{}
	for _, e := range flow.Edges {
		if e.Family == flowControl && (e.EdgeKind == "CCleanup" || e.EdgeKind == "CRecover") {
			deferred[e.To] = true
		}
	}
	for _, e := range append(slices.Clone(flow.Edges), RaiseEdges(flow)...) {
		cand := e.Evidence == Candidate
		switch {
		case e.Family == flowInBlock && c.isBlock[e.From] && kept[e.To] && !deferred[e.To]:
			c.kept[e.From] = true
		case e.Family == flowControl && e.EdgeKind == "CCleanup" && kept[e.To]:
			c.kept[e.From] = true // the deferred call runs at this exit
		case e.Family == flowControl && slices.Contains(successorKinds, e.EdgeKind):
			st := flowStep{to: e.To, kind: e.EdgeKind, cand: cand, edge: e}
			if slices.Contains(sideKinds, e.EdgeKind) {
				st.cross = &Crossed{Block: e.From, Side: e.EdgeKind, Slot: e.Slot}
			}
			c.steps[e.From] = append(c.steps[e.From], st)
		case e.Family == flowControl && (e.EdgeKind == "CReturn" || e.EdgeKind == "CPanic" || e.EdgeKind == "CExit"):
			c.steps[e.From] = append(c.steps[e.From], flowStep{to: e.To, kind: e.EdgeKind, cand: cand, edge: e})
			if !c.isBlock[e.To] || e.EdgeKind == "CReturn" {
				c.kept[e.To] = true // an end of the function: the exit join, a raise leaving it, a call that never returns
			}
		case e.Family == flowTry && e.Form == "resumes":
			c.steps[e.From] = append(c.steps[e.From], flowStep{to: e.To, kind: "CRecover", cand: cand, edge: e})
		case e.EdgeKind == FlowMayRaise:
			c.steps[e.From] = append(c.steps[e.From], flowStep{to: e.To, kind: FlowMayRaise, cand: cand, edge: e})
		}
	}
	if c.entry != "" {
		c.kept[c.entry] = true
	}
	for b, ss := range c.steps {
		slices.SortStableFunc(ss, func(x, y flowStep) int {
			return cmp.Or(cmp.Compare(stepRank(x.kind), stepRank(y.kind)), cmp.Compare(x.edge.Slot, y.edge.Slot), strings.Compare(x.to, y.to))
		})
		c.steps[b] = ss
	}
	return c
}

// stepRank orders a block's steps: its successors, then a return, a raise, a cut, a recovery.
func stepRank(kind string) int {
	switch kind {
	case "CReturn":
		return 1
	case "CPanic":
		return 2
	case "CExit":
		return 3
	case "CRecover":
		return 4
	case FlowMayRaise:
		return 5
	}
	return 0
}

// run finds the retreating edges from the entry, then each kept block's ways.
func (c *contraction) run() {
	state := map[string]uint8{} // 1 on the stack, 2 done
	var dfs func(b string)
	dfs = func(b string) {
		state[b] = 1
		for _, st := range c.steps[b] {
			switch state[st.to] {
			case 1:
				c.back[[2]string{b, st.to}] = true
			case 0:
				if c.isBlock[st.to] {
					dfs(st.to)
				}
			}
		}
		state[b] = 2
	}
	dfs(c.entry)
	for _, b := range c.blocks {
		if c.kept[b] {
			c.ways[b] = c.round(c.out(b), nil)
		}
	}
}

// wayBack is the kind of a way that stops at a retreating edge into a loop header not kept (its to): the way goes on
// from the header (round), which a way of the header itself does not (through: a stutter).
const wayBack = "back"

// out are the ways from block b's end: each step, then on through blocks not kept to a kept block, an end, or a
// loop header not kept that a retreating edge goes back to (wayBack).
func (c *contraction) out(b string) []way {
	var ws []way
	for _, st := range c.steps[b] {
		if c.back[[2]string{b, st.to}] && !c.kept[st.to] {
			ws = append(ws, way{to: st.to, kind: wayBack, path: c.cons(st.cross, noPath), cand: st.cand})
			continue
		}
		if c.kept[st.to] || !c.isBlock[st.to] {
			ws = append(ws, way{to: st.to, kind: wayKind(st.kind), path: c.cons(st.cross, noPath), cand: st.cand})
			continue
		}
		for _, w := range c.through(st.to) {
			ws = append(ws, way{to: w.to, kind: w.kind, path: c.cons(st.cross, w.path), cand: st.cand || w.cand})
		}
	}
	return c.merged(ws)
}

// cons is the list of decision x (none: rest itself) before rest.
func (c *contraction) cons(x *Crossed, rest int32) int32 {
	if x == nil {
		return rest
	}
	k := cell{*x, rest}
	if id, ok := c.cellOf[k]; ok {
		return id
	}
	id := int32(len(c.cells))
	c.cells = append(c.cells, k)
	c.cellOf[k] = id
	return id
}

// crossed is the decision list path.
func (c *contraction) crossed(path int32) []Crossed {
	var out []Crossed
	for ; path != noPath; path = c.cells[path].rest {
		out = append(out, c.cells[path].x)
	}
	return out
}

// wayKind is how a way whose last step is of kind k ends.
func wayKind(k string) string {
	if stepRank(k) > 0 || k == "CBack" {
		return k
	}
	return "CNext"
}

// through are the ways from block b, which is not kept, to the kept blocks and ends it reaches.
func (c *contraction) through(b string) []way {
	if ws, ok := c.memo[b]; ok {
		return ws
	}
	c.memo[b] = nil // a retreating edge is no step (out stops at it: wayBack), so b is not re-entered
	ws := slices.DeleteFunc(c.out(b), func(w way) bool { return w.kind == wayBack && w.to == b })
	c.memo[b] = ws // a way back to b itself is a stutter: from b round b's loop, it passed no kept block
	return ws
}

// round goes on from each way of ws that stops back at a loop header (wayBack): from the header, through the loop's
// blocks not kept, to the kept blocks the loop runs again — CBack, the decisions to the header then the header's own
// ahead of it — and out of the loop to the blocks and ends past it, of the kind its end is. headers are the loops
// already being gone round (innermost first): a way back to one of them went round it again without passing a kept
// block, a stutter.
func (c *contraction) round(ws []way, headers []string) []way {
	var out []way
	for _, w := range ws {
		if w.kind != wayBack {
			out = append(out, w)
			continue
		}
		if slices.Contains(headers, w.to) {
			continue
		}
		loop := c.loopOf(w.to)
		for _, x := range c.round(c.through(w.to), append(slices.Clone(headers), w.to)) {
			kind := x.kind
			if loop[x.to] {
				kind = "CBack"
			}
			out = append(out, way{to: x.to, kind: kind, path: c.join(w.path, x.path), cand: w.cand || x.cand})
		}
	}
	return c.merged(out)
}

// loopOf are the blocks of the loop headed by block h: h and the blocks that reach a retreating edge into h without
// passing h (the natural loop of its back edges).
func (c *contraction) loopOf(h string) map[string]bool {
	if l, ok := c.loops[h]; ok {
		return l
	}
	if c.preds == nil {
		c.preds = map[string][]string{}
		for b, ss := range c.steps {
			for _, st := range ss {
				if c.isBlock[st.to] {
					c.preds[st.to] = append(c.preds[st.to], b)
				}
			}
		}
	}
	l := map[string]bool{h: true}
	var stack []string
	for e := range c.back {
		if e[1] == h && !l[e[0]] {
			l[e[0]] = true
			stack = append(stack, e[0])
		}
	}
	for len(stack) > 0 {
		b := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, p := range c.preds[b] {
			if !l[p] {
				l[p] = true
				stack = append(stack, p)
			}
		}
	}
	c.loops[h] = l
	return l
}

// join is decision list p followed by decision list q.
func (c *contraction) join(p, q int32) int32 {
	xs := c.crossed(p)
	for i := len(xs) - 1; i >= 0; i-- {
		q = c.cons(&xs[i], q)
	}
	return q
}

// merged are ways with each repeated way once and, repeatedly, two ways to one end whose decisions differ only by the
// two sides (true and false) of their first decision made one way without it: both sides lead there. Ways are merged
// at every block they pass, from the ends back, so two ways differing by a later decision were made one at the block
// of that decision; a merge here can make its first decisions' merge possible again, so it repeats until none is.
// Each round is a pass over the ways by key: the cost is in proportion to the ways, not to their lengths.
func (c *contraction) merged(ws []way) []way {
	for {
		byKey := make(map[wayKey]int, len(ws))
		var out []way
		for _, w := range ws {
			k := wayKey{w.to, w.kind, w.path}
			if i, ok := byKey[k]; ok {
				out[i].cand = out[i].cand || w.cand
				continue
			}
			byKey[k] = len(out)
			out = append(out, w)
		}
		ws = out
		type side struct {
			wayKey
			block string
		}
		sides := map[side][2]int{} // a decision's rest → the ways taking its true and its false side (index+1)
		for i, w := range ws {
			if w.path == noPath {
				continue
			}
			x := c.cells[w.path]
			var at int
			switch x.x.Side {
			case "CTrue":
				at = 0
			case "CFalse":
				at = 1
			default:
				continue
			}
			k := side{wayKey{w.to, w.kind, x.rest}, x.x.Block}
			pair := sides[k]
			pair[at] = i + 1
			sides[k] = pair
		}
		var both [][2]int // the true and the false side's ways of each decision both sides of which lead to one rest
		for _, pair := range sides {
			if pair[0] > 0 && pair[1] > 0 {
				both = append(both, [2]int{pair[0] - 1, pair[1] - 1})
			}
		}
		slices.SortFunc(both, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
		drop := map[int]bool{}
		var made []way
		for _, p := range both {
			t, f := p[0], p[1]
			drop[t], drop[f] = true, true
			made = append(made, way{to: ws[t].to, kind: ws[t].kind, path: c.cells[ws[t].path].rest, cand: ws[t].cand || ws[f].cand})
		}
		if len(made) == 0 {
			return ws
		}
		next := make([]way, 0, len(ws))
		for i, w := range ws {
			if !drop[i] {
				next = append(next, w)
			}
		}
		next = append(next, made...)
		ws = next
	}
}

// emit writes the contraction into out: the kept blocks (the result, in the flow's order) and ends, their ops and
// cleanup rows, the contracted edges, and the conditions of the decisions they pass.
func (c *contraction) emit(out *Section) {
	nodes := map[string]bool{}
	add := func(id string) {
		if !nodes[id] {
			if n, ok := c.byID[id]; ok {
				nodes[id] = true
				out.Nodes = append(out.Nodes, *n)
			}
		}
	}
	crossedBlocks := map[string]bool{}
	for _, b := range c.blocks {
		if !c.kept[b] {
			continue
		}
		add(b)
		out.Result = append(out.Result, b)
		ws := c.ways[b]
		texts := make(map[int32]string, len(ws))
		for _, w := range ws {
			texts[w.path] = CrossedText(c.crossed(w.path))
		}
		slices.SortStableFunc(ws, func(x, y way) int {
			return cmp.Or(strings.Compare(x.to, y.to), strings.Compare(x.kind, y.kind), strings.Compare(texts[x.path], texts[y.path]))
		})
		for _, w := range ws {
			add(w.to)
			ev := Exact
			if w.cand {
				ev = Candidate
			}
			out.Edges = append(out.Edges, Edge{From: b, To: w.to, Kind: "contracted", Family: FlowContracted, EdgeKind: w.kind,
				Made: true, Evidence: ev, Crossed: texts[w.path]})
			for _, x := range c.crossed(w.path) {
				crossedBlocks[x.Block] = true
				add(x.Block) // a decision no predicate row states (a select's arms) still names its block
			}
		}
	}
	for _, e := range c.flow.Edges {
		keepEdge := (e.Family == flowInBlock || e.Family == flowTry || (e.Family == flowControl && e.EdgeKind == "CCleanup")) && c.kept[e.From] && c.isBlock[e.From]
		keepEdge = keepEdge || (e.Family == flowPred && crossedBlocks[e.From])
		if keepEdge {
			add(e.From)
			add(e.To)
			out.Edges = append(out.Edges, e)
		}
	}
	// the conditions' rows below their roots and the values they test
	taken := map[int]bool{}
	for changed := true; changed; {
		changed = false
		for i, e := range c.flow.Edges {
			if !taken[i] && (e.Family == flowPred || e.Family == flowPredOperand) && nodes[e.From] && c.byID[e.From].Kind == NodePred {
				taken[i] = true
				add(e.To)
				out.Edges = append(out.Edges, e)
				changed = true
			}
		}
	}
}
