package memgraph

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The network run's reading of a parts answer (queries/endpoint-parts.json) as a text template (network_expr.go): the
// text a value holds, constant text where the answer ends at a literal, a value where it ends at a part, a hole where
// it ends at a parameter of the value's callable.

func init() {
	endNames["part"] = "a value that is one part of a text, not composed further (spec 7 S-7): its own origins are a question of their own"
	endNames["client_call"] = "a client call that may send a request a handler serves (a network row)"
	endNames["sending_call"] = "the call that sends a wrapper caller's request (a network row's sending call)"
	endNames["hole"] = "a parameter of the callable the question starts in: what each call site passes fills it (an endpoint template's hole)"
}

// text is the shape of the text value node v holds, read from its parameter-bounded parts answer
// (queries/endpoint-parts.json) in v's callable: constant text where the answer ends at a literal, a value where it
// ends at a part, and a hole where it ends at a parameter of v's callable that a caller fills with text (what each
// call site passes, filled per call site by network_template.go). A value with no part the answer names is a value.
func (nr *networkRun) text(v uint32) (_ texpr, err error) {
	if e, ok := nr.read[v]; ok {
		return e, nil
	}
	res, err := nr.partsOf(v)
	if err != nil {
		return 0, fmt.Errorf("memgraph: the parts of %s: %w", nr.gr.NodeID(v), err)
	}
	tr := &textRead{nr: nr, res: res, out: map[uint32][]*ResEdge{}, broken: map[uint32]bool{}, read: map[string]texpr{}}
	for _, b := range res.Breaks {
		tr.broken[b.At] = true
	}
	for i := range res.Edges {
		e := &res.Edges[i]
		tr.out[e.From] = append(tr.out[e.From], e)
	}
	tr.looped = loopNodes(tr.out)
	// a reading is held while it reads, and while every reading it starts reads in turn (a parameter's parts read
	// through its callers, liveParam): charged as it starts and returned as it ends. Uncharged, a URL handed down a
	// chain of 400 functions held 400 readings at once, 1.56 MB beside the run's 5.94 MB charge (e2e storeValueChain).
	b := tr.bytes()
	nr.readingBytes += b
	if err := nr.reading.set(nr.readingBytes); err != nil {
		return 0, err
	}
	defer func() {
		nr.readingBytes -= b
		err = cmpErr(err, nr.reading.set(nr.readingBytes))
	}()
	e := tr.tokens(v, nil)
	if tr.err != nil {
		return 0, tr.err
	}
	if e == noWay {
		e = valueText
	}
	nr.read[v] = e
	return e, nil
}

// textRead is one reading of a parts answer: its edges by source, the nodes a break stands at, the nodes on a loop
// of its edges, and the shapes already read per node and stack.
//
// A text whose parts share parts (u = u + "/" + a in each branch of n conditions) has 2^n paths through its answer
// and is one template: each (node, stack) is read once, the ways a node is made joined there. A node on a loop of the
// answer's edges is a text built from itself: a value, wherever it is reached from.
type textRead struct {
	nr     *networkRun
	res    *Result
	out    map[uint32][]*ResEdge
	broken map[uint32]bool
	looped map[uint32]bool
	read   map[string]texpr
	err    error // the first failure of a question asked while reading
}

// bytes is what reading tr holds as it starts: its answer's edges by source, the nodes a break stands at and the nodes
// on a loop (its answer is the run's, charged where it is held: askParts).
func (tr *textRead) bytes() int64 {
	n := capacity.AllocBytes(capacity.SizeOf[textRead]()) + capacity.MapBytes(len(tr.out), capacity.SlotOf[uint32, []*ResEdge]()) +
		capacity.MapBytes(len(tr.broken), capacity.SlotOf[uint32, bool]()) + capacity.MapBytes(len(tr.looped), capacity.SlotOf[uint32, bool]()) +
		capacity.MapBytes(0, capacity.SlotOf[string, texpr]())
	for _, es := range tr.out {
		n += capacity.AllocBytes(8 * int64(cap(es)))
	}
	return n
}

// noWay stands for no way of making a text passing a node (a node no rule left and no end names).
const noWay = ^texpr(0)

