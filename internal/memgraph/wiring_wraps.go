package memgraph

import (
	"cmp"
	"fmt"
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
// A row says about its member and place, nothing more: it is Exact when the item is on a router of the route's
// lineage that is found and the item's place against the route's (or against the group made from the router) is
// stored. It is Open, its Form naming why, when the item's place is not stored (order_not_stored: parallel branches,
// a function run by several calls none of which orders it), or when an outer router of the lineage is one of several
// (router_open: a router mounted twice). A route registered through a function called with several routers has the
// chain of each router, the rows of router k (the k-th maker of its on-router rows) marked "branch k".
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
	wrapReasonMask     = 0xff
	wrapBranchShift    = 8
)

func init() {
	Families = append(Families, FamWrappedBy)
	familyNames[FamWrappedBy] = "wrapped-by"
	familyDecls[FamWrappedBy] = famDecl{Fanout: PerSite, Pairs: []pair{{KindWiring, KindWiring}}, Slot: true, SlotInAnswer: true, Compl: true,
		SlotMeans:   "the middleware's place in the chain a request runs through, the first 0",
		AuxData:     "why the row is not Exact (the low byte: order_not_stored, router_open) and, above it, the router of a route made on several the row's chain is of (branch k, 1 on)",
		AuxValues:   map[string]uint32{"order_not_stored": wrapOrderNotStored, "router_open": wrapRouterOpen},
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
	runners map[uint32][]uint32 // a callable → the Pass item nodes at the calls running it
	orders  map[uint32]*fnOrder // a callable → the order of its items
	usesOn  map[uint32][]uint32 // a maker reference → its Use items of scope Later or All
	made    map[callKey][]uint32
	own     map[callKey][]uint32
	decor   map[model.KeyHash][]uint32 // a declaration → the decorator middleware items applied to it (UseScopeDecorated)
	// the frameworks with a decorator middleware item applied to a declaration not known: the chain of each of their
	// routes is Open (decorator_open)
	decorOpen map[model.FrameworkID]bool
}

// row is record item x's AcrossWiring and row (ok false: its callable has no across facts).
func (c *wrapper) row(x uint32) (*model.AcrossWiring, uint32, bool) { return wiringRowOf(c.gr, c.w, x) }

// wrapRecord computes the FamWrappedBy rows and the chain facts of every HTTP route item of wiring record w, whose
// item x is wiring node node[x] of this graph (the wiring run's, which holds every item), and stores them in w's Wrap
// and Chain columns; intern puts a chain's reason into w's strings. The registration order across functions is read
// from the graph's FamOrderEntry rows.
func (gr *Graph) wrapRecord(w *model.WiringRecord, node []uint32, intern func(string) model.StrIx) {
	c := &wrapper{gr: gr, w: w, node: node, runners: map[uint32][]uint32{}, orders: map[uint32]*fnOrder{}, usesOn: map[uint32][]uint32{},
		made: map[callKey][]uint32{}, own: map[callKey][]uint32{}, decor: map[model.KeyHash][]uint32{},
		decorOpen: map[model.FrameworkID]bool{}}
	for _, n := range node {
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
		if !ok || aw.Kind[i] != model.ItemUse {
			continue
		}
		key := callKey{w.Fn[x], aw.Op[i]}
		switch aw.Scope[i] {
		case model.UseScopeLater, model.UseScopeAll:
			for _, m := range w.OnTo[w.On[x].Off : w.On[x].Off+w.On[x].N] {
				c.usesOn[m] = append(c.usesOn[m], uint32(x))
			}
		case model.UseScopeMade:
			c.made[key] = append(c.made[key], uint32(x))
		case model.UseScopeCall:
			c.own[key] = append(c.own[key], uint32(x))
		case model.UseScopeDecorated:
			if aw.Type[i] == (model.KeyHash{}) {
				c.decorOpen[aw.Framework[i]] = true
			} else {
				c.decor[aw.Type[i]] = append(c.decor[aw.Type[i]], uint32(x))
			}
		case model.UseScopeInvalid, model.UseScopeEarlier:
		}
	}
	for x := range w.Fn {
		w.Wrap = append(w.Wrap, model.Span{Off: uint32(len(w.WrapTo))})
		w.Chain = append(w.Chain, model.Span{Off: uint32(len(w.ChainKeys))})
		w.ChainCompl = append(w.ChainCompl, model.CompletenessInvalid)
		aw, i, ok := c.row(uint32(x))
		if !ok || aw.Entry[i] != model.EntryHTTPRoute || aw.Kind[i] != model.ItemRoute && aw.Kind[i] != model.ItemServe {
			continue
		}
		items, facts := c.chain(uint32(x))
		if aw.Kind[i] == model.ItemRoute {
			// a Serve is no route: the routers it serves are its own answer (its handler), already a gap of the
			// question where it is open; a chain's reasons are a route's
			w.ChainCompl[x] = cmp.Or(facts.compl, model.CompletenessExact)
			for _, k := range facts.keys {
				w.ChainKeys = append(w.ChainKeys, intern(k))
			}
			w.Chain[x].N = uint32(len(w.ChainKeys)) - w.Chain[x].Off
		}
		for _, branch := range items {
			for rank, u := range branch {
				w.WrapTo, w.WrapSlot = append(w.WrapTo, u.x), append(w.WrapSlot, uint32(rank))
				w.WrapCompl, w.WrapReason, w.WrapAux = append(w.WrapCompl, u.compl), append(w.WrapReason, u.reason), append(w.WrapAux, u.aux)
			}
		}
		w.Wrap[x].N = uint32(len(w.WrapTo)) - w.Wrap[x].Off
	}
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

// level is one router on a route's lineage: the router item that made it, the item whose registration order its Uses
// must precede (the route for its own router; for an outer router, the item that made the inner one), and how
// completely the lineage is known down to it.
type level struct {
	maker  uint32
	anchor uint32 // a wiring node
	depth  int
	compl  model.Completeness
	reason model.Reason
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
	}
	return out, facts
}

// lineage is the chain of route item x on the router start (none: the routers its on-router rows name, which are
// none or not known). several: the route has several routers, so each is exact for its own chain.
func (c *wrapper) lineage(x uint32, start []uint32, several bool, facts *chainFacts) []wrapped {
	w, gr := c.w, c.gr
	route := c.node[x]
	var levels []level
	seen := map[uint32]bool{}
	var queue []level
	// push puts the routers makers of record item (the item they are the routers of) onto the lineage. A router found
	// is a router the item is on: the rows of its Uses are exact. That the on-router answer is also open (an exported
	// function's parameter, a call with no rule on the way) says that the item may be on other routers too, which no
	// row states: it is a reason of the chain (chainFacts). With no router found, which Uses are in front is not known:
	// no row, the chain Open (router_unknown).
	push := func(makers []uint32, item, anchor uint32, depth int, compl model.Completeness, reason model.Reason) {
		own := w.OnCompl[item]
		if own == model.CompletenessOpen {
			key := "on_router_open"
			if w.OnKind[item] != model.NoStr {
				key = w.Strings.At(w.OnKind[item])
			}
			facts.add(model.CompletenessOpen, key+" "+w.OnReason[item].String())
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
			if !seen[m] {
				seen[m] = true
				queue = append(queue, level{m, anchor, depth, known, why})
			}
		}
	}
	pushOn := func(item, anchor uint32, depth int, compl model.Completeness, reason model.Reason) {
		sp := w.On[item]
		push(w.OnTo[sp.Off:sp.Off+sp.N], item, anchor, depth, compl, reason)
	}
	if len(start) == 0 {
		pushOn(x, route, 0, model.CompletenessExact, model.ReasonInvalid) // a Serve's routers are the ones its handler is
	} else {
		push(start, x, route, 0, model.CompletenessExact, model.ReasonInvalid)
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
		pushOn(m, c.node[m], lv.depth+1, lv.compl, lv.reason)
		for _, mount := range w.MountBy[w.Mounts[m].Off : w.Mounts[m].Off+w.Mounts[m].N] {
			if c.node[mount] != model.NoIndex {
				pushOn(mount, c.node[mount], lv.depth+1, lv.compl, lv.reason)
			}
		}
	}
	slices.SortStableFunc(levels, func(a, b level) int { return b.depth - a.depth })
	var out []wrapped
	have := map[uint32]bool{}
	add := func(u wrapped) {
		if !have[u.x] {
			have[u.x] = true
			out = append(out, u)
		}
	}
	for _, lv := range levels {
		for _, u := range c.levelItems(lv) {
			add(u)
		}
	}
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
	if c.decorOpen[aw.Framework[i]] {
		facts.add(model.CompletenessOpen, "decorator_open "+model.ReasonNotBuilt.String())
	}
	return out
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
	facts.add(model.CompletenessOpen, key+" "+w.NowhereReason[m].String())
}

// levelItems are the items one router of a lineage puts in front of the route, in the order they run.
func (c *wrapper) levelItems(lv level) []wrapped {
	w := c.w
	var out []wrapped
	at := func(u uint32) wrapped {
		it := wrapped{x: u, compl: lv.compl, reason: lv.reason}
		if lv.compl != model.CompletenessExact {
			it.aux = wrapRouterOpen
		}
		return it
	}
	if int(lv.maker) < len(w.Fn) && c.node[lv.maker] != model.NoIndex {
		aw, i, _ := c.row(lv.maker)
		for _, u := range c.made[callKey{w.Fn[lv.maker], aw.Op[i]}] {
			out = append(out, at(u))
		}
		if aw.Kind[i] == model.ItemWith {
			out = append(out, at(lv.maker))
		}
	}
	var later []wrapped
	for _, u := range c.usesOn[lv.maker] {
		aw, i, _ := c.row(u)
		if aw.Scope[i] == model.UseScopeAll {
			later = append(later, at(u))
			continue
		}
		switch before, decided := c.before(c.node[u], lv.anchor); {
		case decided && before:
			later = append(later, at(u))
		case !decided:
			later = append(later, wrapped{u, model.CompletenessOpen, model.ReasonNotBuilt, wrapOrderNotStored})
		}
	}
	slices.SortStableFunc(later, func(a, b wrapped) int {
		na, nb := c.node[a.x], c.node[b.x]
		if before, decided := c.before(na, nb); decided {
			if before {
				return -1
			}
			return 1
		}
		return int(na) - int(nb)
	})
	return append(out, later...)
}
