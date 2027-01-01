package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The callers relation of the held graph: per callable, the stored rows that call it, read in place from the held
// reverse rows (callsInto). The load-time and publication readers of "who calls callable t" read it: the caller
// sites of the cell questions (computeCallerSites) and the sync and persist runs' call sites (callSitesOf). A
// dispatch node's calls are read once per candidate asking, through the node, and never stored per candidate: the
// relation is as large as the call rows, not their product with the candidates.

// callIn is one row of the callers relation of a callable t: a call of t, or a row naming t that is no call (a
// function value made, read by the readers that follow it to its calls).
//   - site: the value whose link row names t, or the dispatch node naming t as a candidate (via); for a call-layer row
//     from a calling callable (layer), the row's site;
//   - kind, aux: the link row's (the call-layer row's for layer);
//   - via: the dispatch node through which the row reaches t, model.NoIndex for a row naming t itself;
//   - cand: the dispatch node's candidate row's decision (model.CandidateReach, the row's flag: a test-only candidate
//     runs only in the test binary, an undecided one may or may not run), CandidateInvalid for a row naming t itself.
type callIn struct {
	site  uint32
	kind  model.EdgeKind
	aux   uint32
	via   uint32
	cand  model.CandidateReach
	layer bool
}

// callsInto visits the rows of the callers relation of callable t, in the held rows' order: the link rows into t, then
// per call-layer row into t (test code included: the row carries its decision) its own site where it comes from a
// callable, or every link row into the dispatch node it comes from.
func (gr *Graph) callsInto(t uint32, visit func(callIn)) {
	links := func(n, via uint32, cand model.CandidateReach) {
		gr.Rev.Edges(n, graphaccess.FamLink, func(k uint32) {
			visit(callIn{site: gr.Rev.To[k], kind: gr.Rev.Kind[k], aux: gr.Rev.Aux[k], via: via, cand: cand})
		})
	}
	links(t, model.NoIndex, model.CandidateInvalid)
	gr.callRows(&gr.Rev, t, WithTestCode, func(j uint32) {
		x := gr.Rev.To[j]
		if gr.Fn(x) {
			visit(callIn{site: gr.Rev.Slot[j], kind: gr.Rev.Kind[j], aux: gr.Rev.Aux[j], via: model.NoIndex, layer: true})
			return
		}
		links(x, x, model.CandidateReach(gr.Rev.Flag[j]))
	})
}

// siteFacts are the facts of a calling function the call sites read (callbackWhens), made at its first call site and
// kept for the others of one reading.
type siteFacts struct {
	whens map[[2]uint32]model.CallbackWhen
}

// factsOf are caller c's site facts, made at the first asking and kept in facts.
func factsOf(facts map[uint32]*siteFacts, c uint32, f *fnInfo) *siteFacts {
	sf := facts[c]
	if sf == nil {
		sf = &siteFacts{}
		if f.x != nil {
			sf.whens = callbackWhens(f)
		}
		facts[c] = sf
	}
	return sf
}

// creationSites are the calls that run function value creation cr, from the value-flow record's who-calls-it (vc): each call through a function value its value reaches whose arity admits it (mayCall; a
// call of a local closure the call layer also names is listed twice, which the meet over its calls reads the same),
// sync unless it spawns or defers; each library call invoking it, sync (with the caller's package-variable locks) when
// every function the call is handed is invoked before it returns (callbackWhens). ok is false where its calls are
// not all stated: no record, a value code outside the repository may call (an escape), or a callable it makes a
// library call registers for later.
func (gr *Graph) creationSites(vc *valueCalls, cr uint32, facts map[uint32]*siteFacts) (sites []callSite, ok bool) {
	if vc == nil {
		return nil, false
	}
	if _, broke := vc.escapes[cr]; broke {
		return nil, false
	}
	registered := false
	gr.createdNodes(cr, func(t uint32) { registered = registered || gr.registeredFns[t] })
	if registered {
		return nil, false
	}
	for _, s := range vc.sites[cr] {
		c := gr.Owner[s]
		f, j, held := gr.opOf(s)
		if !held || !gr.Fn(c) {
			return nil, false // a call this load does not hold
		}
		i := model.OpIx(j)
		switch {
		case vc.library[s]:
			before := false
			for k, w := range factsOf(facts, c, f).whens {
				if k[0] == uint32(i) {
					if !w.Before() {
						before = false
						break
					}
					before = true
				}
			}
			sites = append(sites, callSite{caller: c, op: i, sync: before && !f.isDeferred(uint32(i)), globals: before})
		case gr.iteratesFunction(s) || gr.mayCall(cr, s, vc.closed[s]):
			plain := f.b.Ops.Kind[i] != model.OpCall || model.CallMode(f.b.Ops.Sub[i]) == model.CallPlain ||
				model.CallMode(f.b.Ops.Sub[i]) == model.CallIterate
			sites = append(sites, callSite{caller: c, op: i, sync: plain && !f.isDeferred(uint32(i))})
		}
	}
	return sites, true
}

