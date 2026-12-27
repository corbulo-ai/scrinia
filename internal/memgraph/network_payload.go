package memgraph

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// NetworkPayloads fills rec.Payload, the payload rows of the network run's match rows (data across
// processes), made once at publication over the held generation NetworkRun matched them on:
//   - the sender's side: the body of the call that sends the request (its EffectData row: an operand, or a member of
//     the object an operand is, fetch's init.body: payloadData), or, for a request object it is given
//     (EffectRequest), of each call that made the request (its origins end at a call making a request, as
//     NetworkRun's requestsFrom finds it: http.NewRequest's body), each sending call read once;
//   - the receiver's side: the parameter of the handler the route's registration passes the request in (its rule's
//     EndCallbackParam row passing an InputRequest value from outside, at the registration's handler operand), with
//     the member of that value the body is (the row's field: catalog.Passed.Body), each route read once. Where the
//     registration's rule states no request parameter, the handler's own calls returning the request's body (an
//     EndResult row of InputBody: Flask's request.get_data()) receive it, each a row with that RecvOp and the
//     member its row names, WholeMember when it names none (the result is the body); before those, a parameter of
//     the handler a parameter decorator names as the body's (bodyParams: NestJS's @Body()) receives it; with none of
//     those either, Param NoIndex: the hop's receiver is not known.
//
// A match row whose request carries no body operand has no payload row.
func (gr *Graph) NetworkPayloads(ctx context.Context, rec *model.NetworkRecord) (err error) {
	if rec == nil || rec.Head.Absent != model.ReasonInvalid {
		return nil
	}
	parts, err := Query("endpoint-parts")
	if err != nil {
		return err
	}
	origins, err := Query("endpoint-origins")
	if err != nil {
		return err
	}
	nr := newNetworkRun(ctx, gr, parts, origins)
	defer func() { err = cmpErr(err, nr.drop()) }()
	type call struct {
		fn uint32
		op model.OpIx
	}
	type recv struct {
		param  uint32
		member model.KeyHash
	}
	// the request origins of every sent call, asked ahead of the reading (held already when the network run asked
	// them: HoldNetworkOrigins)
	var reqs []uint32
	for r := range rec.CallFn {
		if f := gr.fns[rec.SentFn[r]]; f != nil && !f.absent {
			reqs = append(reqs, requestOperands(f, rec.SentOp[r])...)
		}
	}
	if err := nr.askRequests(reqs); err != nil {
		return err
	}
	defer func() {
		gr.prof.Count("payload request origin relations", nr.waves)
		gr.prof.Count("payload parts relations", nr.partsWaves)
		gr.prof.Count("payload parts asked late", nr.partsLate)
	}()
	bodies := map[call][]operandSite{}
	recvs := map[[2]uint32]recv{}
	var params map[uint32][]bodyParam // made on the first route whose registration states no request parameter
	p := &rec.Payload
	for r := range rec.CallFn {
		if err := ctx.Err(); err != nil {
			return err
		}
		sent := call{rec.SentFn[r], rec.SentOp[r]}
		bs, ok := bodies[sent]
		if !ok {
			f := gr.fns[sent.fn]
			if f == nil || f.absent {
				return fmt.Errorf("memgraph: the network record's match row %d is sent by %s, whose facts the load does not hold", r, gr.NodeID(sent.fn))
			}
			if bs, err = nr.payloadData(sent.fn, sent.op); err != nil {
				return err
			}
			made, err := gr.requestMakers(nr, f, sent.op)
			if err != nil {
				return err
			}
			for _, m := range made {
				ms, err := nr.payloadData(m.fn, m.op)
				if err != nil {
					return err
				}
				bs = append(bs, ms...)
			}
			bodies[sent] = bs
		}
		if len(bs) == 0 {
			continue
		}
		route := [2]uint32{rec.RouteFn[r], rec.RouteRow[r]}
		rv, ok := recvs[route]
		if !ok {
			param, member, err := gr.requestParam(route[0], route[1])
			if err != nil {
				return err
			}
			rv = recv{param, member}
			recvs[route] = rv
		}
		var calls []receivingCall
		var decorated []bodyParam
		if h := gr.fns[rec.Handler[r]]; rv.param == model.NoIndex && h != nil && !h.absent {
			if params == nil {
				params = gr.bodyParams()
			}
			decorated = params[rec.Handler[r]]
			if len(decorated) == 0 {
				calls = receivingCalls(h, model.InputBody)
			}
		}
		for _, b := range bs {
			for _, d := range decorated {
				addPayload(p, uint32(r), b, rec.Handler[r], d.param, noOp, d.member, model.ReasonInvalid)
			}
			if len(decorated) > 0 {
				continue
			}
			if len(calls) == 0 {
				addPayload(p, uint32(r), b, rec.Handler[r], rv.param, noOp, rv.member, model.ReasonInvalid)
			}
			for _, rc := range calls {
				member := rc.member
				if member == (model.KeyHash{}) {
					member = WholeMember
				}
				addPayload(p, uint32(r), b, rec.Handler[r], model.NoIndex, rc.op, member, model.ReasonInvalid)
			}
		}
	}
	return nil
}

