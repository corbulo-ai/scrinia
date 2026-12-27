package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The payload hop (data across processes): data one program sends and another receives, held from the
// stored publication runs that match a sender to its receiver (the network run's payload rows, NetworkPayloads). A
// row is the sender's data operand → the receiver's value the data arrives in, and the member of that value the data
// is (a request's body: net/http's Request.Body, a framework context's declared body cell). The family FamPayload
// holds the rows (Aux: the member's index in payloadHeld.members), each a candidate (ClosedSet: another program may
// send or serve the same request).
//
// The follow takes a row as one step, in either direction (memmember.go and mementry.go hold the step's member
// logic, the one implementation every payload source shares):
//   - forward (value-calls, member "edge"): the data → the receiving value, at the row's member: a read of that member
//     of it reads the data, a read of another member does not;
//   - backward (origins): a cell the follow decides at the receiving function's entry whose objects are the receiving
//     parameter's and whose member is the row's (mementry.go payloadEntry) → the data (made FamPayload edges).
//
// A row whose receiving value is the data itself (a receiving call's result that is the body: Flask's
// request.get_data(); its member WholeMember) is an edge from the data to that value, Aux AuxWhole: forward the data
// passes whole (no member entered), backward a call's result takes it as one step.
//
// A row whose receiver is not stated (no rule of the registration names the request parameter, or its body member)
// is an edge from the data to the receiving callable itself, Aux AuxReceiverOpen: value-calls breaks there (no_rule),
// never "no flow"; the forward step takes only edges into a value.

// FamPayload is the payload hop's family: the data → the value receiving it (above).
const FamPayload graphaccess.Family = 89

// AuxReceiverOpen is the Aux bit of a FamPayload edge to the receiving callable whose parameter, or the member of it
// the data is, no rule states. AuxTopicDynamic is the bit of one to the publishing callable itself, whose topic is
// no constant: no receiver is stated.
// AuxWhole is the bit of one to the receiving value that is the data itself. AuxRegistrationOpen is the bit of one to
// the publishing callable itself whose constant topic no receiver the program states takes, where one it does not
// state may (network_namegaps.go).
const (
	AuxReceiverOpen     uint32 = 1 << 31
	AuxTopicDynamic     uint32 = 1 << 30
	AuxWhole            uint32 = 1 << 29
	AuxRegistrationOpen uint32 = 1 << 28
)

// WholeMember is a payload row's Member when the receiving value is the data itself, not a member of it (a receiving
// call whose result is the body). A member key is catalog.Key("field:" + name), so no member is this key.
var WholeMember = catalog.Key("whole:")

func init() {
	Families = append(Families, FamPayload)
	familyNames[FamPayload] = "payload"
	// stored: data → receiving value, or → receiving callable (ReceiverOpen, TopicDynamic); made: data → an entry
	// memory node (read in)
	// a call-site state's: a function's result slot (an updater's, an initialiser's, a reducer's) → a reader
	familyDecls[FamPayload] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindCallable}, {KindValue, KindMemory}, {KindSlot, KindValue}}, Compl: true,
		AuxBits: map[string]uint32{"ReceiverOpen": AuxReceiverOpen, "TopicDynamic": AuxTopicDynamic, "Whole": AuxWhole,
			"RegistrationOpen": AuxRegistrationOpen, "SourcesOpen": AuxSourcesOpen},
		AuxData: "the member of the receiving value the data is: an index into the held payload members (none with ReceiverOpen or Whole)"}
}

// payloadHeld is the load's payload rows by receiving function, and the members they enter.
type payloadHeld struct {
	members []model.KeyHash          // the members rows enter, by index (Aux)
	index   map[model.KeyHash]uint32 // member → its index
	into    map[uint32][]payloadIn   // receiving callable → its rows
}

// payloadIn is one payload row as its receiver holds it: the receiving parameter (its OpParam op; NoIndex for a
// receiving call) or the receiving call (noOp for a parameter), the member the data is, and the data's node.
type payloadIn struct {
	param  uint32
	call   model.OpIx
	member model.KeyHash
	from   uint32
}

// member is the index of member m in the held table (interned on first use).
func (p *payloadHeld) member(m model.KeyHash) uint32 {
	if i, ok := p.index[m]; ok {
		return i
	}
	i := uint32(len(p.members))
	p.members, p.index[m] = append(p.members, m), i
	return i
}

