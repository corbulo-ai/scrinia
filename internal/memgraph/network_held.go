package memgraph

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The held network run (NetworkRun, stored at publication as model.NetworkRecord): its match rows held as the
// family FamNetwork, a client call → the handler callable of a route that may serve it (Aux: the match form in the
// low byte, the host basis in the next, the method the call sends in the third; every row Open — another program may serve or send the request, and a
// route's callers through these rows are those of the generation only), and the held attribute unmapped on a client
// call no row serves: dynamic_name (its path has no constant segment), request_unknown (the request object it
// sends comes from no call the origins reach), registration_open (an invocation by a name nothing the program states
// registers, where the program's registrations are not all known: network_namegaps.go) or no_route (no route of the
// generation serves it). So "neighbours <call> network forward" names the handlers a call may reach, and "neighbours
// <handler> network backward" the calls that may reach it.

// The held network run's families: FamNetwork its match rows, a client call → a handler callable that may serve it;
// FamNetworkSent a client call that is a call site of a wrapper → each call that sends a request it names. One call of
// a wrapper sends every request the wrapper's body sends (a helper with two http.Get calls, a chain each of whose
// functions sends one): one edge per sending call, so the family is PerSite, its edges at a call the sending calls
// under its callees whose request templates the call's arguments fill (network_template.go's groups), never more
// than its network groups.
const (
	FamNetwork     graphaccess.Family = 90
	FamNetworkSent graphaccess.Family = 91
)

func init() {
	Families = append(Families, FamNetwork, FamNetworkSent)
	familyNames[FamNetwork] = "network"
	familyNames[FamNetworkSent] = "network-sent"
	familyDecls[FamNetworkSent] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}},
		Slot: true, SlotMeans: networkSentSlot, Binds: true}
	familyDecls[FamNetwork] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindValue, KindCallable}}, Compl: true,
		Slot: true, SlotMeans: networkSentSlot, Binds: true,
		AuxData:     "the match form (model.MatchForm) in the low byte, the host basis (model.HostBasis) in the next, the method sent (model.RequestMethod) in the third",
		AuxInAnswer: networkForm}
	registerAttrs(&heldAttr{Name: "unmapped", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
		if why, ok := gr.network.unmapped[n]; ok {
			visit(why)
		}
	}})
}

// networkSentSlot is the Slot of both network families: the call that sends the row's request (the client call itself
// when it sends it). A row pairs a client call, a handler and its sending call; a wrapper's caller sending several
// requests holds one network row per handler and one network-sent edge per sending call, so the pairing lives on the
// edges: a question from a handler takes, at the client call, only the network-sent edge whose Slot its network row
// names (endpoint-calls matches sites: the network row Pushes its Slot, the network-sent edge Pops it).
const networkSentSlot = "the call that sends the row's request (the client call itself when it sends it)"

// unmappedNames are the held unmapped attribute's values, by the stored reason.
var unmappedNames = map[model.Reason]string{model.ReasonInvalid: "no_route", model.ReasonDynamicName: "dynamic_name",
	model.ReasonNoPointsTo: "request_unknown", model.ReasonOpenDispatch: "registration_open"}

// unmappedWiringAbsent is the unmapped attribute's value on a client call of a network record made without the wiring
// record (model.NetworkHead.Lacks, its reason the call's stored reason): which route serves it is not known.
const unmappedWiringAbsent = "wiring_absent"

// networkHeld is the generation's network run as the load holds it.
type networkHeld struct {
	rec *model.NetworkRecord // nil when the generation has none (or the run failed: absent)
	// absent is why the run failed at publication (detail: what failed); ReasonInvalid when it did not
	absent model.Reason
	// lacks is, on a record the run made without an input record, that input's Absent reason (model.NetworkHead.Lacks): an answer reading what the record builds carries it (runAbsences); ReasonInvalid when it lacks none
	lacks  model.Reason
	detail string
	// unmapped are the client calls no row serves, with why ("dynamic_name", "no_route")
	unmapped map[uint32]string
}

// loadNetwork holds the generation's network run, if it has one (none until publication stores it). A run that
// failed at publication is held as no run, its reason and detail kept.
func (gr *Graph) loadNetwork(ctx context.Context) error {
	rec, stored, _, err := gr.g.NetworkStored(ctx, NetworkCode())
	if err != nil {
		return err
	}
	dropUnstoredWritten(stored, rec)
	if rec != nil && rec.Head.Absent != model.ReasonInvalid {
		gr.network.absent, gr.network.detail, rec = rec.Head.Absent, rec.Strings.At(0), nil
	}
	if rec != nil {
		gr.network.lacks = rec.Head.Lacks
	}
	gr.network.rec = rec
	return nil
}

