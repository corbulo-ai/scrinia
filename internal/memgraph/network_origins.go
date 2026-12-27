package memgraph

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The network run's origins: the endpoint-origins answers its reading reads (a request's, followed to the call
// making it; an object's, followed whole), asked as relations for their paths (RelationConfig.Paths) ahead of the
// reading, in waves (prefetchClients), and held for the run. A start the reading asks that no prefetched relation
// holds is asked as a relation of its own (counted late).

// stops are the nodes a path of each origin kind is not followed past.
func (nr *networkRun) stop(kind int) func(uint32) bool {
	if kind == originRequest {
		return nr.gr.makesRequest
	}
	return nil
}

// netOrigins are origins answers held for reading (networkRun.held), by origin kind and start, and the bytes they
// are charged to the unit.
type netOrigins struct {
	answers [2]map[uint32]*startPaths
	// parts are the endpoint-parts answers held for reading a text (networkRun.text), by start, read back from
	// relations asked for their answers (askParts)
	parts   map[uint32]*Result
	charged int64
}

func newNetOrigins() *netOrigins {
	return &netOrigins{answers: [2]map[uint32]*startPaths{{}, {}}, parts: map[uint32]*Result{}}
}

// release returns what o was charged and empties it.
func (o *netOrigins) release(gr *Graph) error {
	var err error
	if o.charged > 0 {
		err = gr.charge.shrink(o.charged)
		o.charged = 0
	}
	o.answers = [2]map[uint32]*startPaths{{}, {}}
	o.parts = map[uint32]*Result{}
	return err
}

// HoldNetworkOrigins has the network run's phases (NetworkRun, NetworkPayloads, PubSubPayloads, and the persisted-data
// run's network reading) share the origins answers they read until release: a request's origins asked by one phase
// are read by the next, never asked again. Without it each phase holds its own, returned when it ends.
func (gr *Graph) HoldNetworkOrigins() (release func() error) {
	o := newNetOrigins()
	gr.netHeld = o
	return func() error {
		gr.netHeld = nil
		return o.release(gr)
	}
}

// ask asks the origins of kind of starts not yet held as one relation and holds them, charged to the unit.
func (nr *networkRun) ask(kind int, starts []uint32) error {
	held := nr.held.answers[kind]
	var todo []uint32
	for _, s := range starts {
		if _, ok := held[s]; !ok {
			todo = append(todo, s)
		}
	}
	slices.Sort(todo)
	todo = slices.Compact(todo)
	if len(todo) == 0 {
		return nil
	}
	nr.waves++
	got, err := nr.gr.pathRelation(nr.ctx, nr.origins, todo, nr.stop(kind), nr.share)
	if err != nil {
		return fmt.Errorf("memgraph: the origins of %d values: %w", len(todo), err)
	}
	var n int64
	for _, s := range todo {
		held[s] = got[s]
		n += heapBytes(got[s])
	}
	if nr.gr.charge.grow != nil && n > 0 {
		if err := nr.gr.charge.grow(n); err != nil {
			return fmt.Errorf("memgraph: holding the origins of %d values: %w", len(todo), err)
		}
		nr.held.charged += n
	}
	return nil
}

// originPaths is value v's origins of kind: held when a relation asked ahead holds them, else asked now (late).
func (nr *networkRun) originPaths(v uint32, kind int) (*startPaths, error) {
	if sp, ok := nr.held.answers[kind][v]; ok {
		return sp, nil
	}
	nr.late++
	if err := nr.ask(kind, []uint32{v}); err != nil {
		return nil, err
	}
	return nr.held.answers[kind][v], nil
}

// askParts asks the endpoint-parts answers of the text values starts not yet held (nor read) as one relation for their
// answers and holds them, charged to the unit.
func (nr *networkRun) askParts(starts []uint32) error {
	held := nr.held.parts
	var todo []uint32
	for _, s := range starts {
		if _, ok := held[s]; ok {
			continue
		}
		if _, ok := nr.read[s]; !ok {
			todo = append(todo, s)
		}
	}
	slices.Sort(todo)
	todo = slices.Compact(todo)
	if len(todo) == 0 {
		return nil
	}
	nr.partsWaves++
	got, err := nr.gr.answerRelation(nr.ctx, nr.parts, todo, nr.share)
	if err != nil {
		return fmt.Errorf("memgraph: the parts of %d values: %w", len(todo), err)
	}
	var n int64
	for _, s := range todo {
		held[s] = got[s]
		n += heapBytes(got[s])
	}
	if nr.gr.charge.grow != nil && n > 0 {
		if err := nr.gr.charge.grow(n); err != nil {
			return fmt.Errorf("memgraph: holding the parts of %d values: %w", len(todo), err)
		}
		nr.held.charged += n
	}
	return nil
}