// networkPayloadRows appends the FamPayload rows of the held network record's payload rows: the body operand's
// value → the handler's request parameter. A row naming a call or callable the load does not hold (a per-scope load)
// is not held; one naming an operand its call does not have, or a match row the record does not have, fails the load.
func (gr *Graph) networkPayloadRows(rows []row, w *model.NetworkRecord) ([]row, error) {
	p := &w.Payload
	gr.payload = payloadHeld{index: map[model.KeyHash]uint32{}, into: map[uint32][]payloadIn{}}
	for k := range p.Row {
		if r := p.Row[k]; r != model.NoIndex && int(r) >= len(w.CallFn) {
			return nil, fmt.Errorf("%w: payload row %d names match row %d of %d", store.ErrCorrupt, k, r, len(w.CallFn))
		}
		if int(p.Fn[k]) >= len(gr.fns) || p.Recv[k] != model.NoIndex && int(p.Recv[k]) >= len(gr.fns) {
			return nil, fmt.Errorf("%w: payload row %d names call-layer node %d or %d of %d", store.ErrCorrupt, k, p.Fn[k], p.Recv[k], len(gr.fns))
		}
		f, h := gr.fns[p.Fn[k]], p.Recv[k]
		if f == nil || h != model.NoIndex && !gr.Fn(h) {
			continue
		}
		from, err := payloadSource(f, p.Op[k], p.Slot[k])
		if err != nil {
			return nil, fmt.Errorf("%w: payload row %d: %w of %s", store.ErrCorrupt, k, err, gr.NodeID(p.Fn[k]))
		}
		if k < len(p.Written) && p.Written[k] != model.NoIndex {
			// what a setter the call makes writes (network_sitestate.go): → the memory the call defines on its write
			// row's cells; from the setter's value whose calls are not all followed, Open (AuxSourcesOpen)
			if h == model.NoIndex {
				return nil, fmt.Errorf("%w: payload row %d writes memory of no callable", store.ErrCorrupt, k)
			}
			dests, err := writtenDests(gr.fns[h], p.RecvOp[k], p.Written[k])
			if err != nil {
				return nil, fmt.Errorf("%w: payload row %d: %w of %s", store.ErrCorrupt, k, err, gr.NodeID(h))
			}
			aux, compl := uint32(0), model.CompletenessClosedSet
			if why := p.Reason[k]; why == model.ReasonOpenDispatch {
				aux, compl = AuxSourcesOpen, model.CompletenessOpen
			} else if why != model.ReasonInvalid {
				return nil, fmt.Errorf("%w: payload row %d writes memory for reason %s", store.ErrCorrupt, k, why)
			}
			for _, d := range dests {
				rows = append(rows, row{from: from, to: d, fam: FamPayload, aux: aux, compl: compl, reason: p.Reason[k]})
			}
			continue
		}
		if h != model.NoIndex && p.Reason[k] != model.ReasonInvalid {
			// a call-site state's reader whose writers are not all known (network_sitestate.go): the value whose
			// calls or uses the index does not all follow → the reader
			// or an injection whose key is not known (network_keyed.go): DynamicName where the key's value is no constant
			to, ok := payloadReceiver(gr.fns[h], p.Param[k], p.RecvOp[k])
			if p.Reason[k] != model.ReasonOpenDispatch && p.Reason[k] != model.ReasonDynamicName || !ok {
				return nil, fmt.Errorf("%w: payload row %d names a receiver of reason %s", store.ErrCorrupt, k, p.Reason[k])
			}
			rows = append(rows, row{from: from, to: to, fam: FamPayload, aux: AuxSourcesOpen, compl: model.CompletenessOpen, reason: p.Reason[k]})
			continue
		}
		if h == model.NoIndex {
			// which subscriptions receive the data is not known: its topic is no constant (DynamicName), or one the
			// program does not state may (OpenDispatch, network_namegaps.go)
			aux, why := AuxTopicDynamic, p.Reason[k]
			if why == model.ReasonOpenDispatch {
				aux = AuxRegistrationOpen
			} else if why != model.ReasonDynamicName {
				return nil, fmt.Errorf("%w: payload row %d states no receiver for reason %s", store.ErrCorrupt, k, why)
			}
			// which receiver takes the data is not known: an open edge, never a closed one
			rows = append(rows, row{from: from, to: p.Fn[k], fam: FamPayload, aux: aux, compl: model.CompletenessOpen, reason: why})
			continue
		}
		g := gr.fns[h]
		to, ok := payloadReceiver(g, p.Param[k], p.RecvOp[k])
		if ok && p.Member[k] == WholeMember {
			rows = append(rows, row{from: from, to: to, fam: FamPayload, aux: AuxWhole, compl: model.CompletenessClosedSet})
			continue
		}
		if !ok || p.Member[k] == (model.KeyHash{}) {
			// where the data lands in the receiver is not stated: an open edge
			rows = append(rows, row{from: from, to: h, fam: FamPayload, aux: AuxReceiverOpen, compl: model.CompletenessOpen, reason: p.Reason[k]})
			continue
		}
		rows = append(rows, row{from: from, to: to, fam: FamPayload, aux: gr.payload.member(p.Member[k]), compl: model.CompletenessClosedSet})
		in := payloadIn{param: model.NoIndex, call: noOp, member: p.Member[k], from: from}
		if p.RecvOp[k] != noOp {
			in.call = p.RecvOp[k]
		} else {
			in.param = g.params[p.Param[k]]
		}
		gr.payload.into[h] = append(gr.payload.into[h], in)
	}
	return rows, nil
}

