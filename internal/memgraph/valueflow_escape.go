package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What reaches code outside the repository escapes for a reason: the break where it leaves what the run follows, as the reach run states it per callable (model.ValueFlowRecord EscapeWhy):
//   - NoPointsTo: stored where the run does not follow its readers (through a pointer, into an address-taken local,
//     an element of a rest parameter, a container the run does not place, a field or package variable whose readers
//     are not all stored);
//   - the call's own reason: handed to code with no facts (a library call no rule says keeps it nowhere: OutsideCode,
//     or the reason the call's rows state, MissingDependency for a module not in the checkout), or to a dispatch whose
//     receiver is not known (OpenDispatch, or the open candidate set's reason);
//   - OutsideCode: returned to callers outside the repository, held by a container outside code holds.
// One var per reason holds what escapes for it; a callable met by several keeps the one escapeBefore states first.

// escTo is the var of what reaches code outside the repository for reason why, made once per reason.
func (vf *valueFlow) escTo(why model.Reason) int32 {
	if x, ok := vf.escs[why]; ok {
		return x
	}
	x := vf.anon()
	vf.escs[why] = x
	vf.escWhy[x] = why
	vf.bytes += 16
	return x
}

// escapedWhy is the reason creation c reached code outside the repository for (escapeBefore's first of its
// reasons); false when it has not.
func (vf *valueFlow) escapedWhy(c uint32) (model.Reason, bool) {
	least, found := model.ReasonInvalid, false
	for why, x := range vf.escs {
		v := &vf.vars[x]
		in := false
		if v.mem != nil {
			_, in = v.mem[c]
		} else {
			in = slices.Contains(v.set, c)
		}
		if in && (!found || escapeBefore(why, least)) {
			least, found = why, true
		}
	}
	return least, found
}

// escapeCallable records that callable t escapes for why, keeping escapeBefore's first reason.
func (vf *valueFlow) escapeCallable(t uint32, why model.Reason) {
	if was, ok := vf.escaped[t]; !ok || escapeBefore(why, was) {
		vf.escaped[t] = why
	}
}

// callReason is why call node v's callees are not all stated: the least reason of its open call rows and of the open
// candidate sets of the dispatch nodes they reach, else its provenance's open reason, else an opaque call's record
// reason, else dflt.
func callReason(gr *Graph, v uint32, dflt model.Reason) model.Reason {
	if why, open := callOpen(gr, v); open {
		return why
	}
	if f, i, ok := gr.opOf(v); ok && int(i) < len(f.b.Ops.Prov) {
		if p := f.b.Ops.Prov[i]; p.Compl == model.CompletenessOpen && p.Why != model.ReasonInvalid {
			return p.Why
		}
		if k := f.b.Ops.Kind[i]; (k == model.OpOpaqueCall || k == model.OpOpaqueValue) && gr.Why[v] != model.ReasonInvalid {
			return gr.Why[v]
		}
	}
	return dflt
}

// callOpen is the least reason of call node v's open call rows and of the open candidate sets of the dispatch nodes
// they reach; false when every row is closed.
func callOpen(gr *Graph, v uint32) (model.Reason, bool) {
	least := model.ReasonInvalid
	take := func(r model.Reason) {
		if r != model.ReasonInvalid && (least == model.ReasonInvalid || r < least) {
			least = r
		}
	}
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		t := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation != 0 || gr.Kinds[t] != KindCallable {
			return
		}
		if gr.Fwd.Compl[e] == model.CompletenessOpen {
			take(gr.Fwd.Reason[e])
		}
		if !gr.Fn(t) && !closedCompl(gr.cl.Nodes.Compl[t]) {
			take(gr.cl.Nodes.Reason[t])
		}
	})
	return least, least != model.ReasonInvalid
}

// reasonBefore is the fixed order over reasons every reason the value-flow run records follows: a var, a site, a
// callable's parameters and escape, a contents site and a join group each keep the least reason that reaches them,
// and a lesser one arriving later replaces it and goes on, so what the record states never depends on the order the
// run delivers its facts in.
func reasonBefore(a, b model.Reason) bool { return escapeBefore(a, b) }

// escapeBefore reports whether reason a is stated before b for a creation that meets both: what the code does (code
// with no facts, an open dispatch, a missing type) before what the composition does not follow (NoPointsTo), the least
// otherwise.
func escapeBefore(a, b model.Reason) bool {
	if (a == model.ReasonNoPointsTo) != (b == model.ReasonNoPointsTo) {
		return b == model.ReasonNoPointsTo
	}
	return a < b
}
