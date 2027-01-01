package memgraph

import (
	"context"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog/imports"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The value-flow run (model.ValueFlowRecord): every value a repository op makes that can be
// called, dispatched on or sent on — a creation: an allocation, a function value (a closure, a function or method
// reference, a bound or unbound method value), a channel's make — is followed forward as a set of creation ids over the
// hops the index stores, never as paths. The holes of derive across's per-function origin sets are the variables of
// one inclusion system over the generation:
//   - a parameter ⊇ what every call binding it passes; a call's result ⊇ what each callee it runs returns;
//   - a field (by declaration) or package variable ⊇ what its stored writes store;
//   - a capture ⊇ the enclosing function's definitions of the local; a local's read ⊇ its def-use definitions;
//   - a range over a function's loop targets ⊇ what its iterators' yield calls pass.
// The call graph grows with the sets: a dispatch call binds a candidate once its receiver holds a creation of the
// candidate's type (allocated of it, or converted to it by a value conversion); a call through a function value binds
// once its callee value holds a creation of the callable; a range over a function binds its iterators' yield
// arguments to its targets.
//
// Open by construction: whatever the run does not place makes the value it reaches Open with a reason — a library
// call's result, a parameter outside code may pass (an entry's, a callable whose caller set link opens for a reason
// other than its value being taken, a callable whose value escapes), a field whose writers are not all stored, a read
// the run does not place (an element, an interior object, a local read through a pointer, a channel's receive), an op
// with no value rule. No site is closed for want of a row.
//
// Escape: a creation reaching code outside the repository — a library call's operand, an operand of a call whose
// callee is not known, a value stored where the run does not follow it (an element, a pointer's target, an
// address-taken local, a channel), a field or package variable outside code reads, a result returned to callers
// outside the repository — escapes. A function value that escapes opens its callables' parameters and their results
// escape; an object that escapes opens the parameters of the methods its type is a dispatch candidate for.

// ValueFlowCode is the version of the code that computes the value-flow record (store.GenValueFlowName): this
// the code it runs (codePackages), as every record the held graph computes.
func ValueFlowCode() [32]byte { return reachCode }

// vfVar is one hole of the system.
type vfVar struct {
	set    []uint32            // creation ids (their value nodes), in arrival order
	mem    map[uint32]struct{} // set's members, once the set is past vfScanned
	why    model.Reason        // ReasonInvalid: closed; else why values from outside reach it
	succ   []int32
	watch  []int32    // sites watching it
	src    *vfRecvSrc // a dispatch call's receiver handing its objects to the candidates they run (valueflow_recv.go)
	delta  []uint32
	queued bool
}

// vfSite is an op whose answer depends on a set: a call through a function value, a dispatch call, a range over a
// function, a channel op, or a value conversion to a named type with methods (not stored: it types creations).
type vfSite struct {
	f           *fnInfo
	i           uint32
	v           uint32
	kind        model.ValueSiteKind // ValueSiteInvalid for a conversion
	convert     model.KeyHash       // a conversion's target type
	from        model.KeyHash       // a conversion's operand's named type (fromNamed: it has one)
	fromNamed   bool
	fromAny     bool         // a conversion's operand's type is not stated as one type (a type parameter): any object
	on          int32        // the var it watches
	open        model.Reason // why it runs code outside the repository though its set is closed (ReasonInvalid: it does not)
	bound       map[uint32]bool
	done        map[model.KeyHash]bool // a dispatch site's types whose candidates are bound
	anyDone     bool                   // a dispatch site's candidates stored with no type are bound
	nodes       []uint32               // a dispatch site's nodes (siteNodes)
	nodesListed bool
	all         bool          // its receiver or callee value is open: every candidate bound, its results open
	back        uint32        // the operand whose methods a library calls there (backSlot); noSlot: the call's own dispatch
	nohub       bool          // a dispatch site whose node has no candidate: any value its receiver can be runs outside code
	contents    vfContentsOp  // a contents site (valueflow_contents.go): what it does with its base's containers
	part        uint32        // a contents site's part of each container
	peer        int32         // a contents site's read target or stored value
	group       *vfGroup      // a call through a function value: the calls of its callee var and shape (valueflow_groups.go)
	dgroup      *vfDispatch   // a dispatch call: the dispatch calls of its receiver var (valueflow_groups.go)
	ftype       model.KeyHash // a spill site's stored struct type (valueflow_objfields.go)
	objCalled   bool          // a call through a value of no checked type that an object reaches (objectCalled)
}

// vfExpr is what an operand can be: creations, vars, and whether values from outside may be it.
type vfExpr struct {
	crea []uint32
	vars []int32
	why  model.Reason
	// making marks valueExprMemo's entry of a value it has not finished: vars then holds the var a cycle met it by
	making bool
}

type valueFlow struct {
	gr     *Graph
	vars   []vfVar
	varOf  map[uint32]int32 // hole key node → var
	sites  []vfSite
	work   []int32
	steps  int64  // the work: members offered to a var, vars popped
	done   vfWork // the work by kind (countWork)
	pops   int64
	fresh  []uint32 // hole key nodes made since the last drain: a field's, variable's or capture's sources are added then
	exprs  map[[2]uint32]vfExpr
	origin map[*fnInfo]map[uint64]model.SetID // per function, its origin rows by op and operand
	escs   map[model.Reason]int32             // per reason, the var of what reaches code outside the repository for it (valueflow_escape.go)
	escWhy map[int32]model.Reason             // an escape var → its reason

	types      map[uint32][]model.KeyHash // creation → the types it is (allocated of, converted to)
	named      map[uint32]bool            // creations allocated of a named type (types' first)
	dtypes     map[model.KeyHash]bool     // the types some dispatch candidate is stored for
	methods    map[model.KeyHash][]uint32 // type → the callables that are dispatch candidates for it
	untyped    map[uint32]bool            // creations whose type is not stated (vfOther)
	selfOf     map[uint32][]uint32        // closure creation → the callables it makes that a dispatch node lists as their own type's member (valueflow_selves.go)
	selves     map[uint32]bool            // callables some closure creation makes that a dispatch node lists (valueflow_selves.go)
	viewable   map[model.KeyHash]bool     // types converted into a type a candidate is stored for
	holders    map[uint32][]int32         // creation → the dispatch sites it reached
	convWait   map[uint32][]int32         // creation → the conversion sites it reached waiting for it to be of their operand's type
	argVars    map[[2]uint32]int32        // (call node, operand slot) → its var
	retVars    map[[2]uint32]int32        // (callable's first value node, return row) → its var, the parameters as entered left out
	retParams  map[[2]uint32][]uint32     // (callable's first value node, return row) → the parameters it returns as entered (retVar)
	hubs       map[uint32]*vfHub          // dispatch node → its hub for calls whose receiver is not known
	held       map[uint64]bool            // (creation, site) pairs in holders
	edges      map[uint64]struct{}        // (from, to) var pairs flow joins
	nodes      map[uint32]*vfNode         // dispatch node → its candidates by type
	escaped    map[uint32]model.Reason    // callables code outside the repository may call through their values
	opened     map[uint32]model.Reason    // callables whose parameters are opened, for the least reason (reasonBefore)
	containers map[uint32]bool            // creations that are containers (valueflow_contents.go)
	promises   map[uint32]bool            // those of them that are promises (valueflow_promise.go)
	parts      map[[2]uint32]int32        // (container's place, part) → its var
	joined     map[uint32]uint32          // container → the container its place is joined into (place)
	leaked     map[uint32]bool            // places a container of which reached code outside the repository
	joins      []*vfJoinGroup             // the appends of one operand var (valueflow_contents.go)
	joinOf     map[int32]int32            // operand var → its joins row
	reads      map[[2]uint32]int32        // (callable's first value node, ObjRead object) → the var of a container part's read
	readOf     map[[2]uint32]int32        // (base var, part) → the var of its containers' part's reads
	groups     map[vfGroupKey]*vfGroup    // calls through one value var of one shape (valueflow_groups.go)
	dispatches map[int32]*vfDispatch      // receiver var → the dispatch calls on it (valueflow_groups.go)
	dhubs      []*vfGroup                 // the dispatch calls of one receiver var, nodes and shape (valueflow_groups.go)
	recvHeld   []*vfRecvSet               // candidates' receivers holding objects to judge at the fixed point (valueflow_recv.go)
	typedNode  map[uint32]bool            // dispatch nodes storing a candidate for an implementer type (gr.candRecv)
	classes    vfClasses                  // the program's classes (valueflow_classes.go)
	chains     vfChains                   // the supertype chains (valueflow_recv.go)
	rowSets    map[vfRowKey]uint32        // receiver rows' sets by var, callee and nodes, made at the record (valueflow_recv.go)
	args       []vfArg
	cellIx     map[*fnInfo]*vfCellIndex            // per function, its locals as the cells read them (valueflow_cells.go)
	cellAt     map[[2]uint32]int32                 // (function, local) → the var of the cell it is; -1: none
	invoked    map[uint32]int32                    // library call node → its site invoking the values it is handed (valueflow_library.go)
	kept       map[*fnInfo]map[uint32]model.Reason // per function, why each object it makes leaves it (valueflow_kept.go)
	anonf      vfAnonFields                        // anonymous struct fields' places (valueflow_anonfields.go)
	objf       vfObjFields                         // fields' places per object (valueflow_objfields.go)
	props      vfProps                             // the properties of no declaration calls go through (valueflow_props.go)
	charge     *runCharge
	pick       func(n int) int // the worklist index solve takes next (nil: the last; valueFlowRunOrdered)
	// rowsReversed: the argument bindings are read last first (valueFlowRunOrdered): the record states each argument
	// row the same whatever order its bindings were met in
	rowsReversed bool
	bytes        int64 // what the run holds, stated from its tables' lengths (charged as it grows)
	asked        int64 // bytes at the last charge (room)
	full         error // the charge refused while a callable's constraints were made (room)
}

// vfArg is an argument bound to a repository callee's parameter.
type vfArg struct {
	site, callee, pos uint32
	x                 int32
	nodes             []uint32 // a dispatch call's receiver row: x's objects that run callee on these nodes (rowMembers)
}

// ValueFlowRun is the generation's value flow, made once when the generation is published (model.ValueFlowRecord). It
// reads no record: the stored facts and the call layer only.
func (gr *Graph) ValueFlowRun(ctx context.Context) (_ *model.ValueFlowRecord, steps int64, err error) {
	_, rec, steps, err := gr.valueFlowRun(ctx)
	return rec, steps, err
}

// valueFlowRun is ValueFlowRun, with the run that made the record (its vars and sites, for a test of what it
// decided).
func (gr *Graph) valueFlowRun(ctx context.Context) (_ *valueFlow, _ *model.ValueFlowRecord, steps int64, err error) {
	return gr.valueFlowRunOrdered(ctx, nil, nil, false)
}

// valueFlowRunOrdered is valueFlowRun delivering its facts in another order: the callables' constraints in the order
// callables states (nil: node order) and the solver's next var taken from its worklist at the index pick states (nil:
// the last), and with rowsReversed its argument bindings met last first. A test runs it in other orders to show the
// record does not depend on the order facts are delivered in.
func (gr *Graph) valueFlowRunOrdered(ctx context.Context, callables []uint32, pick func(n int) int, rowsReversed bool) (_ *valueFlow, _ *model.ValueFlowRecord, steps int64, err error) {
	pool := gr.newChargePool()
	defer func() { err = cmpErr(err, pool.close()) }()
	vf := &valueFlow{gr: gr, varOf: map[uint32]int32{}, exprs: map[[2]uint32]vfExpr{}, origin: map[*fnInfo]map[uint64]model.SetID{},
		types: map[uint32][]model.KeyHash{}, named: map[uint32]bool{},
		dtypes: map[model.KeyHash]bool{}, methods: map[model.KeyHash][]uint32{}, typedNode: map[uint32]bool{},
		untyped: map[uint32]bool{}, selfOf: map[uint32][]uint32{}, selves: map[uint32]bool{}, viewable: map[model.KeyHash]bool{}, holders: map[uint32][]int32{}, convWait: map[uint32][]int32{}, argVars: map[[2]uint32]int32{}, retVars: map[[2]uint32]int32{}, retParams: map[[2]uint32][]uint32{}, hubs: map[uint32]*vfHub{}, held: map[uint64]bool{}, edges: map[uint64]struct{}{}, nodes: map[uint32]*vfNode{}, escaped: map[uint32]model.Reason{},
		opened: map[uint32]model.Reason{}, containers: map[uint32]bool{}, promises: map[uint32]bool{}, parts: map[[2]uint32]int32{}, joined: map[uint32]uint32{}, leaked: map[uint32]bool{}, joinOf: map[int32]int32{}, reads: map[[2]uint32]int32{}, readOf: map[[2]uint32]int32{}, groups: map[vfGroupKey]*vfGroup{}, dispatches: map[int32]*vfDispatch{},
		cellIx: map[*fnInfo]*vfCellIndex{}, cellAt: map[[2]uint32]int32{}, invoked: map[uint32]int32{}, kept: map[*fnInfo]map[uint32]model.Reason{}, escs: map[model.Reason]int32{}, escWhy: map[int32]model.Reason{}, charge: pool.charge(), pick: pick, rowsReversed: rowsReversed,
		anonf: vfAnonFields{places: map[vfAnonField]int32{}, byType: map[model.KeyHash][]int32{}, open: map[model.KeyHash]model.Reason{},
			keys: map[*fnInfo]*model.TypeKeys{}}, objf: newVFObjFields(),
		props: vfProps{places: map[calledKey]int32{}, ids: map[uint32]bool{}, literals: map[uint32]bool{}}}
	defer func() { err = cmpErr(err, vf.charge.release()) }()
	vf.untyped[vfOther] = true
	for k, ts := range gr.candRecv {
		vf.typedNode[k[0]] = true
		for _, t := range ts {
			vf.dtypes[t] = true
			if !slices.Contains(vf.methods[t], k[1]) {
				vf.methods[t] = append(vf.methods[t], k[1])
			}
		}
	}
	endTypes := gr.phase("types")
	if err := vf.loadChains(ctx); err != nil {
		endTypes()
		return nil, nil, 0, err
	}
	vf.loadClasses()
	vf.closureSelves()
	vf.viewableTypes()
	vf.objTypes()
	endTypes()
	endSites := gr.phase("constraints")
	one := func(c uint32) error {
		f := gr.fns[c]
		if f == nil || f.absent || f.x == nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return vf.function(c, f)
	}
	if callables == nil {
		for c := range gr.fns {
			if err := one(uint32(c)); err != nil {
				return nil, nil, 0, err
			}
		}
	}
	for _, c := range callables {
		if err := one(c); err != nil {
			return nil, nil, 0, err
		}
	}
	endSites()
	vf.classLanguages()
	endSolve := gr.phase("solve")
	err = vf.solveOpeningEmpty(ctx)
	endSolve()
	if err != nil {
		return nil, nil, 0, err
	}
	vf.countWork()
	endRecord := gr.phase("record")
	rec := vf.record()
	endRecord()
	return vf, rec, vf.steps, nil
}

// function adds callable c's constraints and sites.
func (vf *valueFlow) function(c uint32, f *fnInfo) error {
	// every allocation is typed up front: a private type's parameters hold all of its allocations, those of functions
	// only outside code calls included
	for o, k := range f.x.Objects.Kind {
		if k == model.ObjAlloc {
			var e vfExpr
			vf.object(f, uint32(o), &e)
		}
	}
	vf.paramsOpen(c, f, vf.callerReason(c))
	if vf.callerReason(c) != model.ReasonInvalid {
		vf.returnsEscape(f, model.ReasonOutsideCode)
	}
	o := &f.b.Ops
	for i, k := range o.Kind {
		if !vf.room() {
			return vf.full
		}
		u := uint32(i)
		if k == model.OpConvert || k == model.OpTypeAssert {
			vf.anonBoundary(f, u) // a value of an anonymous struct type into or out of an interface
		}
		switch {
		case chanOps[k] && (k != model.OpIterElem || vf.chanRange(f, u)):
			// a send or receive: its channel operand; a range's element: the ranged channel
			at := u
			if k == model.OpIterElem {
				at = uint32(o.A[i])
			}
			on := vf.varOfExpr(vf.operand(f, at, 0))
			vf.sites = append(vf.sites, vfSite{f: f, i: u, v: f.value(u), kind: model.ValueSiteChannel, on: on})
			if k == model.OpChanSend {
				vf.stores(f, u, k) // what is sent: the channel's contents
			}
		case k == model.OpChanClose:
			// a close: its channel operand (the sync run's closer decisions read which makes it may close)
			vf.sites = append(vf.sites, vfSite{f: f, i: u, v: f.value(u), kind: model.ValueSiteChannel, on: vf.varOfExpr(vf.operand(f, u, 0))})
		case o.IteratesFunction(i):
			vf.watchSite(vfSite{f: f, i: u, v: f.value(u), kind: model.ValueSiteRange, bound: map[uint32]bool{}}, vf.operand(f, u, 0))
		case k == model.OpConvert:
			if t, ok := vf.viewTarget(f, u); ok {
				var keys *model.TypeKeys
				s := vfSite{f: f, i: u, v: f.value(u), convert: t}
				if v, held := f.b.CallOperand(model.OpIx(u), 0); held {
					s.from, s.fromNamed = viewKey(f.b, &keys, o.Type[v])
					s.fromAny = !s.fromNamed && !concreteType(f.b, o.Type[v])
				} else {
					s.fromAny = true
				}
				vf.watchSite(s, vf.operand(f, u, 0))
			}
		case k == model.OpCall:
			vf.call(f, u)
		case k == model.OpAwait:
			vf.watchContents(f, u, vfAdopt, vfElems, vf.v(f.value(u)), vf.operand(f, u, 0))
		case k == model.OpOpaqueCall:
			vf.outside(f, u, model.ReasonOutsideCode) // a call with no facts: its record's reason (callReason)
		case k == model.OpOpaqueValue || k == model.OpOpaqueStmt:
			why := model.ReasonNotBuilt // a construct with no facts: what it is handed goes where no row says
			if r := f.b.Ops.A[i]; k == model.OpOpaqueStmt && int(r) < len(f.b.Opaques.Reason) && f.b.Opaques.Reason[r] == model.ReasonMissingDependency {
				why = model.ReasonMissingDependency // code that is not read for want of what it needs
			}
			vf.outside(f, u, why)
		case k == model.OpStore:
			vf.into(vf.operand(f, u, 1), vf.escTo(model.ReasonNoPointsTo)) // stored through a pointer: not followed
			vf.spillSite(f, u, 1)                                          // a struct value: its fields land in the pointed-at object
		case k == model.OpCopyMembers:
			vf.copyMembers(f, u) // the members of B land in object A (valueflow_objfields.go)
		case k == model.OpElemWrite || k == model.OpAppend || k == model.OpConstructCollection || k == model.OpCopyElems ||
			k == model.OpAddrElem:
			vf.stores(f, u, k) // a container's contents
		case k == model.OpAssign || k == model.OpDefine:
			// a local whose address is taken is read through pointers the run does not follow
			if l := uint32(o.A[i]); l < uint32(len(f.b.Locals.Flags)) && f.b.Locals.Flags[l]&model.LocalAddressTaken != 0 {
				vf.into(vf.operand(f, u, 1), vf.escTo(model.ReasonNoPointsTo))
			}
		case k == model.OpFieldWrite || k == model.OpGlobalWrite:
			vf.declWriteEscapes(f, u)
			if k == model.OpFieldWrite {
				vf.libraryField(f, u)
				e := vf.operand(f, u, 2)
				if x := vf.anonPlace(f, u); x >= 0 {
					vf.into(e, x) // an anonymous struct's field: its declaration place holds what is stored
				} else {
					vf.propertyWrite(f, u) // a property of no declaration (valueflow_kept.go)
					name, named := vf.gr.memberName(f.value(u))
					lang, known := vf.gr.languageOf(f.value(u))
					if named && known && len(vf.objf.called[calledKey{lang, name}]) > 0 && vf.literalGiven(f, u) {
						for _, id := range vf.objf.called[calledKey{lang, name}] {
							vf.into(e, vf.fieldVar(id)) // and the declared fields of its name a call runs through (calledDecls)
						}
					}
				}
				vf.objWriteSite(f, u, e) // the places of the objects written (valueflow_objfields.go)
			}
		case k == model.OpAddrField:
			if x := vf.anonPlace(f, u); x >= 0 {
				vf.anonOpen(x, model.ReasonNoPointsTo) // written through a pointer the run does not follow
			}
		}
	}
	return vf.grow()
}

// chanRange reports whether element op i of f ranges over a channel.
func (vf *valueFlow) chanRange(f *fnInfo, i uint32) bool {
	o := &f.b.Ops
	at := uint32(o.A[i])
	if at >= uint32(len(o.Kind)) {
		return false
	}
	src := uint32(o.A[at])
	return src < uint32(len(o.Kind)) && chanType(f.b, o.Type[src])
}

// callerReason is why callable c's caller set is open as link states it, leaving out that its value is taken: where
// its values go is the run's to decide (escape); ReasonInvalid when it is closed. An entry's callers are outside code.
func (vf *valueFlow) callerReason(c uint32) model.Reason {
	gr := vf.gr
	if gr.cl.Nodes.Flags[c]&EntryFlags != 0 || gr.routeHandlers[c] || gr.registeredFns[c] {
		return model.ReasonOutsideCode
	}
	if closedCompl(gr.cl.Nodes.Compl[c]) {
		return model.ReasonInvalid
	}
	if r := gr.cl.Nodes.Reason[c]; r != model.ReasonUsedAsValue {
		if r == model.ReasonInvalid {
			return model.ReasonOutsideCode
		}
		return r
	}
	return model.ReasonInvalid
}

// watchSite adds site s watching what e can be.
func (vf *valueFlow) watchSite(s vfSite, e vfExpr) {
	s.on = vf.varOfExpr(e)
	vf.sites = append(vf.sites, s)
	vf.vars[s.on].watch = append(vf.vars[s.on].watch, int32(len(vf.sites)-1))
	vf.bytes += 4
	vf.push(s.on)
}

// v is the var of hole key node n.
func (vf *valueFlow) v(n uint32) int32 {
	if x, ok := vf.varOf[n]; ok {
		return x
	}
	x := vf.anon()
	vf.varOf[n] = x
	if k := vf.gr.Kinds[n]; k == KindDecl || k == KindValue && vf.gr.Op[n] == model.OpCaptureIn {
		vf.fresh = append(vf.fresh, n)
	}
	return x
}

// anon is a var of its own.
func (vf *valueFlow) anon() int32 {
	vf.vars = append(vf.vars, vfVar{})
	vf.bytes += vfVarBytes
	return int32(len(vf.vars) - 1)
}

// vfVarBytes is one var's own bytes (the slice headers, its reason and flag), beside its members.
const vfVarBytes = 4*24 + 16

func (vf *valueFlow) setOpen(x int32, why model.Reason) {
	if w := vf.vars[x].why; w == model.ReasonInvalid || reasonBefore(why, w) {
		vf.vars[x].why = why
		vf.push(x)
	}
}

func (vf *valueFlow) push(x int32) {
	if !vf.vars[x].queued {
		vf.vars[x].queued = true
		vf.work = append(vf.work, x)
	}
}

func (vf *valueFlow) add(x int32, ids ...uint32) {
	if len(ids) == 0 {
		return
	}
	v := &vf.vars[x]
	vf.steps += int64(len(ids)) // each member offered is work, kept or not
	grew := false
	for _, id := range ids {
		if v.mem != nil {
			if _, ok := v.mem[id]; ok {
				continue
			}
			v.mem[id] = struct{}{}
			vf.bytes += 16
		} else if slices.Contains(v.set, id) {
			continue
		}
		v.set = append(v.set, id)
		v.delta = append(v.delta, id)
		vf.bytes += 8
		grew = true
		if v.mem == nil && len(v.set) > vfScanned {
			// past a scan's length a member is found by its index: the work of an offer stays one lookup
			v.mem = make(map[uint32]struct{}, 2*len(v.set))
			for _, m := range v.set {
				v.mem[m] = struct{}{}
			}
			vf.bytes += int64(16 * len(v.set))
		}
	}
	if grew {
		vf.push(x)
	}
}

// vfScanned is the set length up to which a membership test scans the set: the length a scan costs no more than a map
// lookup (measured in Go on uint32 slices: a short linear scan beats hashing).
const vfScanned = 32

// flow adds the edge from → to and carries what from holds now.
func (vf *valueFlow) flow(from, to int32) {
	if from == to {
		return
	}
	k := uint64(uint32(from))<<32 | uint64(uint32(to))
	if _, dup := vf.edges[k]; dup {
		return
	}
	vf.edges[k] = struct{}{}
	vf.bytes += 16
	vf.steps++ // an edge made is work
	vf.vars[from].succ = append(vf.vars[from].succ, to)
	vf.bytes += 4
	vf.add(to, vf.vars[from].set...)
	if r := vf.vars[from].why; r != model.ReasonInvalid {
		vf.setOpen(to, r)
	}
}

// into makes var to hold expression e.
func (vf *valueFlow) into(e vfExpr, to int32) {
	vf.add(to, e.crea...)
	for _, x := range e.vars {
		vf.flow(x, to)
	}
	if e.why != model.ReasonInvalid {
		vf.setOpen(to, e.why)
	}
}

// varOfExpr is a var holding e (e's one var when it is only that).
func (vf *valueFlow) varOfExpr(e vfExpr) int32 {
	if len(e.crea) == 0 && e.why == model.ReasonInvalid && len(e.vars) == 1 {
		return e.vars[0]
	}
	x := vf.anon()
	vf.into(e, x)
	return x
}

func (vf *valueFlow) union(e *vfExpr, x vfExpr) {
	e.crea, e.vars = append(e.crea, x.crea...), append(e.vars, x.vars...)
	if x.why != model.ReasonInvalid && (e.why == model.ReasonInvalid || reasonBefore(x.why, e.why)) {
		e.why = x.why
	}
}

// originSet is f's stored origin set of operand slot of op i, and whether one is stored.
func (vf *valueFlow) originSet(f *fnInfo, i, slot uint32) (model.SetID, bool) {
	m, ok := vf.origin[f]
	if !ok {
		x := f.x
		m = make(map[uint64]model.SetID, len(x.Origins.Op))
		for row, op := range x.Origins.Op {
			k := uint64(op)<<32 | uint64(x.Origins.Operand[row])
			if _, dup := m[k]; !dup {
				m[k] = x.Origins.Set[row]
			}
		}
		vf.origin[f] = m
		vf.bytes += int64(len(m)) * 16
	}
	s, found := m[uint64(i)<<32|uint64(slot)]
	return s, found
}

// operand is what operand slot of op i of f can be: its stored origin set, or (none stored, or an empty one: derive
// across names no object for it) what the operand's own op can be.
func (vf *valueFlow) operand(f *fnInfo, i, slot uint32) vfExpr {
	e := vf.operandValue(f, i, slot)
	if v, held := f.b.CallOperand(model.OpIx(i), slot); held && int(v) < len(f.b.Ops.Kind) {
		if d, ok := vf.namedClass(f, uint32(v)); ok { // a class: derive across states no object for it
			e.crea = append(slices.Clone(e.crea), vf.standFor(vf.classes.itself, f.value(uint32(v)), d))
		}
	}
	return e
}

func (vf *valueFlow) operandValue(f *fnInfo, i, slot uint32) vfExpr {
	if s, ok := vf.originSet(f, i, slot); ok {
		x := f.x
		if x.Sets.Root[s] != model.NoIndex || x.Sets.Reason[s] != model.ReasonInvalid {
			v, held := f.b.CallOperand(model.OpIx(i), slot)
			return vf.placed(f, s, uint32(v), held)
		}
	}
	v, held := f.b.CallOperand(model.OpIx(i), slot)
	if !held {
		return vfExpr{why: model.ReasonNotBuilt}
	}
	return vf.valueExprMemo(f, uint32(v))
}

// placed is what value v of f can be, where s is the origin set stored for it. An open set need not name all that is known of the value (of one that
// is a closure on one way and comes from a module that is not there on another it names neither), so v's own op is asked too: what it says is added,
// and each op the run has no rule for is open there as well.
func (vf *valueFlow) placed(f *fnInfo, s model.SetID, v uint32, held bool) vfExpr {
	if !held || f.x.Sets.Reason[s] == model.ReasonInvalid && len(f.named) == 0 {
		return vf.setExpr(f, s)
	}
	var e vfExpr
	vf.members(f, s, &e)
	vf.union(&e, vf.valueExprMemo(f, v))
	return e
}

// valueExprMemo is what value op i of f can be, made once. A value of several sources (a local read after two
// assignments) is a var of its own that they flow into, so what reads it holds that var and not a copy of its sources:
// each stored def-use row is met once. (A list copied at each read doubles with every "if c { s = s[1:] }".) A value
// met again while it is being made, a cycle of copies, is such a var too.
func (vf *valueFlow) valueExprMemo(f *fnInfo, i uint32) vfExpr {
	k := [2]uint32{f.value(0), i}
	if e, ok := vf.exprs[k]; ok {
		if e.making && len(e.vars) == 0 {
			e.vars = []int32{vf.anon()}
			vf.exprs[k] = e
		}
		return vfExpr{crea: e.crea, vars: e.vars, why: e.why}
	}
	if !vf.room() {
		return vfExpr{why: model.ReasonBudget} // the run ends with the refusal: no record is made of this
	}
	vf.exprs[k] = vfExpr{making: true}
	var e vfExpr
	if i >= uint32(len(f.b.Ops.Kind)) {
		vf.gr.Rev.Edges(f.value(i), graphaccess.FamMerge, func(k uint32) {
			vf.union(&e, vf.valueExprMemo(f, vf.gr.Local(vf.gr.Rev.To[k])))
		})
	} else {
		e = vf.valueExpr(f, i)
	}
	slices.Sort(e.crea)
	slices.Sort(e.vars)
	e.crea, e.vars = slices.Compact(e.crea), slices.Compact(e.vars)
	if in := vf.exprs[k].vars; len(in) > 0 {
		vf.into(e, in[0])
		e = vfExpr{vars: in}
	} else if len(e.crea)+len(e.vars) > 1 {
		e = vfExpr{vars: []int32{vf.varOfExpr(e)}}
	}
	vf.exprs[k] = e
	vf.bytes += 64 + 4*int64(len(e.crea)+len(e.vars))
	return e
}

// valueExpr is what value op i of f can be, read from its op: an op with no rule here is Open (NotBuilt).
func (vf *valueFlow) valueExpr(f *fnInfo, i uint32) vfExpr {
	gr := vf.gr
	n := f.value(i)
	o := &f.b.Ops
	switch o.Kind[i] {
	case model.OpClosure, model.OpFuncRef, model.OpChanMake:
		return vfExpr{crea: []uint32{n}}
	case model.OpParam, model.OpCaptureIn, model.OpCall, model.OpAwait:
		return vfExpr{vars: []int32{vf.v(n)}}
	case model.OpOpaqueValue:
		if f.takesByName(i) {
			return vfExpr{vars: []int32{vf.v(n)}, why: model.ReasonNotBuilt} // what calls give it by its name, and its default
		}
	case model.OpExtract:
		src := uint32(o.A[i])
		if src < uint32(len(o.Kind)) && o.Kind[src] == model.OpCall {
			return vfExpr{vars: []int32{vf.v(n)}}
		}
		if src < uint32(len(o.Kind)) && o.Kind[src] == model.OpTypeAssert && o.B[i] == 0 {
			return vf.valueExprMemo(f, src)
		}
	case model.OpTypeAssert:
		// the asserted value is the operand's (or nothing, when the assertion fails)
		if v, held := f.b.CallOperand(model.OpIx(i), 0); held && uint32(v) != i {
			return vf.valueExprMemo(f, uint32(v))
		}
	case model.OpFieldRead:
		if x := vf.fieldRead(f, i); x >= 0 {
			return vfExpr{vars: []int32{x}} // its base's objects' places (valueflow_objfields.go)
		}
	case model.OpGlobalRead:
		if d, ok := vf.globalDecl(n); ok {
			return vfExpr{vars: []int32{vf.v(d)}}
		}
	case model.OpIterKey, model.OpIterElem:
		if it := uint32(o.A[i]); it < uint32(len(o.Kind)) && o.IteratesFunction(int(it)) {
			return vfExpr{vars: []int32{vf.v(n)}} // what the iterators' yield calls pass (yieldInto)
		}
	case model.OpUse:
		// a read of a local: what its reaching definitions are (derive per function's def-use rows); of a cell, also
		// what its other sharers write (def-use states this function's definitions only)
		var e vfExpr
		some := false
		gr.Rev.Edges(n, graphaccess.FamDefUse, func(k uint32) {
			some = true
			vf.union(&e, vf.valueExprMemo(f, gr.Local(gr.Rev.To[k])))
		})
		if x := vf.cellRead(f, model.LocalIx(o.A[i])); x >= 0 {
			e.vars = append(e.vars, x)
			some = true
		}
		if some {
			return e
		}
	case model.OpConvert, model.OpDefine, model.OpAssign:
		// a conversion or a copy: what its operand is (A for a conversion, B for a definition)
		slot := uint32(0)
		if k := o.Kind[i]; k == model.OpDefine || k == model.OpAssign {
			slot = 1
		}
		if v, held := f.b.CallOperand(model.OpIx(i), slot); held && uint32(v) != i {
			return vf.valueExprMemo(f, uint32(v))
		}
	case model.OpLiteral:
		// a literal makes no creation; nil (or undefined) is the value vfNil, so a site reached by nothing else is
		// provably only nil
		if l := model.LitIx(o.A[i]); int(l) < len(f.b.Lits.Kind) && (f.b.Lits.Kind[l] == model.LitNil || f.b.Lits.Kind[l] == model.LitUndefined) {
			return vfExpr{crea: []uint32{vfNil}}
		}
		return vfExpr{}
	case model.OpMerge:
		// the value reaching a join (TypeScript's default parameter: the argument or the default): what each incoming
		// operand is
		var e vfExpr
		some := false
		model.ValueOperands(f.b, int(i), func(v model.OpIx, slot uint32) {
			some = true
			// an incoming operand is a (block, value) pair: the value is v, not CallOperand's slot
			if s, ok := vf.originSet(f, i, slot); ok && (f.x.Sets.Root[s] != model.NoIndex || f.x.Sets.Reason[s] != model.ReasonInvalid) {
				vf.union(&e, vf.placed(f, s, uint32(v), true))
				return
			}
			vf.union(&e, vf.valueExprMemo(f, uint32(v)))
		})
		if some {
			return e
		}
	case model.OpZero:
		// a zero value: the object derive across stores for it (an aggregate's), else nil for a type whose zero is nil
		if s, ok := vf.originSet(f, i, model.OperandSelf); ok && (f.x.Sets.Root[s] != model.NoIndex || f.x.Sets.Reason[s] != model.ReasonInvalid) {
			return vf.setExpr(f, s)
		}
		if t := o.Type[i]; int(t) < len(f.b.Types.Kind) {
			if tk := f.b.Types.Kind[t]; tk == model.TypeFunc || tk == model.TypePointer || tk == model.TypeInterface || tk == model.TypeChan ||
				tk == model.TypeMap || tk == model.TypeSlice {
				return vfExpr{crea: []uint32{vfNil}}
			}
		}
	case model.OpConstructObject:
		if vf.literal(n) {
			return vfExpr{crea: []uint32{n}}
		}
	case model.OpConstructCollection, model.OpAppend:
		return vf.self(f, i) // a container: its creation (an append's: its new array, or its operand's)
	case model.OpSlice:
		// a slice of a container is the container
		if v, held := f.b.CallOperand(model.OpIx(i), 0); held && uint32(v) != i {
			return vf.valueExprMemo(f, uint32(v))
		}
	case model.OpAddrElem, model.OpAddrField, model.OpAddrGlobal, model.OpAddrLocal,
		model.OpCatch, model.OpChanClose, model.OpChanRecv, model.OpChanSend, model.OpCleanup,
		model.OpCopyElems, model.OpCopyMembers, model.OpElemRead, model.OpElemWrite,
		model.OpFieldWrite, model.OpGlobalWrite, model.OpInvalidate, model.OpIterDerived, model.OpIterNext, model.OpLoad,
		model.OpOpaqueCall, model.OpOpaqueStmt, model.OpOperator, model.OpRecover,
		model.OpStore, model.OpYield:
		// no value rule here: what such an op yields is not placed (the stored origin sets place what they can)
	}
	return vfExpr{why: model.ReasonNotBuilt}
}

func (vf *valueFlow) globalDecl(n uint32) (uint32, bool) {
	d, found := uint32(0), false
	vf.gr.Rev.Edges(n, graphaccess.FamLink, func(k uint32) {
		if vf.gr.Rev.Kind[k] == model.EdgeVGlobalRead && vf.gr.Kinds[vf.gr.Rev.To[k]] == KindDecl {
			d, found = vf.gr.Rev.To[k], true
		}
	})
	return d, found
}

// setExpr is the expression of origin set s of f: its creations, and the vars of the holes it names.
func (vf *valueFlow) setExpr(f *fnInfo, s model.SetID) vfExpr {
	var e vfExpr
	if r := f.x.Sets.Reason[s]; r != model.ReasonInvalid {
		e.why = r
	}
	vf.members(f, s, &e)
	return e
}

// members adds what the objects origin set s of f names can be to e.
func (vf *valueFlow) members(f *fnInfo, s model.SetID, e *vfExpr) {
	x := f.x
	if x.Sets.Root[s] == model.NoIndex {
		return
	}
	stack := []uint32{x.Sets.Root[s]}
	for len(stack) > 0 {
		nd := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if x.Sets.Left[nd] != model.NoIndex {
			stack = append(stack, x.Sets.Right[nd], x.Sets.Left[nd])
			continue
		}
		vf.object(f, x.Sets.Key[nd], e)
	}
}

// object adds object o of f to e.
func (vf *valueFlow) object(f *fnInfo, o uint32, e *vfExpr) {
	x := f.x
	op := uint32(x.Objects.Op[o])
	n := f.value(op)
	switch x.Objects.Kind[o] {
	case model.ObjClosure, model.ObjFunction, model.ObjBound, model.ObjUnbound:
		e.crea = append(e.crea, n)
		if d, ok := vf.classOf(f.b, f.b.Ops.Type[op]); ok && !slices.Contains(vf.classes.of[n], d) {
			vf.classes.of[n] = append(vf.classes.of[n], d) // the class itself
		}
	case model.ObjAlloc:
		if f.b.Ops.Kind[op] == model.OpChanMake {
			e.crea = append(e.crea, n) // a channel: its make
			vf.containerAt(n)
			return
		}
		t := x.Objects.Type[o]
		if x.Objects.TypeWhy[o] == model.ReasonInvalid && (vf.dtypes[t] || vf.viewable[t]) {
			e.crea = append(e.crea, n) // an object some candidate may run on: told apart by its allocation
			vf.typed(n, t)
			vf.named[n] = true
			if vf.container(f, op) {
				vf.containerAt(n)
			} else if identOK(f, o) {
				vf.identAt(n, t) // its fields' places are its own (valueflow_objfields.go)
			}
			return
		}
		if vf.container(f, op) {
			e.crea = append(e.crea, n) // a container: what is stored into it is placed by its creation
			vf.containerAt(n)
			if x.Objects.TypeWhy[o] == model.ReasonInvalid {
				vf.classAt(n, t)
			}
			return
		}
		if x.Objects.TypeWhy[o] == model.ReasonInvalid && vf.objf.types[t] && identOK(f, o) {
			e.crea = append(e.crea, n) // an object told apart for its fields only (valueflow_objfields.go)
			vf.holderAt(n, t)
			vf.classAt(n, t)
			return
		}
		if vf.literal(n) {
			e.crea = append(e.crea, n)
			return
		}
		if x.Objects.TypeWhy[o] == model.ReasonInvalid {
			if d, ok := vf.classOfType(t); ok {
				e.crea = append(e.crea, vf.classObject(n, d))
				return
			}
		}
		// an object of a type no candidate is stored for (nor converted to one), or of a type not stated: what it runs
		// is no repository method, so every such object is the one creation vfOther
		e.crea = append(e.crea, vfOther)
	case model.ObjParam, model.ObjCapture, model.ObjResult:
		e.vars = append(e.vars, vf.v(n))
	case model.ObjRead:
		if x := vf.readVar(f, op, n); x >= 0 {
			e.vars = append(e.vars, x)
			return
		}
		if x := vf.elemRead(f, o); x >= 0 {
			e.vars = append(e.vars, x) // a container's part
			return
		}
		if e.why == model.ReasonInvalid {
			e.why = model.ReasonNotBuilt // an element, a channel's receive, a local read through a pointer: not placed
		}
	case model.ObjInterior:
		// an aggregate held in place inside another object (an element's struct, a field's array), or an address
		// into one: no function value, no channel, no container the run places; it runs its type's methods. One held
		// in a field keyed per object is the objects stored there (valueflow_objfields.go)
		if x := vf.interiorVar(f, o); x >= 0 {
			e.vars = append(e.vars, x)
			return
		}
		t := x.Objects.Type[o]
		switch {
		case x.Objects.TypeWhy[o] != model.ReasonInvalid:
			e.crea = append(e.crea, vfHeld) // of a type not stated: a dispatch on it may run any candidate
		case vf.dtypes[t] || vf.viewable[t]:
			e.crea = append(e.crea, n)
			vf.typed(n, t)
			vf.named[n] = true
		default:
			if d, ok := vf.classOfType(t); ok {
				e.crea = append(e.crea, vf.classObject(n, d))
				return
			}
			e.crea = append(e.crea, vfOther)
		}
	case model.ObjStorage:
		if x := vf.storageVar(f, op); x >= 0 {
			e.vars = append(e.vars, x) // a struct value held by value: the objects copied into it (valueflow_objfields.go)
			return
		}
		if e.why == model.ReasonInvalid {
			e.why = model.ReasonNotBuilt // a storage whose address is taken: written through pointers not followed
		}
	case model.ObjGlobal, model.ObjInvalid:
		if e.why == model.ReasonInvalid {
			e.why = model.ReasonNotBuilt // storage, interior objects, package variables' storage: not placed
		}
	}
}

// readVar is the var of state read op of f (node n): a field's or package variable's, a range over a function's loop
// target's; -1 when the run does not place the read.
func (vf *valueFlow) readVar(f *fnInfo, op, n uint32) int32 {
	o := &f.b.Ops
	k := o.Kind[op]
	if k == model.OpFieldRead {
		if x := vf.fieldRead(f, op); x >= 0 {
			return x // its base's objects' places (valueflow_objfields.go)
		}
	}
	if k == model.OpGlobalRead {
		if d, ok := vf.globalDecl(n); ok {
			return vf.v(d)
		}
	}
	if k == model.OpIterKey || k == model.OpIterElem {
		if it := uint32(o.A[op]); it < uint32(len(o.Kind)) && o.IteratesFunction(int(it)) {
			return vf.v(n)
		}
	}
	if k == model.OpUse {
		return vf.cellRead(f, model.LocalIx(o.A[op])) // a local's cell (valueflow_cells.go)
	}
	return -1
}

// convertible reports whether creation c can be the operand of conversion site s: an object of the operand's named
// type (allocated of it or converted to it); for an operand of one unnamed type, a creation of no named type (a
// function value converted to a named function type, a channel, a container, vfOther); for an operand of a type
// parameter, any. Another creation reaches the operand only through the run's imprecision (a set holding values
// of several types): a value conversion's operand is of its operand type. vfHeld (any type) needs no type: a dispatch
// on it runs every candidate.
func (vf *valueFlow) convertible(s *vfSite, c uint32) bool {
	if c == vfOther || s.fromAny || vf.standsForClass(c) {
		return true // objects of types no candidate is stored for, or not stated: one of them may be of the operand's
	}
	if t, ok := vf.objf.ident[c]; ok && vf.objf.holder[c] {
		// a holder (valueflow_objfields.go) is of the one type it is allocated of, named or an anonymous struct
		if s.fromNamed {
			return t == s.from || slices.Contains(vf.types[c], s.from)
		}
		return vf.objf.anon[t]
	}
	if s.fromNamed {
		return slices.Contains(vf.types[c], s.from)
	}
	return !vf.named[c] // a function value, a channel, a container: no named type of its own (a type a conversion gave
	// it does not make it one: which conversions reach it first is no fact)
}

// concreteType reports whether type t (or what it points at) is one unnamed concrete type: a value of it is no object
// of a named type (a type parameter, an interface or a type not established may be any).
func concreteType(b *model.Body, t model.TypeIx) bool {
	ty := &b.Types
	if int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t]
	}
	if int(t) >= len(ty.Kind) {
		return false
	}
	switch ty.Kind[t] {
	case model.TypeBasic, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeFunc, model.TypeStruct,
		model.TypeTuple, model.TypeLiteral:
		return true
	case model.TypeInvalid, model.TypeNamed, model.TypePointer, model.TypeInterface, model.TypeParam, model.TypeInstance,
		model.TypeUnresolved, model.TypeUnion, model.TypeIntersection, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
	}
	return false
}

