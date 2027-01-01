package memgraph

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// WiringCode is the version of the code that computes the wiring run (this package's non-test sources, as
// ReachCode): it names the stored wiring record (store.GenWiringName), so a record another version computed is never
// read.
func WiringCode() [32]byte { return reachCode }

// The break kinds the wiring run states itself (the trajectories' own are the written queries' break kinds).
const (
	wiringNotModelled  = "not_modelled"    // the router or handler is an object no catalogue maker makes, or a form with no stored rows
	wiringNoStoredHop  = "no_stored_hop"   // an item names an operand the held graph has no edge to
	wiringOpenCallers  = "open_caller_set" // the router is a parameter of an entry: callers outside the repository supply it
	wiringUsesUnread   = "absent"          // where the generation's routers go was not read (routerUses, RouterUsesWork)
	wiringRouterAbsent = "absent"          // the callable holding the item has no across facts
)

// wiringAnswer is what one trajectory answer says about a wiring item: the makers it ends at, the callables it
// names, and its completeness.
type wiringAnswer struct {
	makers    []uint32 // the maker items (wiring nodes), ascending
	callables []uint32 // the callables a function-value end names (call-layer nodes), ascending
	compl     model.Completeness
	reason    model.Reason
	kind      string
}

// noneEnds are the ends of a router-values trajectory that name nothing and leave it closed: a parameter of a
// function nobody calls, a nil value, a value of code no path reaches (never computed: no router comes from it).
var noneEnds = map[string]bool{"no_caller": true, "zero_value": true, "unreached": true}

// wiringAnswerOf classifies sub-query answer a: Open with its least break when a trajectory breaks; Open, not modelled,
// when a trajectory ends at a value no maker item made (an allocation, a literal; a function where makers is
// what is asked); Open, open caller set, at an entry's parameter; Open, NotBuilt, its kind the end, when its only
// ends name nothing (no_caller, zero_value); else Exact for one end, ClosedSet for several.
func (gr *Graph) wiringAnswerOf(a *SubAnswer, functions bool) wiringAnswer {
	var w wiringAnswer
	for s := range a.Sites {
		if gr.Kinds[s] == KindWiring {
			w.makers = append(w.makers, s)
		}
	}
	for c := range a.Named {
		w.callables = append(w.callables, c)
	}
	slices.Sort(w.makers)
	slices.Sort(w.callables)
	modelled := map[string]bool{endRouterMaker: true}
	if functions {
		modelled["function"] = true
	}
	var other []string
	for e := range a.Ends {
		if !modelled[e] && !noneEnds[e] {
			other = append(other, e)
		}
	}
	slices.Sort(other)
	var none []string
	for e := range a.Ends {
		if noneEnds[e] {
			none = append(none, e)
		}
	}
	slices.Sort(none)
	switch {
	case a.Broke:
		w.compl, w.reason, w.kind = model.CompletenessOpen, a.BreakWhy, a.BreakKind
	case slices.Contains(other, "entry_input"):
		w.compl, w.reason, w.kind = model.CompletenessOpen, model.ReasonOutsideCode, wiringOpenCallers
	case len(other) > 0:
		w.compl, w.reason, w.kind = model.CompletenessOpen, model.ReasonNotBuilt, wiringNotModelled
	case len(w.makers)+len(w.callables) == 0 && len(none) > 0:
		// only ends that name nothing (a parameter nobody passes, a nil): no maker or callable is known, so no row
		// is Exact (one maker) or ClosedSet (several); the record states why there is none
		w.compl, w.reason, w.kind = model.CompletenessOpen, model.ReasonNotBuilt, none[0]
	case len(w.makers)+len(w.callables) > 1:
		w.compl = model.CompletenessClosedSet
	default:
		w.compl = model.CompletenessExact
	}
	return w
}

// routerMakers are the item kinds that make a router: a constructor, a group or sub-router (chi Route and Group,
// a gin or echo Group, gorilla's Subrouter), a router with middleware (chi With).
var routerMakers = map[model.WiringItemKind]bool{model.ItemRouter: true, model.ItemGroup: true, model.ItemWith: true}

