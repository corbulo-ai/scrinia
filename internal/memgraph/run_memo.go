package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What a question works out once for all facts that ask it. A memory follow reaches a node with many facts: another
// entry the callable was entered by, another cell or read whose state it asks. On nats-server one origins question has
// 1.9 million facts on 69,000 nodes. What depends on the node alone, on the node and the read, or on a cell's variable
// is kept here for the life of the question.
type runMemo struct {
	// preds are the predicates of the question's rules, ends and breaks decided at a node, by the node: where its words
	// begin in bits. Two words per 64 predicates: decided, and held.
	preds map[uint32]uint32
	bits  []uint64
	// plain are the predicates kept so, by their number (predNumber): those the node alone decides
	plain []bool
	at    uint32 // where the words of the node being expanded begin
	vars  map[varsKey][]uint32
	lists int64              // the bytes of vars' lists
	past  map[[2]uint32]bool // (other-code node, read) → the step past it is taken (callerPast)
	below map[belowStep]bool // the calls whose writers below were stepped to (writtenBelow)
	// places are the expansions under an entry (run_again.go), steps and brk what they did; now is the one being recorded
	places    map[place]expansion
	steps     []follows
	brk       []uint32
	now       expansion
	recording bool
}

// varsKey is what callerVars is asked: a cell's owner, objects and variable.
type varsKey struct {
	owner uint32
	set   model.SetID
	v     cellbind.Var
}

type belowStep struct {
	n, read uint32
	lane    uint8
}

func newRunMemo(d *Desc) *runMemo {
	m := &runMemo{preds: map[uint32]uint32{}, vars: map[varsKey][]uint32{}, past: map[[2]uint32]bool{}, below: map[belowStep]bool{}}
	add := func(p *NodePred) { m.plain = append(m.plain, nodeDecides(p)) }
	for i := range d.Rules {
		add(&d.Rules[i].From)
	}
	for i := range d.Ends {
		add(&d.Ends[i].When)
	}
	for i := range d.Breaks {
		add(&d.Breaks[i].When)
	}
	return m
}

// nodeDecides reports whether p is decided by the node alone: by no sub-query (its answer may state breaks), no earlier
// answer and no name (a node it holds on is marked so, run.holds).
func nodeDecides(p *NodePred) bool {
	return p.Sub == nil && !p.hasSub() && p.In == nil && !p.ByName && !p.boundByName() && (p.Not == nil || nodeDecides(p.Not))
}

// begin makes n the node whose predicates holdsAt decides.
func (m *runMemo) begin(n uint32) {
	at, ok := m.preds[n]
	if !ok {
		at = uint32(len(m.bits))
		m.bits = append(m.bits, make([]uint64, 2*((len(m.plain)+63)/64))...)
		m.preds[n] = at
	}
	m.at = at
}

// holdsAt is holds of the question's predicate number i, p, at the node being expanded (begin). One not decided there is
// asked again: it records its break.
func (r *run) holdsAt(i int, p *NodePred, n uint32) bool {
	m := r.memo
	if !m.plain[i] {
		return r.holds(p, n)
	}
	w, bit := m.bits[m.at+uint32(i/64*2):], uint64(1)<<(i%64)
	if w[0]&bit != 0 {
		return w[1]&bit != 0
	}
	ok, u := r.gr.evalNode(p, n, r, r.candidateCode(), r.declShapes)
	if u != nil {
		return r.holds(p, n)
	}
	r.gr.prof.Count("predicates decided at a node", 1)
	w[0] |= bit
	if ok {
		w[1] |= bit
	}
	return ok
}

// callerVars is callerVars of cell c of f, made once.
func (r *run) callerVars(f *fnInfo, c cellKey) []uint32 {
	k := varsKey{c.owner, c.set, c.v}
	vs, ok := r.memo.vars[k]
	if !ok {
		vs = callerVars(f, r.objFn(c.owner), c.v, c.set)
		r.memo.vars[k] = vs
		r.memo.lists += int64(cap(vs)) * 4
		r.gr.prof.Count("variables of a caller's cell found", 1)
	}
	return vs
}

// bytes is what the memo holds.
func (m *runMemo) bytes() int64 {
	if m == nil {
		return 0
	}
	return m.placesBytes() + m.lists + capacity.MapBytes(len(m.preds), capacity.SlotOf[uint32, uint32]()) + int64(cap(m.bits))*8 +
		capacity.MapBytes(len(m.vars), capacity.SlotOf[varsKey, []uint32]()) + capacity.MapBytes(len(m.past), capacity.SlotOf[[2]uint32, bool]()) +
		capacity.MapBytes(len(m.below), capacity.SlotOf[belowStep, bool]())
}