// typed records that creation c is of type t (made of it, or converted to it), and converts it at the conversion
// sites it reached that wait for an operand of t (convertOne).
func (vf *valueFlow) typed(c uint32, t model.KeyHash) {
	if slices.Contains(vf.types[c], t) {
		return
	}
	vf.types[c] = append(vf.types[c], t)
	vf.bytes += 48
	vf.recvTyped(c, t)
	for _, si := range vf.convWait[c] {
		if s := &vf.sites[si]; s.fromNamed && s.from == t {
			vf.convertOne(si, c)
		}
	}
}

// convertOne gives creation c, which reached value conversion site si, the conversion's target type when c can be
// its operand (convertible). An operand of a named type the creation is not of yet waits (convWait): a later
// conversion giving c that type converts it then, so the answer does not depend on which conversion c meets first.
func (vf *valueFlow) convertOne(si int32, c uint32) {
	s := &vf.sites[si]
	if c == vfNil || c == vfHeld || slices.Contains(vf.types[c], s.convert) {
		return
	}
	if !vf.convertible(s, c) {
		if s.fromNamed && !slices.Contains(vf.convWait[c], si) {
			vf.convWait[c] = append(vf.convWait[c], si)
			vf.bytes += 16
		}
		return
	}
	t := s.convert
	vf.typed(c, t)
	// the sites it reached bind the new type's candidates (their other types' are bound); an object of it that
	// reached outside code may run the new type's methods there too
	vf.done.converted++
	vf.done.holderVisits += int64(len(vf.holders[c]))
	for _, h := range vf.holders[c] {
		// a group's calls bind a type once, whatever number of its objects are converted to it
		if g := vf.sites[h].dgroup; !g.done[t] {
			g.done[t] = true
			for _, m := range g.sites {
				vf.bindType(m, t)
			}
		}
	}
	if why, ok := vf.escapedWhy(c); ok {
		for _, m := range vf.methods[t] {
			vf.openCallable(m, why)
		}
	}
}

