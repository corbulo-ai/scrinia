package memgraph

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"sync/atomic"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Profile holds generation g in memory: every repository callable's facts are mapped and numbered, then every
// family's rows are read into edges, per build unit through the capacity fan-out (width and memory from limits).
// With a clock (now), each phase's wall time and each family's busy time (summed over the fan-out's units) are
// measured. With units, only those build units' callables and link rows are held (a per-scope
// load): the call layer is held whole.
func Profile(ctx context.Context, g *store.Generation, lim *capacity.Limits, now func() time.Time, units []uint32) (*Graph, *LoadProfile, error) {
	return load(ctx, g, lim, now, units, nil, false, false)
}

// ProfileLayers is Profile of the whole generation with the calls that layers name as store calls too (StoreLayer).
func ProfileLayers(ctx context.Context, g *store.Generation, lim *capacity.Limits, now func() time.Time, layers []StoreLayer) (*Graph, *LoadProfile, error) {
	return load(ctx, g, lim, now, nil, layers, false, false)
}

// LoadPublication holds generation g whole for the publication's runs, as the reach run reads it: without the
// generation's reach record (the run computes it), keeping what the joins that read the record need (JoinReach),
// so the runs after it hold the generation with its record without loading it again.
func LoadPublication(ctx context.Context, g *store.Generation, lim *capacity.Limits) (*Graph, *LoadProfile, error) {
	return load(ctx, g, lim, nil, nil, nil, true, false)
}

// LoadPublicationFresh is LoadPublication holding none of the records the units after the reach run store (wiring,
// network, similarity, sync, persisted data), as publication's load of a generation holds it before they ran
// (index-build -publish-record, which runs them all again; publication's own load, pipeline valueFlowRun, belowRun and reachRun,
// whose later runs make or reuse each record in order): a stored record of another build or an earlier publication
// changes what the runs read (a held network record's payload edges are hops the site-state payloads' value calls
// follow), and a held wiring record refuses HoldWiringRoutes.
func LoadPublicationFresh(ctx context.Context, g *store.Generation, lim *capacity.Limits) (*Graph, *LoadProfile, error) {
	return load(ctx, g, lim, nil, nil, nil, true, true)
}