// payloadSource is the node of f a payload row's data is: operand slot of op (Body.CallOperand numbering); with slot
// NoIndex, op's own value (a call-site state's setter value whose calls are not all followed); with op noOp, f's result
// slot slot (what an updater, an initialiser or a reducer returns into a call-site state).
func payloadSource(f *fnInfo, op model.OpIx, slot uint32) (uint32, error) {
	switch {
	case op == noOp:
		if slot >= f.n[7] {
			return 0, fmt.Errorf("names result slot %d of %d", slot, f.n[7])
		}
		return f.off[7] + slot, nil
	case slot == model.NoIndex:
		if int(op) >= len(f.b.Ops.Kind) {
			return 0, fmt.Errorf("names op %d of %d", op, len(f.b.Ops.Kind))
		}
		return f.value(uint32(op)), nil
	}
	v, ok := f.b.CallOperand(op, slot)
	if !ok || int(v) >= len(f.b.Ops.Kind) {
		return 0, fmt.Errorf("names operand %d of op %d, which it does not have", slot, op)
	}
	return f.value(uint32(v)), nil
}

// writtenDests are the memory nodes library call op of g defines on the cells of its write row w (a setter's write,
// model.AcrossLibrary.SetterWrite: callbackDefs); an error when g has no such call or row.
func writtenDests(g *fnInfo, op model.OpIx, w uint32) ([]uint32, error) {
	if g == nil || g.absent {
		return nil, fmt.Errorf("names a write of a callable with no facts")
	}
	l := &g.x.Library
	if int(op) >= len(g.b.Ops.Kind) || int(w) >= len(l.Call) || l.Call[w] != op || l.End[w] != model.EndMemory || l.Pass[w] != model.PassSiteState {
		return nil, fmt.Errorf("names write row %d of op %d, which is no setter's write", w, op)
	}
	return callbackDefs(g, uint32(op), int(w)), nil
}

// payloadReceiver is the value node of g a payload row delivers into: its parameter at position param, or the
// message result of its call op recvOp (the call's own value, or its Extract of slot 0), or the value of any other op
// recvOp (a read of a call-site state's value member); false when g has none.
func payloadReceiver(g *fnInfo, param uint32, recvOp model.OpIx) (uint32, bool) {
	if recvOp != noOp {
		o := &g.b.Ops
		if int(recvOp) >= len(o.Kind) {
			return 0, false
		}
		if o.Kind[recvOp] != model.OpCall {
			return g.value(uint32(recvOp)), true
		}
		for j := int(recvOp) + 1; j < len(o.Kind); j++ {
			if o.Kind[j] == model.OpExtract && o.A[j] == model.Operand(recvOp) && o.B[j] == 0 {
				return g.value(uint32(j)), true
			}
		}
		return g.value(uint32(recvOp)), true
	}
	if param == model.NoIndex {
		return 0, false
	}
	p, ok := g.params[param]
	return g.value(p), ok
}