// dropUnstoredWritten drops the payload rows' Written column of a record whose blob does not store it (stored: what
// the layout that wrote the record's blob stores of it). Format 164 added it with NoIndex for "no write row", and an
// absent column reads as zeros: held as read, every payload row of an older record names write row 0 and the load
// fails as corrupt (every generation before 164 did).
func dropUnstoredWritten(stored store.Stored, rec *model.NetworkRecord) {
	if rec == nil || len(rec.Payload.Written) == 0 {
		return
	}
	if !stored("Payload.Written") {
		rec.Payload.Written = nil
	}
}

// networkRows appends the held record's rows. A row naming a call or callable the load does not hold (a per-scope
// load) is not held; one naming an op its callable does not have fails the load (it was computed from other facts).
func (gr *Graph) networkRows(rows []row) ([]row, error) {
	gr.network.unmapped = map[uint32]string{}
	w := gr.network.rec
	if w == nil {
		return rows, nil
	}
	call := func(c uint32, op model.OpIx) (uint32, bool, error) {
		if int(c) >= len(gr.fns) {
			return 0, false, fmt.Errorf("%w: the network record names call-layer node %d of %d", store.ErrCorrupt, c, len(gr.fns))
		}
		f := gr.fns[c]
		if f == nil {
			return 0, false, nil
		}
		if int(op) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[op] != model.OpCall {
			return 0, false, fmt.Errorf("%w: the network record names op %d of %s, which is no call", store.ErrCorrupt, op, gr.NodeID(c))
		}
		return f.value(uint32(op)), true, nil
	}
	sent := map[[2]uint32]bool{}
	// sentRow holds client call v's network-sent edge to the call sending its request (fn, op), and returns that
	// call (v itself when v sends it, or when the load does not hold it)
	sentRow := func(v uint32, fn uint32, op model.OpIx) (uint32, error) {
		s, ok, err := call(fn, op)
		if err != nil || !ok || s == v {
			return v, err
		}
		if !sent[[2]uint32{v, s}] {
			sent[[2]uint32{v, s}] = true
			rows = append(rows, row{from: v, to: s, slot: s, fam: FamNetworkSent})
		}
		return s, nil
	}
	for r := range w.CallFn {
		v, ok, err := call(w.CallFn[r], w.CallOp[r])
		if err != nil {
			return nil, err
		}
		if !ok || !gr.Fn(w.Handler[r]) {
			continue
		}
		s, err := sentRow(v, w.SentFn[r], w.SentOp[r])
		if err != nil {
			return nil, err
		}
		rows = append(rows, row{from: v, to: w.Handler[r], slot: s, fam: FamNetwork, aux: uint32(w.Match[r]) | uint32(w.Host[r])<<8 | uint32(w.Method[r])<<16,
			compl: model.CompletenessOpen, reason: model.ReasonOutsideCode})
	}
	for r := range w.UnmappedFn {
		v, ok, err := call(w.UnmappedFn[r], w.UnmappedOp[r])
		if err != nil {
			return nil, err
		}
		if ok {
			if _, err := sentRow(v, w.UnmappedSentFn[r], w.UnmappedSentOp[r]); err != nil {
				return nil, err
			}
			why, ok := unmappedNames[w.UnmappedReason[r]]
			if !ok && w.Head.Lacks != model.ReasonInvalid && w.UnmappedReason[r] == w.Head.Lacks {
				// made without the wiring record: no route was known to match it against (routesLost)
				why, ok = unmappedWiringAbsent, true
			}
			if !ok {
				return nil, fmt.Errorf("%w: the network record states an unmapped call for reason %s", store.ErrCorrupt, w.UnmappedReason[r])
			}
			gr.network.unmapped[v] = why
		}
	}
	return gr.networkPayloadRows(rows, w)
}

// networkForm names a network row's Aux: its match form, host basis and the method the call sends ("Template, host
// Unknown, method Get"; method Any: not known).
func networkForm(_ model.EdgeKind, aux uint32) string {
	return model.MatchForm(aux&0xff).String() + ", host " + model.HostBasis(aux>>8&0xff).String() + ", method " +
		model.RequestMethod(aux>>16&0xff).String()
}