// load holds g; a publication load (LoadPublication) reads no reach or below record and keeps the reach joins'
// inputs.
func load(ctx context.Context, g *store.Generation, lim *capacity.Limits, now func() time.Time, only []uint32, layers []StoreLayer, publication, fresh bool) (*Graph, *LoadProfile, error) {
	prof := &LoadProfile{Family: map[graphaccess.Family]time.Duration{}}
	var last time.Time
	if now != nil {
		last = now()
	}
	phase := func(name string) {
		if now != nil {
			t := now()
			prof.Phases = append(prof.Phases, PhaseCost{Name: name, Wall: t.Sub(last)})
			last = t
		}
	}
	cl, ok, err := g.CallLayer(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		// the generation stores no call layer (its manifest lists none; one it cannot read is ErrNeedsReindex): it
		// holds no function, and every question over it answers nothing
		cl = &model.CallLayer{Fwd: model.CallLayerEdges{Off: []uint32{0}}, Rev: model.CallLayerEdges{Off: []uint32{0}}}
	}
	gr := &Graph{g: g, lim: lim, cl: cl, fns: make([]*fnInfo, len(cl.Nodes.Unit)), Decls: map[DeclKey]uint32{},
		repo: map[unitKey]uint32{}, ext: map[extKey]uint32{}, byKey: map[model.KeyHash][]uint32{}, fallbacks: map[uint32]fallbackInfo{}, valueSets: map[uint32]valueSetInfo{}}
	var reach, belowErr, flowErr error
	var rr *model.ReachRecord
	var below *model.BelowRecord     // the below run's record, held once the graph's key nodes are (HoldBelow)
	var vflow *model.ValueFlowRecord // the value-flow record, held once the graph's functions are (holdFlow)
	switch {
	case !ok:
		// the reach, below, wiring, network and similarity records are numbered by the call layer: without it
		// none is read
	case publication:
		gr.join = &reachJoin{} // the publication's runs store the reach and below records after this load
	default:
		rr, _, reach = gr.g.Reach(ctx, reachCode) // held once the call layer names all candidates (nameBehind)
		below, belowErr = gr.loadBelow(ctx)
		vflow, flowErr = gr.loadFlow(ctx)
	}
	if below != nil && below.Head.Absent != model.ReasonInvalid {
		gr.below.absent, gr.below.detail = below.Head.Absent, below.Detail.At(0) // the generation's absence reads it
	}
	if err := cmp.Or(reach, belowErr, flowErr); err != nil {
		return nil, nil, err
	}
	if ok && !fresh {
		if err := cmp.Or(gr.loadWiring(ctx), gr.loadNetwork(ctx), gr.loadSimilarity(ctx), gr.loadCloser(ctx), gr.loadPersist(ctx)); err != nil {
			return nil, nil, err
		}
	}
	nunits := g.UnitCount()
	byUnit := make([][]uint32, nunits)
	for c, u := range cl.Nodes.Unit {
		if u == model.NoIndex {
			k := extKey{kind: cl.Nodes.Kind[c], key: cl.Nodes.Key[c]}
			if d, dup := gr.ext[k]; dup {
				// a key is a declaration's digest within its kind: two nodes of one kind and key are one identity
				// the call layer split, and an id or link row could name only one of them
				return nil, nil, fmt.Errorf("memgraph: call-layer nodes %d and %d are both external %v %x", d, c, k.kind, k.key[:4])
			}
			gr.ext[k] = uint32(c)
			continue
		}
		if int(u) >= nunits {
			return nil, nil, fmt.Errorf("memgraph: call-layer node %d names unit %d of %d", c, u, nunits)
		}
		byUnit[u] = append(byUnit[u], uint32(c))
		if d, dup := gr.repo[unitKey{u, cl.Nodes.Key[c]}]; dup {
			// a key names one callable of a unit: a link row of either would be read against the other's body
			return nil, nil, fmt.Errorf("memgraph: call-layer nodes %d and %d are both unit %d's callable %x", d, c, u, cl.Nodes.Key[c][:4])
		}
		gr.repo[unitKey{u, cl.Nodes.Key[c]}] = uint32(c)
		gr.byKey[cl.Nodes.Key[c]] = append(gr.byKey[cl.Nodes.Key[c]], uint32(c))
	}
	held := make([]bool, nunits)
	for u := range held {
		held[u] = only == nil
	}
	for _, u := range only {
		if int(u) < nunits {
			held[u] = true
		}
	}
	for u := range byUnit {
		if held[u] {
			prof.Units++
		} else {
			byUnit[u] = nil
		}
	}
	phase("call layer")
	units := make([]capacity.Unit, nunits)
	for u := range units {
		units[u] = capacity.Unit{Name: fmt.Sprintf("memgraph unit %d", u)}
	}
	// pass 1: map every callable's facts and count its nodes
	err = capacity.Ordered(ctx, lim, capacity.QuestionMemory, "memgraph-map", units, nil,
		func(ctx context.Context, u int) ([]*fnInfo, error) {
			out := make([]*fnInfo, len(byUnit[u]))
			for i, c := range byUnit[u] {
				f, err := gr.mapFn(ctx, c)
				if err != nil {
					return nil, err
				}
				out[i] = f
			}
			return out, nil
		},
		func(u int, fs []*fnInfo) error {
			for i, c := range byUnit[u] {
				gr.fns[c] = fs[i]
			}
			return nil
		})
	if err != nil {
		return nil, nil, err
	}
	phase("map facts")
	next := uint32(len(cl.Nodes.Unit))
	for _, f := range gr.fns {
		if f == nil {
			continue
		}
		gr.Stats.Callables++
		if f.absent {
			gr.Stats.Absent++
		}
		for k := range f.n {
			f.off[k] = next
			next += f.n[k]
		}
	}
	gr.declBase = next
	// pass 2: every family's rows, per unit; the commit interns the unit's pending declaration ends in unit order
	var rows []row
	err = capacity.Ordered(ctx, lim, capacity.QuestionMemory, "memgraph-rows", units, nil,
		func(ctx context.Context, u int) (*unitRows, error) {
			ur := &unitRows{clock: newFamClock(now)}
			for _, c := range byUnit[u] {
				if err := gr.callableRows(ur, c); err != nil {
					return nil, err
				}
			}
			ur.clock.mark(graphaccess.FamLink)
			if !held[u] {
				return ur, nil
			}
			if err := gr.linkRows(ctx, ur, uint32(u)); err != nil {
				return nil, err
			}
			ur.clock.mark(graphaccess.FamInvalid)
			return ur, nil
		},
		func(_ int, ur *unitRows) error {
			ids := make([]uint32, len(ur.pending))
			for i, k := range ur.pending {
				ids[i] = gr.intern(k)
				if key, ok := ur.extKeys[k]; ok {
					if gr.extKeys == nil {
						gr.extKeys = map[uint32]string{}
					}
					gr.extKeys[ids[i]] = key
				}
			}
			if len(ur.published) > 0 && gr.published == nil {
				gr.published = map[uint32]string{}
			}
			maps.Copy(gr.published, ur.published) // one declaration has one published name, in every unit's rows
			if len(ur.overloads) > 0 && gr.overloads == nil {
				gr.overloads = map[uint32]overload{}
			}
			maps.Copy(gr.overloads, ur.overloads)
			if len(ur.standard) > 0 && gr.standard == nil {
				gr.standard = map[uint32]bool{}
			}
			maps.Copy(gr.standard, ur.standard)
			for _, r := range ur.rows {
				if r.from&pendingBit != 0 {
					r.from = ids[r.from&^pendingBit]
				}
				if r.to&pendingBit != 0 {
					r.to = ids[r.to&^pendingBit]
				}
				rows = append(rows, r)
			}
			gr.Stats.LinkTables += ur.tables
			ur.clock.addTo(prof.Family)
			return nil
		})
	if err != nil {
		return nil, nil, err
	}
	gr.gapFns = gr.withGaps()
	if err := gr.postingRows(ctx, &rows); err != nil {
		return nil, nil, err
	}
	if err := gr.constantRows(ctx, &rows); err != nil { // the package constants' nodes and their literals (constants.go)
		return nil, nil, err
	}
	if err := gr.fallbackRows(ctx, &rows); err != nil { // after the link rows: they number the fallback nodes
		return nil, nil, err
	}
	gr.internDefaultRouters()
	if err := gr.noteServed(ctx); err != nil {
		return nil, nil, err
	}
	if err := gr.readAggregates(ctx); err != nil { // after every other interning: the tag-key fields' nodes come last
		return nil, nil, err
	}
	phase("stored rows")
	if err := gr.addLayers(layers); err != nil {
		return nil, nil, err
	}
	if err := gr.nodeColumns(ctx, lim); err != nil {
		return nil, nil, err
	}
	if err := gr.holdKeys(ctx, lim); err != nil { // the names of the functions and declarations (N1), by which noteBehind knows a method
		return nil, nil, err
	}
	gr.noteBehind()
	gr.notePrinted()
	recorded := 0
	if rr != nil {
		recorded = len(rr.Dispatch)
	}
	gr.nameBehind(recorded)
	rows = gr.printedRows(rows)
	if !publication {
		if err := gr.holdReach(rr); err != nil {
			return nil, nil, err
		}
	}
	// a dispatch candidate row carries the reach record's decision (model.CandidateReach) as its flag; a record
	// without the column (an older run) leaves every row undecided by it, every candidate kept (reachrta.go); one
	// whose column does not match the call layer's rows is refused (holdReach)
	var dispatch []model.CandidateReach
	if gr.reach != nil && len(gr.reach.Dispatch) != 0 {
		dispatch = gr.reach.Dispatch
	}
	for c := range gr.cl.Fwd.Off[:len(gr.cl.Fwd.Off)-1] {
		e := &gr.cl.Fwd
		for r := e.Off[c]; r < e.Off[c+1]; r++ {
			flag, why := uint8(0), model.ReasonInvalid
			switch {
			case dispatch != nil:
				flag, why = uint8(dispatch[r]), gr.reach.DispatchWhy[r] // an undecided row's reason (candidateGap)
			case gr.join != nil && gr.cl.Nodes.Flags[c]&model.CallableNode != 0 && e.Aux[r]&model.AuxCreation == 0:
				flag = reachPending // a dispatch candidate row the join decides (holdDispatchDecisions)
			}
			rows = append(rows, row{from: uint32(c), to: e.To[r], fam: graphaccess.FamCall, kind: e.Kind[r], aux: e.Aux[r], slot: e.Sites[r], compl: e.Compl[r],
				flag: flag, reason: why})
		}
	}
	if rows, err = gr.structureRows(rows); err != nil {
		return nil, nil, err
	}
	order := famOrder(rows)
	gr.Fwd = build(rows, order, len(gr.Kinds), false)
	gr.Rev = build(rows, order, len(gr.Kinds), true)
	prof.CSRRows += 2 * len(rows)
	stored := len(rows) // the rows the CSR holds: the joins below read it and only append to rows
	phase("CSR of the stored rows")
	if err := gr.loadAdvisories(ctx); err != nil {
		return nil, nil, err
	}
	gr.markDeferred()
	gr.holdClosedCallees()
	// which callables are async and coroutines, before the flow rows: a coroutine's call runs nothing of its body
	// where a library call runs it (coroutinesRunElsewhere)
	if err := gr.holdAsync(ctx); err != nil {
		return nil, nil, err
	}
	gr.holdLoaded()
	gr.holdRepoPackages() // before the flow rows: which fields a library declares (libraryPartRows)
	gr.raiseMemo = make([]atomic.Uint32, len(gr.fns))
	gr.classes = &handlerClasses{}
	flow, err := gr.flowRows(ctx, lim, byUnit, now, prof.Family)
	gr.classes = nil
	if err != nil {
		return nil, nil, err
	}
	// the invoke rows join a library call's stored rule rows with the invoked operand's stored origins
	gr.unbound = gr.valueCalledUnbound()
	invoked, err := gr.invokeJoin(ctx, lim, byUnit)
	if err != nil {
		return nil, nil, err
	}
	if err := gr.heldLoads(ctx, lim); err != nil {
		return nil, nil, err
	}
	if !publication {
		// the below run's run summary at each call, before the rows that read it (a publication load joins it once
		// the below run stores it: JoinRuns)
		gr.holdRuns(below)
		gr.runs.joined = true
	}
	if gr.join != nil {
		gr.keepCandidates()
	}
	flow = append(flow, invoked...)
	phase("value-flow joins")
	rows = append(rows, flow...)
	if rows, err = gr.wiringRows(rows); err != nil {
		return nil, nil, err
	}
	rows = gr.wrapRows(rows)
	gr.holdFullPaths()
	gr.holdServedFiles()
	if rows, err = gr.networkRows(rows); err != nil {
		return nil, nil, err
	}
	if err := gr.holdCloser(); err != nil {
		return nil, nil, err
	}
	if rows, err = gr.syncRows(rows); err != nil {
		return nil, nil, err
	}
	if rows, err = gr.persistRows(rows); err != nil {
		return nil, nil, err
	}
	rows = gr.runByRows(rows)
	rows = gr.registrationRows(rows) // a library call → the callables it registers (registration.go)
	gr.holdReachCalls()
	rows = append(rows, gr.creationCallRows()...) // the reach record's creation → indirect call rows (creation_calls.go)
	valueFlow, err := gr.valueCallCflowRows()     // control flow through the calls it closes (cflow_value.go)
	if err != nil {
		return nil, nil, err
	}
	rows = append(rows, valueFlow...)
	// a modifier's run of the body it wraps, inline (cflow_inline.go)
	lexical := gr.lexicalParentRows() // a callable → the callables creating it (lexical_parent.go)
	rows = append(rows, lexical...)
	rows = append(rows, gr.holdInline(valueFlow, rowsFrom(lexical))...)
	rows = append(rows, gr.unwoundDispatchRows()...) // a dispatch node → its candidates' exit blocks (control.go)
	rows = append(rows, gr.memberOf...)              // a field → its owner type (member_of.go)
	rows = append(rows, gr.fileImportEdges()...)     // a file → the repository files its imports name (imports.go)
	for _, r := range rows {
		gr.Stats.Edges[r.fam]++
	}
	// the joins' rows merged into the stored rows' CSR: each node's edges in family order, a family's stored rows
	// before its joined ones, as one build of every row places them
	joined := rows[stored:]
	gr.Fwd = addRows(&gr.Fwd, joined, false)
	gr.Rev = addRows(&gr.Rev, joined, true)
	gr.holdDispatchSites() // the dispatched calls' argument and result rows, read with the joined rows (dispatch_hub.go)
	if err := gr.holdInherited(ctx); err != nil {
		return nil, nil, err
	}
	prof.CSRRows += 2 * len(joined)
	phase("CSR of the joined rows")
	gr.holdOwnInterfaces()
	gr.holdOwnDeclared()
	if err := gr.openRuledInterfaces(ctx); err != nil {
		return nil, nil, err
	}
	gr.linkedPrints()
	if err := gr.edgeFlags(); err != nil {
		return nil, nil, err
	}
	gr.otherCodeMarks()
	gr.yieldCalls = gr.yieldCallMarks() // reads the creation → call rows (yield.go)
	if err := gr.HoldBelow(below); err != nil {
		return nil, nil, err
	}
	if !publication {
		if err := gr.holdFlow(vflow); err != nil { // a publication load holds the record its join is given (joinReach)
			return nil, nil, err
		}
	}
	if err := cmp.Or(gr.argRowsCheck(), gr.elemsWriteCheck()); err != nil {
		return nil, nil, err
	}
	gr.baseInputFlags()    // which constructors' parameters are given outside the index (base_inputs.go)
	gr.libWriteHeldMarks() // the held-write mark (spec 8 §5.1): one function's stored rows each
	gr.routeHandlerMarks()
	gr.holdInputSources()
	phase("edge flags")
	// the callers the load's own marks read are a cache of the reads, not part of what a load holds: a load holds the
	// generation as a join of its records holds it (reachjoin.go), whose callers start unread
	gr.forgetCallerSites()
	gr.forgetKept()
	gr.forgetKeyIndexes() // the same holds of the key indexes (start_keys.go)
	return gr, prof, nil
}

