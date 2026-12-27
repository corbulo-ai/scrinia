package memgraph

import (
	"slices"
	"sort"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The network run's rows: a client call's requests grouped by the call that names them (network_template.go), each
// group matched to the routes on its own (network_match.go's matcher) and appended to the record.

// matchGroups matches each named group of groups to routes, in the order of the call naming it, and appends its rows
// to rec: its rows name that call as the client call and the client call that sends the request.
func (nr *networkRun) matchGroups(rec *model.NetworkRecord, groups map[endpointGroup][]ctxRequest, routes []netRoute) {
	keys := make([]endpointGroup, 0, len(groups))
	for g := range groups {
		keys = append(keys, g)
	}
	slices.SortFunc(keys, func(a, b endpointGroup) int {
		if a.fn != b.fn {
			return int(a.fn) - int(b.fn)
		}
		return int(a.op) - int(b.op)
	})
	for _, g := range keys {
		nr.matchGroup(rec, g.fn, g.op, g.sfn, g.sop, uniqueCtxRequests(groups[g]), routes, nr.match)
	}
}

// uniqueCtxRequests are reqs with equal requests kept once, in their first order.
func uniqueCtxRequests(reqs []ctxRequest) []ctxRequest {
	seen := map[string]bool{}
	var out []ctxRequest
	for _, r := range reqs {
		if k := strconv.FormatUint(uint64(r.url), 10) + "/" + r.method.String() + "/" + strconv.FormatBool(r.unknown); !seen[k] {
			seen[k] = true
			out = append(out, r)
		}
	}
	return out
}

// unmapped appends an unmapped row: the client call (fn, op) sent by call (sfn, sop), and why.
func (nr *networkRun) unmapped(rec *model.NetworkRecord, fn uint32, op model.OpIx, sfn uint32, sop model.OpIx, why model.Reason) {
	rec.UnmappedFn, rec.UnmappedOp, rec.UnmappedReason = append(rec.UnmappedFn, fn), append(rec.UnmappedOp, op), append(rec.UnmappedReason, why)
	rec.UnmappedSentFn, rec.UnmappedSentOp = append(rec.UnmappedSentFn, sfn), append(rec.UnmappedSentOp, sop)
}

// matchGroup matches one calling context's requests, named at client call (fn, op) and sent by call (sfn, sop), to
// routes (matched through m, their tries): its Constant and Template rows, else its Suffix rows, else one unmapped
// row; and an unmapped row NoPointsTo beside them where a request of the group is not known (ctxRequest.unknown).
func (nr *networkRun) matchGroup(rec *model.NetworkRecord, fn uint32, op model.OpIx, sfn uint32, sop model.OpIx, reqs []ctxRequest, routes []netRoute,
	m *shapeMatcher) {
	type key struct {
		route   int
		handler uint32
		method  model.RequestMethod
	}
	found := map[key]model.MatchForm{}
	constant := false
	unknown := slices.ContainsFunc(reqs, func(r ctxRequest) bool { return r.unknown })
	try := func(suffix bool) {
		for _, req := range reqs {
			if req.unknown || !hasConstantPath(nr.ex, req.url) {
				continue
			}
			constant = true
			take := func(ri, _ int, form model.MatchForm) {
				r := routes[ri]
				if !methodMatches(req.method, r.method) {
					return
				}
				for _, h := range r.handlers {
					k := key{ri, h, req.method}
					if old, ok := found[k]; !ok || form < old {
						found[k] = form
					}
				}
			}
			if !suffix {
				m.whole(req.url, take)
				continue
			}
			// a suffix is a path's match only where it does not match from the start
			whole := map[[2]int]bool{}
			m.whole(req.url, func(ri, pi int, _ model.MatchForm) { whole[[2]int{ri, pi}] = true })
			m.suffix(req.url, func(ri, pi int, form model.MatchForm) {
				if !whole[[2]int{ri, pi}] {
					take(ri, pi, form)
				}
			})
		}
	}
	try(false)
	if len(found) == 0 {
		try(true)
	}
	if unknown {
		// a request of the group is not known: whatever else matches, which route serves it is not known
		nr.unmapped(rec, fn, op, sfn, sop, model.ReasonNoPointsTo)
	}
	if len(found) == 0 {
		why := model.ReasonInvalid
		switch {
		case unknown:
			return
		case !constant:
			why = model.ReasonDynamicName
		case nr.routesLost != model.ReasonInvalid:
			why = nr.routesLost // no route is known: the wiring record is Absent
		case nr.routesOpen:
			why = model.ReasonOpenDispatch // a route the program's known registrations do not list may serve it
		}
		nr.unmapped(rec, fn, op, sfn, sop, why)
		return
	}
	keys := make([]key, 0, len(found))
	for k := range found {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.route != b.route {
			return a.route < b.route
		}
		if a.handler != b.handler {
			return a.handler < b.handler
		}
		return a.method < b.method
	})
	for _, k := range keys {
		r := routes[k.route]
		rec.CallFn, rec.CallOp = append(rec.CallFn, fn), append(rec.CallOp, op)
		rec.SentFn, rec.SentOp = append(rec.SentFn, sfn), append(rec.SentOp, sop)
		rec.RouteFn, rec.RouteRow, rec.Handler = append(rec.RouteFn, r.fn), append(rec.RouteRow, r.row), append(rec.Handler, k.handler)
		rec.Match, rec.Host, rec.Method = append(rec.Match, found[k]), append(rec.Host, model.HostUnknown), append(rec.Method, k.method)
	}
}