// fnValue reports whether creation c makes a function value (a closure or a function or method reference).
func (vf *valueFlow) fnValue(c uint32) bool {
	return c < vfHeld && (vf.gr.Op[c] == model.OpClosure || vf.gr.Op[c] == model.OpFuncRef) // vfOther, vfNil and vfHeld are no node
}

// vfOther is the one creation every object of a type no dispatch candidate is stored for (nor converted to one), or
// of a type not stated, is: no repository method runs on it, so a dispatch reaching it at a node outside code
// implements runs a method outside the repository. It is no node: the record leaves it out of its sets.
const vfOther = ^uint32(0) - 1

// vfHeld is the one creation every aggregate held in place inside another object (an element's struct, a field's
// array, or an address into one) of a type not stated is: no function value, channel or container the run places, but
// a dispatch on it may run any candidate (dispatchArrive). It is no node: the record leaves it out of its sets.
const vfHeld = ^uint32(0) - 3

// viewableTypes are the types some value conversion converts into a type a dispatch candidate is stored for: their
// objects are told apart by allocation too.
func (vf *valueFlow) viewableTypes() {
	for _, f := range vf.gr.fns {
		if f == nil || f.absent {
			continue
		}
		var keys *model.TypeKeys
		o := &f.b.Ops
		for i, k := range o.Kind {
			if k != model.OpConvert {
				continue
			}
			if _, ok := vf.viewTarget(f, uint32(i)); !ok {
				continue
			}
			if v, held := f.b.CallOperand(model.OpIx(i), 0); held {
				if src, ok := viewKey(f.b, &keys, o.Type[v]); ok {
					vf.viewable[src] = true
				}
			}
		}
	}
}