// heldRoute reports whether row i of w is a held route (catalog Wiring.Held: a Route whose router is the fresh object
// its call returns, axum's post(handler)): it makes that router, which a later registration mounts to give the
// route its path.
func heldRoute(w *model.AcrossWiring, i uint32) bool {
	return w.Kind[i] == model.ItemRoute && w.SubKind[i] == model.WiringSubResult
}

// shareHeldMounts gives the held routes one call makes (several rows of one op, each a route of the one object its
// call returns: Django's as_view, a route per method of the class view) the mounts and serving of each: they are one
// router, which a mount of the call's result mounts whichever of its makers the mounted query's trajectory ended at.
func (gr *Graph) shareHeldMounts(items []uint32, mounts [][]uint32, served []uint8) {
	type call struct {
		owner, op, slot uint32
	}
	groups := map[call][]int{}
	var order []call
	for x, it := range items {
		f := gr.fns[gr.Owner[it]]
		w, i := &f.x.Wiring, gr.Local(it)
		if !heldRoute(w, i) {
			continue
		}
		k := call{owner: gr.Owner[it], op: uint32(w.Op[i]), slot: w.SubSlot[i]}
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], x)
	}
	for _, k := range order {
		xs := groups[k]
		if len(xs) < 2 {
			continue
		}
		var all []uint32
		var serve uint8
		for _, x := range xs {
			all = append(all, mounts[x]...)
			serve |= served[x]
		}
		slices.Sort(all)
		all = slices.Compact(all)
		for _, x := range xs {
			mounts[x], served[x] = slices.Clone(all), serve
		}
	}
}

// listRouterOf is, for row i of w that is an element of a list router (a Mount at a list display whose handler is
// the element its element write stores: HandlerOp an OpElemWrite, derive across's listItems), the row of the Router
// item the same display makes: the router the element is registered on. ok false for any other row.
func listRouterOf(w *model.AcrossWiring, b *model.Body, i uint32) (uint32, bool) {
	h := w.HandlerOp[i]
	if w.Kind[i] != model.ItemMount || h == w.Op[i] || int(h) >= len(b.Ops.Kind) || b.Ops.Kind[h] != model.OpElemWrite {
		return 0, false
	}
	for j := range w.Op {
		if w.Op[j] == w.Op[i] && w.Kind[j] == model.ItemRouter && w.SubKind[j] == model.WiringSubResult {
			return uint32(j), true
		}
	}
	return 0, false
}

// mountItem reports whether an item of kind k mounts the router its handler value's trajectory ends at: every item but a Serve, whose router is served (a root). Which items
// mount is decided by where the trajectory ends (a router maker), never by the item's kind or path join: a Mount, a
// Use, net/http's absolute Handle and chi's or gorilla's relative Handle("/api/*", sub) alike.
func mountItem(k model.WiringItemKind) bool { return k != model.ItemServe }

