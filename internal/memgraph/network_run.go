package memgraph

import (
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// NetworkCode is the version of the code computing the network run (the reader's code, as WiringCode): it names the
// stored network record (store.GenNetworkName).
func NetworkCode() [32]byte { return reachCode }

// NetworkRun is the generation's network run at repository scope, made once when the generation is
// published, over the held generation that holds its wiring record (the routes' full paths and handlers):
//   - its client calls: every call an effect row labelled Network gives a URL (EffectURL) or a request
//     (EffectRequest: the request's URL and method are those of the call that made it, found by the request
//     value's origins — never by name; a builder step, a call given a request that returns it extended and sends
//     nothing, stands for the request it is given: builderCall);
//   - per client call, its request templates, read in the call's own callable (network_template.go): its URL as text
//     parts (queries/endpoint-parts.json) and its method (the rule's constant, a constant operand, or a constant
//     member of the object the operand is, wherever its origins find it made in the callable or a callee that
//     returns it, a member copied in from another object read the same way; else not known, MethodAny), a value the
//     callable receives a hole;
//   - a template with holes filled at each call site of its callable, the site's own values read the same way: a site
//     adding a constant part names the request there and fills on from its own callable, and a site adding none
//     leaves it named where it stands, its holes values — each callable read once, each site filled once, never a
//     chain of callers;
//   - each named group matched on its own, its rows naming the call and the client call that sends the request
//     (network_rows.go);
//   - matched against every route of the held wiring (each full path, its method, its handler callables) by the one
//     normaliser and matcher (network_match.go): Constant and Template rows; Suffix rows only for a group with no
//     Constant or Template row; a group whose path has no constant segment gets no row (unmapped, DynamicName), a
//     call sending a request whose making call its origins do not reach is unmapped (NoPointsTo), a group nothing
//     serves is unmapped with no reason (ReasonInvalid) when every route registration of the program is known, else
//     OpenDispatch (routes, registrationsUnknown).
//
// Every row is a candidate (another program may serve or send the request); nothing states the host (HostUnknown).
func (gr *Graph) NetworkRun(ctx context.Context) (_ *model.NetworkRecord, err error) {
	parts, err := Query("endpoint-parts")
	if err != nil {
		return nil, err
	}
	origins, err := Query("endpoint-origins")
	if err != nil {
		return nil, err
	}
	nr := newNetworkRun(ctx, gr, parts, origins)
	defer func() { err = cmpErr(err, nr.drop()) }()
	own, err := gr.networkOwnOf(ctx)
	if err != nil {
		return nil, err
	}
	// its portions, its reading's tables and its record are the run's own (run_charge.go), charged to the unit after
	// each phase and every 1,024 callables read, and returned when it returns; the readings in progress are charged as
	// they start and end (text)
	held := gr.newRunCharge()
	defer func() { err = cmpErr(err, held.release()) }()
	charge := func() error { return held.set(heapBytes(own) + nr.ownBytes()) }
	nr.reading = gr.newRunCharge()
	defer func() { err = cmpErr(err, nr.reading.release()) }()
	if err := charge(); err != nil {
		return nil, err
	}
	endPrefetch := gr.phase("origins")
	err = nr.prefetchClients(own)
	endPrefetch()
	if err == nil {
		err = charge()
	}
	if err != nil {
		return nil, err
	}
	endRoutes := gr.phase("routes")
	routes, open := nr.routes()
	endRoutes()
	if !open && own.clients > 0 {
		// a route may also be registered where the program's registrations are not known (network_namegaps.go)
		endUnknown := gr.phase("registrations unknown")
		open, err = gr.registrationsUnknown(ctx, nil, nil)
		endUnknown()
		if err != nil {
			return nil, err
		}
	}
	nr.routesOpen = open
	if gr.wiring.rec == nil {
		nr.routesLost = gr.wiring.absent
	}
	nr.match = newShapeMatcher(nr.ex, routes) // the routes' tries, built once: every client call's requests read through them
	rec := &model.NetworkRecord{}
	prog := gr.progress(ctx, "client calls", len(gr.fns))
	for c := range gr.fns {
		if err := prog.Item(gr.callableItem(ctx, uint32(c))); err != nil {
			return nil, err
		}
		if c%1024 == 0 {
			if err := charge(); err != nil {
				return nil, err
			}
		}
		f := gr.fns[c]
		if f == nil || f.absent {
			continue
		}
		for _, call := range own.client[uint32(c)] { // clientCalls(f), from its unit's portion (network_portions.go)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			endRequests := gr.phase("requests")
			ts, err := nr.requests(f, call)
			endRequests()
			if err != nil {
				return nil, err
			}
			if len(ts) == 0 {
				nr.unmapped(rec, uint32(c), call, uint32(c), call, model.ReasonNoPointsTo)
				continue
			}
			at := endpointGroup{fn: uint32(c), op: call, sfn: uint32(c), sop: call}
			groups := map[endpointGroup][]ctxRequest{}
			endPropagate := gr.phase("propagate")
			err = nr.propagate(uint32(c), ts, at, groups)
			endPropagate()
			if err != nil {
				return nil, err
			}
			endMatch := gr.phase("match")
			nr.matchGroups(rec, groups, routes)
			endMatch()
		}
	}
	gr.prof.Count("route match steps", nr.ex.matchSteps)
	gr.prof.Count("template fills", nr.fills)
	gr.prof.Count("origin relations", nr.waves)
	gr.prof.Count("origins asked late", nr.late)
	gr.prof.Count("parts relations", nr.partsWaves)
	gr.prof.Count("parts asked late", nr.partsLate)
	rec.Head.Rows = uint32(len(rec.CallFn))
	// the record, charged with what the run holds until it returns (its unit's payload phases add to it, and it
	// stores it at once)
	if err := held.set(heapBytes(own) + nr.ownBytes() + heapBytes(rec)); err != nil {
		return nil, err
	}
	return rec, nil
}

// networkRun is one network run's state: its parameter-bounded questions, its text shapes and the shape already read
// per node, and per parameter whether it is a hole.
type networkRun struct {
	gr      *Graph
	parts   *Desc
	origins *Desc
	ctx     context.Context
	ex      *exprArena
	read    map[uint32]texpr
	live    map[[2]uint32]bool // per parameter (callable, OpParam op), whether it is a hole (liveParam)
	// building are the builder steps (callable, call op) whose given request's templates are being read
	// (requestsFrom): a step its own request's origins reach again adds nothing
	building map[[2]uint32]bool
	reqsFrom map[uint32][]reqTmpl // requestsFrom's templates, read with no builder step being read
	// share holds the sub-query tabulations of the run's questions (parts, origins): a callee decided for one
	// question is decided for every later one, each answering as alone
	share *SubShare
	// routesOpen: not every route registration of the program is known (routes, registrationsUnknown): a request no
	// listed route serves is unmapped OpenDispatch, never "no route"
	routesOpen bool
	// routesLost is the wiring record's Absent reason where its run failed alone at publication: no route is
	// held, so a request no route serves is unmapped for that reason, never "no route" nor OpenDispatch
	routesLost model.Reason
	// match matches request shapes to the routes through their tries (network_routetrie.go)
	match *shapeMatcher
	// members are the member searches' shared answers (memberAlts; nil: every search computed whole,
	// Graph.SearchWhole); memberCuts counts the searches cut as a cycle (an object copied into itself)
	members    map[memberSearch][]valAlt
	memberCuts int64
	// held are the origins question's answers the run reads (originPaths): the publication's, shared by its network
	// phases (HoldNetworkOrigins), or the run's own, returned when it ends (owned)
	held  *netOrigins
	owned bool
	// waves counts the relations asked ahead of the reading (prefetch), late the starts the reading asked that no
	// prefetched relation held, each asked as a relation of its own
	waves, late int64
	// fills counts the request templates filled at a call site (propagate: fillReq)
	fills int64
	// props are the propagations read, by callable and templates, each the same on every chain of hubs reaching it
	// (propagated); onPath the (callable, template) pairs on the chain of hubs being read
	props  map[string]*propTree
	onPath map[string]bool
	// partsWaves counts the parts relations asked (askParts), partsLate the text values read that none held, each
	// asked as a relation of its own
	partsWaves, partsLate int64
	// reading is what the text readings in progress hold (text), readingBytes their bytes
	reading      *runCharge
	readingBytes int64
}

// ownBytes is what the reading holds of its own (run_charge.go): its expressions, the texts and holes it read, its
// templates and propagations, its member searches and its routes' matcher. The origins and parts answers it holds
// are charged as they are asked (ask, askParts).
func (nr *networkRun) ownBytes() int64 {
	return heapBytes(nr.ex) + heapBytes(nr.read) + heapBytes(nr.live) + heapBytes(nr.building) + heapBytes(nr.reqsFrom) +
		heapBytes(nr.members) + heapBytes(nr.props) + heapBytes(nr.onPath) + heapBytes(nr.match)
}

// origin kinds: the paths of a request, not followed past a call making one, and of an object, followed whole.
const (
	originRequest = iota
	originObject
)

func newNetworkRun(ctx context.Context, gr *Graph, parts, origins *Desc) *networkRun {
	nr := &networkRun{gr: gr, parts: parts, origins: origins, ctx: ctx, ex: newExprArena(), read: map[uint32]texpr{},
		live: map[[2]uint32]bool{}, building: map[[2]uint32]bool{}, reqsFrom: map[uint32][]reqTmpl{}, share: unitShare(gr.charge),
		held: gr.netHeld, props: map[string]*propTree{}, onPath: map[string]bool{}}
	if nr.held == nil {
		nr.held, nr.owned = newNetOrigins(), true
	}
	if !gr.searchesWhole {
		nr.members = map[memberSearch][]valAlt{}
	}
	return nr
}

// netRoute is one route of the held wiring: its item, method, full-path segments and handler callables.
type netRoute struct {
	fn, row  uint32
	method   model.RequestMethod
	paths    [][]routeSegment
	handlers []uint32
}

// ctxRequest is one request a named group may send: its method and its URL's shape (no hole left).
type ctxRequest struct {
	method model.RequestMethod
	url    texpr
	// unknown: the request object is not known: a parameter of the sending callable no call site passes a request
	// a call made to (it passes nil, a value no call made, or the callable has no call site): method and url say
	// nothing (propagate)
	unknown bool
}

// routes are the held wiring's HTTP routes that have a full path and a handler callable; open reports whether some
// route item's path or handlers are not known: no full path, one under a prefix not decided (a router whose maker or
// mount is not stated: an unbuilt mount; a path part no constant states is a dynamic segment, which matches), or no
// handler callable. A request no listed route serves may be served by such a route.
func (nr *networkRun) routes() (out []netRoute, open bool) {
	gr := nr.gr
	w := gr.wiring.rec
	if w == nil {
		return nil, false
	}
	for x, n := range gr.wiring.node {
		if n == model.NoIndex {
			continue
		}
		aw, i, ok := gr.wiringRow(uint32(x))
		if !ok || aw.Kind[i] != model.ItemRoute || aw.Entry[i] != model.EntryHTTPRoute || aw.Join[i] == model.PathJoinInvalid && !heldRoute(aw, i) {
			continue
		}
		r := netRoute{fn: w.Fn[x], row: w.Row[x], method: aw.Method[i]}
		for _, p := range gr.wiring.full[x].texts {
			r.paths = append(r.paths, routePath(p))
		}
		r.handlers = gr.itemHandlers(n, uint32(x))
		if full := gr.wiring.full[x]; full.open != nil && full.open.kind != "dynamic_name" {
			open = true
		}
		if len(r.paths) > 0 && len(r.handlers) > 0 {
			out = append(out, r)
		} else {
			open = true
		}
	}
	return out, open
}

// clientCalls are the call ops of f an effect row labelled Network gives a URL or a request, ascending.
func clientCalls(f *fnInfo) []model.OpIx {
	e := &f.x.Effects
	seen := map[model.OpIx]bool{}
	var out []model.OpIx
	for r, c := range e.Call {
		if e.Label[r] == model.LabelNetwork && (e.Role[r] == model.EffectURL || e.Role[r] == model.EffectRequest) && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// requests are the request templates client call op call of f may send, in f: its own URL and method, or, for a call
// given a request object (EffectRequest), those of each call that made the request (requestsFrom).
func (nr *networkRun) requests(f *fnInfo, call model.OpIx) ([]reqTmpl, error) {
	e := &f.x.Effects
	var out []reqTmpl
	for r, c := range e.Call {
		if c != call || e.Role[r] != model.EffectRequest || e.Operand[r] == model.NoIndex {
			continue
		}
		v, ok := nr.operand(f, call, e.Operand[r])
		if !ok {
			continue
		}
		ts, err := nr.requestsFrom(v)
		if err != nil {
			return nil, err
		}
		out = append(out, ts...)
	}
	if hasRole(f, call, model.EffectURL) {
		ts, err := nr.request(f, call)
		if err != nil {
			return nil, err
		}
		out = append(out, ts...)
	}
	return uniqueReqs(out), nil
}

// requestsFrom are the request templates of the request object value node v, in v's callable: per call that made it
// (a call whose effect rows state a URL, whose result, or result 0 of whose tuple, v's parameter-bounded origins
// reach, in v's callable or a callee that returns it), its request, its holes filled through the sites entered; a
// parameter of v's callable the origins end at is a whole-request hole. Read with no builder step being read
// (building empty), the templates are v's alone and are read once: a request a helper is handed is filled at each of
// the helper's call sites on every chain of callers that reaches it.
func (nr *networkRun) requestsFrom(v uint32) ([]reqTmpl, error) {
	if len(nr.building) > 0 {
		return nr.readRequestsFrom(v)
	}
	if ts, ok := nr.reqsFrom[v]; ok {
		return ts, nil
	}
	ts, err := nr.readRequestsFrom(v)
	if err != nil {
		return nil, err
	}
	nr.reqsFrom[v] = ts
	return ts, nil
}

func (nr *networkRun) readRequestsFrom(v uint32) ([]reqTmpl, error) {
	gr := nr.gr
	sp, err := nr.originPaths(v, originRequest)
	if err != nil {
		return nil, fmt.Errorf("memgraph: the origins of the request at %s: %w", gr.NodeID(v), err)
	}
	var out []reqTmpl
	for _, end := range sp.paths { // the request is the making call's: not what it is made from
		if len(end.stack) == 0 && gr.isHoleEnd(sp, end.node) {
			_, op, _ := gr.opOf(end.node)
			out = append(out, reqTmpl{whole: true, fn: gr.Owner[end.node], at: model.OpIx(op)})
			continue
		}
		g, op, ok := gr.makingCall(end.node)
		if !ok {
			continue
		}
		var ts []reqTmpl
		if builderCall(g, model.OpIx(op)) {
			// a builder step's request is the one it is given, extended: that request's templates, read once per step
			// (a step whose request comes back to it through a loop adds none of its own)
			k := [2]uint32{gr.Owner[end.node], op}
			if !nr.building[k] {
				nr.building[k] = true
				ts, err = nr.requests(g, model.OpIx(op))
				delete(nr.building, k)
			}
		} else {
			ts, err = nr.request(g, model.OpIx(op))
		}
		if err != nil {
			return nil, err
		}
		for i := len(end.stack) - 1; i >= 0; i-- { // filled through the sites entered, innermost first
			var next []reqTmpl
			for _, t := range ts {
				filled, err := nr.fillReq(t, end.stack[i])
				if err != nil {
					return nil, err
				}
				for _, f := range filled {
					next = append(next, f.t)
				}
			}
			ts = uniqueReqs(next)
		}
		out = append(out, ts...)
	}
	return uniqueReqs(out), nil
}

// makingCall is the call that makes the request value node n is: a call whose effect rows state a URL, or a builder
// step (builderCall), n its result or result 0 of its tuple (http.NewRequest's (*Request, error)).
func (gr *Graph) makingCall(n uint32) (*fnInfo, uint32, bool) {
	g, op, ok := gr.opOf(n)
	if !ok {
		return nil, 0, false
	}
	if o := &g.b.Ops; o.Kind[op] == model.OpExtract && o.B[op] == 0 && int(o.A[op]) < len(o.Kind) {
		op = uint32(o.A[op])
	}
	if g.b.Ops.Kind[op] != model.OpCall || !hasRole(g, model.OpIx(op), model.EffectURL) && !builderCall(g, model.OpIx(op)) {
		return nil, 0, false
	}
	return g, op, true
}

// builderCall reports whether call op c of f is a step of a request builder: it is given a request (an EffectRequest
// row with an operand) and sends nothing (no row of it is labelled Network), so the request it returns is the one it
// is given, extended (reqwest's RequestBuilder::body: the body its EffectData row names).
func builderCall(f *fnInfo, c model.OpIx) bool {
	e := &f.x.Effects
	given := false
	for r, x := range e.Call {
		if x != c {
			continue
		}
		if e.Label[r] == model.LabelNetwork {
			return false
		}
		given = given || e.Role[r] == model.EffectRequest && e.Operand[r] != model.NoIndex
	}
	return given
}

// makesRequest reports whether value node n is a request a call makes (makingCall).
func (gr *Graph) makesRequest(n uint32) bool {
	_, _, ok := gr.makingCall(n)
	return ok
}

// hasRole reports whether call op c of f has an effect row of role r with an operand.
func hasRole(f *fnInfo, c model.OpIx, r model.EffectRole) bool {
	e := &f.x.Effects
	for k, x := range e.Call {
		if x == c && e.Role[k] == r && e.Operand[k] != model.NoIndex {
			return true
		}
	}
	return false
}

// request are the request templates call op c of f states with its own EffectURL and EffectMethod rows, in f: the one
// template of its URL (exprArena.join) with each method it is made with, the method not known (MethodAny) when the
// call states none.
func (nr *networkRun) request(f *fnInfo, c model.OpIx) ([]reqTmpl, error) {
	e := &f.x.Effects
	var urls []texpr
	var methods []methodTok
	for r, x := range e.Call {
		if x != c {
			continue
		}
		if e.Role[r] == model.EffectURL {
			alts, err := nr.valueAlts(f, c, e.Operand[r], e.Field[r])
			if err != nil {
				return nil, err
			}
			for _, va := range alts {
				t, err := nr.texts(va)
				if err != nil {
					return nil, err
				}
				urls = append(urls, t)
			}
		}
		if e.Role[r] == model.EffectMethod {
			rule := e.Method[r]
			if rule == model.MethodInvalid {
				rule = model.MethodAny
			}
			if e.Operand[r] == model.NoIndex {
				methods = append(methods, methodTok{m: rule, rule: rule})
				continue
			}
			alts, err := nr.valueAlts(f, c, e.Operand[r], e.Field[r])
			if err != nil {
				return nil, err
			}
			ms, err := nr.methodsOf(alts, rule)
			if err != nil {
				return nil, err
			}
			methods = append(methods, ms...)
		}
	}
	if len(methods) == 0 {
		methods = []methodTok{{m: model.MethodAny, rule: model.MethodAny}}
	}
	url := nr.ex.join(urls...)
	if url == noWay {
		return nil, nil
	}
	out := make([]reqTmpl, 0, len(methods))
	for _, m := range methods {
		out = append(out, reqTmpl{url: url, method: m})
	}
	return uniqueReqs(out), nil
}

// operand is the value node of operand slot s of call op c of f.
func (nr *networkRun) operand(f *fnInfo, c model.OpIx, s uint32) (uint32, bool) {
	v, ok := f.b.CallOperand(c, s)
	if !ok || int(v) >= len(f.b.Ops.Kind) {
		return 0, false
	}
	return f.value(uint32(v)), true
}
