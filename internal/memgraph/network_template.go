package memgraph

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Endpoint templates and hubs. A client call's request is read in the callable the call is in, never
// per chain of callers: its URL and method are templates whose holes are the callable's parameters (or members of
// them), and a request object that is a parameter is a hole of its own. A callable whose template has holes is a hub:
// each of its call sites fills the holes with what that site passes, read in the site's own callable the same way.
// A site whose filling adds constant text (or a method) names the endpoint there and, while holes remain, its own
// callable is a hub in turn; a site that adds none leaves the endpoint where it stands, its holes values. So each
// callable's templates are read once and each call site fills them once.

// methodTok is a request's method in a template: a method (MethodAny when not known), or a hole (the parameter at,
// or that member of it, of callable fn); rule is the method the client call's rule states when the request states
// none (an absent member).
type methodTok struct {
	m      model.RequestMethod
	rule   model.RequestMethod
	hole   bool
	fn     uint32
	at     model.OpIx
	member string
}

// reqTmpl is one way a request a client call sends is made, in one callable: its URL and method templates, or, when
// whole, the request object is the hole at (a parameter of callable fn): what a call site passes is the request.
type reqTmpl struct {
	url    texpr
	method methodTok
	whole  bool
	fn     uint32
	at     model.OpIx
}

// holed reports whether t has a hole a call site fills.
func (nr *networkRun) holed(t reqTmpl) bool {
	return t.whole || t.method.hole || nr.ex.flagsOf(t.url).holed
}

// unfilled is t with every hole a value: no call site fills it (no caller adds constant text, or there is none).
func (nr *networkRun) unfilled(t reqTmpl) ctxRequest {
	m := t.method.m
	if t.method.hole {
		m = model.MethodAny
	}
	return ctxRequest{method: m, url: nr.ex.unfilled(t.url)}
}

// key is t's identity.
func (t reqTmpl) key() string {
	if t.whole {
		return "whole:" + strconv.FormatUint(uint64(t.fn), 10) + "." + strconv.FormatUint(uint64(t.at), 10)
	}
	m := t.method.m.String()
	if t.method.hole {
		m = "hole:" + strconv.FormatUint(uint64(t.method.fn), 10) + "." + strconv.FormatUint(uint64(t.method.at), 10) + "." + t.method.member
	}
	return m + "|" + strconv.FormatUint(uint64(t.url), 10)
}

// isHole reports whether node n of answer res is a hole: a parameter of the question's start callable the answer
// ends at (queries endpoint-parts and endpoint-origins: their end "hole").
func (gr *Graph) isHole(res *Result, n uint32) bool {
	return gr.Kinds[n] == KindValue && gr.Op[n] == model.OpParam && slices.Contains(res.Ends[n], "hole")
}

// isHoleEnd is isHole over a start's answer read from a relation (startPaths).
func (gr *Graph) isHoleEnd(sp *startPaths, n uint32) bool {
	return gr.Kinds[n] == KindValue && gr.Op[n] == model.OpParam && slices.Contains(sp.ends[n], "hole")
}

// argAt is the value call site site passes for the parameter whose OpParam op is at, of callable fn; false when the
// site binds nothing to it (it passes fewer arguments, or is no call of fn).
func (gr *Graph) argAt(site, fn uint32, at model.OpIx) (uint32, bool) {
	if int(fn) >= len(gr.fns) || gr.fns[fn] == nil {
		return 0, false
	}
	p := gr.fns[fn].value(uint32(at))
	arg, found := uint32(0), false
	gr.eachEdge(&gr.Rev, p, FamArg, func(a *Adj, k uint32) {
		if !found && a.Slot[k] == site {
			arg, found = a.To[k], true
		}
	})
	return arg, found
}

// callSites are the call sites that call callable fn through a stored call row, ascending.
func (gr *Graph) callSites(fn uint32) []uint32 {
	var out []uint32
	gr.Rev.Edges(fn, graphaccess.FamLink, func(k uint32) {
		site := gr.Rev.To[k]
		if gr.Kinds[site] == KindValue && gr.Op[site] == model.OpCall && slices.Contains(callEdgeKinds, gr.Rev.Kind[k]) {
			out = append(out, site)
		}
	})
	slices.Sort(out)
	return slices.Compact(out)
}

