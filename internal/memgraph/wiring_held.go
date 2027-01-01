package memgraph

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The held wiring run (WiringRun, stored at publication as model.WiringRecord): joined at load into two families
// and the record's handler rows, numbered in wiring.go's range 50–59, and two held attributes. Nothing is computed
// here: every edge and value is a stored row of the record.
//   - FamOnRouter: a wiring item → each maker of the router its router operand can be (a maker item, or the node of
//     a framework's process-wide router); the row's completeness is the item's on-router completeness;
//   - FamMountedBy: a maker item → each item that mounts its router (its handler value's trajectory ends there);
//   - FamHandler gains, per item whose handler is a function value, the callables that value resolves to.
//
// Attributes on wiring items: router (the makers its on-router rows name) and routerRoot (its roots), each a key
// attribute whose values are the makers' node ids. An Open answer decides no value: a predicate on it and its negation are undecided with the answer's break, and a group puts the item in no
// group (the counts are lower bounds); the makers it names are still its on-router rows.
const (
	FamOnRouter graphaccess.Family = 55 + iota
	FamMountedBy
)

func init() {
	Families = append(Families, FamOnRouter, FamMountedBy)
	familyNames[FamOnRouter] = "on-router"
	familyNames[FamMountedBy] = "mounted-by"
	endNames[endRouterMaker] = "the wiring item that made a router (router-values)"
	familyDecls[FamOnRouter] = famDecl{Fanout: PerSite, Pairs: []pair{{KindWiring, KindWiring}, {KindWiring, KindDecl}}, Compl: true}
	familyDecls[FamMountedBy] = famDecl{Fanout: PerNode, Pairs: []pair{{KindWiring, KindWiring}}}
	registerAttrs(
		&heldAttr{Name: "router", Carriers: kinds(KindWiring), Has: (*Graph).wiringRouted, OpenHides: true,
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				if x, ok := gr.wiringItem(n); ok {
					gr.wiringRefs(gr.wiring.rec.OnTo, gr.wiring.rec.On[x], visit)
				}
			},
			Unknown: (*Graph).wiringUnknown,
			Open: func(gr *Graph, n uint32, _ []uint32) *undecided {
				x, ok := gr.wiringItem(n)
				if !ok {
					return nil
				}
				w := gr.wiring.rec
				return cmp.Or(gr.wiringOpen("router", w.OnCompl[x], w.OnReason[x], w.OnKind[x]), gr.wiringUnheld("router", w.OnTo, w.On[x]))
			}},
		&heldAttr{Name: "routerRoot", Carriers: kinds(KindWiring), Has: (*Graph).wiringRooted, OpenHides: true,
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				if x, ok := gr.wiringItem(n); ok {
					gr.wiringRefs(gr.wiring.rec.RootTo, gr.wiring.rec.Roots[x], visit)
				}
			},
			Unknown: (*Graph).wiringUnknown,
			Open: func(gr *Graph, n uint32, _ []uint32) *undecided {
				x, ok := gr.wiringItem(n)
				if !ok {
					return nil
				}
				w := gr.wiring.rec
				return cmp.Or(gr.wiringOpen("routerRoot", w.RootCompl[x], w.RootReason[x], w.RootKind[x]),
					gr.wiringUnheld("routerRoot", w.RootTo, w.Roots[x]))
			}},
	)
}