// WiringRun is the generation's wiring run, made once when the
// generation is published, over the held generation (which holds its reach record):
//   - per wiring item with a router operand, the maker items its value comes from (the router-of query: backward
//     over the value's stored hops, ending at the item that made the router); an item on the framework's
//     process-wide router is on that router;
//   - per Mount, Use, absolute-path route and Serve item, the makers its handler value comes from (the mounted
//     query): such an item mounts (or serves) each; and per item whose handler is no one declaration key, the
//     callables that value is;
//   - per maker, whether every forward trajectory of its router is known (the router-uses query): only then is
//     "mounted nowhere else" decided;
//   - per item, its roots: the makers its on-router and mounted-by hops end at, a maker nothing mounts (or a served
//     one), with a cycle folded.
//   - per item whose path is joined under a router's prefix, its full paths (fullPathRecord): computed here once,
//     never at a load;
//   - per HTTP route item, the middleware items in front of it and its chain's facts (wrapRecord): the wrapped-by
//     rows, computed here once from the record's routers and the stored registration order, never at a load.
//
// Which items mount is decided by where the stored trajectory ends (a maker item versus a callable), never by a
// name. Nothing is guessed: an end that is no maker item is Open, not modelled. work is the run's work (run.work) and
// alone the makers whose router uses were answered by their own run (routerUses), which the publication reports.
func (gr *Graph) WiringRun(ctx context.Context, lim *capacity.Limits) (rec *model.WiringRecord, work int64, alone int, perMaker []MakerFacts, err error) {
	q := map[string]*SubQuery{}
	for _, name := range []string{"router-of-query", "mounted-query"} {
		s, err := subNamed(name)
		if err != nil {
			return nil, 0, 0, nil, err
		}
		q[name] = s
	}
	d, err := Query("router-values")
	if err != nil {
		return nil, 0, 0, nil, err
	}
	uses, err := Query("value-calls")
	if err != nil {
		return nil, 0, 0, nil, err
	}
	// the items' questions share one tabulation per sub-query, in partitions of consecutive items (in the order they
	// are asked): a partition's tabulations and the run's caches are charged to the unit as they grow (Graph.share,
	// capacity.TabulationCost) and dropped, their charge returned, once they cost the partition size
	// (relationPartitionBytes: half a unit's share of the question memory). A tabulation's answers never depend on
	// which facts it made first (subsumption is order-free), so the record is the same whatever the partitions.
	partBytes := relationPartitionBytes(lim)
	var sh *SubShare
	var r *run
	priorWork, partitions := int64(0), int64(0)
	open := func() {
		sh = gr.share()
		r = gr.newRun(d)
		r.ctx, r.share = ctx, sh
		partitions++
	}
	release := func() error {
		if r == nil {
			return nil
		}
		priorWork += r.work()
		err := gr.dropShare(sh)
		sh, r = nil, nil
		return err
	}
	defer func() {
		err = cmpErr(err, release())
		gr.prof.Count("partitions", partitions)
	}()
	rec = &model.WiringRecord{}
	strs := model.NewInterner(&rec.Strings)
	kindOf := func(k string) model.StrIx {
		if k == "" {
			return model.NoStr
		}
		return strs.Intern(k)
	}
	var items []uint32
	index := map[uint32]uint32{}
	fws := map[model.FrameworkID]bool{}
	endItems := gr.phase("items")
	for c, f := range gr.fns {
		if f == nil {
			continue
		}
		for i := uint32(0); i < f.n[5]; i++ {
			index[f.off[5]+i] = uint32(len(items))
			items = append(items, f.off[5]+i)
			rec.Fn, rec.Row = append(rec.Fn, uint32(c)), append(rec.Row, i)
			if w := &f.x.Wiring; w.Default[i] == 1 && w.RouterOperand[i] == 0 {
				fws[w.Framework[i]] = true
			}
		}
	}
	endItems()
	n, err := u32(len(items))
	if err != nil {
		return nil, 0, 0, nil, err
	}
	rec.Head.Items = n
	for fw := range fws {
		rec.Defaults = append(rec.Defaults, fw)
	}
	slices.Sort(rec.Defaults)
	defaultRef := func(fw model.FrameworkID) uint32 {
		i, _ := slices.BinarySearch(rec.Defaults, fw)
		return n + uint32(i)
	}
	refs := func(nodes []uint32) []uint32 {
		out := make([]uint32, len(nodes))
		for i, m := range nodes {
			out[i] = index[m]
		}
		return out
	}
	on := make([][]uint32, n)
	onC := make([]model.Completeness, n)
	onR := make([]model.Reason, n)
	onK := make([]string, n)
	mounts := make([][]uint32, n)
	served := make([]uint8, n)
	nowhere := make([]model.Completeness, n)
	nowhereR := make([]model.Reason, n)
	nowhereK := make([]string, n)
	handlers := make([][]uint32, n)
	handlerC := make([]model.Completeness, n)
	handlerR := make([]model.Reason, n)
	handlerK := make([]string, n)
	maker := make([]bool, n)
	handlerAns := make([]wiringAnswer, n) // per item with a handler: its handler answer, its makers as item rows
	handed := make([][]uint32, n)         // per maker: the items its router reaches as their handler (routerUses)
	var makers []uint32                   // the maker items, ascending
	endAnswers := gr.phase("item answers")
	for _, x := range gr.itemOrder(len(items)) { // in item order, or as the graph's ItemOrder says
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, nil, err
		}
		if r != nil && capacity.TabulationCost(sh.facts())+sh.besideFacts() >= partBytes {
			if err := release(); err != nil {
				return nil, 0, 0, nil, err
			}
		}
		if r == nil {
			open()
		}
		it := items[x]
		f := gr.fns[gr.Owner[it]]
		w := &f.x.Wiring
		i := gr.Local(it)
		kind := w.Kind[i]
		hasEdge := func(fam graphaccess.Family) bool {
			found := false
			gr.Fwd.Edges(it, fam, func(uint32) { found = true })
			return found
		}
		ask := func(name string) (*SubAnswer, error) {
			a, err := r.sub(q[name], it)
			if err != nil {
				return nil, fmt.Errorf("memgraph: the wiring run's %s of %s: %w", name, gr.NodeID(it), err)
			}
			return a, nil
		}
		maker[x] = (routerMakers[kind] || heldRoute(w, i)) && hasEdge(FamMakes)
		switch {
		case w.RouterOperand[i] != 0 && !hasEdge(FamRouterOperand):
			onC[x], onR[x], onK[x] = model.CompletenessOpen, model.ReasonInternalFailure, wiringNoStoredHop
		case w.RouterOperand[i] != 0:
			a, err := ask("router-of-query")
			if err != nil {
				return nil, 0, 0, nil, err
			}
			wa := gr.wiringAnswerOf(a, false)
			on[x], onC[x], onR[x], onK[x] = refs(wa.makers), wa.compl, wa.reason, wa.kind
		case w.Default[i] == 1:
			on[x], onC[x] = []uint32{defaultRef(w.Framework[i])}, model.CompletenessExact
		default:
			if j, ok := listRouterOf(w, f.b, i); ok {
				on[x], onC[x] = []uint32{index[f.off[5]+j]}, model.CompletenessExact
			}
		}
		if global := handlerGlobal(w, i) != (model.KeyHash{}); w.Handler[i] != model.SetID(model.NoIndex) || global {
			var wa wiringAnswer
			switch {
			case hasEdge(FamHandlerOperand):
				a, err := ask("mounted-query")
				if err != nil {
					return nil, 0, 0, nil, err
				}
				wa = gr.wiringAnswerOf(a, true)
			case global:
				// the module the handler operand is declares no global of the member's name: what the library reads
				// there is not the program's (Django's include of a module with no urlpatterns serves the module
				// itself, which is no list of patterns)
				wa = wiringAnswer{compl: model.CompletenessOpen, reason: model.ReasonNotBuilt, kind: wiringNotModelled}
			default:
				wa = wiringAnswer{compl: model.CompletenessOpen, reason: model.ReasonInternalFailure, kind: wiringNoStoredHop}
			}
			handlerAns[x] = wa
			handlerAns[x].makers = refs(wa.makers)
			if kind == model.ItemServe && (len(wa.makers) > 0 || wa.compl == model.CompletenessOpen) {
				// a Serve is registered on no router operand: the routers it serves, its handler's makers, are the routers
				// it is on, so the middleware in front of them is in front of the Serve
				on[x], onC[x], onR[x], onK[x] = handlerAns[x].makers, wa.compl, wa.reason, wa.kind
			}
			for _, m := range wa.makers {
				switch {
				case kind == model.ItemServe:
					served[index[m]] = 1
				case mountItem(kind):
					mounts[index[m]] = append(mounts[index[m]], uint32(x))
				}
			}
			if w.Callable[i] == (model.KeyHash{}) {
				handlers[x], handlerC[x], handlerR[x], handlerK[x] = wa.callables, wa.compl, wa.reason, wa.kind
			}
		}
		if maker[x] {
			makers = append(makers, uint32(x))
		}
	}
	// the lists the answers grew in the order they were asked, in item order
	slices.Sort(makers)
	for _, ms := range mounts {
		slices.Sort(ms)
	}
	if err := release(); err != nil {
		return nil, 0, 0, nil, err
	}
	endAnswers()
	endMounts := gr.phase("routes and mounts")
	gr.decoratedRoutesOn(items, maker, on, onC, onR, onK)
	gr.shareHeldMounts(items, mounts, served)
	makerNodes := make([]uint32, len(makers))
	for i, x := range makers {
		makerNodes[i] = items[x]
	}
	endMounts()
	endUses := gr.phase("router uses")
	usesOf, facts, work, alone, err := gr.routerUses(ctx, lim, uses, makerNodes)
	endUses()
	if err != nil {
		return nil, 0, 0, nil, err
	}
	for i, x := range makers {
		u := usesOf[i]
		nowhere[x], nowhereR[x], nowhereK[x], handed[x] = u.compl, u.why, u.kind, u.handed
	}
	// A maker whose router reaches an item as its handler, where that item's handler answer does not end at the
	// maker (an Open trajectory that broke before it), may be mounted there: "mounted nowhere else" is not decided.
	for x := range n {
		for _, p := range handed[x] {
			ha := &handlerAns[index[p]]
			if slices.Contains(ha.makers, x) {
				continue
			}
			why, kind := model.ReasonInternalFailure, wiringNoStoredHop // a closed handler answer missing the router is a defect
			if ha.compl == model.CompletenessOpen {
				why, kind = ha.reason, ha.kind
			}
			var o openPart
			o.add(nowhere[x], nowhereR[x], nowhereK[x])
			o.add(model.CompletenessOpen, why, kind)
			nowhere[x], nowhereR[x], nowhereK[x] = model.CompletenessOpen, o.reason, o.kind
		}
	}
	endRoots := gr.phase("roots")
	gr.dropSelfMounts(rec, on, mounts)
	roots := gr.wiringRoots(n, len(rec.Defaults), on, onC, onR, onK, mounts, served, maker, nowhere, nowhereR, nowhereK)
	endRoots()
	span := func(col *[]uint32, xs []uint32) model.Span {
		sp := model.Span{Off: uint32(len(*col)), N: uint32(len(xs))}
		*col = append(*col, xs...)
		return sp
	}
	endRecord := gr.phase("record")
	for x := uint32(0); x < n; x++ {
		rec.On = append(rec.On, span(&rec.OnTo, on[x]))
		rec.OnCompl, rec.OnReason, rec.OnKind = append(rec.OnCompl, onC[x]), append(rec.OnReason, onR[x]), append(rec.OnKind, kindOf(onK[x]))
		rec.Mounts = append(rec.Mounts, span(&rec.MountBy, mounts[x]))
		rec.Served = append(rec.Served, served[x])
		rec.Nowhere, rec.NowhereReason = append(rec.Nowhere, nowhere[x]), append(rec.NowhereReason, nowhereR[x])
		rec.NowhereKind = append(rec.NowhereKind, kindOf(nowhereK[x]))
		rec.Handlers = append(rec.Handlers, span(&rec.HandlerTo, handlers[x]))
		rec.HandlerCompl, rec.HandlerReason = append(rec.HandlerCompl, handlerC[x]), append(rec.HandlerReason, handlerR[x])
		rec.HandlerKind = append(rec.HandlerKind, kindOf(handlerK[x]))
		rt := roots[x]
		rec.Roots = append(rec.Roots, span(&rec.RootTo, rt.to))
		rec.RootCompl, rec.RootReason, rec.RootKind = append(rec.RootCompl, rt.compl), append(rec.RootReason, rt.reason), append(rec.RootKind, kindOf(rt.kind))
		rec.Cycle = append(rec.Cycle, rt.cycle)
		gr.packInstances(rec, strs, items[x])
	}
	endRecord()
	endFull := gr.phase("full paths")
	fullBefore := gr.Stats.FullPathWork.Load()
	gr.fullPathRecord(rec, items, strs.Intern) // a full path may be empty text: interned as it is
	gr.prof.Count("full path steps", gr.Stats.FullPathWork.Load()-fullBefore)
	endFull()
	endWraps := gr.phase("wrapped-by rows")
	wrapBefore := gr.Stats.WrapWork.Load()
	most := lim.Get(capacity.WrapsWork).Value
	if wrapsFuse != 0 {
		most = wrapsFuse
	}
	if err := gr.wrapRecord(ctx, rec, items, most, kindOf); err != nil {
		return nil, 0, 0, nil, fmt.Errorf("memgraph: the middleware chains: %w", err)
	}
	gr.prof.Count("wrapped-by steps", gr.Stats.WrapWork.Load()-wrapBefore)
	endWraps()
	for i, m := range makerNodes {
		perMaker = append(perMaker, MakerFacts{Maker: m, Facts: facts[i]})
	}
	return rec, work + priorWork, alone, perMaker, nil
}

