package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// A callable entered at several places, or for several cells, has a fact at each of its nodes for each entry, and each of
// them is expanded to the same steps: what a node and its read lead to does not depend on how the callable was entered.
// So the steps of the first are recorded and taken again, under its own entry, for each other one. Of the 1.9 million
// facts of one origins question on nats-server 1.2 million are under an entry, at 140,000 places.
//
// What does look at the entry is not taken again: a return, which leaves through the sites that entered; a call whose
// callees are told by what those sites pass (entryAsked). Such a fact is expanded each time. A question that records what
// each fact does, stops early or is narrowed expands every one too (mayRepeat).

// place is where facts that differ only in their entry are.
type place struct {
	node, read uint32
	lane       uint8
}

// follows is one step an expansion took (run.follow).
type follows struct {
	to, site, read uint32
	label          Label
	lane           uint8
}

// expansion is what an expansion at a place did, beside what the answer keeps once: its steps and the breaks it recorded
// (spans of runMemo.steps and brk), and the rows it scanned.
type expansion struct {
	steps, brk   uint32
	nSteps, nBrk uint32
	scanned      uint32
	each         bool // it looked at the entry: expanded for each
}

// mayRepeat reports whether the question's expansions are recorded and taken again.
func (r *run) mayRepeat() bool {
	d := r.d
	return d.MatchSites && d.Direction == query.Backward && !r.objects && !r.tabulating() && r.fg == nil && r.routes == nil && r.keeps == nil && r.kept == nil &&
		r.mask == nil && len(d.StopUnlessEnds) == 0 && !d.StopAtBreak && !d.StopPastStarts && len(d.Sinks) == 0 && len(d.Narrow.Vias) == 0 && r.fuse == nil
}

// again takes the steps recorded at fact f's place, where another entry's fact was expanded there; false where f is to be
// expanded: its expansion is then recorded until done.
func (r *run) again(f fact) (taken bool) {
	m := r.memo
	if f.entry == rootEntry || f.obj != noObj || !r.mayRepeat() {
		return false
	}
	p := place{f.node, f.read, f.lane}
	x, ok := m.places[p]
	if !ok {
		m.recording = true
		m.now = expansion{steps: uint32(len(m.steps)), brk: uint32(len(m.brk))}
		return false
	}
	if x.each {
		return false
	}
	r.res.Scanned += int(x.scanned)
	for _, i := range m.brk[x.brk : x.brk+x.nBrk] {
		r.res.Breaks[i].Paths++
	}
	for i := x.steps; i < x.steps+x.nSteps; i++ {
		s := m.steps[i]
		r.follow(f.entry, f.node, s.to, s.label, s.site, s.lane, s.read)
	}
	return true
}

// recorded ends the recording of fact f's expansion, begun with scanned rows scanned.
func (r *run) recorded(f fact, scanned int) {
	m := r.memo
	if !m.recording {
		return
	}
	m.recording = false
	x := m.now
	x.nSteps, x.nBrk, x.scanned = uint32(len(m.steps))-x.steps, uint32(len(m.brk))-x.brk, uint32(r.res.Scanned-scanned)
	if x.each {
		m.steps, m.brk = m.steps[:x.steps], m.brk[:x.brk]
		x = expansion{each: true}
	}
	if m.places == nil {
		m.places = map[place]expansion{}
	}
	m.places[place{f.node, f.read, f.lane}] = x
	r.gr.prof.Count("places expanded under an entry", 1)
}

// pause stops the recording while a step is taken: what it leads to belongs to other facts. It returns what to give
// resume.
func (m *runMemo) pause() bool {
	was := m.recording
	m.recording = false
	return was
}

func (m *runMemo) resume(was bool) { m.recording = was }

// entryAsked states that the expansion looks at its fact's entry.
func (r *run) entryAsked() {
	if m := r.memo; m != nil && m.recording {
		m.now.each = true
	}
}

// placesBytes is what the recorded expansions hold.
func (m *runMemo) placesBytes() int64 {
	return capacity.MapBytes(len(m.places), capacity.SlotOf[place, expansion]()) + capacity.AllocBytes(int64(cap(m.steps))*capacity.SizeOf[follows]()) + int64(cap(m.brk))*4
}