// wiringHeld is the generation's wiring run as the load holds it.
type wiringHeld struct {
	rec *model.WiringRecord // nil when the generation has none (or the run failed: absent)
	// absent is why the run failed at publication (detail: what failed); ReasonInvalid when it did not
	absent model.Reason
	// lacks is, on a record the run made without an input record, that input's Absent reason (model.WiringHead.Lacks): an answer reading what the record builds carries it (runAbsences); ReasonInvalid when it lacks none
	lacks  model.Reason
	detail string
	// node is each record item's wiring node (model.NoIndex: its callable is not held, a per-scope load); item is
	// the inverse
	node []uint32
	item map[uint32]uint32
	// chains are the chain facts of each route item (wiring_chain_attrs.go), by record item
	chains map[uint32]*chainFacts
	// defaults are the nodes of the process-wide routers, one per record Defaults row
	defaults []uint32
	// full are each item's full paths (wiring_fullpath.go), held at load; an item whose rule names no join has none
	full []prefixes
	// listWrites are the value nodes that write a list router's contents other than its elements (listWriteNodes),
	// made once on first use (listWritesOnce): questions asked concurrently share them
	listWritesOnce sync.Once
	listWrites     map[uint32]bool
	// own are the routes registered in the form of a router of the program's own, by call (own_routes.go), made the same way
	ownOnce  sync.Once
	own      map[uint32]*ownRoute
	served   []*servedFile          // file_routes.go
	before   map[string]*servedFile // the files whose function may run before others (fronts.FilesBefore), by directory
	unlisted map[uint32]bool        // the files of them no route is listed of
	// inst are, per call value of an instance (wiring_inst_held.go), its rows in the record's instance columns
	inst map[uint32][]uint32
	// routesOnly: the record is held for its routes alone, on a load made before it was stored (HoldWiringRoutes):
	// its rows are no edges of the graph
	routesOnly bool
	// entries are the entry kinds the manifest's entry rows name per callable key (fileRole, built once)
	entriesOnce sync.Once
	entries     map[model.KeyHash][]model.EntryKind
}

// loadWiring holds the generation's wiring run, if it has one (none until publication stores it: the wiring run's own
// load holds none). A run that failed at publication (an Absent record) is held as no run, its reason and detail
// kept for the generation's absence.
func (gr *Graph) loadWiring(ctx context.Context) error {
	rec, _, err := gr.g.Wiring(ctx, WiringCode())
	if err != nil {
		return err
	}
	gr.setWiring(rec)
	return nil
}

// setWiring holds wiring record rec (nil: none; Absent: its reason and detail, no record).
func (gr *Graph) setWiring(rec *model.WiringRecord) {
	if rec != nil && rec.Head.Absent != model.ReasonInvalid {
		gr.wiring.absent, gr.wiring.detail, rec = rec.Head.Absent, rec.Strings.At(0), nil
	}
	if rec != nil {
		gr.wiring.lacks = rec.Head.Lacks
	}
	gr.wiring.rec = rec
	gr.forgetFileRoles() // a file's roles read its wiring items
}

// defaultRouterKey is the declaration key of the node of catalogue package fw's process-wide router (net/http's
// DefaultServeMux): one node per framework, named by its package's number.
func defaultRouterKey(fw model.FrameworkID) DeclKey {
	return DeclKey{Unit: model.NoIndex, Ext: model.LinkUnitLibrary, Path: fmt.Sprintf("the process-wide router of catalogue package %d", fw),
		Plane: KindDecl}
}

// internDefaultRouters numbers the process-wide routers the held record names, before the node columns are made.
func (gr *Graph) internDefaultRouters() {
	if gr.wiring.rec == nil {
		return
	}
	for _, fw := range gr.wiring.rec.Defaults {
		gr.wiring.defaults = append(gr.wiring.defaults, gr.intern(defaultRouterKey(fw)))
	}
}