// viewKey is the type key of the named type a value of type t is (or points at), and whether there is one.
func viewKey(b *model.Body, keys **model.TypeKeys, t model.TypeIx) (model.KeyHash, bool) {
	ty := &b.Types
	if int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t]
	}
	if int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance {
		return model.KeyHash{}, false
	}
	if *keys == nil {
		*keys = model.NewTypeKeys(&b.Syms, &b.Types, &b.TypeMembers, &b.Strings, &b.Lits)
	}
	return (*keys).Key(t), true
}

// viewTarget is the type a value conversion at op i of f (Go: between named types of one underlying type, or pointers
// to them) makes its operand's objects run their methods as, when some dispatch candidate is stored for it and it
// differs from the operand's own: the origin sets name the converted object, not its new type.
func (vf *valueFlow) viewTarget(f *fnInfo, i uint32) (model.KeyHash, bool) {
	o := &f.b.Ops
	if model.ConvertKind(o.Sub[i]) != model.ConvertValue {
		return model.KeyHash{}, false
	}
	var keys *model.TypeKeys
	t, ok := viewKey(f.b, &keys, o.Type[i])
	if !ok || !vf.dtypes[t] {
		return model.KeyHash{}, false
	}
	if v, held := f.b.CallOperand(model.OpIx(i), 0); held {
		if src, ok := viewKey(f.b, &keys, o.Type[v]); ok && src == t {
			return model.KeyHash{}, false
		}
	}
	return t, true
}

