package memgraph

import "fmt"

// tabMode is what a run's tabulation (run.log) is: the one value every branch of the engine that a tabulation changes
// reads (tabulating, subTabulation, wholeTabulation), never the log's other fields.
type tabMode uint8

const (
	// tabSub: a sub-query's tabulation (subRun), its answers the sub-query's own (its breaks recorded per fact, its
	// ends naming what they create, only its stored callers followed).
	tabSub tabMode = iota + 1
	// tabWhole: a whole question's tabulation from many start sets (wholeTab), each set's answer its breaks.
	tabWhole
	// tabRelation: a whole question's tabulation from many starts (relationTab), each start's answer its rows: at every
	// branch it takes the question's own (demand) behaviour, and records per fact its ends with their texts and its
	// breaks with their node, kind and reason.
	tabRelation
)

// tabulating reports whether r records a tabulation's facts (any mode) instead of expanding a question's own run.
func (r *run) tabulating() bool { return r.log != nil }

// subTabulation reports whether r is a sub-query's tabulation (tabSub).
func (r *run) subTabulation() bool { return r.log != nil && r.log.mode == tabSub }

// wholeTabulation reports whether r is a whole question's tabulation (tabWhole).
func (r *run) wholeTabulation() bool { return r.log != nil && r.log.mode == tabWhole }

// relationTabulation reports whether r is a relation's tabulation (tabRelation).
func (r *run) relationTabulation() bool { return r.log != nil && r.log.mode == tabRelation }

// newSubLog is an empty tabulation log of question d in mode, its end names numbered.
func newSubLog(d *Desc, mode tabMode) (*subLog, error) {
	lg := &subLog{mode: mode, ids: map[factKey]uint32{}, bit: map[string]uint64{}, src: noFact}
	for i := range d.Ends {
		name := d.Ends[i].Name
		if _, ok := lg.bit[name]; ok {
			continue
		}
		if len(lg.names) == 64 {
			return nil, fmt.Errorf("memgraph: question %s names more than 64 ends", d.Name)
		}
		lg.bit[name] = uint64(len(lg.names))
		lg.names = append(lg.names, name)
	}
	return lg, nil
}

// descAsksSub reports whether d reads a sub-query anywhere.
func descAsksSub(d *Desc) bool {
	for i := range d.Rules {
		ru := &d.Rules[i]
		if ru.Edge.Narrow != nil || ru.From.Sub != nil || ru.To.Sub != nil {
			return true
		}
	}
	for i := range d.Ends {
		if d.Ends[i].When.Sub != nil {
			return true
		}
	}
	for i := range d.Breaks {
		if d.Breaks[i].When.Sub != nil {
			return true
		}
	}
	return d.OtherwiseWhen.Sub != nil || d.StartWhen.Sub != nil
}

// logFact records the edge from the fact being expanded (log.src) to fact k, queueing k when it is new (isNew).
func (r *run) logFact(k factKey) (id uint32, isNew bool) {
	lg := r.log
	id, ok := lg.ids[k]
	if !ok {
		id = uint32(len(lg.facts))
		lg.ids[k] = id
		lg.facts = append(lg.facts, subFact{})
		r.queue = append(r.queue, fact{entry: k.entry, node: k.node, lane: k.lane, id: id, read: k.read, obj: k.obj})
	}
	if lg.src == noFact {
		return id, !ok
	}
	f := &lg.facts[lg.src]
	if f.ans != nil {
		// an answered fact gained an edge: the answers already read would differ from this tabulation's (cannot
		// happen while summaries are kept per entry; checked, never absorbed)
		from := factKey{}
		for fk, x := range lg.ids {
			if x == lg.src {
				from = fk
				break
			}
		}
		r.fail(fmt.Errorf("memgraph: sub-query %s: fact (entry %v, node %d, lane %d) gained an edge to (entry %v, node %d, lane %d) after its answer was read",
			r.d.Name, from.entry, from.node, from.lane, k.entry, k.node, k.lane))
		return id, !ok
	}
	if n := len(f.out); n == 0 || f.out[n-1] != id {
		f.out = append(f.out, id)
	}
	return id, !ok
}