// bodyParam is a parameter a wiring item names as receiving a request's body: its position and the member of the
// body it receives (WholeMember: the body itself).
type bodyParam struct {
	param  uint32
	member model.KeyHash
}

// bodyParams are, per callable, the parameters the generation's wiring items name as receiving the request's body (a
// parameter decorator's ItemRequestParam of InputBody: NestJS's @Body() the whole body, @Body("title") its member
// title), the input sources paramInputs holds on them. A route's handler with one receives the body there when its
// registration's rule states no request parameter.
func (gr *Graph) bodyParams() map[uint32][]bodyParam {
	out := map[uint32][]bodyParam{}
	for _, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		w := &f.x.Wiring
		if len(w.Source) != len(w.Op) {
			continue // stored before the Source column: none named
		}
		for r := range w.Op {
			if w.Kind[r] != model.ItemRequestParam || w.Source[r] != model.InputBody || w.Callable[r] == (model.KeyHash{}) {
				continue
			}
			member := WholeMember
			if w.Path[r] != model.NoStr {
				member = catalog.Key("field:" + f.x.Strings.At(w.Path[r]))
			}
			for _, c := range gr.byKey[w.Callable[r]] {
				if gr.Fn(c) && !gr.fns[c].absent {
					if bp := (bodyParam{param: w.SubParam[r], member: member}); !slices.Contains(out[c], bp) {
						out[c] = append(out[c], bp)
					}
				}
			}
		}
	}
	return out
}

// noOp is a payload row's RecvOp when no receiving call is stated.
const noOp = model.OpIx(model.NoIndex)

// addPayload appends one payload row to p: the data is operand data.
func addPayload(p *model.NetworkPayloads, row uint32, data operandSite, recv, param uint32, recvOp model.OpIx,
	member model.KeyHash, why model.Reason) {
	p.Row, p.Fn, p.Op, p.Slot = append(p.Row, row), append(p.Fn, data.fn), append(p.Op, data.op), append(p.Slot, data.slot)
	p.Recv, p.Param, p.RecvOp = append(p.Recv, recv), append(p.Param, param), append(p.RecvOp, recvOp)
	p.Member, p.Reason, p.Written = append(p.Member, member), append(p.Reason, why), append(p.Written, model.NoIndex)
}

// addWritten appends to p a payload row of data written into memory by the write row w of library call op of callable
// recv (NetworkPayloads.Written: a setter the call makes, whose calls write their argument), Reason why (OpenDispatch
// from a setter value whose calls are not all followed).
func addWritten(p *model.NetworkPayloads, data operandSite, recv uint32, op model.OpIx, w uint32, why model.Reason) {
	addPayload(p, model.NoIndex, data, recv, model.NoIndex, op, model.KeyHash{}, why)
	p.Written[len(p.Written)-1] = w
}

// payloadData are the data call op c of callable fn sends, each the operand it is, in effect-row order, each once:
// each operand its effect rows give the body role (EffectData); for a row naming a member of the operand (fetch's
// init.body), each way the member is made where the object is (valueAlts): the value operand of the member's
// write. Where that is not known (the object is a parameter of the callable, or is used otherwise), the data is the
// operand itself, the object holding it; an object that states no such member sends none.
func (nr *networkRun) payloadData(fn uint32, c model.OpIx) ([]operandSite, error) {
	f := nr.gr.fns[fn]
	e := &f.x.Effects
	var out []operandSite
	add := func(s operandSite) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for r, x := range e.Call {
		if x != c || e.Role[r] != model.EffectData || e.Operand[r] == model.NoIndex {
			continue
		}
		whole := operandSite{fn: fn, op: c, slot: e.Operand[r]}
		if e.Field[r] == model.NoStr {
			add(whole)
			continue
		}
		alts, err := nr.valueAlts(f, c, e.Operand[r], e.Field[r])
		if err != nil {
			return nil, err
		}
		for _, va := range alts {
			switch {
			case va.absent:
			case va.unknown || va.hole:
				add(whole)
			default:
				add(va.site)
			}
		}
	}
	return out, nil
}