// decoratedRoute reports whether row i of w is a route a member decorator registers on no router (derive across's
// memberRouteItems: a controller's method): the framework puts it on the application its module builds.
func decoratedRoute(w *model.AcrossWiring, i uint32) bool {
	return w.Kind[i] == model.ItemRoute && w.RouterOperand[i] == 0 && w.Default[i] == 0 && w.SubKind[i] == model.WiringSubNone &&
		w.HandlerOp[i] != w.Op[i]
}

// decoratedRoutesOn puts each decorated route (decoratedRoute) on the router makers (model.ItemRouter) of its rule's
// framework the generation holds: the applications, one of which builds the module listing the route's class. A
// route's class (its Type) listed by classes (list items: AcrossWiring Listed, Owner) each of which a maker is made
// from (a maker's Owner) is on those makers alone: Exact when that is one maker; on several, which one serves a
// request is not read: Open (not modelled) with a row to each of them. Where a listing class is made into no maker the
// generation holds (a module another imports), or the class is listed nowhere, the application it is on is not
// known: no row (a row per application of the framework would state each a candidate), the answer Open (not
// modelled). A framework with no application maker in the generation leaves the route at the root, as before.
func (gr *Graph) decoratedRoutesOn(items []uint32, maker []bool, on [][]uint32, onC []model.Completeness, onR []model.Reason, onK []string) {
	apps := map[model.FrameworkID]bool{}            // the frameworks with an application maker in the generation
	madeFrom := map[model.KeyHash][]uint32{}        // class → the makers made from it
	listedBy := map[model.KeyHash][]model.KeyHash{} // class → the classes listing it
	for x, it := range items {
		w := &gr.fns[gr.Owner[it]].x.Wiring
		i := gr.Local(it)
		var owner, listed model.KeyHash
		if int(i) < len(w.Owner) {
			owner, listed = w.Owner[i], w.Listed[i]
		}
		switch {
		case maker[x] && w.Kind[i] == model.ItemRouter:
			apps[w.Framework[i]] = true
			if owner != (model.KeyHash{}) {
				madeFrom[owner] = append(madeFrom[owner], uint32(x))
			}
		case listed != (model.KeyHash{}) && owner != (model.KeyHash{}):
			listedBy[listed] = append(listedBy[listed], owner)
		}
	}
	for x, it := range items {
		w := &gr.fns[gr.Owner[it]].x.Wiring
		i := gr.Local(it)
		if !decoratedRoute(w, i) || !apps[w.Framework[i]] || onC[x] != model.CompletenessInvalid {
			continue
		}
		var makers []uint32
		matched := len(listedBy[w.Type[i]]) > 0
		for _, c := range listedBy[w.Type[i]] {
			ms := madeFrom[c]
			matched = matched && len(ms) > 0
			for _, m := range ms {
				if !slices.Contains(makers, m) {
					makers = append(makers, m)
				}
			}
		}
		switch {
		case matched && len(makers) == 1:
			on[x], onC[x] = makers, model.CompletenessExact
		case matched:
			on[x], onC[x], onR[x], onK[x] = makers, model.CompletenessOpen, model.ReasonNotBuilt, wiringNotModelled
		default:
			on[x], onC[x], onR[x], onK[x] = nil, model.CompletenessOpen, model.ReasonNotBuilt, wiringNotModelled
		}
	}
}

// MakerFacts is one router maker's share of the wiring run's tabulation: the facts its uses' expansion made first.
type MakerFacts struct {
	Maker uint32
	Facts int64
}