// callSitesOf are callable t's stored calls (callSite) from the callers relation: per link row of a call kind from an
// op of a repository callable, into t or into a dispatch node naming t, the sites it runs t at and how; facts holds
// the calling functions' facts across the callables one reading asks (nil: none kept). In caller order, then the
// op the row is of: the order a forward reading of every caller's ops gives.
//   - a spawn, a deferred call, a library's callback: the callee runs on another thread of control or at another time
//     (not sync);
//   - a library's callback invoked before the call returns runs on the caller's thread (sync, globals);
//   - a dispatch call the held value-flow record closes runs only the callables it names (flowDispatchAt): a
//     candidate row of another is no call, and one of a named callable is decided (a value of its type reaches it);
//   - a function value made is run where the value-flow record vc says its value is called (creationSites): at each
//     call through a value it reaches and each library call invoking it, when it reaches no code outside the
//     repository; otherwise (or without a record, vc nil) it is called when code the index does not see calls it
//     (not sync).
func (gr *Graph) callSitesOf(t uint32, facts map[uint32]*siteFacts, vc *valueCalls) []callSite {
	if facts == nil {
		facts = map[uint32]*siteFacts{}
	}
	type at struct {
		origin model.OpIx
		sites  []callSite
	}
	var out []at
	gr.callsInto(t, func(in callIn) {
		v := in.site
		if in.layer || !callKinds[in.kind] || gr.Kinds[v] != KindValue || (in.via != model.NoIndex && gr.Kinds[in.via] != KindCallable) {
			return
		}
		c := gr.Owner[v]
		if !gr.Fn(c) {
			return
		}
		f := gr.fns[c]
		i := gr.Local(v)
		if int(i) >= len(f.b.Ops.Kind) {
			return
		}
		cand := in.cand
		if in.via != model.NoIndex {
			// a dispatch the value-flow record closes runs the callables it names alone: t is called there only if
			// named, and then a value of its type reaches the call (decided)
			if callees, closed := gr.flowDispatchAt(v); closed && gr.recordDecides(v, in.kind, in.aux) {
				if !slices.Contains(callees, t) {
					return
				}
				if cand == model.CandidateUndecided {
					cand = model.CandidateLive
				}
			}
		}
		sf := factsOf(facts, c, f)
		deferred := f.isDeferred(i)
		aux := callFlags(in.kind, in.aux)
		plain := in.kind != model.EdgeKCallback && aux&(model.AuxSpawn|model.AuxDefer|model.AuxCreation) == 0 && !deferred
		sites := []callSite{{caller: c, op: model.OpIx(i), sync: plain, cand: cand}}
		switch {
		case in.kind == model.EdgeKCallback && !deferred && sf.whens[[2]uint32{i, in.aux}].Before():
			sites[0].sync, sites[0].globals = true, true
		case in.kind == model.EdgeKStatic && aux&model.AuxCreation != 0:
			if called, ok := gr.creationSites(vc, v, facts); ok {
				sites = called
			}
		}
		if len(sites) == 0 {
			return // a function value made that no call runs
		}
		out = append(out, at{origin: model.OpIx(i), sites: sites})
	})
	slices.SortStableFunc(out, func(a, b at) int {
		if a.sites[0].caller != b.sites[0].caller {
			return int(a.sites[0].caller) - int(b.sites[0].caller)
		}
		return int(a.origin) - int(b.origin)
	})
	var ss []callSite
	for _, a := range out {
		ss = append(ss, a.sites...)
	}
	return ss
}

// callersOfFns are, per callable with facts, its stored calls (callSitesOf), for a run reading every callable's.
func (gr *Graph) callersOfFns(vc *valueCalls) map[uint32][]callSite {
	out := map[uint32][]callSite{}
	facts := map[uint32]*siteFacts{}
	for t := range gr.fns {
		if !gr.Fn(uint32(t)) {
			continue
		}
		if ss := gr.callSitesOf(uint32(t), facts, vc); len(ss) > 0 {
			out[uint32(t)] = ss
		}
	}
	return out
}