// maker is a call that makes a request object: its callable and op.
type maker struct {
	fn uint32
	op model.OpIx
}

// requestMakers are the calls that made the request objects call op c of f is given (its EffectRequest operands):
// where their origins end at a call making a request (makingCall), in that call's own callable; and for a builder
// step among them (builderCall: reqwest's body, which gives the request its body), the calls that made the request it
// is given, each call once. The origins are read from nr's held answers (askRequests asked them ahead).
func (gr *Graph) requestMakers(nr *networkRun, f *fnInfo, c model.OpIx) ([]maker, error) {
	seen := map[maker]bool{}
	return gr.requestMakersSeen(nr, f, c, seen)
}

func (gr *Graph) requestMakersSeen(nr *networkRun, f *fnInfo, c model.OpIx, seen map[maker]bool) ([]maker, error) {
	var out []maker
	for _, v := range requestOperands(f, c) {
		sp, err := nr.originPaths(v, originRequest)
		if err != nil {
			return nil, fmt.Errorf("memgraph: the origins of the request at %s: %w", gr.NodeID(v), err)
		}
		for _, end := range sp.paths {
			g, op, ok := gr.makingCall(end.node)
			if !ok {
				continue
			}
			m := maker{gr.Owner[g.value(op)], model.OpIx(op)}
			if seen[m] {
				continue
			}
			seen[m] = true
			out = append(out, m)
			if builderCall(g, m.op) {
				more, err := gr.requestMakersSeen(nr, g, m.op, seen)
				if err != nil {
					return nil, err
				}
				out = append(out, more...)
			}
		}
	}
	return out, nil
}

// requestOperands are the value nodes of call op c of f's EffectRequest operands, in effect row order.
func requestOperands(f *fnInfo, c model.OpIx) []uint32 {
	e := &f.x.Effects
	var out []uint32
	for r, x := range e.Call {
		if x != c || e.Role[r] != model.EffectRequest || e.Operand[r] == model.NoIndex {
			continue
		}
		if v, ok := f.b.CallOperand(c, e.Operand[r]); ok && int(v) < len(f.b.Ops.Kind) {
			out = append(out, f.value(uint32(v)))
		}
	}
	return out
}

// requestParam is the parameter of a route's handler the request is passed in, and the member of it the body is:
// the EndCallbackParam row of the route's registration (wiring row row of callable fn: its HandlerOp, at its
// HandlerSlot) passing an InputRequest value from outside, its Slot and its field (LibFieldPath, the catalogue's
// Passed.Body); or one passing the body itself (InputBody: axum's String extractor), its Slot and WholeMember.
// NoIndex when no row states one; a zero member when the row names no body member.
func (gr *Graph) requestParam(fn, row uint32) (uint32, model.KeyHash, error) {
	f := gr.fns[fn]
	if f == nil || f.absent {
		return 0, model.KeyHash{}, fmt.Errorf("memgraph: the network record names route %d of %s, whose facts the load does not hold", row, gr.NodeID(fn))
	}
	w := &f.x.Wiring
	if int(row) >= len(w.HandlerOp) {
		return 0, model.KeyHash{}, fmt.Errorf("memgraph: the network record names wiring row %d of %s, which has %d", row, gr.NodeID(fn), len(w.HandlerOp))
	}
	op, slot := uint32(w.HandlerOp[row]), w.HandlerSlot[row]
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, op)
	for n := lo; n < hi; n++ {
		if l.End[n] != model.EndCallbackParam || l.To[n] != slot || l.Pass[n] != model.PassExternal {
			continue
		}
		if l.Source[n] == model.InputBody {
			return l.Slot[n], WholeMember, nil // the parameter is the body itself (axum's String extractor)
		}
		if l.Source[n] != model.InputRequest {
			continue
		}
		var member model.KeyHash
		if l.Flags[n]&model.LibFieldPath != 0 {
			member = l.Field[n]
		}
		return l.Slot[n], member, nil
	}
	return model.NoIndex, model.KeyHash{}, nil
}
