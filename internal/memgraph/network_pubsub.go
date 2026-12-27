package memgraph

import (
	"context"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// PubSubPayloads appends to rec.Payload the published messages' payload rows (data across processes), made
// once at publication beside the network run's (NetworkPayloads), over the held generation:
//   - a publication is a call labelled Publish whose effect rows give a topic and a data operand; a subscription is a
//     call with no Publish label whose effect rows give a topic, or a pattern (a glob over topics);
//   - a topic or pattern is the constant text its operand is made of, read as the network run reads a URL (valueAlts,
//     texts): every way it is made a constant, or the operand is no constant;
//   - a subscription's receiving values: the parameter of each function its rule hands a message from outside
//     (an EndCallbackParam row of InputMessage), and the result of each call whose rule states it an external message
//     (an EndResult row of InputMessage) whose receiver's origins end at the subscription's result (ReceiveMessage on
//     the subscription's PubSub); each with the member of it the payload is (the row's field);
//   - each publication's data, per topic, to every receiving value of every subscription whose topic is that text or
//     whose pattern matches it (path.Match's glob), each a candidate. A publication whose topic is no constant has one
//     row with no receiver, Reason DynamicName: which subscriptions receive it is not known;
//   - a publication and a subscription match only of the same protocol (protocol of their rules' catalogue package:
//     catalog.Catalog.Protocol).
//
// A subscription whose topic is no constant matches no publication; its receiving values keep their own origins.
// The call-site state rows come first (siteStatePayloads): their value calls are one relation, run under the run's
// relation limits and scratch (UseRelations).
func (gr *Graph) PubSubPayloads(ctx context.Context, rec *model.NetworkRecord, protocol func(model.FrameworkID) string) (err error) {
	if rec == nil || rec.Head.Absent != model.ReasonInvalid {
		return nil
	}
	// a call-site state is the same payload rows: what its setter's calls write, received by its readers
	endSiteState := gr.phase("site-state payloads")
	err = gr.siteStatePayloads(ctx, rec)
	endSiteState()
	if err != nil {
		return err
	}
	// a provision matched to an injection of its key is the same payload rows (network_keyed.go)
	endKeyed := gr.phase("keyed payloads")
	err = gr.keyedPayloads(ctx, &rec.Payload, protocol)
	endKeyed()
	if err != nil {
		return err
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
	defer func() {
		gr.prof.Count("pubsub parts relations", nr.partsWaves)
		gr.prof.Count("pubsub parts asked late", nr.partsLate)
	}()
	own, err := gr.networkOwnOf(ctx)
	if err != nil {
		return err
	}
	// the texts the topic operands are, asked as one relation ahead of the reading
	var texts []uint32
	for c := range gr.fns {
		f := gr.fns[c]
		if f == nil || f.absent {
			continue
		}
		for _, call := range own.topic[uint32(c)] {
			for _, s := range call.slots {
				if s.slot == model.NoIndex || s.field != model.NoStr {
					continue
				}
				if v, ok := nr.operand(f, call.op, s.slot); ok {
					texts = append(texts, v)
				}
			}
		}
	}
	if err := nr.askParts(texts); err != nil {
		return err
	}
	var pubs, subs []topicCall
	subAt := map[uint32]int{} // a subscription call's value node → its index in subs
	endTopics := gr.phase("topic calls")
	prog := gr.progress(ctx, "topic calls", len(gr.fns))
	for c := range gr.fns {
		if err := prog.Item(gr.callableItem(ctx, uint32(c))); err != nil {
			return err
		}
		f := gr.fns[c]
		if f == nil || f.absent {
			continue
		}
		for _, call := range own.topic[uint32(c)] { // topicCalls(f), from its unit's portion (network_portions.go)
			if err := ctx.Err(); err != nil {
				return err
			}
			tc := topicCall{fn: uint32(c), op: call.op, form: call.form, byPath: call.byPath, named: call.named, proto: protocol(call.fw)}
			for _, s := range call.slots {
				if s.slot == model.NoIndex {
					tc.texts = append(tc.texts, f.x.Strings.At(s.field)) // the constant the call's rule states
					continue
				}
				alts, err := nr.valueAlts(f, call.op, s.slot, s.field)
				if err != nil {
					return err
				}
				for _, va := range alts {
					if va.absent || s.field == model.NoStr && !va.unknown && gr.funcValued(va.node) {
						// a member not given names nothing (the registration's own name is its default, where its rule
						// states one); a function value is invoked by value, not by a name (a registration row)
						continue
					}
					e, err := nr.texts(va)
					if err != nil {
						return err
					}
					if n := nr.ex.node(e); n.kind == exprLit {
						tc.texts = append(tc.texts, n.text)
					} else {
						tc.dynamic = true
					}
				}
			}
			if call.publish {
				pubs = append(pubs, tc)
			} else {
				subAt[f.value(uint32(call.op))] = len(subs)
				subs = append(subs, tc)
			}
		}
	}
	endTopics()
	if len(pubs) == 0 {
		return nil
	}
	type recvValue struct {
		fn, param uint32
		op        model.OpIx
		member    model.KeyHash
	}
	endReceivers := gr.phase("subscription receivers")
	recvs := make([][]recvValue, len(subs))
	for i, s := range subs {
		f := gr.fns[s.fn]
		l := &f.x.Library
		lo, hi := cellbind.LibRows(f.x, uint32(s.op))
		for n := lo; n < hi; n++ {
			if l.End[n] != model.EndCallbackParam || l.Pass[n] != model.PassExternal || l.Source[n] != model.InputMessage {
				continue
			}
			var member model.KeyHash
			if l.Flags[n]&model.LibFieldPath != 0 {
				member = l.Field[n]
			}
			gr.invokedRowCallables(f, n, func(g *fnInfo) {
				recvs[i] = append(recvs[i], recvValue{fn: gr.callableOf(g), param: l.Slot[n], op: noOp, member: member})
			})
		}
	}
	endReceivers()
	// the receiving calls: an external message result whose receiver's origins end at a subscription
	isSub := func(n uint32) bool {
		if _, ok := subAt[n]; ok {
			return true
		}
		_, ok := subAt[gr.resultCall(n)]
		return ok
	}
	endReceiving := gr.phase("receiving calls")
	// the receivers of every receiving call, their origins asked as one relation, then read in callable order
	type receiving struct {
		fn uint32
		rc receivingCall
		v  uint32
	}
	var receivings []receiving
	var starts []uint32
	for c := range gr.fns {
		f := gr.fns[c]
		if f == nil || f.absent {
			continue
		}
		for _, rc := range receivingCalls(f, model.InputMessage) {
			v, ok := f.b.CallOperand(rc.op, 1)
			if !ok || int(v) >= len(f.b.Ops.Kind) {
				continue
			}
			receivings = append(receivings, receiving{fn: uint32(c), rc: rc, v: f.value(uint32(v))})
			starts = append(starts, f.value(uint32(v)))
		}
	}
	slices.Sort(starts)
	paths, err := gr.pathRelation(ctx, origins, slices.Compact(starts), isSub, nr.share)
	if err != nil {
		return fmt.Errorf("memgraph: the origins of %d receivers: %w", len(starts), err)
	}
	prog = gr.progress(ctx, "receiving calls", len(receivings))
	for _, rv := range receivings {
		if err := prog.Item(gr.callableItem(ctx, rv.fn)); err != nil {
			return err
		}
		seen := map[int]bool{}
		for _, end := range paths[rv.v].paths {
			i, ok := subAt[end.node]
			if !ok {
				i, ok = subAt[gr.resultCall(end.node)]
			}
			if ok && !seen[i] {
				seen[i] = true
				recvs[i] = append(recvs[i], recvValue{fn: rv.fn, param: model.NoIndex, op: rv.rc.op, member: rv.rc.member})
			}
		}
	}
	endReceiving()
	endRows := gr.phase("payload rows")
	// the subscriptions a publication reaches, found by its topics (a hash join), never by asking each subscription
	reach := subscriptionIndex(subs)
	var matched []int
	p := &rec.Payload
	prog = gr.progress(ctx, "payload rows", len(pubs))
	for _, pub := range pubs {
		if err := prog.Item(gr.callableItem(ctx, pub.fn)); err != nil {
			return err
		}
		data, err := nr.payloadData(pub.fn, pub.op)
		if err != nil {
			return err
		}
		if pub.dynamic {
			for _, s := range data {
				addPayload(p, model.NoIndex, s, model.NoIndex, model.NoIndex, noOp, model.KeyHash{}, model.ReasonDynamicName)
			}
		}
		for _, i := range reach.reach(pub.proto, pub.texts, matched[:0]) {
			for _, rv := range recvs[i] {
				for _, s := range data {
					addPayload(p, model.NoIndex, s, rv.fn, rv.param, rv.op, rv.member, model.ReasonInvalid)
				}
			}
		}
	}
	// a subscription read by a receiving call (a consumer's loop: for { m := r.ReadMessage(ctx); handle(m) }): the
	// functions the received message is handed to are what a publication to its topic invokes
	endRows()
	endHandlers := gr.phase("received handlers")
	loops := make([][]uint32, len(subs))
	for i := range subs {
		for _, rv := range recvs[i] {
			if rv.param != model.NoIndex {
				continue
			}
			for _, h := range gr.receivedHandlers(rv.fn, rv.op) {
				if !slices.Contains(loops[i], h) {
					loops[i] = append(loops[i], h)
				}
			}
		}
	}
	endHandlers()
	defer gr.phase("row names")()
	err = gr.nameRows(ctx, nr, rec, pubs, subs, reach, loops)
	gr.prof.Count("topic match steps", reach.steps)
	return err
}

// subscriptionIndex is subs' texts, each under its subscription's index in subs.
func subscriptionIndex(subs []topicCall) *topicIndex {
	x := &topicIndex{}
	for i, s := range subs {
		for _, t := range s.texts {
			x.add(i, s.proto, s.form, t)
		}
	}
	return x
}

// passesMessage are the ops whose value is their operand A's, or a part of it: a received message held through them is
// still the message (a result's slot, a member, a conversion, a load).
var passesMessage = map[model.OpKind]bool{model.OpExtract: true, model.OpFieldRead: true, model.OpConvert: true, model.OpLoad: true}

// defines are the ops binding a local to their operand B.
var defines = map[model.OpKind]bool{model.OpDefine: true, model.OpAssign: true}

// receivedHandlers are the repository functions callable fn hands the message its receiving call op returns: the
// callees of its calls taking as an argument the result, a member of it, or a local holding either (a consumer's
// handler, called per message the loop receives). A receiving call's result that reaches no call this way has none.
func (gr *Graph) receivedHandlers(fn uint32, op model.OpIx) []uint32 {
	f := gr.fns[fn]
	o := &f.b.Ops
	held := make([]bool, len(o.Kind)) // per op: its value is the message, or a member of it
	locals := map[model.Operand]bool{}
	held[op] = true
	for changed := true; changed; {
		changed = false
		for i, k := range o.Kind {
			if held[i] {
				continue
			}
			from := func(x model.Operand) bool { return x != model.NoOperand && int(x) < len(o.Kind) && held[x] }
			switch {
			case passesMessage[k]:
				held[i] = from(o.A[i])
			case k == model.OpUse:
				held[i] = locals[o.A[i]]
			case defines[k] && from(o.B[i]) && !locals[o.A[i]]:
				locals[o.A[i]] = true
				changed = true
			}
			changed = changed || held[i]
		}
	}
	var out []uint32
	for i, k := range o.Kind {
		if k != model.OpCall || uint32(i) == uint32(op) {
			continue
		}
		takes := false
		for _, x := range f.b.Operands[o.Extra[i].Off : o.Extra[i].Off+o.Extra[i].N] {
			takes = takes || x != model.NoOperand && int(x) < len(o.Kind) && held[x]
		}
		if !takes {
			continue
		}
		gr.callTargetsOf(f.value(uint32(i)), func(t uint32) {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		})
	}
	return out
}

// topicCall is one call naming a topic, a pattern or a name: a publication or invocation by name, or a subscription
// or registration.
type topicCall struct {
	fn      uint32
	op      model.OpIx
	texts   []string         // the constant topics, patterns or names
	dynamic bool             // some topic is no constant
	form    topicForm        // how a subscription's texts match a topic
	byPath  bool             // an invocation's texts name functions by their import paths (EffectCallablePath)
	named   model.EffectRole // EffectHandlerName or EffectHandlerPath: with no text, each handler's own name; invalid otherwise
	proto   string           // the protocol its names travel by (Catalog.Protocol of its rule's package)
}

// nameRows appends the network record's rows of the invocations by name (the S4 match generalised from paths
// to names): per publication or invocation, a match row of form MatchName to each function registered under a name
// it names — the functions its matching subscription registers (its FamRegistration rows: the callables the call
// hands to the library to be called later), under the call's constant names, or, where the call gives none and its
// rule names a default (EffectHandlerName, EffectHandlerPath), each under its own name, and the functions a receiving
// call of the subscription hands the message (loops: receivedHandlers); for an invocation by import path
// (EffectCallablePath), the program's function declared under that path; an unmapped row DynamicName where its name
// is no constant; where a constant name matches nothing the generation registers, one of no reason when every
// registration of the program is known, else one of reason OpenDispatch (network_namegaps.go).
func (gr *Graph) nameRows(ctx context.Context, nr *networkRun, rec *model.NetworkRecord, pubs, subs []topicCall, reach *topicIndex, loops [][]uint32) error {
	type named struct {
		text    string
		handler uint32
	}
	keys := make([][]named, len(subs))
	handled := make([]bool, len(subs)) // per subscription: its handlers are known
	for i, s := range subs {
		var hs []uint32
		f := gr.fns[s.fn]
		gr.Fwd.Edges(f.value(uint32(s.op)), FamRegistration, func(k uint32) { hs = append(hs, gr.Fwd.To[k]) })
		// a decorator factory's registration is made at the call applying the decorator it returns (its wiring item's
		// HandlerOp): the functions registered there are registered under the names the factory's call gives
		w := &f.x.Wiring
		for r := range w.Op {
			if w.Op[r] == s.op && w.HandlerOp[r] != s.op && uint32(w.HandlerOp[r]) < uint32(len(f.b.Ops.Kind)) {
				gr.Fwd.Edges(f.value(uint32(w.HandlerOp[r])), FamRegistration, func(k uint32) {
					if !slices.Contains(hs, gr.Fwd.To[k]) {
						hs = append(hs, gr.Fwd.To[k])
					}
				})
			}
		}
		for _, h := range loops[i] {
			if !slices.Contains(hs, h) {
				hs = append(hs, h)
			}
		}
		handled[i] = len(hs) > 0
		for _, t := range s.texts {
			for _, h := range hs {
				keys[i] = append(keys[i], named{t, h})
			}
		}
		if len(s.texts) > 0 || s.dynamic || s.named == model.EffectRoleInvalid {
			continue
		}
		members := gr.namespaceMembers(f, s.op)
		for _, h := range hs {
			if ks := gr.objectMemberKeys(f, s.op, h); members[h] && len(ks) > 0 {
				// a member of an object literal the registration enumerates: registered under each key it is written
				// under
				for _, k := range ks {
					keys[i] = append(keys[i], named{k, h})
				}
				continue
			}
			if xs := gr.exportNames[h]; members[h] && len(xs) > 0 {
				// a member of a module's namespace object the registration enumerates: registered under each key
				// the module exports it under
				for _, x := range xs {
					keys[i] = append(keys[i], named{x, h})
				}
				continue
			}
			_, _, name, err := gr.callableNames(ctx, h)
			if err != nil {
				return err
			}
			if s.named == model.EffectHandlerName {
				name = name[strings.LastIndexByte(name, '.')+1:]
			}
			keys[i] = append(keys[i], named{name, h})
		}
	}
	// the names registrations are under, each a (subscription, name) entry in subscription then name order: an
	// invocation's names find the entries they reach (a hash join), never by asking each registration
	type entry struct {
		sub int
		k   named
	}
	var entries []entry
	names := &topicIndex{}
	for i, s := range subs {
		for _, k := range keys[i] {
			names.add(len(entries), s.proto, s.form, k.text)
			entries = append(entries, entry{i, k})
		}
	}
	var matched []int
	var byPath map[string][]uint32 // made at the first invocation by import path
	// whether a registration the generation does not state may sit anywhere in the program (registrationsUnknown),
	// decided at the first invocation whose constant name matches nothing
	var unknown, decided bool
	for _, p := range pubs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if p.dynamic {
			nr.unmapped(rec, p.fn, p.op, p.fn, p.op, model.ReasonDynamicName)
		}
		seen := map[uint32]bool{}
		match := func(routeFn, handler uint32) {
			seen[handler] = true
			rec.CallFn, rec.CallOp = append(rec.CallFn, p.fn), append(rec.CallOp, p.op)
			rec.SentFn, rec.SentOp = append(rec.SentFn, p.fn), append(rec.SentOp, p.op)
			rec.RouteFn, rec.RouteRow, rec.Handler = append(rec.RouteFn, routeFn), append(rec.RouteRow, model.NoIndex), append(rec.Handler, handler)
			rec.Match, rec.Host, rec.Method = append(rec.Match, model.MatchName), append(rec.Host, model.HostUnknown), append(rec.Method, model.MethodNone)
		}
		matched = names.reach(p.proto, p.texts, matched[:0])
		for _, e := range matched {
			if k := entries[e].k; !seen[k.handler] {
				match(subs[entries[e].sub].fn, k.handler)
			}
		}
		if p.byPath {
			// a function named by its import path: the program's callable declared under that name, which the
			// worker imports (no registration names it; the invocation is its own route)
			if byPath == nil {
				var err error
				if byPath, err = gr.callablesByPath(ctx); err != nil {
					return err
				}
			}
			for _, t := range p.texts {
				for _, c := range byPath[t] {
					if !seen[c] {
						match(p.fn, c)
					}
				}
			}
		}
		if len(seen) == 0 && len(p.texts) > 0 && !p.dynamic {
			// nothing of the generation registers the name: complete and empty when every registration is known,
			// else open (network_namegaps.go)
			if !decided {
				var err error
				if unknown, err = gr.registrationsUnknown(ctx, subs, handled); err != nil {
					return err
				}
				decided = true
			}
			why := model.ReasonInvalid
			if unknown || unhandledUnder(p, reach, handled) {
				why = model.ReasonOpenDispatch
			}
			nr.unmapped(rec, p.fn, p.op, p.fn, p.op, why)
			if why == model.ReasonOpenDispatch {
				// data it publishes that reaches no receiver the program states may reach one it does not state: a
				// row with no receiver, Reason OpenDispatch (as data to a topic no constant names has one, DynamicName)
				data, err := nr.payloadData(p.fn, p.op)
				if err != nil {
					return err
				}
				for _, s := range data {
					if !received(&rec.Payload, s) {
						addPayload(&rec.Payload, model.NoIndex, s, model.NoIndex, model.NoIndex, noOp, model.KeyHash{}, model.ReasonOpenDispatch)
					}
				}
			}
		}
	}
	gr.prof.Count("name match steps", names.steps)
	rows, err := u32(len(rec.CallFn))
	rec.Head.Rows = rows
	return err
}

// namespaceMembers are the callables call op of f registers by enumerating an object's members (link's EdgeKCallback
// rows of reason Reflection from the call: a module namespace object's exports, link registeredModule; a struct's
// methods, registeredMethods).
func (gr *Graph) namespaceMembers(f *fnInfo, op model.OpIx) map[uint32]bool {
	out := map[uint32]bool{}
	gr.Fwd.Edges(f.value(uint32(op)), graphaccess.FamLink, func(k uint32) {
		if gr.Fwd.Kind[k] == model.EdgeKCallback && gr.Fwd.Reason[k] == model.ReasonReflection {
			out[gr.Fwd.To[k]] = true
		}
	})
	return out
}

// objectMemberKeys are the keys an object literal handed to call op of f writes callable h under (link
// registeredObject: a registration enumerating an object of functions registers each under its key): the stored
// field writes of the object literals the call's arguments are, and of the object literals written into their
// members, whose value makes h (its creation row), by the written field's name.
func (gr *Graph) objectMemberKeys(f *fnInfo, op model.OpIx, h uint32) []string {
	b := f.b
	o := &b.Ops
	nops := uint32(len(o.Kind))
	var objs []uint32
	seen := map[uint32]bool{}
	push := func(x uint32) {
		if x < nops && o.Kind[x] == model.OpConstructObject && !seen[x] {
			seen[x] = true
			objs = append(objs, x)
		}
	}
	for _, a := range b.Operands[o.Extra[op].Off : o.Extra[op].Off+o.Extra[op].N] {
		push(uint32(a))
	}
	var out []string
	for n := 0; n < len(objs); n++ {
		x := objs[n]
		for j, k := range o.Kind {
			if k != model.OpFieldWrite || uint32(o.A[j]) != x || uint32(o.C[j]) >= nops {
				continue
			}
			v := uint32(o.C[j])
			push(v)
			made := false
			gr.Fwd.Edges(f.value(v), graphaccess.FamLink, func(e uint32) {
				made = made || gr.Fwd.Kind[e] == model.EdgeKStatic && gr.Fwd.Aux[e]&model.AuxCreation != 0 && gr.Fwd.To[e] == h
			})
			if s := uint32(o.B[j]); made && s < uint32(len(b.Syms.Name)) && b.Syms.Name[s] != model.NoStr {
				if name := b.Strings.At(b.Syms.Name[s]); !slices.Contains(out, name) {
					out = append(out, name)
				}
			}
		}
	}
	return out
}

// received reports whether a payload row of p delivers data s to a receiver.
func received(p *model.NetworkPayloads, s operandSite) bool {
	for k := range p.Fn {
		if p.Fn[k] == s.fn && p.Op[k] == s.op && p.Slot[k] == s.slot && p.Recv[k] != model.NoIndex {
			return true
		}
	}
	return false
}

// callablesByPath are the repository callables the generation holds facts of, by the name their unit declares them
// under (a Python function's module-qualified path: "app.tasks.add"), which an invocation by import path names
// (EffectCallablePath).
func (gr *Graph) callablesByPath(ctx context.Context) (map[string][]uint32, error) {
	out := map[string][]uint32{}
	for c, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		_, _, name, err := gr.callableNames(ctx, uint32(c))
		if err != nil {
			return nil, err
		}
		out[name] = append(out[name], uint32(c))
	}
	return out, nil
}