// fnRowHooks are the join phase's per-callable row hooks, one per load-join family file (derived.go, control.go,
// wiring.go): a new family adds its rows func and one line here — the one place load.go names a family file, so
// graph-building and question code merge mechanically (proof/handover-builder3.txt, "SPLIT FOR MECHANICAL MERGES").
var fnRowHooks = []func(gr *Graph, out []row, f *fnInfo, clock *famClock) []row{
	(*Graph).fnFlowRows,
	(*Graph).fnControlRows,
	(*Graph).fnWiringRows,
	(*Graph).fnHeldRows,
	(*Graph).putIntoRows,
}

// flowRows are the value-flow rows of every callable, per build unit through the fan-out, in unit order.
func (gr *Graph) flowRows(ctx context.Context, lim *capacity.Limits, byUnit [][]uint32, now func() time.Time,
	cost map[graphaccess.Family]time.Duration) ([]row, error) {
	units := make([]capacity.Unit, len(byUnit))
	for u := range units {
		units[u] = capacity.Unit{Name: fmt.Sprintf("memgraph flow unit %d", u)}
	}
	var rows []row
	err := capacity.Ordered(ctx, lim, capacity.QuestionMemory, "memgraph-flow", units, nil,
		func(_ context.Context, u int) (*flowUnit, error) {
			fu := &flowUnit{clock: newFamClock(now)}
			for _, c := range byUnit[u] {
				f := gr.fns[c]
				if f == nil {
					continue
				}
				for _, hook := range rowHooks(f) {
					fu.rows = hook(gr, fu.rows, f, fu.clock)
				}
				// the control rows of every callable, absent or not (its Succs need no derived fact); they fail the
				// load on a stored row naming no block or op, so they are no hook
				var err error
				if fu.rows, err = gr.fnBlockRows(fu.rows, c, f, fu.clock); err != nil {
					return nil, err
				}
				if fu.rows, err = gr.fnCflowRows(fu.rows, c, f, fu.clock); err != nil {
					return nil, err
				}
			}
			fu.clock.mark(graphaccess.FamInvalid)
			return fu, nil
		},
		func(_ int, fu *flowUnit) error {
			rows = append(rows, fu.rows...)
			fu.clock.addTo(cost)
			return nil
		})
	return rows, err
}

// flowUnit is one build unit's value-flow rows.
type flowUnit struct {
	rows  []row
	clock *famClock
}