// partsOf is text value v's endpoint-parts answer: held when a relation asked ahead holds it, else asked now (late).
func (nr *networkRun) partsOf(v uint32) (*Result, error) {
	if res, ok := nr.held.parts[v]; ok {
		return res, nil
	}
	nr.partsLate++
	if err := nr.askParts([]uint32{v}); err != nil {
		return nil, err
	}
	return nr.held.parts[v], nil
}

// askArgs asks the parts of what every call site of callable fn passes for the parameters whose OpParam ops are ats
// (the texts filling them: liveParam, fillShape), as one relation.
func (nr *networkRun) askArgs(fn uint32, ats []model.OpIx) error {
	var starts []uint32
	for _, s := range nr.gr.callSites(fn) {
		for _, at := range ats {
			if arg, ok := nr.gr.argAt(s, fn, at); ok {
				starts = append(starts, arg)
			}
		}
	}
	return nr.askParts(starts)
}

// drop returns what the run was charged: its share of sub-query tabulations and the origins it holds of its own.
func (nr *networkRun) drop() error {
	err := nr.gr.dropShare(nr.share)
	if nr.owned {
		err = cmpErr(err, nr.held.release(nr.gr))
	}
	return err
}

// prefetchClients asks, ahead of the reading, the origins it will read for the client calls of own: the objects of
// their URL and method operands that name a member (an object's origins), then their request operands'
// (askRequests); and the parts of their URL and method operands that are the text itself (askParts).
func (nr *networkRun) prefetchClients(own *networkOwn) error {
	gr := nr.gr
	var reqs, objs, texts []uint32
	for c := range gr.fns {
		f := gr.fns[c]
		if f == nil || f.absent {
			continue
		}
		for _, call := range own.client[uint32(c)] {
			reqs = append(reqs, requestOperands(f, call)...)
			e := &f.x.Effects
			for r, x := range e.Call {
				if x != call || e.Operand[r] == model.NoIndex || e.Role[r] != model.EffectURL && e.Role[r] != model.EffectMethod {
					continue
				}
				v, ok := nr.operand(f, call, e.Operand[r])
				if !ok {
					continue
				}
				if e.Field[r] == model.NoStr {
					texts = append(texts, v) // the text the operand is (request: its parts)
				} else {
					objs = append(objs, v)
				}
			}
		}
	}
	if err := nr.ask(originObject, objs); err != nil {
		return err
	}
	if err := nr.askRequests(reqs); err != nil {
		return err
	}
	return nr.askParts(texts)
}

// askRequests asks the origins of the request values reqs (a request's origins), in waves: each later wave the
// request operands of the builder steps and the arguments every call site passes for the whole-request holes (a
// parameter of the request's callable) the last wave's paths end at, not yet held.
func (nr *networkRun) askRequests(reqs []uint32) error {
	gr := nr.gr
	held := nr.held.answers[originRequest]
	for len(reqs) > 0 {
		if err := nr.ask(originRequest, reqs); err != nil {
			return err
		}
		asked := reqs
		reqs = nil
		for _, v := range asked {
			sp := held[v]
			for _, end := range sp.paths {
				if len(end.stack) == 0 && gr.isHoleEnd(sp, end.node) {
					gr.eachEdge(&gr.Rev, end.node, FamArg, func(a *Adj, k uint32) { reqs = append(reqs, a.To[k]) })
					continue
				}
				if g, op, ok := gr.makingCall(end.node); ok && builderCall(g, model.OpIx(op)) {
					reqs = append(reqs, requestOperands(g, model.OpIx(op))...)
				}
			}
		}
		reqs = slices.DeleteFunc(reqs, func(v uint32) bool { _, ok := held[v]; return ok })
	}
	return nil
}