// paramsOpen opens callable c's parameters for reason why (none when it is ReasonInvalid), again when why comes
// before the reason they were opened for (reasonBefore), and reports whether it did.
func (vf *valueFlow) paramsOpen(c uint32, f *fnInfo, why model.Reason) bool {
	if was, ok := vf.opened[c]; why == model.ReasonInvalid || ok && !reasonBefore(why, was) {
		return false
	}
	vf.opened[c] = why
	vf.anonParams(f, why)
	one := func(op uint32) { vf.setOpen(vf.v(f.value(op)), why) }
	if f.recv != model.NoIndex {
		one(f.recv)
	}
	for _, op := range f.params {
		one(op)
	}
	if f.rest != model.NoIndex {
		if op, ok := f.params[f.rest]; ok {
			one(op)
		}
	}
	return true
}

// returnsEscape makes what callable f returns reach code outside the repository, for why.
func (vf *valueFlow) returnsEscape(f *fnInfo, why model.Reason) {
	vf.anonReturns(f, why)
	esc := vf.escTo(why)
	for row := range f.x.Returns.Slot {
		vf.into(vf.setExpr(f, f.x.Returns.Set[row]), esc)
	}
}

// call adds call op i of f: its static callees bound now, its dispatch or function-value callees bound as its watched
// set grows; a callee outside the repository makes its results open and its operands escape.
func (vf *valueFlow) call(f *fnInfo, i uint32) {
	gr := vf.gr
	v := f.value(i)
	sh := shapeOf(f.b, i, false)
	if _, indirect := cellbind.ResolveRow(f.x, i); indirect {
		// a call through a function value: one some origin of whose value comes from outside the function
		// (FlagIndirect), or one derive across resolved inside it (ResolveLocal, whose rows localCallRows joins as
		// FamArg and FamRet rows, never FamLink): either runs what its callee value holds
		vf.callSite(f, i, v)
		return
	}
	if slot, back, ok := gr.dispatchedOn(f, i); ok {
		hub := false
		gr.dispatchNodes(v, back, func(x uint32) {
			gr.callRows(&gr.Fwd, x, WithTestCode, func(uint32) { hub = true })
		})
		switch {
		case hub:
			vf.dispatchSite(vfSite{f: f, i: i, v: v, kind: model.ValueSiteDispatch, back: back, bound: map[uint32]bool{}, done: map[model.KeyHash]bool{}}, vf.operand(f, i, slot))
		case back == noSlot:
			// a dispatch through a node no repository type implements: its receiver only nil runs nothing (the call
			// panics); any other value runs code outside the repository (growSite opens it), as the call does below
			vf.watchSite(vfSite{f: f, i: i, v: v, kind: model.ValueSiteDispatch, back: noSlot, nohub: true, bound: map[uint32]bool{}}, vf.operand(f, i, slot))
		}
		if hub && back == noSlot {
			return
		}
	}
	some := false
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		t := gr.Fwd.To[k]
		if !callKinds[gr.Fwd.Kind[k]] || callFlags(gr.Fwd.Kind[k], gr.Fwd.Aux[k])&model.AuxCreation != 0 || gr.Kinds[t] != KindCallable {
			return
		}
		if tf := gr.fns[t]; tf != nil && !tf.absent {
			row := rowShape(sh, backSlot(gr.Fwd.Kind[k], gr.Fwd.Aux[k]))
			some = some || !row.back
			vf.bind(f, i, &row, tf, 0, -1, nil)
		}
	})
	if !some && !vf.settle(f, i) {
		vf.outside(f, i, model.ReasonOutsideCode)
	}
}

// firstArgument is the slot of a call's first argument (model.ValueOperands).
const firstArgument = 3

// outsideCallee is the package and the name, with the type it is declared in, of the function that call op i of f names; "" for none.
func outsideCallee(f *fnInfo, i uint32) (pkg, name string) {
	s := calledSym(f.b, model.OpIx(i))
	if s == model.NoSym {
		return "", ""
	}
	name = nameOfSym(f.b, s)
	if of := symRecv(f.b, s); of != "" {
		name = of + "." + name
	}
	return symPkg(f.b, s), name
}

// outside is call op i of f running code outside the repository: its results are open for why, but a result whose
// stated type is a type some dispatch candidate is stored for (libraryMade), and its operands but the value it calls
// reach that code, for the reason the call's rows state (else why), but a value its library rule invokes and keeps
// nowhere (valueflow_library.go).
func (vf *valueFlow) outside(f *fnInfo, i uint32, why model.Reason) {
	vf.anonOutside(f, i, why)
	vf.takers(f.value(i), func(c uint32) {
		if !vf.libraryMade(c) {
			vf.setOpen(vf.v(c), why)
		}
	})
	pkg, name := outsideCallee(f, i)
	all, first := imports.LookedAt(pkg, name)
	if all {
		return // it keeps nothing it is given, and calls nothing of it that is the program's alone
	}
	esc := int32(-1)
	call, bare := f.b.Ops.Kind[i] == model.OpCall, vf.bareCreation(f, i)
	model.ValueOperands(f.b, int(i), func(op model.OpIx, slot uint32) {
		if call && slot == 0 || bare && slot == 1 || first && slot == firstArgument || vf.invokedOperand(f, i, slot) {
			return // the value called is run, not handed to the code the call runs (its receiver and arguments are)
		}
		if names := imports.CallsAlone(pkg, name, int(slot)-firstArgument); names != nil && vf.handOutMethods(f, i, slot, names, why) {
			return // an object made here, of which that code calls these methods alone
		}
		if esc < 0 {
			esc = vf.escTo(callReason(vf.gr, f.value(i), why))
		}
		vf.into(vf.operand(f, i, slot), esc)
		if slot != 1 && op != model.NoOp { // what a method is called on is an object the call's own rows are about
			vf.handOutStated(f, uint32(op), vf.escWhy[esc])
		}
	})
}

// libraryMade reports whether result value c of a call into code outside the repository is a value the library makes
// of a type some dispatch candidate is stored for (the op's stated type, a named implementer or a pointer to one): a
// value of that concrete type, whatever the library hands back, so what a dispatch on it runs is that type's method
// (cmp.Or[third](): the generic's zero value). It is then a creation of that type, typed, with no field identity of
// its own (a field read through it takes the field's per-declaration place); c is that creation. A type that another of
// the program derives from says less: what the library hands back may be of any below it (a repository's find), so it is none.
func (vf *valueFlow) libraryMade(c uint32) bool {
	f := vf.gr.fns[vf.gr.Owner[c]]
	var keys *model.TypeKeys
	t, named := viewKey(f.b, &keys, f.b.Ops.Type[vf.gr.Local(c)])
	if !named || !vf.dtypes[t] || vf.chains.derived[vf.chains.declOf[t]] {
		return false
	}
	vf.typed(c, t)
	vf.named[c] = true
	vf.add(vf.v(c), c)
	return true
}