// wiringRows appends the held record's rows. An item whose callable is held must be one of its wiring items: a
// record that names another fails the load (it was computed from other facts).
func (gr *Graph) wiringRows(rows []row) ([]row, error) {
	w := gr.wiring.rec
	if w == nil {
		return rows, nil
	}
	if err := gr.numberWiring(); err != nil {
		return nil, err
	}
	ref := func(m uint32) (uint32, bool) {
		n := gr.wiringRef(m)
		return n, n != model.NoIndex
	}
	for x, n := range gr.wiring.node {
		if n == model.NoIndex {
			continue
		}
		for _, m := range w.OnTo[w.On[x].Off : w.On[x].Off+w.On[x].N] {
			if to, ok := ref(m); ok {
				rows = append(rows, row{from: n, to: to, fam: FamOnRouter, compl: w.OnCompl[x], reason: w.OnReason[x]})
			}
		}
		for _, p := range w.MountBy[w.Mounts[x].Off : w.Mounts[x].Off+w.Mounts[x].N] {
			if to, ok := ref(p); ok {
				rows = append(rows, row{from: n, to: to, fam: FamMountedBy})
			}
		}
		f := gr.fns[gr.Owner[n]]
		kind := uint32(f.x.Wiring.Kind[gr.Local(n)])
		for _, c := range w.HandlerTo[w.Handlers[x].Off : w.Handlers[x].Off+w.Handlers[x].N] {
			rows = append(rows, row{from: n, to: c, fam: FamHandler, aux: kind})
		}
	}
	return gr.instanceRows(rows)
}

// HoldWiringRoutes holds the generation's wiring record, stored after this publication load was made, for the
// network run alone (NetworkRun reads its route items, their full paths and their handlers): the record's items are
// numbered to their wiring nodes and their full paths computed, as a load holding the record does, without its rows
// (the graph's edges are those of the load). A load that holds a record already is refused.
func (gr *Graph) HoldWiringRoutes(ctx context.Context) error {
	rec, _, err := gr.g.Wiring(ctx, WiringCode())
	if err != nil {
		return err
	}
	return gr.HoldWiringRoutesOf(rec)
}

// HoldWiringRoutesOf is HoldWiringRoutes with wiring record rec made on this load and not stored (index-build
// -publish-record, on a load holding no stored wiring record: LoadPublicationFresh).
func (gr *Graph) HoldWiringRoutesOf(rec *model.WiringRecord) error {
	if gr.wiring.rec != nil || gr.wiring.absent != model.ReasonInvalid {
		return errors.New("memgraph: HoldWiringRoutes on a graph that holds a wiring record already")
	}
	gr.setWiring(rec)
	if gr.wiring.rec == nil {
		return nil
	}
	if err := gr.numberWiring(); err != nil {
		return err
	}
	gr.wiring.routesOnly = true
	gr.holdFullPaths()
	return nil
}

// numberWiring numbers the held record's items to their wiring nodes (wiring.node, wiring.item). An item whose callable
// is held must be one of its wiring items: a record that names another fails (it was computed from other facts).
func (gr *Graph) numberWiring() error {
	w := gr.wiring.rec
	gr.wiring.node = make([]uint32, w.Head.Items)
	gr.wiring.item = make(map[uint32]uint32, w.Head.Items)
	for x := range w.Fn {
		gr.wiring.node[x] = model.NoIndex
		c := w.Fn[x]
		if int(c) >= len(gr.fns) {
			return fmt.Errorf("%w: the wiring record's item %d names call-layer node %d of %d", store.ErrCorrupt, x, c, len(gr.fns))
		}
		f := gr.fns[c]
		if f == nil {
			continue // not held: a per-scope load
		}
		if w.Row[x] >= f.n[5] {
			return fmt.Errorf("%w: the wiring record's item %d is row %d of %s, which holds %d wiring items", store.ErrCorrupt, x,
				w.Row[x], gr.NodeID(c), f.n[5])
		}
		n := f.off[5] + w.Row[x]
		gr.wiring.node[x], gr.wiring.item[n] = n, uint32(x)
	}
	return nil
}

// itemHandlers are the handlers of wiring node n, record item x, in the order of its FamHandler edges on a load
// holding the record: those its callable's stored wiring rows name (fnWiringRows, every load's), then those the
// record adds (wiringRows). On a load made before the record (HoldWiringRoutes) the record's are not edges of the
// graph, so they are read from the record; on a load holding it they are edges already.
func (gr *Graph) itemHandlers(n, x uint32) []uint32 {
	var out []uint32
	gr.Fwd.Edges(n, FamHandler, func(k uint32) { out = append(out, gr.Fwd.To[k]) })
	if !gr.wiring.routesOnly {
		return out
	}
	w := gr.wiring.rec
	return append(out, w.HandlerTo[w.Handlers[x].Off:w.Handlers[x].Off+w.Handlers[x].N]...)
}