// callEdgeKinds are the link row kinds of a call's row to its callee (common.json "call-edge-kinds").
var callEdgeKinds = []model.EdgeKind{model.EdgeKStatic, model.EdgeKInterface, model.EdgeKFuncValue, model.EdgeKCallback,
	model.EdgeKReflect, model.EdgeKLinked}

// liveParam reports whether the parameter whose OpParam op is at, of callable fn, is a hole: some call site of fn
// passes for it a text with constant text, or one holding a hole of its own callable (a hub passing its own
// parameter through, live in turn). A parameter no caller fills with text reads as a value, so the ways a text is
// made over it collapse (a text built in n branches over two such parameters is one text, not 2^n). A parameter on a
// cycle of hubs being decided is not live through that cycle.
func (nr *networkRun) liveParam(fn uint32, at model.OpIx) (bool, error) {
	k := [2]uint32{fn, uint32(at)}
	if live, ok := nr.live[k]; ok {
		return live, nil
	}
	nr.live[k] = false // on the cycle being decided
	// the texts every site passes, asked as one relation
	if err := nr.askArgs(fn, []model.OpIx{at}); err != nil {
		return false, err
	}
	for _, s := range nr.gr.callSites(fn) {
		arg, ok := nr.gr.argAt(s, fn, at)
		if !ok {
			continue
		}
		e, err := nr.text(arg)
		if err != nil {
			return false, err
		}
		if f := nr.ex.flagsOf(e); f.constant || f.holed {
			nr.live[k] = true
			return true, nil
		}
	}
	return false, nil
}

// fillShape is shape e filled at call site site, in the site's callable: each hole takes the shape of what the site
// passes for it (or that member of it); a hole the site binds nothing to is a value. constant reports whether a hole
// took constant text.
func (nr *networkRun) fillShape(e texpr, site uint32) (texpr, bool, error) {
	constant := false
	r, err := nr.ex.subst(e, func(h *exprNode) (texpr, error) {
		s, err := nr.holeShape(h.fn, h.at, h.member, site)
		if err != nil {
			return 0, err
		}
		constant = constant || nr.ex.flagsOf(s).constant
		return s, nil
	}, map[texpr]texpr{})
	return r, constant, err
}

// holeShape is the shape of what call site site passes for the hole at (with member) of callable fn.
func (nr *networkRun) holeShape(fn uint32, at model.OpIx, member string, site uint32) (texpr, error) {
	arg, ok := nr.gr.argAt(site, fn, at)
	if !ok {
		return valueText, nil
	}
	switch member {
	case "":
		return nr.text(arg)
	case pointeeMember:
		return nr.pointeeText(arg)
	}
	vas, err := nr.memberAlts(arg, member, map[uint32]bool{})
	if err != nil {
		return 0, err
	}
	var alts []texpr
	for _, va := range vas {
		t, err := nr.texts(va)
		if err != nil {
			return 0, err
		}
		alts = append(alts, t)
	}
	if t := nr.ex.join(alts...); t != noWay {
		return t, nil
	}
	return valueText, nil // no way of making the member is known: a value
}

// filledReq is one way a request template is filled at a call site, and whether the site added a constant part (a
// URL hole took constant text, a method hole a method, or the request hole a request made there).
type filledReq struct {
	t        reqTmpl
	constant bool
}