// takers visits the values taking any result slot of the call at node site: the call's own value and each Extract
// of it.
func (vf *valueFlow) takers(site uint32, visit func(c uint32)) {
	gr := vf.gr
	visit(site)
	gr.Fwd.Edges(site, graphaccess.FamOperand, func(e uint32) {
		if x := gr.Fwd.To[e]; gr.Fwd.Slot[e] == 0 && gr.Kinds[x] == KindValue && gr.Op[x] == model.OpExtract {
			visit(x)
		}
	})
}

// bind binds call op i of f (shape sh) to callee tf: its arguments into tf's parameters, tf's returns into the
// call's results. A method a library calls takes its receiver alone (rowShape).
//
// A dispatch call's receiver (nodes: the dispatch nodes it names) hands tf the objects of src, its receiver var, that
// run tf there (recvInto); any other call's receiver hands tf every value it holds.
func (vf *valueFlow) bind(f *fnInfo, i uint32, sh *callShape, tf *fnInfo, shift uint32, src int32, nodes []uint32) {
	site := f.value(i)
	callee := vf.gr.Owner[tf.value(0)]
	own := vfOwnArgs{}
	positionalBindings(sh, tf, shift, func(pos, slot, elem uint32, candidate bool) {
		if elem != 0 {
			vf.flow(vf.argVar(f, i, slot), vf.escTo(model.ReasonNoPointsTo)) // an element of a rest parameter: not followed
			own.not(pos)
			return
		}
		x := vf.argVar(f, i, slot)
		vf.intoParam(x, tf, tf.params[pos], site, callee, pos)
		own.bind(pos, x, candidate)
	})
	namedBindings(f, i, sh, tf, shift, func(j, op uint32) { vf.intoNamed(vf.argVar(f, i, sh.args[j]), tf, op) })
	if tf.recv != model.NoIndex {
		switch {
		case shift == 1 && len(sh.args) > 0:
			x := vf.argVar(f, i, sh.args[0])
			vf.intoParam(x, tf, tf.recv, site, callee, model.NoIndex)
			own.bind(model.NoIndex, x, false)
		case sh.recv != noSlot && len(nodes) > 0:
			// a dispatch call's receiver: tf's receiver takes the objects that run it (its argument row states those)
			vf.recvInto(src, tf, nodes, []uint32{site})
			vf.args = append(vf.args, vfArg{site: site, callee: callee, pos: model.NoIndex, x: src, nodes: nodes})
			vf.bytes += 40
			own.bind(model.NoIndex, src, false)
		case sh.recv != noSlot:
			x := vf.argVar(f, i, sh.recv)
			vf.intoParam(x, tf, tf.recv, site, callee, model.NoIndex)
			own.bind(model.NoIndex, x, false)
		}
	}
	if sh.back {
		vf.openCallable(callee, model.ReasonOutsideCode) // its arguments are the library's, its results go there
		return
	}
	if tf.x == nil {
		return
	}
	for row, slot := range tf.x.Returns.Slot {
		r := vf.retVar(tf, row)
		vf.gr.callTakers(site, slot, func(c uint32) {
			vf.flow(r, vf.v(c))
			vf.ownResults(tf, row, own, vf.v(c))
		})
	}
}

// vfOwnArgs are one call's argument vars by the callee's parameter position (NoIndex: the receiver): -1 where the
// position is bound other than by one argument of its own (a candidate, a rest parameter's element, several).
type vfOwnArgs map[uint32]int32

func (o vfOwnArgs) bind(pos uint32, x int32, candidate bool) {
	if _, seen := o[pos]; seen || candidate {
		x = -1
	}
	o[pos] = x
}

func (o vfOwnArgs) not(pos uint32) { o[pos] = -1 }

// ownResults makes var to (a taker of one call's result at return row row of tf) hold the parameters the row returns
// as entered: the call's own argument at each (one level of context), or, where the call
// binds the position other than by one argument (own: -1) or not at all, the parameter's var (every call's
// arguments, and whatever outside callers pass when it is open).
func (vf *valueFlow) ownResults(tf *fnInfo, row int, own vfOwnArgs, to int32) {
	for _, pos := range vf.retParams[[2]uint32{tf.value(0), uint32(row)}] {
		if x, ok := own[pos]; ok && x >= 0 {
			vf.flow(x, to)
			continue
		}
		vf.flow(vf.paramVar(tf, pos), to)
	}
}

// paramVar is the var of tf's parameter at position pos (NoIndex: the receiver).
func (vf *valueFlow) paramVar(tf *fnInfo, pos uint32) int32 {
	if pos == model.NoIndex {
		return vf.v(tf.value(tf.recv))
	}
	return vf.v(tf.value(tf.params[pos]))
}

// argVar is the var of operand slot of call op i of f, made once whatever number of callees the call binds.
func (vf *valueFlow) argVar(f *fnInfo, i, slot uint32) int32 {
	k := [2]uint32{f.value(i), slot}
	if x, ok := vf.argVars[k]; ok {
		return x
	}
	x := vf.varOfExpr(vf.operand(f, i, slot))
	vf.argVars[k] = x
	vf.bytes += 16
	return x
}

// retVar is the var of return row row of callable tf, made once whatever number of calls bind it: what the row
// returns but the parameters it returns as entered (retParams), which each call takes from its own argument
// (ownResults). Every taker of retVar takes those too.
func (vf *valueFlow) retVar(tf *fnInfo, row int) int32 {
	k := [2]uint32{tf.value(0), uint32(row)}
	if x, ok := vf.retVars[k]; ok {
		return x
	}
	e, ps := vf.returnExpr(tf, tf.x.Returns.Set[row])
	x := vf.varOfExpr(e)
	vf.retVars[k] = x
	vf.bytes += 16
	if len(ps) > 0 {
		vf.retParams[k] = ps
		vf.bytes += 24 + 4*int64(len(ps))
	}
	return x
}

// returnExpr is setExpr of return set s of tf without its parameters as entered (ObjParam objects of tf's own
// receiver or parameters), and those parameters' positions (NoIndex: the receiver).
func (vf *valueFlow) returnExpr(tf *fnInfo, s model.SetID) (e vfExpr, ps []uint32) {
	x := tf.x
	if r := x.Sets.Reason[s]; r != model.ReasonInvalid {
		e.why = r
	}
	if x.Sets.Root[s] == model.NoIndex {
		return e, nil
	}
	stack := []uint32{x.Sets.Root[s]}
	for len(stack) > 0 {
		nd := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if x.Sets.Left[nd] != model.NoIndex {
			stack = append(stack, x.Sets.Right[nd], x.Sets.Left[nd])
			continue
		}
		o := x.Sets.Key[nd]
		if x.Objects.Kind[o] == model.ObjParam {
			if pos, ok := paramPos(tf, uint32(x.Objects.Op[o])); ok {
				if !slices.Contains(ps, pos) {
					ps = append(ps, pos)
				}
				continue
			}
		}
		vf.object(tf, o, &e)
	}
	return e, ps
}

// paramPos is the position of tf's parameter op (NoIndex: the receiver), and whether op is one of them.
func paramPos(tf *fnInfo, op uint32) (uint32, bool) {
	if tf.recv != model.NoIndex && op == tf.recv {
		return model.NoIndex, true
	}
	for pos, p := range tf.params {
		if p == op {
			return pos, true
		}
	}
	return 0, false
}

// intoParam makes parameter op of tf hold argument var x, as position pos of call site runs callee.
func (vf *valueFlow) intoParam(x int32, tf *fnInfo, op, site, callee, pos uint32) {
	vf.flow(x, vf.v(tf.value(op)))
	vf.args = append(vf.args, vfArg{site: site, callee: callee, pos: pos, x: x})
	vf.bytes += 16
}

// declSources: a field or package variable holds what its stored writes store; Open when its writers are not all
// stored.
func (vf *valueFlow) declSources(d uint32) {
	gr := vf.gr
	x := vf.v(d)
	if r := declWriters(gr, d); r != model.ReasonInvalid {
		vf.setOpen(x, r)
	}
	gr.Rev.Edges(d, graphaccess.FamLink, func(k uint32) {
		kind := gr.Rev.Kind[k]
		if kind != model.EdgeVFieldWrite && kind != model.EdgeVGlobalWrite && kind != model.EdgeVGlobalInit {
			return
		}
		wf, wi, ok := gr.opOf(gr.Rev.To[k])
		if !ok || wf.absent || wf.x == nil {
			vf.setOpen(x, model.ReasonNotBuilt)
			return
		}
		vf.into(vf.written(wf, wi), x)
	})
}

// written is what write op wi of wf stores: a field write's value C, a package variable write's value B; any other
// write the stored value rows of its other operands.
func (vf *valueFlow) written(wf *fnInfo, wi uint32) vfExpr {
	if k := wf.b.Ops.Kind[wi]; k == model.OpFieldWrite {
		return vf.operand(wf, wi, 2)
	} else if k == model.OpGlobalWrite {
		return vf.operand(wf, wi, 1)
	}
	var e vfExpr
	stored := false
	for row, op := range wf.x.Origins.Op {
		if uint32(op) == wi && wf.x.Origins.Operand[row] != 0 && wf.x.Origins.Operand[row] != model.OperandSelf {
			vf.union(&e, vf.setExpr(wf, wf.x.Origins.Set[row]))
			stored = true
		}
	}
	if !stored {
		e.why = model.ReasonNotBuilt
	}
	return e
}

// declWriteEscapes makes what write op i of f stores reach outside code when the field or package variable it writes
// has readers the stored rows do not all name.
func (vf *valueFlow) declWriteEscapes(f *fnInfo, i uint32) {
	gr := vf.gr
	gr.Fwd.Edges(f.value(i), graphaccess.FamLink, func(k uint32) {
		kind := gr.Fwd.Kind[k]
		d := gr.Fwd.To[k]
		if kind != model.EdgeVFieldWrite && kind != model.EdgeVGlobalWrite && kind != model.EdgeVGlobalInit || gr.Kinds[d] != KindDecl {
			return
		}
		if gr.Flags[d]&FlagReadersClosed == 0 {
			vf.into(vf.written(f, i), vf.escTo(model.ReasonNoPointsTo)) // its readers are not all stored
		}
	})
}

// captureSources: a by-reference capture holds what its cell holds (valueflow_cells.go); any other capture what the
// enclosing function's definitions of the local are.
func (vf *valueFlow) captureSources(n uint32) {
	gr := vf.gr
	x := vf.v(n)
	if f, i, ok := gr.opOf(n); ok && model.CaptureMode(f.b.Ops.Sub[i]) == model.CaptureByReference {
		if c := vf.cellRead(f, model.LocalIx(f.b.Ops.A[i])); c >= 0 {
			vf.flow(c, x)
			return
		}
	}
	some := false
	gr.Rev.Edges(n, FamCapture, func(j uint32) {
		df, di, ok := gr.opOf(gr.Rev.To[j])
		if !ok || df.absent {
			return
		}
		some = true
		vf.into(vf.valueExprMemo(df, di), x)
	})
	if !some {
		vf.setOpen(x, model.ReasonNotBuilt)
	}
}