// loopNodes are the nodes on a loop of the edges out (a strongly connected set of more than one node, or a node with
// an edge to itself).
func loopNodes(out map[uint32][]*ResEdge) map[uint32]bool {
	index, low := map[uint32]int{}, map[uint32]int{}
	onStack := map[uint32]bool{}
	var stack []uint32
	looped := map[uint32]bool{}
	next := 0
	var connect func(n uint32)
	connect = func(n uint32) {
		index[n], low[n] = next, next
		next++
		stack = append(stack, n)
		onStack[n] = true
		for _, e := range out[n] {
			m := e.To
			if m == n {
				looped[n] = true
			}
			if _, seen := index[m]; !seen {
				connect(m)
				low[n] = min(low[n], low[m])
			} else if onStack[m] {
				low[n] = min(low[n], index[m])
			}
		}
		if low[n] != index[n] {
			return
		}
		var comp []uint32
		for {
			m := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[m] = false
			comp = append(comp, m)
			if m == n {
				break
			}
		}
		if len(comp) > 1 {
			for _, m := range comp {
				looped[m] = true
			}
		}
	}
	nodes := make([]uint32, 0, len(out))
	for n := range out {
		nodes = append(nodes, n)
	}
	slices.Sort(nodes)
	for _, n := range nodes {
		if _, seen := index[n]; !seen {
			connect(n)
		}
	}
	return looped
}

// follow is the template of what text edge e leads to, from stack: the ways the edge is taken (ctxSteps) joined.
func (tr *textRead) follow(e *ResEdge, stack []uint32) texpr {
	var alts []texpr
	for _, st := range ctxSteps(tr.res, e, stack) {
		alts = append(alts, tr.tokens(e.To, st))
	}
	return tr.nr.ex.join(alts...)
}

// product is parts made in sequence; a part no way of making reaches is a value (its text is not known).
func (nr *networkRun) product(parts []texpr) texpr {
	for i, p := range parts {
		if p == noWay {
			parts[i] = valueText
		}
	}
	return nr.ex.cat(parts...)
}

// tokens is the shape of node n of the answer, from a path whose stack of entered sites is stack.
func (tr *textRead) tokens(n uint32, stack []uint32) texpr {
	if tr.looped[n] {
		return valueText // a text built from itself (a loop): not known
	}
	key := stackKey(n, stack)
	if e, ok := tr.read[key]; ok {
		return e
	}
	e := tr.made(n, stack)
	if e == noWay && len(stack) == 0 {
		e = tr.pointeeHole(n)
	}
	tr.read[key] = e
	return e
}

// pointeeMember is the member of a hole that is what its parameter points to (a C++ reference parameter's referent).
const pointeeMember = "*"

// pointeeHole is the shape of node n that no way of making reaches in its own callable (the answer stops at the
// callable's entry, never entering a caller): a load through a parameter of the start callable (a C++ reference
// parameter's use) is the hole of what the parameter points to, which each call site fills (pointeeText); any other
// node stays noWay.
func (tr *textRead) pointeeHole(n uint32) texpr {
	gr, nr := tr.nr.gr, tr.nr
	f, op, ok := gr.opOf(n)
	if !ok || f.b.Ops.Kind[op] != model.OpLoad {
		return noWay
	}
	at, isParam := valueParam(f.b, f.b.Ops.A[op])
	if !isParam {
		return noWay
	}
	return nr.ex.hole(gr.Owner[n], at, pointeeMember)
}

// pointeeText is the shape of what address value arg points to: the value a local is bound to, when arg is the one
// address taken of a local defined once and never assigned or captured (nothing else writes its storage before the
// call it is handed to); any other address is a value.
func (nr *networkRun) pointeeText(arg uint32) (texpr, error) {
	f, op, ok := nr.gr.opOf(arg)
	if !ok || f.b.Ops.Kind[op] != model.OpAddrLocal {
		return valueText, nil
	}
	o := &f.b.Ops
	l := o.A[op]
	value, defs := model.NoOperand, 0
	for j, k := range o.Kind {
		switch {
		case k == model.OpDefine && o.A[j] == l:
			value, defs = o.B[j], defs+1
		case (k == model.OpAssign || k == model.OpAddrLocal) && o.A[j] == l && uint32(j) != op:
			return valueText, nil // the storage written, or reachable, another way
		case k == model.OpClosure && slices.Contains(f.b.Operands[o.Extra[j].Off:o.Extra[j].Off+o.Extra[j].N], l):
			return valueText, nil // captured: a closure may write it
		}
	}
	if defs != 1 || uint32(value) >= uint32(len(o.Kind)) {
		return valueText, nil
	}
	return nr.text(f.value(uint32(value)))
}