// fillReq are the ways request template t is filled at call site site, in the site's callable.
func (nr *networkRun) fillReq(t reqTmpl, site uint32) ([]filledReq, error) {
	if t.whole {
		arg, ok := nr.gr.argAt(site, t.fn, t.at)
		if !ok {
			return nil, nil
		}
		reqs, err := nr.requestsFrom(arg)
		if err != nil {
			return nil, err
		}
		out := make([]filledReq, 0, len(reqs))
		for _, r := range reqs {
			out = append(out, filledReq{t: r, constant: true})
		}
		return out, nil
	}
	url, urlConstant, err := nr.fillShape(t.url, site)
	if err != nil {
		return nil, err
	}
	type mAlt struct {
		m        methodTok
		constant bool
	}
	methods := []mAlt{{m: t.method}}
	if t.method.hole {
		methods = nil
		ms, err := nr.holeMethods(t.method, site)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			methods = append(methods, mAlt{m: m, constant: !m.hole && m.m != model.MethodAny})
		}
	}
	out := make([]filledReq, 0, len(methods))
	for _, m := range methods {
		out = append(out, filledReq{t: reqTmpl{url: url, method: m.m}, constant: urlConstant || m.constant})
	}
	return out, nil
}

// holeMethods are the ways method hole h is made at call site site: what the site passes, read as a method; an
// absent member is the rule's method.
func (nr *networkRun) holeMethods(h methodTok, site uint32) ([]methodTok, error) {
	arg, ok := nr.gr.argAt(site, h.fn, h.at)
	if !ok {
		return []methodTok{{m: h.rule, rule: h.rule}}, nil
	}
	var vas []valAlt
	switch h.member {
	case "":
		vas = []valAlt{{node: arg}}
	case pointeeMember:
		t, err := nr.pointeeText(arg)
		if err != nil {
			return nil, err
		}
		return []methodTok{nr.ex.method(t, h.rule)}, nil
	default:
		var err error
		if vas, err = nr.memberAlts(arg, h.member, map[uint32]bool{}); err != nil {
			return nil, err
		}
	}
	return nr.methodsOf(vas, h.rule)
}

// methodsOf are the methods the alternatives make, one each: an absent member is the rule's method; a text that is one hole is
// a method hole; constant text names a method; anything else is not known.
func (nr *networkRun) methodsOf(vas []valAlt, rule model.RequestMethod) ([]methodTok, error) {
	var out []methodTok
	for _, va := range vas {
		if va.absent {
			out = append(out, methodTok{m: rule, rule: rule})
			continue
		}
		t, err := nr.texts(va)
		if err != nil {
			return nil, err
		}
		out = append(out, nr.ex.method(t, rule))
	}
	return out, nil
}

// endpointGroup names one group of requests: the call the rows are named at, and the client call that sends them.
type endpointGroup struct {
	fn, sfn uint32
	op, sop model.OpIx
}

// propagate files the requests templates ts of callable x may send, named at (at, atOp) and sent by (sfn, sop): a
// template with no hole is a request there; one with holes is filled at each call site of x — a site adding a
// constant part names the request there (and propagates on from the site's callable), and when a site adds none, or
// x has no call site, the template stays a request named where it stands, its holes values. A (callable, template)
// pair already on the current chain of hubs (nr.onPath: a recursion) fills nothing more. What templates propagate
// from a callable is read once per run (propagated) and filed at each group it is reached at (file).
func (nr *networkRun) propagate(x uint32, ts []reqTmpl, at endpointGroup, groups map[endpointGroup][]ctxRequest) error {
	tr, _, err := nr.propagated(x, ts)
	if err != nil {
		return err
	}
	nr.file(tr, at, groups, map[filedAt]bool{})
	return nil
}

// propTree is what propagating templates from a callable files: in order, the requests named where the templates
// stand (req), and per call site whose filling added a constant part the site's own propagation (next, named at the
// site, op of fn).
type propTree struct {
	items []propItem
}

// propItem is one item of a propTree: a request (next nil), or a call site's propagation.
type propItem struct {
	req  ctxRequest
	next *propTree
	fn   uint32
	op   model.OpIx
}

// filedAt is a propagation filed at a group (file).
type filedAt struct {
	tr *propTree
	at endpointGroup
}