// drain adds the sources of the holes made since the last drain.
func (vf *valueFlow) drain() {
	for len(vf.fresh) > 0 {
		n := vf.fresh[len(vf.fresh)-1]
		vf.fresh = vf.fresh[:len(vf.fresh)-1]
		if vf.gr.Kinds[n] == KindDecl {
			vf.declSources(n)
		} else {
			vf.captureSources(n)
		}
	}
}

// grow charges what the run holds now: twice what its tables' lengths state (a slice holds up to twice its length).
func (vf *valueFlow) grow() error {
	vf.asked = vf.bytes
	return cmpErr(vf.full, vf.charge.set(2*vf.bytes))
}

// room charges what one callable's constraints have added each time that is vfChargeBytes more, and reports whether the
// unit still has room: one callable alone may outgrow the budget, and is stopped there, not when it is finished.
func (vf *valueFlow) room() bool {
	if vf.full == nil && vf.bytes-vf.asked >= vfChargeBytes {
		vf.full = vf.grow()
	}
	return vf.full == nil
}

// vfChargeBytes is how much a callable adds before it is charged for: small beside a unit's smallest claim (megabytes),
// large beside one value's entries (a hundred bytes), so few values ask.
const vfChargeBytes = 256 << 10

// solve carries every delta to a fixed point, binding sites as their watched sets grow.
func (vf *valueFlow) solve(ctx context.Context) error {
	for {
		vf.drain()
		if len(vf.work) == 0 {
			break
		}
		last := len(vf.work) - 1
		at := last
		if vf.pick != nil {
			at = vf.pick(len(vf.work))
		}
		x := vf.work[at]
		vf.work[at] = vf.work[last]
		vf.work = vf.work[:last]
		vf.vars[x].queued = false
		vf.steps++
		vf.pops++
		if vf.pops&0xffff == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := vf.grow(); err != nil {
				return err
			}
		}
		d := vf.vars[x].delta
		vf.vars[x].delta = nil
		v := vf.vars[x]
		for _, s := range v.succ {
			vf.add(s, d...)
			if v.why != model.ReasonInvalid {
				vf.setOpen(s, v.why)
			}
		}
		if v.src != nil {
			vf.carryRecv(v.src, d)
			if v.why != model.ReasonInvalid {
				for _, set := range v.src.sets {
					for _, to := range set.to {
						vf.setOpen(to, v.why)
					}
				}
			}
		}
		if why, ok := vf.escWhy[x]; ok {
			vf.escape(d, why)
		}
		for _, si := range v.watch {
			vf.growSite(si, d)
			if s := &vf.sites[si]; s.contents != vfNoContents && v.why != model.ReasonInvalid {
				vf.contentsOpen(si, v.why)
			}
			if s := &vf.sites[si]; v.why != model.ReasonInvalid && !s.all && s.kind == model.ValueSiteCall {
				vf.groupAll(si) // a callee value not known may run code outside the repository
				continue
			}
			if s := &vf.sites[si]; v.why != model.ReasonInvalid && s.kind == model.ValueSiteDispatch && !s.nohub {
				for _, m := range s.dgroup.sites {
					if ms := &vf.sites[m]; !ms.all {
						ms.all = true
						vf.bindAll(m)
						// a receiver not known may run code outside the repository, unless no code outside it
						// implements the call's nodes: then it runs the stored candidates alone (bindAll)
						if !vf.closedNode(ms) {
							vf.outside(ms.f, ms.i, model.ReasonOpenDispatch)
						}
					}
				}
			}
		}
	}
	return nil
}

// escape handles creations d reaching code outside the repository for why: a function value's callables may be
// called by it (their parameters open, their results escape); an object's methods may be (the methods its type is a
// candidate for).
func (vf *valueFlow) escape(d []uint32, why model.Reason) {
	gr := vf.gr
	for _, c := range d {
		if vf.containers[c] {
			vf.leak(c)
		}
		if vf.fnValue(c) {
			gr.creationTargets(c, func(t uint32, _ bool) { vf.openCallable(t, why) })
		}
		// the methods of the types it is (a function value converted to a named function type has them too), as a
		// conversion giving an escaped creation a type opens that type's (convertOne): in either order
		for _, t := range vf.types[c] {
			for _, m := range vf.methods[t] {
				vf.openCallable(m, why)
			}
		}
		vf.handOutOf(c, why)
	}
}

// growSite binds site si to what its new creations d run.
func (vf *valueFlow) growSite(si int32, d []uint32) {
	gr := vf.gr
	s := &vf.sites[si]
	switch {
	case s.contents != vfNoContents:
		vf.growContents(si, d)
	case s.kind == model.ValueSiteChannel:
	case s.kind == model.ValueSiteInvoked:
		vf.growInvoked(si, d)
	case s.convert != (model.KeyHash{}):
		for _, c := range d {
			vf.convertOne(si, c)
		}
	case s.kind == model.ValueSiteRange:
		for _, c := range d {
			if !vf.fnValue(c) {
				continue
			}
			gr.creationTargets(c, func(t uint32, open bool) {
				tf := gr.fns[t]
				if open {
					vf.openSite(si, model.ReasonOpenDispatch)
				}
				if tf == nil || tf.absent || s.bound[t] {
					return
				}
				s.bound[t] = true
				vf.yieldInto(s.f, s.i, tf)
			})
		}
	case s.kind == model.ValueSiteCall:
		// the group's first call watches its var for every call of it
		g := s.group
		for _, c := range d {
			if !vf.fnValue(c) {
				if g.unchecked && c != vfNil && (vf.named[c] || vf.untyped[c] || c == vfHeld) {
					// an object called where the callee's type is not checked: its class's call method runs, which
					// the run binds nothing to (uncheckedCallee)
					vf.objectCalled(si)
				}
				continue
			}
			form := model.FuncRefFunction
			if gr.Op[c] == model.OpFuncRef {
				form = model.FuncRefForm(gr.fns[gr.Owner[c]].b.Ops.Sub[gr.Local(c)])
			}
			gr.creationTargets(c, func(t uint32, open bool) {
				if open {
					vf.groupOpen(si, model.ReasonOpenDispatch)
				}
				tf := gr.fns[t]
				if g.bound[t] {
					return
				}
				if tf == nil || tf.absent {
					vf.bindLibrary(g, t)
					return
				}
				g.bound[t] = true
				vf.bindGroup(g, tf, argShift(form, tf), -1, nil)
			})
			vf.libraryTargets(c, func(t uint32) { vf.bindLibrary(g, t) })
		}
	case s.nohub:
		if slices.ContainsFunc(d, func(c uint32) bool { return c != vfNil }) {
			vf.openSite(si, model.ReasonOutsideCode) // a value no repository method runs on
		}
	case s.kind == model.ValueSiteDispatch:
		// the group's first call watches its receiver var for every call of it; creations of one set of types arrive
		// at its calls once
		g := s.dgroup
		for _, c := range d {
			if k := uint64(c)<<32 | uint64(uint32(si)); !vf.held[k] {
				vf.held[k] = true
				vf.holders[c] = append(vf.holders[c], si)
				vf.bytes += 20
			}
			vf.steps++ // a creation arriving at the group is work
			vf.done.groupArrivals++
			if !g.arrives(vf, c) {
				continue
			}
			for _, m := range g.sites {
				vf.dispatchArrive(m, c)
			}
		}
	}
}

// dispatchArrive binds dispatch site si to what creation c (of its types) runs on its nodes, and opens it when c runs
// a method outside the repository.
func (vf *valueFlow) dispatchArrive(si int32, c uint32) {
	vf.steps++ // a creation arriving at a call is work
	vf.done.arrivals++
	s := &vf.sites[si]
	if c == vfHeld {
		// an object of a type not stated may be of any implementer: every candidate, and code outside the repository
		if !s.all {
			s.all = true
			vf.bindAll(si)
			if !vf.closedNode(s) {
				vf.outside(s.f, s.i, model.ReasonOpenDispatch)
			}
		}
		return
	}
	sh := s.shape()
	ts := vf.types[c]
	for _, x := range vf.siteNodes(s) {
		nd := vf.node(x)
		if len(nd.untyped) > 0 && !s.anyDone {
			s.anyDone = true
			for _, t := range nd.untyped {
				vf.bindOnce(si, &sh, t)
			}
		}
		for _, rt := range ts {
			vf.bindType(si, rt)
		}
		vf.bindSelves(si, &sh, nd, c) // a closure that is its own type's member runs where it is the receiver
		if len(ts) == 0 && vf.untyped[c] && len(nd.untyped) == 0 && !nd.closed {
			vf.openSite(si, model.ReasonOutsideCode) // an object of a type not stated
		}
		// an object of types none of which a candidate is stored for opens the call on its final types, after the
		// fixed point (openUnmatched): a conversion may give it a matching type after it arrives
	}
}

// bindType binds dispatch site si to the candidates of type rt on its nodes, once per site, whatever number of objects
// of the type arrive.
func (vf *valueFlow) bindType(si int32, rt model.KeyHash) {
	vf.steps++ // a type offered to a call is work
	s := &vf.sites[si]
	if s.done[rt] {
		return
	}
	s.done[rt] = true
	sh := s.shape()
	for _, x := range vf.siteNodes(s) {
		for _, t := range vf.node(x).byType[rt] {
			vf.bindOnce(si, &sh, t)
		}
	}
}

// openCallable records that code outside the repository may call callable t through a value of it (why): its
// parameters open and its results reach that code.
func (vf *valueFlow) openCallable(t uint32, why model.Reason) {
	tf := vf.gr.fns[t]
	if tf == nil || tf.absent {
		return
	}
	vf.escapeCallable(t, why)
	if vf.paramsOpen(t, tf, why) {
		if tf.x != nil {
			vf.returnsEscape(tf, why)
		}
	}
}

// bindOnce binds dispatch site si (shape sh) to candidate t, once.
func (vf *valueFlow) bindOnce(si int32, sh *callShape, t uint32) {
	s := &vf.sites[si]
	if s.bound[t] {
		return
	}
	s.bound[t] = true
	if len(s.dgroup.sites) == 1 {
		vf.bind(s.f, s.i, sh, vf.gr.fns[t], 0, s.on, vf.siteNodes(s))
		return
	}
	// a call of a group binds what every call of its nodes and shape binds: through their group's vars, once
	if g := vf.dispatchHub(si); !g.bound[t] {
		g.bound[t] = true
		vf.bindGroup(g, vf.gr.fns[t], 0, s.on, vf.siteNodes(s)) // the group's calls share s's receiver var
	}
}

// vfNode is a dispatch node's candidates with facts by the implementer type they are run for, and those stored with
// no type (run for any receiver).
type vfNode struct {
	byType  map[model.KeyHash][]uint32
	untyped []uint32
	selves  []uint32 // closures each its own type's member (valueflow_selves.go): run only for their own creation
	closed  bool     // no implementer outside the repository
}

