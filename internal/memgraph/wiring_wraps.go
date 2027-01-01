package memgraph

import (
	"cmp"
	"context"
	"fmt"
	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamWrappedBy is computed by the wiring run (wrapRecord) from the wiring record and the stored registration order,
// stored in the record's Wrap columns and read at load (wrapRows): an HTTP route item → each
// middleware item (a Use, or a With that makes a router on its path) in front of it, the row's slot the item's place
// in the chain a request runs through (0 runs first). Which items wrap a route is decided by the router each item is
// registered on, never by their order alone:
//   - a Use of scope Later is in front of the routes registered after it on its router, and on the routers made from it
//     after it (a Group, a With, a sub-router, a router mounted under it); one registered after the route, or on
//     another router, is not;
//   - a Use of scope All is in front of every route on its router and the routers made from it, whatever the order;
//   - a Use of scope Made (the arguments of a Group call) is in front of the routes on the router that same call makes;
//   - a Use of scope Call (a route's own middleware arguments) is in front of the route its own call registers;
//   - a With is in front of the routes on the router it makes.
//
// The chain runs the outermost router first; at one router the middleware of its making, then its Uses in
// registration order; a route's own middleware last.
//
//   - a Use of scope Earlier (a layer) is in front of the routes registered before it on its router, and on the routers
//     mounted there before it; the one added last runs first;
//   - a Use under a path is in front of the routes its path covers alone.
//
// An Exact row is certain: whenever the route is served, the item stands in front of it. The item is on a router every
// request to the route comes through, no path of the program registers the route without it, and its path covers the
// route's. A row is Open, its Form naming why, when the item may stand in front and may not: it is behind a condition, or its
// place is not stored (order_not_stored), a router of the lineage is one of several (router_open: a router mounted twice,
// one mount without the item), or whether its path covers the route's is not known (path_open). The chain then names the
// item and why (chainOpen). A route registered through a function called with several routers has the chain of each
// router, the rows of router k (the k-th maker of its on-router rows) marked "branch k".
//
// Where no router of the route (or of a router it is made from) is found, or a decorator's middleware is applied to a
// declaration not known, which Uses are in front of the route is not known: no row names one (a row per Use of the
// program would state every Use a candidate of every such route), and the chain is Open with router_unknown or
// decorator_open. That more middleware may be added by code the index does not hold (the engine is returned or handed
// on, the on-router answer is open at an exported parameter) is likewise no property of a row but of the chain: the
// route's chainCompleteness and chainOpen attributes (wiring_chain_attrs.go).
const FamWrappedBy graphaccess.Family = 59

// The reasons a row of FamWrappedBy is not Exact (the low byte of its Aux; the branch is above it).
const (
	wrapOrderNotStored = 1 // the item's place against the route's is not stored
	wrapRouterOpen     = 2 // the route's router, or an outer one it is made from, is not fully known
	wrapPathOpen       = 3 // whether the path of the item covers the route's is not known
	wrapReasonMask     = 0xff
	wrapBranchShift    = 8
)

func init() {
	Families = append(Families, FamWrappedBy)
	familyNames[FamWrappedBy] = "wrapped-by"
	familyDecls[FamWrappedBy] = famDecl{Fanout: PerSite, Pairs: []pair{{KindWiring, KindWiring}}, Slot: true, SlotInAnswer: true, Compl: true,
		SlotMeans:   "the middleware's place in the chain a request runs through, the first 0",
		AuxData:     "why the row is not Exact (the low byte: order_not_stored, router_open, path_open) and, above it, the router of a route made on several the row's chain is of (branch k, 1 on)",
		AuxValues:   map[string]uint32{"order_not_stored": wrapOrderNotStored, "router_open": wrapRouterOpen, "path_open": wrapPathOpen},
		AuxInAnswer: wrapForm}
}

// wrapForm names a row's Aux: its reason and its branch, empty for an Exact row of a route on one router.
func wrapForm(_ model.EdgeKind, aux uint32) string {
	var parts []string
	if b := aux >> wrapBranchShift; b > 0 {
		parts = append(parts, fmt.Sprintf("branch %d", b))
	}
	switch aux & wrapReasonMask {
	case wrapOrderNotStored:
		parts = append(parts, "order_not_stored")
	case wrapRouterOpen:
		parts = append(parts, "router_open")
	case wrapPathOpen:
		parts = append(parts, "path_open")
	}
	return strings.Join(parts, " ")
}

// callKey names one call of one callable.
type callKey struct {
	fn uint32
	op model.OpIx
}

// wrapped is one item in front of a route.
type wrapped struct {
	x      uint32 // the record item
	compl  model.Completeness
	reason model.Reason
	aux    uint32 // the row's Aux: its reason, then its branch
}

func exactWrap(x uint32) wrapped { return wrapped{x: x, compl: model.CompletenessExact} }

// wrapper holds the wiring run's computation of the wrapped-by rows: the record's items by what they wrap, and the
// registration order read from the stored rows.
type wrapper struct {
	gr      *Graph
	w       *model.WiringRecord
	node    []uint32            // each record item's wiring node
	item    map[uint32]uint32   // and back
	runners map[uint32][]uint32 // a callable → the Pass item nodes at the calls running it
	orders  map[uint32]*fnOrder // a callable → the order of its items
	usesOn  map[uint32][]uint32 // a maker reference → its Use items of scope Later, All or Earlier
	// unreadOn are the items of scope Unread on each maker reference, unread those on a router not known, by framework
	unreadOn map[uint32][]uint32
	unread   map[model.FrameworkID][]uint32
	// here are the items of scope Here by what they are written in: a route, router or mount item, or a route's handler; loose
	// those in neither, by framework
	here           map[uint32][]uint32
	unsure         map[uint32]bool // the items of those that stand there on some ways alone
	hereIn         map[uint32][]uint32
	loose          map[model.FrameworkID][]uint32
	verdicts       map[refuseKey]verdict
	raisers        map[uint32]*raiser // by function (raiserOf)
	quiet          map[uint32]bool    // the functions that no raise leaves (raisesWithout)
	until          int64              // the count of Stats.WrapWork at which the phase ends (capacity.WrapsWork)
	over           bool               // it did
	writes         map[string][]written
	changed        map[string][]written // the calls that change one
	around         map[uint32][]written // a class → the decorators around it (classWrapped)
	decorated      map[uint32][]written // a class → the calls that made the decorators on it
	lists          map[string]madeList
	modules        map[uint32]*appModule
	namedLast      map[string][]string
	app            *appRules
	chainOf        map[string]*ruleChain // by the function that configures it
	roots          []appRoot
	classKey       map[model.KeyHash]uint32
	typeLast       map[string][]string // the last part of a name → the names of typeEnds that end in it
	tokens         map[string][]tokenUse
	globalWrites   map[string][]written
	typeEnds       map[string]string // the end of a type's full name → the name
	typeIdent      map[uint32]string // a type's node → its full name
	libraryClasses map[DeclKey]string
	named          map[string]uint32
	fronts         map[uint32][]front    // per route
	byType         map[callKey]bool      // the calls of an item of scope Params
	place          func(n uint32) string // where wiring node n is, for a chain's reasons
	made           map[callKey][]uint32
	own            map[callKey][]uint32
	withs          map[callKey][]uint32       // the With items of one call
	decor          map[model.KeyHash][]uint32 // a declaration → the decorator middleware items applied to it (UseScopeDecorated)
	// the frameworks with a decorator middleware item applied to a declaration not known: the chain of each of their
	// routes is Open (decorator_open)
	decorOpen map[model.FrameworkID][]uint32
	passed    map[callKey][]uint32 // the items written in a call of a function that gives them to a registration (putPassed)
	pass      *passing
	returns   map[*fnInfo]*returns // what each function read returns (returnedClosures)
	returning []*fnInfo            // those that are being read, the outermost first
}

// row is record item x's AcrossWiring and row (ok false: its callable has no across facts).
func (c *wrapper) row(x uint32) (*model.AcrossWiring, uint32, bool) { return wiringRowOf(c.gr, c.w, x) }

// wrapRecord computes the FamWrappedBy rows and the chain facts of every HTTP route item of wiring record w, whose
// item x is wiring node node[x] of this graph (the wiring run's, which holds every item), and stores them in w's Wrap
// and Chain columns; intern puts a chain's reason into w's strings. The registration order across functions is read
// from the graph's FamOrderEntry rows.
func (gr *Graph) wrapRecord(ctx context.Context, w *model.WiringRecord, node []uint32, work int64, intern func(string) model.StrIx) error {
	var placeErr error
	c := &wrapper{chainOf: map[string]*ruleChain{}, unsure: map[uint32]bool{}, tokens: map[string][]tokenUse{}, withs: map[callKey][]uint32{}, lists: map[string]madeList{}, verdicts: map[refuseKey]verdict{}, raisers: map[uint32]*raiser{}, quiet: map[uint32]bool{}, until: gr.Stats.WrapWork.Load() + work, fronts: map[uint32][]front{}, byType: map[callKey]bool{}, here: map[uint32][]uint32{}, hereIn: map[uint32][]uint32{}, loose: map[model.FrameworkID][]uint32{}, unreadOn: map[uint32][]uint32{}, unread: map[model.FrameworkID][]uint32{}, place: func(n uint32) string {
		at, err := gr.placeText(ctx, n)
		placeErr = cmpErr(placeErr, err)
		return at
	}, gr: gr, w: w, node: node, runners: map[uint32][]uint32{}, orders: map[uint32]*fnOrder{}, usesOn: map[uint32][]uint32{},
		made: map[callKey][]uint32{}, own: map[callKey][]uint32{}, decor: map[model.KeyHash][]uint32{},
		decorOpen: map[model.FrameworkID][]uint32{}, passed: map[callKey][]uint32{}, pass: newPassing(gr)}
	c.item = make(map[uint32]uint32, len(node))
	for x, n := range node {
		c.item[n] = uint32(x)
		fn := gr.Owner[n]
		gr.Fwd.Edges(n, FamOrderEntry, func(e uint32) {
			if p := gr.Fwd.To[e]; !slices.Contains(c.runners[fn], p) {
				c.runners[fn] = append(c.runners[fn], p)
			}
		})
	}
	mounting := map[uint32]bool{} // the Use items that mount a router (app.use("/api", api)): no middleware of any route
	for m := range w.Fn {
		for _, u := range w.MountBy[w.Mounts[m].Off : w.Mounts[m].Off+w.Mounts[m].N] {
			mounting[u] = true
		}
	}
	for x := range w.Fn {
		if mounting[uint32(x)] {
			continue
		}
		aw, i, ok := c.row(uint32(x))
		if ok && aw.Kind[i] == model.ItemWith {
			k := callKey{w.Fn[x], aw.Op[i]}
			c.withs[k] = append(c.withs[k], uint32(x))
		}
		if !ok || aw.Kind[i] != model.ItemUse {
			continue
		}
		key := callKey{w.Fn[x], aw.Op[i]}
		switch aw.Scope[i] {
		case model.UseScopeLater, model.UseScopeAll, model.UseScopeEarlier:
			for _, m := range w.OnTo[w.On[x].Off : w.On[x].Off+w.On[x].N] {
				c.usesOn[m] = append(c.usesOn[m], uint32(x))
			}
		case model.UseScopeMade:
			c.made[key] = append(c.made[key], uint32(x))
		case model.UseScopeCall:
			c.own[key] = append(c.own[key], uint32(x))
		case model.UseScopeDecorated:
			if aw.Type[i] == (model.KeyHash{}) {
				c.decorOpen[aw.Framework[i]] = append(c.decorOpen[aw.Framework[i]], uint32(x))
			} else {
				c.decor[aw.Type[i]] = append(c.decor[aw.Type[i]], uint32(x))
			}
		case model.UseScopeUnread:
			if w.On[x].N == 0 || w.OnCompl[x] == model.CompletenessOpen {
				c.unread[aw.Framework[i]] = append(c.unread[aw.Framework[i]], uint32(x))
			}
			for _, m := range w.OnTo[w.On[x].Off : w.On[x].Off+w.On[x].N] {
				c.unreadOn[m] = append(c.unreadOn[m], uint32(x))
			}
		case model.UseScopeParams:
			c.byType[key] = true
		case model.UseScopeHere:
			c.putHere(uint32(x))
		case model.UseScopeInvalid:
		}
	}
	var unread int64
	for x := range w.Fn {
		w.Wrap = append(w.Wrap, model.Span{Off: uint32(len(w.WrapTo))})
		w.Chain = append(w.Chain, model.Span{Off: uint32(len(w.ChainKeys))})
		w.ChainCompl = append(w.ChainCompl, model.CompletenessInvalid)
		aw, i, ok := c.row(uint32(x))
		if !ok || aw.Entry[i] != model.EntryHTTPRoute || aw.Kind[i] != model.ItemRoute && aw.Kind[i] != model.ItemServe {
			w.Front = append(w.Front, model.Span{Off: uint32(len(w.FrontFn))})
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		items, facts := [][]wrapped(nil), &chainFacts{}
		if !c.spent() {
			items, facts = c.chain(uint32(x))
		}
		if c.spent() { // of a route that was begun nothing is told either: what is missing of it is not known
			items, facts = nil, &chainFacts{}
			facts.add(model.CompletenessOpen, c.place(c.node[x])+": what runs in front of this route was not worked out: the step that does it reached the most work it may take (WrapsWork)")
			delete(c.fronts, uint32(x))
			unread++
		}
		if aw.Kind[i] == model.ItemRoute {
			// a Serve is no route: the routers it serves are its own answer (its handler), already a gap of the
			// question where it is open; a chain's reasons are a route's
			w.ChainCompl[x] = cmp.Or(facts.compl, model.CompletenessExact)
			for _, k := range facts.keys {
				w.ChainKeys = append(w.ChainKeys, intern(k))
			}
			w.Chain[x].N = uint32(len(w.ChainKeys)) - w.Chain[x].Off
		}
		w.Front = append(w.Front, model.Span{Off: uint32(len(w.FrontFn))})
		if aw.Kind[i] == model.ItemRoute {
			for _, r := range c.fronts[uint32(x)] {
				name := model.NoStr
				if r.name != "" {
					name = intern(r.name)
				}
				w.FrontFn, w.FrontName = append(w.FrontFn, r.fn), append(w.FrontName, name)
				w.FrontAt, w.FrontRefuse = append(w.FrontAt, intern(r.at)), append(w.FrontRefuse, r.v.refuses)
				w.FrontHow = append(w.FrontHow, intern(strings.Join(r.v.at, ", ")))
			}
		}
		w.Front[x].N = uint32(len(w.FrontFn)) - w.Front[x].Off
		for _, branch := range items {
			for rank, u := range branch {
				w.WrapTo, w.WrapSlot = append(w.WrapTo, u.x), append(w.WrapSlot, uint32(rank))
				w.WrapCompl, w.WrapReason, w.WrapAux = append(w.WrapCompl, u.compl), append(w.WrapReason, u.reason), append(w.WrapAux, u.aux)
			}
		}
		w.Wrap[x].N = uint32(len(w.WrapTo)) - w.Wrap[x].Off
	}
	if unread > 0 {
		gr.prof.Count("routes whose middleware was not worked out", unread)
	}
	return placeErr
}

// spent reports whether the phase took the most work it may: what is asked from then on is answered at once, as not known.
func (c *wrapper) spent() bool {
	c.over = c.over || c.gr.Stats.WrapWork.Load() >= c.until
	return c.over
}

// wrapRows appends the held wiring record's FamWrappedBy rows whose route and middleware items this load holds, and
// holds its routes' chain facts (both computed once by the wiring run: wrapRecord). A record stored before its Wrap
// and Chain columns states neither: no row, and each route's chain Open (wrapNotStored), never computed here.
func (gr *Graph) wrapRows(rows []row) []row {
	w := gr.wiring.rec
	if w == nil {
		return rows
	}
	gr.wiring.chains = map[uint32]*chainFacts{}
	if len(w.Wrap) != len(w.Fn) || len(w.ChainCompl) != len(w.Fn) || len(w.Chain) != len(w.Fn) {
		for x, n := range gr.wiring.node {
			if n == model.NoIndex {
				continue
			}
			if aw, i, ok := gr.wiringRow(uint32(x)); ok && aw.Entry[i] == model.EntryHTTPRoute && aw.Kind[i] == model.ItemRoute {
				gr.wiring.chains[uint32(x)] = &chainFacts{compl: model.CompletenessOpen, keys: []string{wrapNotStored}}
			}
		}
		return rows
	}
	for x, n := range gr.wiring.node {
		if n == model.NoIndex {
			continue
		}
		if c := w.ChainCompl[x]; c != model.CompletenessInvalid {
			f := &chainFacts{compl: c}
			for _, k := range w.ChainKeys[w.Chain[x].Off : w.Chain[x].Off+w.Chain[x].N] {
				f.keys = append(f.keys, w.Strings.At(k))
			}
			if len(w.Front) != len(w.Fn) {
				f.add(model.CompletenessOpen, wrapNotStored) // stored before the front was: which of them refuse is not stated
			}
			gr.wiring.chains[uint32(x)] = f
		}
		for k := w.Wrap[x].Off; k < w.Wrap[x].Off+w.Wrap[x].N; k++ {
			if to := gr.wiring.node[w.WrapTo[k]]; to != model.NoIndex {
				rows = append(rows, row{from: n, to: to, fam: FamWrappedBy, slot: w.WrapSlot[k], compl: w.WrapCompl[k], reason: w.WrapReason[k],
					aux: w.WrapAux[k]})
			}
		}
	}
	return rows
}

// wrapNotStored is the chain reason of a route of a generation whose wiring record was stored before the wrapped-by
// rows were (an old generation, read as stored): which middleware wraps it is not stated.
var wrapNotStored = "absent " + model.ReasonNotBuilt.String()

// level is one router on a route's lineage: the router item that made it, the items whose registration order its Uses
// are held against (the route for its own router; for an outer router, each item that puts an inner one under it), the
// routers it is under, and how completely the lineage is known down to it.
type level struct {
	maker   uint32
	anchors []uint32 // wiring nodes
	outer   []uint32 // maker references
	depth   int
	compl   model.Completeness
	reason  model.Reason
	always  bool // every request to the route comes through it
	// passed are the items in the lists that the calls of a function of the program mounting the router here give the mount;
	// passedOpen: not on every way to the router
	passed     []uint32
	passedOpen bool
	apart      bool // some way from the route to it goes through an application mounted whole (fronts.Framework.Apart)
}

// worse is the less complete of two completenesses, the first reason kept: Exact, ClosedSet, Open in that order.
func worse(a, b model.Completeness, ra, rb model.Reason) (model.Completeness, model.Reason) {
	rank := func(c model.Completeness) int {
		switch c {
		case model.CompletenessOpen:
			return 2
		case model.CompletenessClosedSet:
			return 1
		case model.CompletenessInvalid, model.CompletenessExact:
		}
		return 0
	}
	if rank(b) > rank(a) {
		return b, rb
	}
	return a, ra
}

// chain is, per router of route item x (one, when its on-router rows name one or none), the items in front of the
// route, the first to run first, and what the chain as a whole is.
func (c *wrapper) chain(x uint32) ([][]wrapped, *chainFacts) {
	sp := c.w.On[x]
	starts := c.w.OnTo[sp.Off : sp.Off+sp.N]
	facts := &chainFacts{}
	var out [][]wrapped
	for k := 0; k < max(1, len(starts)); k++ {
		var start []uint32
		if len(starts) > 0 {
			start = starts[k : k+1]
		}
		items := c.lineage(x, start, len(starts) > 1, facts)
		if len(starts) > 1 {
			for i := range items {
				items[i].aux |= uint32(k+1) << wrapBranchShift
			}
		}
		out = append(out, items)
	}
	if len(starts) > 1 {
		facts.add(model.CompletenessClosedSet, "several_routers")
		c.onEveryBranch(out, facts)
	}
	return out, facts
}

// onEveryBranch makes the rows of an item that is not certain on each of the route's routers Open: a request comes through one.
func (c *wrapper) onEveryBranch(branches [][]wrapped, facts *chainFacts) {
	on := map[uint32]int{}
	for _, items := range branches {
		for _, u := range items {
			if u.compl == model.CompletenessExact {
				on[u.x]++
			}
		}
	}
	for _, items := range branches {
		for i, u := range items {
			if u.compl == model.CompletenessExact && on[u.x] < len(branches) {
				items[i].compl, items[i].reason, items[i].aux = model.CompletenessOpen, model.ReasonNotBuilt, u.aux&^wrapReasonMask|wrapRouterOpen
				c.uncertain(facts, u.x, "in front on one of the routers the route is on, not on all")
			}
		}
	}
}

// uncertain states on the chain that item u may stand in front of the route and may not, and why.
func (c *wrapper) uncertain(facts *chainFacts, u uint32, why string) {
	facts.add(model.CompletenessOpen, c.place(c.node[u])+": "+why)
}

// lineage is the chain of route item x on the router start (none: the routers its on-router rows name, which are
// none or not known). several: the route has several routers, so each is exact for its own chain.
func (c *wrapper) lineage(x uint32, start []uint32, several bool, facts *chainFacts) []wrapped {
	w, gr := c.w, c.gr
	route := c.node[x]
	byMaker := map[uint32]*level{}
	var levels []*level
	var queue []*level
	// push puts the routers makers of record item (the item they are the routers of) onto the lineage. A router found
	// is a router the item is on: the rows of its Uses are exact. That the on-router answer is also open (an exported
	// function's parameter, a call with no rule on the way) says that the item may be on other routers too, which no
	// row states: it is a reason of the chain (chainFacts). With no router found, which Uses are in front is not known:
	// no row, the chain Open (router_unknown).
	push := func(makers []uint32, item, anchor uint32, inner *level, depth int, compl model.Completeness, reason model.Reason) {
		own := w.OnCompl[item]
		if own == model.CompletenessOpen {
			key := "on_router_open"
			if w.OnKind[item] != model.NoStr {
				key = w.Strings.At(w.OnKind[item])
			}
			if key != writtenOutside { // what code importing the repository may do is no reason of the program's own chain
				facts.add(model.CompletenessOpen, key+" "+w.OnReason[item].String())
			}
			if len(makers) == 0 {
				facts.add(model.CompletenessOpen, "router_unknown "+model.ReasonNotBuilt.String())
			}
			own = model.CompletenessExact
		}
		if several && own == model.CompletenessClosedSet {
			own = model.CompletenessExact // each router is exact for its own chain
		}
		known, why := worse(compl, own, reason, model.ReasonInvalid)
		for _, m := range makers {
			if inner != nil && !slices.Contains(inner.outer, m) {
				inner.outer = append(inner.outer, m)
			}
			lv := byMaker[m]
			if lv == nil {
				lv = &level{maker: m, depth: depth, compl: known, reason: why, apart: inner != nil && inner.apart}
				byMaker[m] = lv
				queue = append(queue, lv)
			}
			if !slices.Contains(lv.anchors, anchor) {
				lv.anchors = append(lv.anchors, anchor)
			}
		}
	}
	pushOn := func(item, anchor uint32, inner *level, depth int, compl model.Completeness, reason model.Reason) {
		sp := w.On[item]
		push(w.OnTo[sp.Off:sp.Off+sp.N], item, anchor, inner, depth, compl, reason)
	}
	routeRow, at, _ := c.row(x)
	c.noteOptions(x, facts)
	switch {
	case len(start) > 0:
		push(start, x, route, nil, 0, model.CompletenessExact, model.ReasonInvalid)
	case heldRoute(routeRow, at) && w.OnCompl[x] == model.CompletenessInvalid:
		// the object the call returns holds the route: it is on the router a later registration puts that object on
		push([]uint32{x}, x, route, nil, 0, model.CompletenessExact, model.ReasonInvalid)
		if w.Mounts[x].N == 0 {
			facts.add(model.CompletenessOpen, c.place(route)+": which router the route is put on is not read; what that one runs in front is not listed")
		}
	default:
		pushOn(x, route, nil, 0, model.CompletenessExact, model.ReasonInvalid) // a Serve's routers are the ones its handler is
	}
	for len(queue) > 0 {
		lv := queue[0]
		queue = queue[1:]
		gr.Stats.WrapWork.Add(1)
		levels = append(levels, lv)
		m := lv.maker
		if int(m) >= len(w.Fn) || c.node[m] == model.NoIndex {
			continue
		}
		c.noteNowhere(m, facts)
		if !lv.apart {
			c.noteOptions(m, facts)
		}
		if m != x {
			pushOn(m, c.node[m], lv, lv.depth+1, lv.compl, lv.reason)
		}
		for _, mount := range w.MountBy[w.Mounts[m].Off : w.Mounts[m].Off+w.Mounts[m].N] {
			if c.node[mount] == model.NoIndex {
				continue
			}
			if !lv.apart && !c.mountsWhole(mount) {
				if us, sure := c.passedOptions(mount, m, facts); len(us) > 0 {
					lv.passed, lv.passedOpen = append(lv.passed, us...), lv.passedOpen || !sure
				}
			}
			if row, i, ok := c.row(mount); ok && w.OnCompl[mount] == model.CompletenessInvalid && row.SubKind[i] != model.WiringSubNone && mount != m {
				// a mount that is on no router and makes one: Mount("/x", routes=[…]), include(…), an application given its list
				push([]uint32{mount}, mount, c.node[mount], lv, lv.depth+1, lv.compl, lv.reason)
				continue
			}
			if c.pass.mayMount(w, mount) {
				facts.add(model.CompletenessOpen, c.place(c.node[mount])+": it may put the route's router on another: which router it is given is not known")
			}
			was := lv.apart
			lv.apart = lv.apart || c.mountsWhole(mount)
			pushOn(mount, c.node[mount], lv, lv.depth+1, lv.compl, lv.reason)
			lv.apart = was
		}
	}
	for _, lv := range levels {
		lv.always = c.throughAlways(lv.maker, levels, byMaker)
	}
	slices.SortStableFunc(levels, func(a, b *level) int { return b.depth - a.depth })
	var out []wrapped
	have := map[uint32]bool{}
	add := func(u wrapped) {
		if !have[u.x] {
			have[u.x] = true
			out = append(out, u)
		}
	}
	for _, lv := range levels {
		for _, u := range c.levelItems(x, lv, facts) {
			add(u)
		}
		for _, u := range c.unreadOn[lv.maker] {
			c.noteUnread(u, facts)
		}
	}
	for _, u := range c.writtenHere(c.here[x], facts) {
		add(exactWrap(u))
	}
	for _, h := range c.handlersOf(x) {
		for _, u := range c.writtenHere(c.hereIn[h], facts) {
			add(exactWrap(u))
		}
	}
	for _, h := range c.copiedFrom(x) {
		for _, u := range c.writtenHere(c.hereIn[h.fn], facts) {
			if h.sure {
				add(exactWrap(u))
			} else {
				c.uncertain(facts, u, "in front only where what is around the handler takes over its parameters, which is not known")
			}
		}
	}
	if us := c.loose[routeRow.Framework[at]]; len(us) > 0 {
		c.uncertain(facts, us[0], fmt.Sprintf("written outside of any route (%d such): which routes it is in front of is not read", len(us)))
	}
	c.noteAllUnread(c.unread[routeRow.Framework[at]], facts)
	aw, i, _ := c.row(x)
	for _, u := range c.own[callKey{w.Fn[x], aw.Op[i]}] {
		add(exactWrap(u))
	}
	// a decorator's middleware: its class's (the route's Type), then its method's (the route's handler), each in the
	// order they are registered (a decorator-based controller runs the controller's before the method's)
	for _, k := range []model.KeyHash{aw.Type[i], aw.Callable[i]} {
		if k == (model.KeyHash{}) {
			continue
		}
		for _, u := range c.decor[k] {
			add(exactWrap(u))
		}
	}
	for _, u := range out {
		// an element that names no function: what runs in its place is in no row
		if uw, k, ok := c.row(u.x); ok && uw.Compl[k] == model.CompletenessOpen && uw.Callable[k] == (model.KeyHash{}) && uw.Reason[k] == model.ReasonDynamicName {
			facts.add(model.CompletenessOpen, "element_open "+uw.Reason[k].String())
		}
	}
	c.addFronts(x, c.frontOf(x, out, facts))
	if c.byType[callKey{w.Fn[x], aw.Op[i]}] {
		c.noteExtractors(x, facts)
	}
	if us := c.decorOpen[aw.Framework[i]]; len(us) > 0 {
		for _, u := range us {
			c.uncertain(facts, u, "a decorator that puts something in front is made here; which routes it is applied to is not read")
		}
		facts.add(model.CompletenessOpen, "decorator_open "+model.ReasonNotBuilt.String())
	}
	return out
}

// mountsWhole reports whether registration item m puts an application below its router (fronts.Framework.Apart).
func (c *wrapper) mountsWhole(m uint32) bool {
	aw, i, ok := c.row(m)
	if !ok {
		return false
	}
	apart := fronts.Of(aw.Framework[i]).Apart
	f, op := c.opOfItem(m)
	return len(apart) > 0 && slices.Contains(apart, lastName(f.b, calledSym(f.b, op)))
}

// noteUnread states on the chain's facts that item u, a call of scope Unread, puts something in front of routes it does not name.
func (c *wrapper) noteUnread(u uint32, facts *chainFacts) {
	aw, i, ok := c.row(u)
	if !ok || aw.RawPath[i] == model.NoStr {
		return
	}
	c.uncertain(facts, u, c.gr.fns[c.w.Fn[u]].x.Strings.At(aw.RawPath[i]))
}

// noteAllUnread is noteUnread of each of us, those of one reason together: a program has one for each of its plugins.
func (c *wrapper) noteAllUnread(us []uint32, facts *chainFacts) {
	places := map[string][]string{}
	var whys []string
	for _, u := range us {
		aw, i, ok := c.row(u)
		if !ok || aw.RawPath[i] == model.NoStr {
			continue
		}
		why := c.gr.fns[c.w.Fn[u]].x.Strings.At(aw.RawPath[i])
		if len(places[why]) == 0 {
			whys = append(whys, why)
		}
		if at := c.place(c.node[u]); !slices.Contains(places[why], at) {
			places[why] = append(places[why], at)
		}
	}
	for _, why := range whys {
		facts.add(model.CompletenessOpen, strings.Join(places[why], ", ")+": "+why)
	}
}

// throughAlways reports whether every way from the route's routers (depth 0) to a router nothing is around comes through maker m.
func (c *wrapper) throughAlways(m uint32, levels []*level, byMaker map[uint32]*level) bool {
	seen := map[uint32]bool{}
	var queue []*level
	for _, lv := range levels {
		if lv.depth == 0 {
			queue = append(queue, lv)
		}
	}
	for len(queue) > 0 {
		lv := queue[0]
		queue = queue[1:]
		c.gr.Stats.WrapWork.Add(1)
		if lv.maker == m || seen[lv.maker] {
			continue
		}
		seen[lv.maker] = true
		if len(lv.outer) == 0 || int(lv.maker) < len(c.w.Served) && c.w.Served[lv.maker] == 1 {
			return false
		}
		for _, o := range lv.outer {
			queue = append(queue, byMaker[o])
		}
	}
	return true
}

// noteNowhere states on the chain's facts why more middleware may be registered on router maker m by code the index
// does not hold: its router's uses are not all known (the engine is handed to code outside, a call with no rule).
func (c *wrapper) noteNowhere(m uint32, facts *chainFacts) {
	w := c.w
	if w.Nowhere[m] != model.CompletenessOpen {
		return
	}
	key := "uses_open"
	if w.NowhereKind[m] != model.NoStr {
		key = w.Strings.At(w.NowhereKind[m])
	}
	if key != writtenOutside {
		facts.add(model.CompletenessOpen, key+" "+w.NowhereReason[m].String())
	}
}

// levelItems are the items one router of route x's lineage puts in front of it, in the order they run; one that may stand there and may
// not is Open and named in facts.
func (c *wrapper) levelItems(x uint32, lv *level, facts *chainFacts) []wrapped {
	w := c.w
	at := func(u uint32) wrapped {
		it := wrapped{x: u, compl: lv.compl, reason: lv.reason}
		if !lv.always {
			it.compl, it.reason = model.CompletenessOpen, model.ReasonNotBuilt
			c.uncertain(facts, u, "in front where the route's router is mounted there; it is also reached another way")
		}
		if it.compl != model.CompletenessExact {
			it.aux = wrapRouterOpen
		}
		return it
	}
	open := func(u uint32, aux uint32, why string) wrapped {
		c.uncertain(facts, u, why)
		return wrapped{u, model.CompletenessOpen, model.ReasonNotBuilt, aux}
	}
	var out, later, layers []wrapped
	if int(lv.maker) < len(w.Fn) && c.node[lv.maker] != model.NoIndex {
		aw, i, _ := c.row(lv.maker)
		for _, u := range c.made[callKey{w.Fn[lv.maker], aw.Op[i]}] {
			out = append(out, at(u))
		}
		if aw.Kind[i] == model.ItemWith { // With(a, b) is an item for each
			for _, u := range c.withs[callKey{w.Fn[lv.maker], aw.Op[i]}] {
				out = append(out, at(u))
			}
		}
		for _, u := range c.writtenHere(c.here[lv.maker], facts) {
			if lv.maker != x && lv.apart {
				if len(lv.anchors) > 1 {
					c.uncertain(facts, u, "in front where the route's router is included there; it may be mounted as an application of its own")
				}
				continue
			}
			if lv.maker != x {
				out = append(out, at(u))
			}
		}
	}
	for _, r := range lv.anchors { // written in the mount that puts the inner router here
		y, ok := c.item[r]
		if !ok || y == x || y == lv.maker {
			continue
		}
		for _, u := range c.writtenHere(c.here[y], facts) {
			if len(lv.anchors) > 1 {
				out = append(out, open(u, wrapRouterOpen, "in front where the route's router is mounted there; it is also reached another way"))
			} else {
				out = append(out, at(u))
			}
		}
	}
	for _, u := range c.writtenHere(lv.passed, facts) {
		if lv.passedOpen {
			out = append(out, open(u, wrapRouterOpen, "in front where the route's router is mounted there; it is also reached another way"))
		} else {
			out = append(out, at(u))
		}
	}
	for _, u := range c.usesOn[lv.maker] {
		aw, i, _ := c.row(u)
		covers, known := c.covers(u, x)
		if known && !covers {
			continue
		}
		in, sure := c.stands(aw.Scope[i], c.node[u], lv.anchors)
		if !in {
			continue
		}
		it := wrapped{}
		switch {
		case !known:
			it = open(u, wrapPathOpen, "in front of the routes under its path; whether that covers this route is not known")
		case !sure:
			it = open(u, wrapOrderNotStored, c.onlyUnder(u, "in front only when it is registered before the route on the way taken: it is behind a condition, or its order is not known"))
			if aw.Scope[i] != model.UseScopeLater {
				facts.keys[len(facts.keys)-1] = c.place(c.node[u]) + ": " + c.onlyUnder(u, "in front only when it is registered: it is behind a condition, or its order is not known")
			}
		default:
			it = at(u)
		}
		if aw.Scope[i] == model.UseScopeEarlier {
			layers = append(layers, it)
		} else {
			later = append(later, it)
		}
	}
	order := func(items []wrapped, first int) {
		slices.SortStableFunc(items, func(a, b wrapped) int {
			na, nb := c.node[a.x], c.node[b.x]
			if before, decided := c.before(na, nb); decided {
				if before {
					return -first
				}
				return first
			}
			return first * (int(na) - int(nb))
		})
	}
	order(later, 1)
	order(layers, -1) // each layer is around what is there: the last one added runs first
	return append(append(out, layers...), later...)
}