// wiringItem is wiring node n's row in the held record.
func (gr *Graph) wiringItem(n uint32) (uint32, bool) {
	if gr.wiring.rec == nil || gr.Kinds[n] != KindWiring {
		return 0, false
	}
	x, ok := gr.wiring.item[n]
	return x, ok
}

// wiringRouted reports whether wiring node n has a router (its on-router completeness is stated); wiringRooted
// whether it has roots stated. With no record held, every wiring item carries both (their values are not known).
func (gr *Graph) wiringRouted(n uint32) bool {
	x, ok := gr.wiringItem(n)
	return !ok && gr.Kinds[n] == KindWiring || ok && gr.wiring.rec.OnCompl[x] != model.CompletenessInvalid
}

func (gr *Graph) wiringRooted(n uint32) bool {
	x, ok := gr.wiringItem(n)
	return !ok && gr.Kinds[n] == KindWiring || ok && gr.wiring.rec.RootCompl[x] != model.CompletenessInvalid
}

// wiringUnknown is why a wiring item's router and roots are not known: the generation holds no wiring run (it
// failed at publication, or was never made), or the item's callable has no across facts.
func (gr *Graph) wiringUnknown(n uint32) model.Reason {
	switch {
	case gr.Kinds[n] != KindWiring:
		return model.ReasonInvalid
	case gr.wiring.absent != model.ReasonInvalid:
		return gr.wiring.absent
	case gr.wiring.rec == nil:
		return model.ReasonNotBuilt
	}
	if _, ok := gr.wiring.item[n]; !ok {
		return model.ReasonInternalFailure // a held wiring item the record does not name
	}
	return model.ReasonInvalid
}

// wiringRefs visits the node ids of the maker references of span sp of col.
func (gr *Graph) wiringRefs(col []uint32, sp model.Span, visit func(string)) {
	for _, m := range col[sp.Off : sp.Off+sp.N] {
		if n := gr.wiringRef(m); n != model.NoIndex {
			visit(gr.NodeID(n))
		}
	}
}

// wiringRef is the node of maker reference m: an item's wiring node (model.NoIndex: its callable is not held), or
// a process-wide router's node.
func (gr *Graph) wiringRef(m uint32) uint32 {
	if int(m) < len(gr.wiring.node) {
		return gr.wiring.node[m]
	}
	return gr.wiring.defaults[int(m)-len(gr.wiring.node)]
}

// wiringUnheld is the undecided of attribute name whose stored makers (span sp of col) include one a per-scope load
// does not hold: that maker has no node, so the values the attribute shows are not all its values.
func (gr *Graph) wiringUnheld(name string, col []uint32, sp model.Span) *undecided {
	for _, m := range col[sp.Off : sp.Off+sp.N] {
		if gr.wiringRef(m) == model.NoIndex {
			return &undecided{kind: "absent", reason: model.ReasonNotBuilt, detail: name + " names a maker this per-scope load does not hold"}
		}
	}
	return nil
}

// wiringOpen is the undecided of an Open answer stored for attribute name: its break kind and reason.
func (gr *Graph) wiringOpen(name string, c model.Completeness, why model.Reason, kind model.StrIx) *undecided {
	return wiringOpenIn(gr.wiring.rec, name, c, why, kind)
}

// wiringOpenIn is the undecided of an Open answer stored in wiring record w for attribute name.
func wiringOpenIn(w *model.WiringRecord, name string, c model.Completeness, why model.Reason, kind model.StrIx) *undecided {
	if c != model.CompletenessOpen {
		return nil
	}
	k := "open"
	if kind != model.NoStr {
		if k = w.Strings.At(kind); k == writtenOutside {
			k = "accessor_set"
		}
	}
	return &undecided{kind: k, reason: why, detail: name + " is open"}
}