// node is dispatch node x's candidates, made once.
func (vf *valueFlow) node(x uint32) *vfNode {
	if nd, ok := vf.nodes[x]; ok {
		return nd
	}
	gr := vf.gr
	nd := &vfNode{byType: map[model.KeyHash][]uint32{}, closed: closedCompl(gr.cl.Nodes.Compl[x])}
	gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) {
		t := gr.Fwd.To[r]
		if tf := gr.fns[t]; tf == nil || tf.absent {
			return
		}
		if gr.candUntyped[[2]uint32{x, t}] {
			if vf.selves[t] {
				nd.selves = append(nd.selves, t) // a closure of its own type: run only for its own value
			} else {
				nd.untyped = append(nd.untyped, t)
			}
		}
		for _, rt := range gr.candRecv[[2]uint32{x, t}] {
			nd.byType[rt] = append(nd.byType[rt], t)
		}
	})
	vf.nodes[x] = nd
	vf.bytes += int64(64 + 48*len(nd.byType) + 4*len(nd.untyped) + 4*len(nd.selves))
	return nd
}

// shape is how dispatch site s passes values to what it runs (rowShape).
func (s *vfSite) shape() callShape { return rowShape(shapeOf(s.f.b, s.i, false), s.back) }

// siteNodes are the dispatch nodes dispatch site s's call names on its watched operand, listed once per site.
func (vf *valueFlow) siteNodes(s *vfSite) []uint32 {
	if s.nodesListed {
		return s.nodes
	}
	vf.gr.dispatchNodes(s.v, s.back, func(x uint32) { s.nodes = append(s.nodes, x) })
	s.nodesListed = true
	vf.bytes += int64(4 * len(s.nodes))
	return s.nodes
}

// yieldInto makes the targets of the range over a function at op i of f hold what iterator tf's yield calls pass.
func (vf *valueFlow) yieldInto(f *fnInfo, i uint32, tf *fnInfo) {
	y, ok := tf.params[0]
	if !ok {
		return
	}
	// the loop body's yield function is no creation: a call through it the iterator hands it to elsewhere (iter(n,
	// y)) runs the loop body, which no callee set names, so what that call's callee value can be is open there
	vf.setOpen(vf.v(tf.value(y)), model.ReasonNotBuilt)
	o := &f.b.Ops
	for j, k := range o.Kind {
		if (k != model.OpIterKey && k != model.OpIterElem) || uint32(o.A[j]) != i || uint32(o.B[j]) >= 2 {
			continue
		}
		x := vf.v(f.value(uint32(j)))
		for _, c := range vf.gr.callsOf(tf, y) {
			vf.into(vf.operand(tf, c, 3+uint32(o.B[j])), x)
		}
	}
}

// openSite marks site si as running code outside the repository though its set may be closed: its results are open.
func (vf *valueFlow) openSite(si int32, why model.Reason) {
	s := &vf.sites[si]
	if s.open != model.ReasonInvalid && !reasonBefore(why, s.open) {
		return
	}
	s.open = why
	if s.kind == model.ValueSiteCall || s.kind == model.ValueSiteDispatch {
		vf.outside(s.f, s.i, why)
	}
}

// bindAll binds dispatch site si, whose receiver may be a value of any implementer, to every stored candidate of its
// nodes through each node's hub: the calls of one node whose receiver is not known meet its candidates in one place
// (one edge per call and per candidate, never per pair: each such call runs every candidate anyway, so the candidates'
// parameters hold what any of them passes and each call takes what any candidate returns).
func (vf *valueFlow) bindAll(si int32) {
	s := &vf.sites[si]
	sh := s.shape()
	if sh.invalid != "" || sh.yield {
		return
	}
	for _, x := range vf.siteNodes(s) {
		h := vf.hub(x)
		if sh.recv != noSlot {
			vf.flow(vf.argVar(s.f, s.i, sh.recv), vf.hubArg(h, model.NoIndex))
		}
		for j, slot := range sh.args {
			vf.flow(vf.argVar(s.f, s.i, slot), vf.hubArg(h, uint32(j)))
		}
		if sh.back {
			for _, tf := range h.cands {
				vf.openCallable(vf.gr.Owner[tf.value(0)], model.ReasonOutsideCode) // as bind: the library's arguments and results
			}
			continue
		}
		vf.takersBySlot(s.v, func(c, slot uint32) { vf.flow(vf.hubRet(h, slot), vf.v(c)) })
	}
}

// vfHub is a dispatch node's meeting place for its calls whose receiver is not known: per argument position (NoIndex
// the receiver) and result slot one var, each joined to every candidate of the node.
type vfHub struct {
	x     uint32
	args  map[uint32]int32
	rets  map[uint32]int32
	cands []*fnInfo
}

// hub is dispatch node x's hub, its candidates listed once.
func (vf *valueFlow) hub(x uint32) *vfHub {
	if h, ok := vf.hubs[x]; ok {
		return h
	}
	gr := vf.gr
	h := &vfHub{x: x, args: map[uint32]int32{}, rets: map[uint32]int32{}}
	gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) {
		if tf := gr.fns[gr.Fwd.To[r]]; tf != nil && !tf.absent {
			h.cands = append(h.cands, tf)
		}
	})
	vf.hubs[x] = h
	vf.bytes += int64(96 + 8*len(h.cands))
	return h
}

// hubArg is hub h's var of argument position j (NoIndex: the receiver), joined to each candidate's parameter there (a
// rest parameter's elements are not followed).
func (vf *valueFlow) hubArg(h *vfHub, j uint32) int32 {
	if a, ok := h.args[j]; ok {
		return a
	}
	a := vf.anon()
	h.args[j] = a
	for _, tf := range h.cands {
		switch {
		case j == model.NoIndex:
			if tf.recv != model.NoIndex {
				vf.recvInto(a, tf, []uint32{h.x}, nil) // the objects that run tf
			}
		case tf.rest != model.NoIndex && j >= tf.rest:
			vf.flow(a, vf.escTo(model.ReasonNoPointsTo)) // an element of a rest parameter: not followed
		default:
			if op, ok := tf.params[j]; ok {
				vf.flow(a, vf.v(tf.value(op)))
			}
		}
	}
	return a
}

// hubRet is hub h's var of result slot j, joined from each candidate's returns at that slot.
func (vf *valueFlow) hubRet(h *vfHub, j uint32) int32 {
	if r, ok := h.rets[j]; ok {
		return r
	}
	r := vf.anon()
	h.rets[j] = r
	for _, tf := range h.cands {
		if tf.x == nil {
			continue
		}
		for row, slot := range tf.x.Returns.Slot {
			if slot == j {
				// the hub's calls meet in one var: the parameters it returns are every call's (no context)
				vf.flow(vf.retVar(tf, row), r)
				vf.ownResults(tf, row, nil, r)
			}
		}
	}
	return r
}

// takersBySlot visits the values taking a result of the call at node site with their slot: the call's own value
// (slot 0) and each Extract of it.
func (vf *valueFlow) takersBySlot(site uint32, visit func(c, slot uint32)) {
	gr := vf.gr
	visit(site, 0)
	f := gr.fns[gr.Owner[site]]
	gr.Fwd.Edges(site, graphaccess.FamOperand, func(e uint32) {
		if x := gr.Fwd.To[e]; gr.Fwd.Slot[e] == 0 && gr.Kinds[x] == KindValue && gr.Op[x] == model.OpExtract {
			visit(x, uint32(f.b.Ops.B[gr.Local(x)]))
		}
	})
}

// closedNode reports whether every dispatch node dispatch site s's call names is closed (no implementer outside the
// repository).
func (vf *valueFlow) closedNode(s *vfSite) bool {
	gr := vf.gr
	closed, some := true, false
	gr.dispatchNodes(s.v, s.back, func(x uint32) {
		some = true
		closed = closed && closedCompl(gr.cl.Nodes.Compl[x])
	})
	return some && closed
}

// vfWork is the run's work by kind, reported with its phases (a unit states why it took its time).
type vfWork struct {
	converted, holderVisits, groupArrivals, arrivals int64
	rounds, unmatchedScanned, unmatchedOpened        int64 // solveOpeningEmpty's rounds; openUnmatched's objects read and calls opened
	roundsUnmatched, roundsEmptyBases, roundsEmpty   int64 // the rounds that went on because an unmatched call opened, a field base was empty, a site was empty
	// receivers (valueflow_recv.go): the calls handing their receiver whole (no node stores a candidate by type, or
	// one candidate), the candidates' receivers filtered by type, those of them handed objects of no stored type and
	// why (a node's reason, a row's), and the objects so handed
	recvWhole, recvFiltered, recvHanded int64
	recvSubtreeGap                      int64 // objects the hierarchy places under a call's type that its nodes store no candidate for
	recvUnknown                         map[string]int64
}

// countWork reports the run's work by kind: the conversions giving a held object a new type and the dispatch groups
// holding those objects visited, the creations arriving at dispatch groups and at their calls, the members its vars
// hold, the largest var, the containers and their places.
func (vf *valueFlow) countWork() {
	p := vf.gr.prof
	p.Count("value-flow objects given a type by a conversion", vf.done.converted)
	p.Count("value-flow dispatch groups visited for a conversion", vf.done.holderVisits)
	p.Count("value-flow creations arriving at dispatch groups", vf.done.groupArrivals)
	p.Count("value-flow creations arriving at dispatch calls", vf.done.arrivals)
	p.Count("value-flow solve rounds", vf.done.rounds)
	p.Count("value-flow objects read for unmatched dispatch", vf.done.unmatchedScanned)
	p.Count("value-flow dispatch calls opened for an unmatched object", vf.done.unmatchedOpened)
	p.Count("value-flow dispatch receivers handed whole", vf.done.recvWhole)
	p.Count("value-flow dispatch receivers filtered by type", vf.done.recvFiltered)
	p.Count("value-flow objects of no stored type handed to every candidate", vf.done.recvHanded)
	p.Count("value-flow objects under a call's type its nodes store no candidate for", vf.done.recvSubtreeGap)
	for _, k := range slices.Sorted(maps.Keys(vf.done.recvUnknown)) {
		p.Count("value-flow filtered receivers handing objects of no stored type for "+k, vf.done.recvUnknown[k])
	}
	var members, largest, holders int64
	for i := range vf.vars {
		n := int64(len(vf.vars[i].set))
		members += n
		largest = max(largest, n)
		for _, c := range vf.vars[i].set {
			if vf.objf.holder[c] {
				holders++
			}
		}
	}
	p.Count("value-flow members that are holders (told apart for their fields only)", holders)
	p.Count("value-flow members held by vars", members)
	p.Count("value-flow largest var's members", largest)
	p.Count("value-flow containers", int64(len(vf.containers)))
	p.Count("value-flow container places with a part", int64(len(vf.parts)))
	p.Count("value-flow dispatch groups", int64(len(vf.dispatches)))
	p.Count("value-flow call groups", int64(len(vf.groups)))
	p.Count("value-flow rounds after an unmatched dispatch opened", vf.done.roundsUnmatched)
	p.Count("value-flow rounds after a field base was empty", vf.done.roundsEmptyBases)
	p.Count("value-flow rounds after a site was empty", vf.done.roundsEmpty)
	of := &vf.objf
	p.Count("value-flow fields keyed per object", int64(len(of.perObj)))
	p.Count("value-flow objects told apart for their fields", int64(len(of.ident)))
	p.Count("value-flow holders (told apart for their fields only)", int64(len(of.holder)))
	p.Count("value-flow field places per object", int64(len(of.places)))
	p.Count("value-flow field read and write sites", int64(len(of.sites)))
	p.Count("value-flow field sites with an empty base", int64(len(of.fell)))
	p.Count("value-flow objects spilled", int64(len(of.spilled)))
	p.Count("value-flow field reads and writes on an object not of the field's type", of.foreign)
	p.Count("value-flow storages placed", int64(len(of.storage)))
}
