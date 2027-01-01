package memgraph

import (
	"slices"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The calls that read their callee from a field of an object that is not told apart (model.ValueFlowRecord SitePerDecl)
// run what any object's field was given. The reach record stores no creation → call row of them (flowCallsOf), as their
// number is the field's writers × its readers; the value-flow record states the same once per set of values and once per
// call. fieldCalls reads it from the value's side: FamCreationCall's rows of these calls, made where a question steps
// them (eachEdge), so that a function's callers are the calls it is a callee of.

// fieldCalls is that reading: per set of the record one of these calls has, the calls, and per creation the sets it is
// in. Its size is the sets' members and the calls. Made at the first question that steps one, once per held record.
type fieldCalls struct {
	once  sync.Once
	sets  map[uint32][]uint32 // creation → the sets it is a member of
	calls map[uint32][]uint32 // set → call nodes, ascending
	bytes int64
}

// fieldCallEntry is what a map entry with its slice is counted as.
const fieldCallEntry = 48

func (gr *Graph) fieldCalls() *fieldCalls {
	x := gr.flow.fields
	if x == nil {
		return nil // no value-flow record
	}
	x.once.Do(func() {
		rec := gr.flow.rec
		x.sets, x.calls = map[uint32][]uint32{}, map[uint32][]uint32{}
		for s, i := range gr.flow.site {
			if set := rec.SiteSet[i]; rec.SiteKind[i] == model.ValueSiteCall && rec.SitePerDecl[i] == 1 && set != model.NoIndex {
				x.calls[set] = append(x.calls[set], s)
				x.bytes += 4
			}
		}
		for set, ss := range x.calls {
			slices.Sort(ss)
			gr.setCreations(set, func(c uint32) {
				x.sets[c] = append(x.sets[c], set)
				x.bytes += 4
			})
		}
		for _, sets := range x.sets {
			slices.Sort(sets)
		}
		x.bytes += int64(len(x.sets)+len(x.calls)) * fieldCallEntry
		gr.lifeGrew(x.bytes)
	})
	return x
}

// setCreations visits the function values this load holds that set of the held value-flow record has.
func (gr *Graph) setCreations(set uint32, visit func(c uint32)) {
	rec := gr.flow.rec
	sp := rec.Sets[set]
	for j := sp.Off; j < sp.Off+sp.N; j++ {
		fn, op := rec.MemberFn[j], rec.MemberOp[j]
		if int(fn) >= len(gr.fns) || gr.fns[fn] == nil || uint32(op) >= gr.fns[fn].n[0] {
			continue // a callable this load does not hold (a per-scope load)
		}
		if c := gr.fns[fn].value(uint32(op)); gr.funcCreation(c) {
			visit(c)
		}
	}
}

// fieldCallSites visits the calls that may run callable g through a field of an object not told apart, each once: those of
// each function value the program makes of it.
func (gr *Graph) fieldCallSites(g uint32, visit func(site uint32)) {
	seen := map[uint32]bool{}
	gr.callsInto(g, func(in callIn) {
		if in.layer || !gr.funcCreation(in.site) {
			return
		}
		gr.fieldCallEdges(false, in.site, func(a *Adj, k uint32) {
			if s := a.To[k]; !seen[s] {
				seen[s] = true
				visit(s)
			}
		})
	})
}

// fieldCallEdges visits node n's FamCreationCall rows of the calls that read a field of an object not told apart, but
// those stored: a value's calls, or against the rows (rev) a call's values. Each is Open: which object the call reads is not known.
func (gr *Graph) fieldCallEdges(rev bool, n uint32, visit func(a *Adj, k uint32)) {
	if gr.Kinds[n] != KindValue {
		return
	}
	var tos []uint32
	if rev {
		if gr.flow.rec == nil {
			return
		}
		rec := gr.flow.rec
		i, ok := gr.flow.site[n]
		if !ok || rec.SiteKind[i] != model.ValueSiteCall || rec.SitePerDecl[i] != 1 || rec.SiteSet[i] == model.NoIndex {
			return
		}
		gr.setCreations(rec.SiteSet[i], func(c uint32) { tos = append(tos, c) })
	} else {
		x := gr.fieldCalls()
		if x == nil {
			return
		}
		for _, set := range x.sets[n] {
			tos = append(tos, x.calls[set]...)
		}
	}
	if len(tos) == 0 {
		return
	}
	a := &gr.Fwd
	if rev {
		a = &gr.Rev
	}
	var held []uint32 // the rows stored: a value made in the call's own function (localCallRows)
	a.Edges(n, FamCreationCall, func(k uint32) { held = append(held, a.To[k]) })
	tos = slices.DeleteFunc(sortedOnce(tos), func(to uint32) bool {
		value, call := n, to
		if rev {
			value, call = to, n
		}
		return slices.Contains(held, to) || !gr.mayCall(value, call, gr.flow.rec.SiteWhy[gr.flow.site[call]] == model.ReasonInvalid)
	})
	t := nodeTable(len(tos), rev)
	copy(t.To, tos)
	for k := range tos {
		t.Fam[k], t.Kind[k], t.Compl[k], t.Reason[k] = FamCreationCall, model.EdgeInvalid, model.CompletenessOpen, model.ReasonInvalid
		visit(t, uint32(k))
	}
}

// nodeTable is a table of n rows of one node.
func nodeTable(n int, rev bool) *Adj {
	return &Adj{To: make([]uint32, n), Fam: make([]graphaccess.Family, n), Kind: make([]model.EdgeKind, n), Compl: make([]model.Completeness, n),
		Reason: make([]model.Reason, n), Flag: make([]uint8, n), Slot: make([]uint32, n), Aux: make([]uint32, n), rev: rev}
}