// funcValued reports whether value node n is a function value: a function or method reference, a closure, a value of
// a function type, or one converted to an interface.
func (gr *Graph) funcValued(n uint32) bool {
	f, i, ok := gr.opOf(n)
	if !ok {
		return false
	}
	o := &f.b.Ops
	for steps := 0; steps < len(o.Kind) && o.Kind[i] == model.OpConvert && uint32(o.A[i]) < uint32(len(o.Kind)); steps++ {
		i = uint32(o.A[i])
	}
	if k := o.Kind[i]; k == model.OpFuncRef || k == model.OpClosure {
		return true
	}
	t, ty := o.Type[i], &f.b.Types
	return t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypeFunc
}

// topicForm is how a subscription's texts match a publication's topic.
type topicForm uint8

// Topic forms.
const (
	topicExact  topicForm = iota // the same text
	topicGlob                    // a glob matching it (path.Match: EffectPattern)
	topicPrefix                  // a prefix of it (EffectTopicPrefix: asynq's ServeMux pattern)
)

// roleForms are the roles naming a subscription's texts that match otherwise than by equality.
var roleForms = map[model.EffectRole]topicForm{model.EffectPattern: topicGlob, model.EffectTopicPrefix: topicPrefix}

// topicMatches reports whether a publication to one of topics reaches a subscription to one of subs, whose texts
// match as form says.
func topicMatches(topics, subs []string, form topicForm) bool {
	for _, t := range topics {
		for _, s := range subs {
			switch form {
			case topicExact:
				if s == t {
					return true
				}
			case topicGlob:
				if ok, err := path.Match(s, t); err == nil && ok {
					return true
				}
			case topicPrefix:
				if strings.HasPrefix(t, s) {
					return true
				}
			}
		}
	}
	return false
}