// propagated is what templates ts of callable x propagate (propagate), and whether it met a (callable, template) pair
// already on the chain of hubs (cyclic): a propagation that met none is the same on every chain that reaches it, so
// it is kept (nr.props) and read once per run (never once per chain of callers); one that met one
// depends on the chain and is read anew.
func (nr *networkRun) propagated(x uint32, ts []reqTmpl) (*propTree, bool, error) {
	ts = uniqueReqs(ts)
	var key strings.Builder
	key.WriteString(strconv.FormatUint(uint64(x), 10))
	for _, t := range ts {
		key.WriteString("\n")
		key.WriteString(t.key())
	}
	if tr, ok := nr.props[key.String()]; ok {
		return tr, false, nil
	}
	tr := &propTree{}
	cyclic := false
	var holed []reqTmpl
	for _, t := range ts {
		if !nr.holed(t) {
			tr.items = append(tr.items, propItem{req: nr.unfilled(t)})
			continue
		}
		holed = append(holed, t)
	}
	if len(holed) == 0 {
		nr.props[key.String()] = tr
		return tr, false, nil
	}
	sites := nr.gr.callSites(x)
	stays := len(sites) == 0
	// the texts every site passes for the templates' holes, asked as one relation before the sites fill them
	var ats []model.OpIx
	for _, t := range holed {
		if !t.whole {
			ats = nr.ex.wholeHoles(t.url, x, ats)
			if t.method.hole && t.method.fn == x && t.method.member == "" {
				ats = append(ats, t.method.at)
			}
		}
	}
	slices.Sort(ats)
	if err := nr.askArgs(x, slices.Compact(ats)); err != nil {
		return nil, false, err
	}
	for _, t := range holed {
		k := strconv.FormatUint(uint64(x), 10) + "/" + t.key()
		if nr.onPath[k] {
			stays, cyclic = true, true
			continue
		}
		nr.onPath[k] = true
		for _, s := range sites {
			if err := nr.ctx.Err(); err != nil {
				return nil, false, err
			}
			nr.fills++
			filled, err := nr.fillReq(t, s)
			if err != nil {
				return nil, false, err
			}
			var on []reqTmpl
			for _, f := range filled {
				if f.constant {
					on = append(on, f.t)
				} else {
					stays = true
				}
			}
			if len(filled) == 0 {
				stays = true
			}
			if len(on) > 0 {
				_, op, ok := nr.gr.opOf(s)
				if !ok {
					continue
				}
				next, cyc, err := nr.propagated(nr.gr.Owner[s], on)
				if err != nil {
					return nil, false, err
				}
				cyclic = cyclic || cyc
				tr.items = append(tr.items, propItem{next: next, fn: nr.gr.Owner[s], op: model.OpIx(op)})
			}
		}
		delete(nr.onPath, k)
	}
	if stays {
		for _, t := range holed {
			if t.whole {
				// the request object is a parameter no call site fills with a request a call made: which request
				// is sent is not known, never "no request" (matchGroup: unmapped NoPointsTo)
				tr.items = append(tr.items, propItem{req: ctxRequest{unknown: true}})
				continue
			}
			tr.items = append(tr.items, propItem{req: nr.unfilled(t)})
		}
	}
	if !cyclic {
		nr.props[key.String()] = tr
	}
	return tr, cyclic, nil
}

// file appends propagation tr's requests to groups: its own at group at, each site's at the site's group (sent by
// at's client call). A propagation kept for the run filed at a group again adds nothing (filed: matchGroups reads a
// group's requests once each, in their first order), so it is filed once per group.
func (nr *networkRun) file(tr *propTree, at endpointGroup, groups map[endpointGroup][]ctxRequest, filed map[filedAt]bool) {
	for _, it := range tr.items {
		if it.next == nil {
			groups[at] = append(groups[at], it.req)
			continue
		}
		next := endpointGroup{fn: it.fn, op: it.op, sfn: at.sfn, sop: at.sop}
		if k := (filedAt{it.next, next}); !filed[k] {
			filed[k] = true
			nr.file(it.next, next, groups, filed)
		}
	}
}

// uniqueReqs are ts with equal templates kept once, in their first order.
func uniqueReqs(ts []reqTmpl) []reqTmpl {
	seen := map[string]bool{}
	var out []reqTmpl
	for _, t := range ts {
		if k := t.key(); !seen[k] {
			seen[k] = true
			out = append(out, t)
		}
	}
	return out
}