// made is the shape of node n from stack.
func (tr *textRead) made(n uint32, stack []uint32) texpr {
	var left, right, base, ref, made *ResEdge
	var composed []*ResEdge
	var moved []*ResEdge
	for _, e := range tr.out[n] {
		switch e.Via {
		case "text part 1 of a concatenation":
			left = e
		case "text part 2 of a concatenation":
			right = e
		case "a part of the text the call composes":
			composed = append(composed, e)
		case "the base the reference is resolved against":
			base = e
		case "the reference resolved against the base":
			ref = e
		case "the constructor call that makes the object from a reference and a base":
			made = e
		default:
			moved = append(moved, e)
		}
	}
	nr := tr.nr
	switch {
	case left != nil && right != nil:
		return nr.product([]texpr{tr.follow(left, stack), tr.follow(right, stack)})
	case len(composed) > 0:
		return tr.composed(n, composed, stack)
	case made != nil:
		return tr.follow(made, stack)
	case base != nil && ref != nil:
		return nr.product([]texpr{tr.follow(base, stack), tr.follow(ref, stack)})
	}
	gr := nr.gr
	if len(moved) > 0 {
		var alts []texpr
		for _, e := range moved {
			alts = append(alts, tr.follow(e, stack))
		}
		return nr.ex.join(alts...)
	}
	if len(stack) == 0 && gr.isHole(tr.res, n) { // a parameter of the start's callable: what its callers pass
		_, op, _ := gr.opOf(n)
		live, err := nr.liveParam(gr.Owner[n], model.OpIx(op))
		if err != nil {
			tr.err = err
			return valueText
		}
		if !live {
			return valueText // no caller fills it with text: a value
		}
		return nr.ex.hole(gr.Owner[n], model.OpIx(op), "")
	}
	for _, end := range tr.res.Ends[n] {
		if strings.HasPrefix(end, "literal") {
			if f, l, ok := gr.litOf(n); ok {
				if t, ok := litText(&f.b.Lits, &f.b.Strings, l); ok {
					return nr.ex.lit(t)
				}
			}
		}
	}
	if len(tr.res.Ends[n]) > 0 { // an end that is no literal text (a part, an input, an allocation): a value
		return valueText
	}
	return noWay // a node no rule left and no end names: no way the text is made passes it
}

// composed is the shape the text call node c composes from the operands its edges name: a format's constant pieces
// around its placed arguments; slash-joined elements (a path element role) in their places; other placed operands
// in their places; a text whose operands' places are not all stated is a value.
func (tr *textRead) composed(c uint32, edges []*ResEdge, stack []uint32) texpr {
	nr := tr.nr
	var format *ResEdge
	placed := map[uint32]*ResEdge{}
	for _, e := range edges {
		switch {
		case e.Template:
			format = e
		case e.HasPart:
			placed[e.Part] = e
		}
	}
	if len(placed)+boolInt(format != nil) != len(edges) {
		return valueText
	}
	var parts []texpr
	if format != nil {
		f, l, ok := nr.gr.litOf(format.To)
		if !ok {
			return valueText
		}
		text, ok := litText(&f.b.Lits, &f.b.Strings, l)
		if !ok {
			return valueText
		}
		syntax := model.EffectFormat // the format operand's role states its syntax (derive across textPlaces)
		if nr.hasEffectRole(c, model.EffectFormatBraces) {
			syntax = model.EffectFormatBraces
		}
		pieces, ok := model.FormatPieces(syntax, text)
		if !ok || len(pieces)-1 != len(placed) {
			return valueText
		}
		for i, p := range pieces {
			parts = append(parts, nr.ex.lit(p))
			if i < len(pieces)-1 {
				parts = append(parts, tr.follow(placed[uint32(i)], stack))
			}
		}
		return nr.product(parts)
	}
	slashes := nr.hasEffectRole(c, model.EffectPathElement)
	for i := range uint32(len(placed)) {
		e, ok := placed[i]
		if !ok {
			return valueText
		}
		if slashes && i > 0 {
			parts = append(parts, nr.ex.lit("/"))
		}
		parts = append(parts, tr.follow(e, stack))
	}
	return nr.product(parts)
}

// hasEffectRole reports whether value node c (a call) has an effect-operand edge of role r.
func (nr *networkRun) hasEffectRole(c uint32, r model.EffectRole) bool {
	found := false
	nr.gr.Fwd.Edges(c, FamEffectOperand, func(k uint32) { found = found || nr.gr.Fwd.Aux[k] == uint32(r) })
	return found
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