// topicCallRows is one call of f whose effect rows give a topic or a pattern: its operand slots (each with the member
// of the operand the topic is, NoStr: the operand itself), whether it publishes (a Publish label), how the slots'
// texts match (a subscription's), whether they name a function by its import path (EffectCallablePath: an
// invocation's), the role naming its handlers' own names as its default (EffectRoleInvalid: none), and the catalogue
// package of the rule naming its first topic or name role (its protocol's: Catalog.Protocol).
type topicCallRows struct {
	op      model.OpIx
	slots   []topicSlot
	publish bool
	form    topicForm
	byPath  bool
	named   model.EffectRole
	fw      model.FrameworkID
	fwSet   bool
}

// topicSlot is an operand slot naming a topic, and the member of it that does (NoStr: the operand itself); slot
// NoIndex: field is the topic itself, a constant the call's rule states.
type topicSlot struct {
	slot  uint32
	field model.StrIx
}

// topicCalls are the calls of f with a topic or pattern operand, in op order.
func topicCalls(f *fnInfo) []topicCallRows {
	e := &f.x.Effects
	at := map[model.OpIx]*topicCallRows{}
	var order []model.OpIx
	for r, c := range e.Call {
		role := e.Role[r]
		named := role == model.EffectHandlerName || role == model.EffectHandlerPath
		texted := role == model.EffectTopic || role == model.EffectPattern || role == model.EffectTopicPrefix || role == model.EffectCallablePath
		if !texted && !named && e.Label[r] != model.LabelPublish {
			continue
		}
		tc, ok := at[c]
		if !ok {
			tc = &topicCallRows{op: c}
			at[c] = tc
			order = append(order, c)
		}
		tc.publish = tc.publish || e.Label[r] == model.LabelPublish
		if named {
			tc.named = role
		}
		if (texted || named) && !tc.fwSet {
			tc.fw, tc.fwSet = e.Framework[r], true
		}
		if texted && (e.Operand[r] != model.NoIndex || e.Field[r] != model.NoStr) { // an operand, or the rule's constant
			if form, ok := roleForms[role]; ok {
				tc.form = form
			}
			tc.byPath = tc.byPath || role == model.EffectCallablePath
			s := topicSlot{slot: e.Operand[r], field: e.Field[r]}
			if !slices.Contains(tc.slots, s) {
				tc.slots = append(tc.slots, s)
			}
		}
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	var out []topicCallRows
	for _, c := range order {
		if len(at[c].slots) > 0 || at[c].named != model.EffectRoleInvalid {
			out = append(out, *at[c])
		}
	}
	return out
}

// receivingCall is a call of f its rule states returns a value from outside of one source (an EndResult row: a
// message, a request's body), with the member of it the payload is (zero: none stated).
type receivingCall struct {
	op     model.OpIx
	member model.KeyHash
}

// receivingCalls are f's calls returning a value from outside of source src, in op order.
func receivingCalls(f *fnInfo, src model.InputSource) []receivingCall {
	l := &f.x.Library
	var out []receivingCall
	for n := range l.Call {
		if l.End[n] != model.EndResult || l.Pass[n] != model.PassExternal || l.Source[n] != src {
			continue
		}
		var member model.KeyHash
		if l.Flags[n]&model.LibFieldPath != 0 {
			member = l.Field[n]
		}
		if k := len(out); k == 0 || out[k-1].op != l.Call[n] {
			out = append(out, receivingCall{op: l.Call[n], member: member})
		}
	}
	return out
}

// resultCall is the call whose result value node n is (n's own op, or the call an Extract of slot 0 takes); NoIndex
// for any other node.
func (gr *Graph) resultCall(n uint32) uint32 {
	g, op, ok := gr.opOf(n)
	if !ok {
		return model.NoIndex
	}
	if o := &g.b.Ops; o.Kind[op] == model.OpExtract && o.B[op] == 0 && int(o.A[op]) < len(o.Kind) {
		return g.value(uint32(o.A[op]))
	}
	return model.NoIndex
}
