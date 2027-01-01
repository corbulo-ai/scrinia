// Package memgraph holds one whole published generation in memory as one graph: dense node ids and, for every
// edge family, a CSR adjacency in both directions with the rows' attributes in parallel columns. It is a
// measurement of the held-graph form (docs: proof order 7m); its queries are plain graph algorithms over it.
//
// Some facts are computed here at load time although indexing could store them (argrows, libload, the recover pairing
// in control.go, cellbind). They stay until one of them causes a defect; removing them is not a cleanup to do alone.
package memgraph

import (
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	irun "github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Kind is what a node is.
type Kind uint8

// Node kinds. Every kind from KindValue to KindSlot belongs to one callable (Graph.Owner).
const (
	KindInvalid     Kind = iota
	KindCallable         // a call-layer node: a repository callable, an external declaration, a dispatch node
	KindValue            // a value of a callable: an op, or a merge of its derived facts (ops + MergeTable row)
	KindBlock            // a block of a callable; the last one of its range is the normal exit join (model.NoBlock)
	KindMemory           // a memory node of a callable: (MemNodeKind, ref, partition)
	KindObject           // an Objects row of a callable's origins
	KindSet              // an origin set of a callable
	KindWiring           // a wiring item of a callable
	KindWiringMerge      // a join of a callable's registration order
	KindSlot             // a result slot of a callable (the end of a link VResultCall row, the target of its returns)
	KindDecl             // a link end that is a declaration: a field, a package variable, an external or missing name
	KindElems            // the elements of a collection or channel a link VElem*/VChan* row names
	KindType             // a type, by its key
	// KindLibPassed is the cell a library call reads under an argument it passes to a function it invokes (spec 8
	// §4.1a): one per (call op, source operand, pass) of the call's EndCallbackParam rows passing an element, a key
	// or what the operand points at, local to the calling function — the read of that argument's cell at the call,
	// which the call op's one Reads row covers for every operand at once.
	KindLibPassed
	// KindFile, KindUnit and KindModule are the repository's structure (structure.go): a file of the manifest's file
	// table, a build unit of its unit table, a module of its module table — each a node with no callable.
	KindFile
	KindUnit
	KindModule
	// KindGeneration is the one node of the generation itself (structure.go): where a break stands for a failure the
	// generation stores at no file, unit or module (a failed merge range, a unit that failed before publishing).
	KindGeneration
	// KindFallback is an indirect call's fallback node: the open marker of the repository callable
	// values that could arrive when the callee value's flow breaks, by basis (a signature, an argument count); a
	// plane of the declaration keys (its key the fallback key). No trajectory enters it from a call: a break's
	// candidate names it (fallback.go).
	KindFallback
	// KindClass is a value class of a callable (AcrossValueClasses): the ops computing one value in
	// one activation; its member edges reach them.
	KindClass
	// KindPred is a row of a callable's typed branch predicates (Derived.Preds): a comparison, a nil or type test, a
	// truth test, or the Not, And or Or of its child rows (preds.go). A branch block's predicate is its root row;
	// rows are shared where conditions share a prefix (a && b && c: each prefix's row is the next one's left child).
	KindPred
	// KindValueSet is a value set (fallback.go): the callables posted under one value-posting key, held
	// once for every fallback node whose rule reads the key; a plane of the declaration keys (its key the posting
	// key).
	KindValueSet
	// KindCollection and KindStoreField are the persisted data's collections and their fields (persist_held.go):
	// each a node with no callable, from the generation's persisted-data record.
	KindCollection
	KindStoreField
	// KindGroup is a group of an answer (group.go): a node of that answer only; no node of the held graph has it.
	KindGroup
	kindCount
)

var kindNames = [...]string{"invalid", "callable", "value", "block", "memory", "object", "set", "wiring", "wiring-merge", "slot",
	"decl", "elems", "type", "lib-passed", "file", "unit", "module", "generation", "fallback", "class", "pred", "value-set", "collection", "store-field", "group"}

func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "kind?"
}

// localKinds are the kinds of a callable's own range, in their order inside it.
var localKinds = [...]Kind{KindValue, KindBlock, KindMemory, KindObject, KindSet, KindWiring, KindWiringMerge, KindSlot, KindLibPassed, KindClass, KindPred}

// Families of the stored rows, read directly into edges at load (load.go's stored-rows pass): graphaccess's 17,
// with changes and additions so that every row is a node-to-node edge.
// FamPrev starts at the definition's own memory node M(MemDef, op, variable) instead of the op's value (the row
// names the variable, so the node is exact); FamMemDef is the step from the defining op's value to that node.
// FamReturn is a return exit's operand → the callable's result slot (Blocks.Args of an ExitReturn block).
// FamCapture is a definition of a captured local in the closure's parent → the closure's capture op (the
// CaptureIn link row joined with the parent's ops giving the local a value).
const (
	FamMemDef   = graphaccess.FamNarrow + 1 + iota
	FamReturn   //
	FamCapture  //
	FamMade     // an allocation op's value → the object it creates (Objects rows of kind ObjAlloc: Op)
	FamLocalDef // a Define or Assign of a local → each op taking that local's address (AddrLocal; Ops A is the local)
	// FamLocalEntry is the op giving a local its value at entry (its OpCaptureIn or OpParam) → each Use of that local
	// (Ops A is the local): what a cell local holds where its memory rows reach the entry.
	FamLocalEntry
)

// The families joined at load are declared each in its own file, in a fixed numeric range famCount bounds —
// derived.go 30–39, control.go 40–49, wiring.go 50–59, memfamilies.go 60–69, structure.go 80–89 — and registered (Families,
// familyNames) in an init() there, so a graph-building change (a new family) touches no question-side file
// (proof/handover-builder3.txt, "SPLIT FOR MECHANICAL MERGES").

// famCount bounds the family numbers: graphaccess's stored families, the six above, and each load-join family
// file's fixed range (derived 30–39, control 40–49, wiring 50–59, cell 60–69, held facts 70–79, structure 80–89,
// network 90–99, per-question indirect steps 100–109, the sync run's objects and locks 110–119, control flow through
// closed function-value calls 120–129, persisted data 130–139, loop and closure facts 140–149, a loop counter's
// start and test 150–154, a block's nearest guard 155).
const famCount = 160

// The held control-structure families (N4, columns.go fnHeldRows), each a block → block relation of one body's
// stored derived facts: FamDom a block → its immediate dominator (Derived.Dom), FamPostDom a block → its immediate
// post-dominator (Derived.PostDom; none for a block whose post-dominator is the virtual exit), FamLoop a block →
// the header of each natural loop it is in (Derived.InLoops).
const (
	FamDom graphaccess.Family = 70 + iota
	FamPostDom
	FamLoop
)

func init() {
	Families = append(Families, FamDom, FamPostDom, FamLoop)
	familyNames[FamDom] = "dom"
	familyNames[FamPostDom] = "postdom"
	familyNames[FamLoop] = "loop"
}

// Families are every family the graph holds: the stored families above; each load-join family file appends its
// own in its init().
var Families = append(append([]graphaccess.Family{}, graphaccess.Families...), FamMemDef, FamReturn, FamCapture, FamMade,
	FamLocalDef, FamLocalEntry)

var familyNames = map[graphaccess.Family]string{FamMemDef: "mem-def", FamReturn: "return", FamCapture: "capture", FamMade: "made",
	FamLocalDef: "local-def", FamLocalEntry: "local-entry"}

// FamilyName names a family.
func FamilyName(f graphaccess.Family) string {
	if n, ok := familyNames[f]; ok {
		return n
	}
	return f.String()
}

// fnInfo is one repository callable's mapped facts and its node range.
type fnInfo struct {
	b      *model.Body
	d      *model.Derived
	x      *model.AcrossFacts
	absent bool
	// accessStored is whether the layout that wrote the callable's part stores the direction rows
	// (AcrossFacts.Access; store.Generation.StoresIn): a part written before holds none, so every direction is not
	// known there, whatever the generation's other parts store
	accessStored bool
	mem          map[memKey]uint32
	keys         []memKey                // per local memory node its key
	n            [len(localKinds)]uint32 // node count per local kind
	off          [len(localKinds)]uint32 // first node per local kind
	params       map[uint32]uint32       // position → OpParam op
	positions    []uint32                // the positions of params, ascending
	named        map[string]uint32       // a parameter that a keyword argument alone binds (model.ParamKeywordOnly) → the op that gives it its value
	gathers      bool                    // a parameter holds the arguments that no other takes, and no position binds it (Python's *args, **kwargs)
	recv         uint32                  // the receiver's OpParam op; model.NoIndex when none
	rest         uint32                  // the rest parameter's position (model.ParamRest); model.NoIndex when none
	passed       []passedCell            // per KindLibPassed node (local index) its (call, operand, pass)
	// deferred is per op whether it is a deferred call (markDeferred): it runs at the exits whose cleanup rows name
	// it, never at its registration (cflow.go)
	deferred []bool
	// line is the callable's first source line and fileOrd its file's ordinal in its unit (its Callables row);
	// fileNode its KindFile node (structure.go)
	line, fileOrd, fileNode uint32
	// rooted is per object of x whether a package variable reaches it (globalRooted), computed once on first use:
	// questions running concurrently share the graph
	rootedOnce sync.Once
	rooted     []bool
	// cyclic is per op whether its block lies on a cycle of the body's control edges (cyclicOps), computed once on
	// first use: a call there may be met again on its own function's chains
	cyclicOnce sync.Once
	cyclic     []bool
	// carried are the callable's objects whose members are read through another object (memcarried.go), made once on
	// first use
	carriedOnce sync.Once
	carried     *carriedObjects
	// rows are the callable's stored rows by block and op (attr_rows.go), made once on first use (rowsOnce)
	rowsOnce sync.Once
	rows     *attrRows
	// copiedArgs are the arguments a library call's result is a copy of, by call op (copied), made once on first use
	copiedOnce sync.Once
	// ways are the ops that stand for a piece of source beside others (copied_ops.go), made once on first use
	waysOnce   sync.Once
	ways       map[uint32]opWay
	copiedArgs map[uint32][]uint32
	// typeKeyCol is per type of the body its key (held_n2.go typeKeys), made once on first use (typeKeysOnce)
	typeKeysOnce sync.Once
	typeKeyCol   []string
	// dispatch are the callable's call ops whose call row names a dispatch node (fnFlowRows): the hubs bind their
	// arguments and results to each candidate (dispatch_hub.go)
	dispatch []*dispatchSite
}

// passedCell is what one KindLibPassed node reads: the cell under operand slot from of library call op call that a
// callback row passes as pass (an element, a key, what it points at), or (row ≥ 0) the declared cell memory row row
// loads under from and writes below its target (LibFieldFrom), or the member callback row row loads under from and
// invokes the function values of (model.AcrossLibrary.Member): the variable its stored Read names.
type passedCell struct {
	call, from uint32
	pass       model.PassKind
	row        int // the LibFieldFrom memory row or the member callback row; -1 for a callback's passed cell
}

// passedNode is f's KindLibPassed node of (call, from, pass, row), if it has one (row -1: a callback's passed cell).
func (f *fnInfo) passedNode(call, from uint32, pass model.PassKind, row int) (uint32, bool) {
	for i, p := range f.passed {
		if p.call == call && p.from == from && p.pass == pass && p.row == row {
			return f.off[8] + uint32(i), true
		}
	}
	return 0, false
}

type memKey struct {
	kind model.MemNodeKind
	ref  uint32
	part uint32
}

// DeclKey identifies a declaration-like node: a link end that is not a callable's value, parameter or slot.
type DeclKey struct {
	Unit  uint32 // the build unit; model.NoIndex outside the repository
	Ext   model.LinkUnitKind
	Path  string
	Key   model.KeyHash
	Sub   uint32
	Plane Kind // KindDecl, KindElems, KindType, KindFallback or KindValueSet
}

// declPlace is a declaration's stored kind and where it is written.
type declPlace struct {
	kind model.DeclKind
	file string
	line uint32
	// reach: which code can name it (nameReach); constant: a variable nothing writes after its
	// start (model.DeclReadOnly; a field so marked is written wherever an object is made)
	reach    nameReach
	constant bool
}

// Graph is one generation held in memory.
type Graph struct {
	lim *capacity.Limits // the limits it was loaded with: the width of a question answered in parts (questionWidth)
	g   *store.Generation
	cl  *model.CallLayer
	fns []*fnInfo // per call-layer node; nil without a body
	// hubs bind the dispatch sites' arguments and results to each candidate when a reader steps FamArg or FamRet
	// (dispatch_hub.go); nil until the joined rows are held
	hubs *dispatchHubs
	// keyWriters are, per key node, its writer rows by owner (keyWriterRows, belowcall.go), made on first use:
	// questions running concurrently share them
	keyWriters sync.Map
	// varHolds are, per package variable, the anchors of the objects its whole writes store (variableHolds), made on
	// first use and shared the same way
	varHolds sync.Map
	// eqKeys are the keys edge shapes compare (EdgeEq), each key's reading made once: key → keyAt
	eqKeys sync.Map
	// prof is the profile of the publication unit running on the graph (UseProfile): its runs' phases and questions; nil: none is kept
	prof *irun.Profile
	// charge is what a publication run's memory beyond the held generation is charged to (UseCharge); zero: uncharged
	charge unitCharge
	// portions settles the running publication run's per-unit portions (UsePortions); nil: each is made
	portions PortionSettle
	// netOwn is the network run's merged portions (networkOwnOf), settled once per UsePortions
	netOwn *networkOwn
	// relations are the limits and scratch directory a publication run's relations run under (UseRelations)
	relations relationUse
	// simSettle reads and stores the similarity run's per-unit portions (UseSimilarityPortions); nil: none
	simSettle *SimilarityPortionSettle
	// searchesWhole: the publication runs compute every key-space and member search whole (SearchWhole)
	searchesWhole bool
	// order is the order the publication runs ask their listed questions in (UseItemOrder; the zero value: as listed)
	order ItemOrder
	// cellTab are the cells the questions' memory follows carry (memobject.go)
	// reachSites are the held reach record's Sites rows as this load's nodes (NoIndex: not held), read by callersOf
	reachSites []uint32
	// closedCallees are, per indirect call whose callee set the held reach record states closed (SiteClosed), the
	// callables of the creations its stored rows name (holdClosedCallees): control flow enters them there
	closedCallees map[uint32][]uint32
	// raiseMemo holds, per callable, whether a raise leaves it through its exit block and whether a row is written
	// into that block (cflow_raise.go raiseGets, raiseArrives), each read once while the control-flow rows are built.
	raiseMemo []atomic.Uint32
	// classes is held while the control-flow rows are built: what decides a handler's class test per raise
	// (cflow_class.go). Nil afterwards: the rows built later decide none.
	classes *handlerClasses
	// chanRecv are, per channel elements node, the receives through a copy of its channels the held below record
	// names (BelowRecord ChanRecvs), and chanElemsOf per such receive its elements nodes: FamDeclRead's rows beside
	// the stored receive rows (belowrun_chan.go)
	chanRecv, chanElemsOf map[uint32][]uint32
	// chanSend are, per channel elements node, the memory nodes of the sends through a copy of its channels the held
	// below record names (BelowRecord ChanSends: each send's own variable's node, as a stored send row's
	// FamElemsWrite row starts), and chanSentTo per such memory node its elements nodes: FamElemsWrite's rows beside
	// the stored send rows (belowrun_chan.go); chanSendOps and chanOpSentTo the same per send op value: FamLink's
	// VChanSend rows beside the stored ones (the send is a stored send row's writer of the elements)
	chanSend, chanSentTo, chanSendOps, chanOpSentTo map[uint32][]uint32
	// values are the calls through a function value resolved across functions whose callee sets the held below
	// record closes (BelowRecord ValueNode…, belowrun_values.go)
	values valuesHeld
	// flow is the held value-flow record the questions resolve calls through values and dispatch by (flow_held.go)
	flow flowHeld
	// cond is the call layer's condensation over what the graph holds (belowscc.go condensation), condMu its lock;
	// nil until built, and after what it was built over changed
	cond   *callSCCs
	condMu sync.Mutex
	// condBytes is what cond holds, charged with the lifetime caches (life_charge.go) until it is dropped
	condBytes int64
	// inline are, per body and modifier running it, the calls of the modifier passing the body; inlineOwner the
	// callable each body is the code of (cflow_inline.go)
	inline      map[inlineKey][]uint32
	inlineOwner map[uint32]uint32
	// reachCreation are the held reach record's Creations rows by this load's node
	reachCreation map[uint32]uint32
	// openReach marks the callables an unseen caller may reach (reachrun.go openReach), from the held reach record
	openReach []bool
	// openLoaded is openReach with what code that loads a file from outside may reach too (holdLoaded)
	openLoaded []bool
	// openTest marks the callables a test may reach through code the index does not see (openReach, tests only)
	openTest []bool
	// fwdBelow is the below run's part the forward memory follow reads (forward_held.go)
	fwdBelow forwardHeld
	cellTab  cellTable
	life     lifeCharge    // what the lifetime caches (cellTab, keyWriters, varHolds, callers, rooted) hold and where it is charged
	refw     refWriteState // the program's member writes behind a reference (memrefwrites.go)
	Kinds    []Kind
	Owner    []uint32 // per node its callable (call-layer node); model.NoIndex for a global node
	Op       []model.OpKind
	Flags    []Flag
	Why      []model.Reason   // a value's across gap row or opaque record reason; ReasonInvalid otherwise
	Exit     []model.ExitKind // a block's exit kind
	Decls    map[DeclKey]uint32
	decl     []DeclKey // per global node from declBase
	// keys are the held identity keys (N1, held_n1.go): a callable's and a declaration's package path and name
	keys map[uint32]string
	// extKeys are the identity keys of the external declaration nodes, from the link tables' names (links.go)
	extKeys map[uint32]string
	// published is the name a library publishes a callable under, where its own key is another (model.LinkPublished): empty for
	// a repository that holds no such copy of a library
	published map[uint32]string
	// overloads are the names of the callables whose name others of their type share (model.LinkNames.Overload)
	overloads      map[uint32]overload
	layered        []layeredCall   // the calls of the layers over the store that the reader named (persist_layer.go)
	standard       map[uint32]bool // the external callables that a language or its standard library declares (model.LinkNames.Tier)
	constants      map[uint32]bool // the package constants' nodes (constants.go), each: whether outside code may name it
	storageFacts                   // variables.go
	signatureFacts                 // signatures.go
	// typeKinds are the repository's type declaration nodes and their kinds; typeByKey the node of each type's
	// symbol key (noType where two declarations share it): typedecls.go
	typeKinds map[uint32]model.TypeDeclKind
	// apart is whether two struct types can share no memory (types_apart.go), by their keys
	apart typePairs
	// unseen are the types that have members from bases that are no code of the repository's own (unseen_members.go)
	unseen []unseenType
	// basesOf are the declared bases of the types of such files' languages, by package and name
	basesOf map[string]basedType
	// ownBases are those of them a type of the repository's own code has as a base (own_uses.go)
	ownBases map[string]bool
	// inherited are the functions of a library's copy a deployable contract of the repository has from a base, each
	// whether one has it unreplaced (own_code.go)
	inherited map[uint32]bool
	// aliasOf is each alias declaration's aliased type, as text; underlyingOf each defined type's underlying type
	aliasOf      map[uint32]string
	underlyingOf map[uint32]string
	typeByKey    map[string]uint32
	// typeArity is the arity of each repository type declaration whose underlying type (primitive T5, the
	// declaration's stored Type) is a function signature, or names a declaration whose underlying type is one
	// (typedecls.go typeUnderlyings); mayCall reads it for a value of the named type
	typeArity map[uint32]arity
	// typeBasic is the basic type each repository defined type or alias is built on: its underlying type, or the
	// one of the defined type or alias that names, through any chain of them (typedecls.go typeUnderlyings); an
	// operation of the named type has that basic kind and width (held_n2.go opBasicType)
	typeBasic map[uint32]basicType
	// fileImports are the import declarations of each read file row whose fragment states them (imports.go): the
	// attribute imports
	fileImports map[uint32][]string
	// the read file rows whose fragment does not state its imports (imports.go), or states what macros wrote (expansions.go)
	importsUnrecorded, expansionsStated map[uint32]bool
	discardsStated                      map[uint32]bool // a file row whose fragment states its discards (discards.go)
	// buildConds is file row → the expression of its stored presence condition (buildcond.go); a file with none has no entry
	buildConds map[uint32]string
	buildWhen  map[uint32]*catalog.BuildCondition // the same conditions, to be decided
	// declConds is callable → the expression of the presence condition its own declaration is stored with (buildcond.go)
	declConds map[uint32]string
	// importTargets are the recorded imports until fileImportEdges resolves them to files (imports.go)
	importTargets []importTarget
	// the declared visibilities, the module a Module one names, and why one is not known (visibility.go)
	visibility map[uint32]model.Visibility
	visScope   map[uint32]string
	visUnknown map[uint32]model.Reason
	// the declared effect of each callable that states one, and whether each type of a file that states it is abstract
	// (state_effect.go)
	stateEffects map[uint32]model.StateEffect
	effectOf     map[model.KeyHash]model.StateEffect // the same effects by declaration key, as a body's symbol names it (call_form.go)
	effectLangs  map[model.LanguageID]bool           // the languages of the files that state effects
	abstractType map[uint32]bool
	// constructorOf is the type each constructor of a file that states effects constructs, by callable node (base_inputs.go)
	constructorOf map[uint32]uint32
	// langNames are the generation's language table (store.LanguageTable): each language's or format's name by id
	langNames map[model.LanguageID]string
	// langEffects are, per language, the effect labels its catalogue states at all (store.LanguageTable.Effects, one
	// bit per label); nil for a generation written before they were recorded
	langEffects map[model.LanguageID]uint64
	// codeLangs: the languages a function of the generation is written in (codeLanguages), once
	codeLangs     map[model.LanguageID]bool
	codeLangsOnce sync.Once
	// langEvents are, per language, the concurrency event kinds its catalogue and own constructs state at all
	// (store.LanguageTable.Events, one bit per model.EventKind); nil for a generation written before they were
	// recorded
	langEvents map[model.LanguageID]uint64
	// langProfiles are, per language, what it does where languages differ (store.LanguageTable.Profile); nil for a
	// generation written before profiles were recorded. dialects are the dialect table's rows (store.DialectTable),
	// which a file compiled as a dialect names (held_language_profile.go)
	langProfiles map[model.LanguageID]model.Profile
	dialects     []dialectRow
	// langBlockingIO are the languages whose network and store calls block their caller (store.LanguageTable.BlockingIO)
	langBlockingIO map[model.LanguageID]bool
	// langUnset is what a field nothing set holds, per language (store.LanguageTable.Unset); empty in a generation
	// written before it was recorded: then no language states it
	langUnset map[model.LanguageID]store.UnsetField
	// langFormat are the ids of data formats (store.LanguageTable.Format): their units publish data entries and no
	// code. Nil in a generation written before it was recorded: then no failed unit is known to hold no code.
	langFormat map[model.LanguageID]bool
	// langUnruledOpen are the languages whose unruled library calls leave an effect question open
	// (store.LanguageTable.UnruledOpen)
	langUnruledOpen map[model.LanguageID]bool
	// declPlaces are a repository declaration's kind, file and line, read from its stored row (its file fragment's path,
	// its site and the file's line starts) when its key is held (held_n1.go)
	declPlaces map[uint32]declPlace
	// fieldNames are a field declaration's own name, without its owner (N1, held_n1.go)
	fieldNames map[uint32]string
	// async is, per call-layer node, whether a repository callable with a body is async (held_async.go): yes or no
	// as the yesNo vocabulary numbers them, 0 for any other node
	async []uint8
	// coroutine is, per call-layer node, whether a repository callable with a body is a coroutine: async and lazy
	// (model.LazyCall), its call making a computation that runs its body where it is awaited or run (held_async.go)
	coroutine []bool
	// synthetic is, per call-layer node, whether a repository callable with a body is one the language declares
	// (held_async.go): its declaration's DeclSynthetic flag, or a package's or module's initialiser scope
	// (CallablePackageInit); false for any other node
	synthetic []bool
	// madeByIndex are the call-layer nodes of the repository callables no program runs (model.FileFragment.MadeByIndex): a list of
	// functions leaves them out.
	madeByIndex map[uint32]bool
	// calledUnseen are the methods that a library or the language calls, as their declarations state it (library_calls.go)
	calledUnseen map[uint32]model.DeclFlags
	// taken are the constructors of the classes that are read as a value (class_values.go)
	taken     map[uint32]bool
	takenOnce sync.Once
	// initOrdered are the units that state the order of their initialisers (model.InitOrder): each variable's runs after
	// those of the variables it names, itself or through the functions it names, and before any importer's
	initOrdered map[uint32]bool
	// initRuns is, per call-layer node, whether it may read a variable before its start is computed (memvariable.go
	// runsAtInit), made on the first question that needs it
	initRuns []bool
	initOnce sync.Once
	// outsideNames are the names of the types outside the repository (outside_types.go), made on the first question that
	// shows one
	outsideNames map[model.KeyHash]string
	outsideOnce  sync.Once
	// anonymous is, per call-layer node, whether a repository callable with a body has no declared name (held_async.go):
	// its declaration's name is NoStr — a function value written inline that no binding, key or export names — yes or
	// no as the yesNo vocabulary numbers them, 0 for any other node
	anonymous []uint8
	// constOf are, per package constant's key, the keys of the types it is a member of (N2, held_n2.go)
	constOf map[string][]string
	// repoPkgs are the import paths of the repository's units, library-held units not among them (held_n2.go
	// fieldOutside)
	repoPkgs map[string]bool
	// aggs are the units' aggregate portions (nil: absent), callableAt a repository callable's node by (unit,
	// unit-wide index), labels a call op's catalogue labels (N3, held_n3.go)
	aggs       []*model.AggregatePortion
	aggWhy     map[uint32]model.Reason // an absent aggregate portion's stored reason, by unit
	callableAt map[[2]uint32]uint32
	labels     map[uint32][]model.LabelKind
	// labelsUndecided are, per call value, the labels a text label rule leaves not decided at the call (an
	// EffectLabelOpen row: the operand naming its event is no literal there)
	labelsUndecided map[uint32][]model.LabelKind
	// access are a call op's directions of its directional labels (AcrossFacts.Access rows, held_access.go);
	// whether its callable's part stores those rows at all is fnInfo.accessStored
	access map[uint32][]labelAccess
	// externalOf is, for the Extract of a result slot a library row states as read from outside the program
	// (PassExternal), the value of its call (held_n3.go sourceLabels)
	externalOf map[uint32]uint32
	// inputOf are the input sources a value holds (held_input.go inputSources)
	inputOf map[uint32][]model.InputSource
	// boundKeys are the names under which parameters are bound to parts of a request, where the program states them (held_input.go)
	boundKeys map[uint32]string
	// writtenOf are the sources of what a library call writes from outside the program (held_input.go
	// writtenSources)
	writtenOf map[uint32][]model.InputSource
	// classOf is a repository callable's file class, keyReads a configuration read's literal keys, tagKeys a
	// field declaration's catalogue tag keys (N5, held_n5.go)
	classOf  map[uint32]model.CodeClass
	keyReads map[uint32][]string
	tagKeys  map[uint32][]string
	// tagDefaults are a configuration field's default values (TagKeys.Default); tagDefaultsOpen the fields of a
	// generation that did not record them
	tagDefaults     map[uint32][]string
	tagDefaultsOpen map[uint32]bool
	tagPrefixes     map[uint32][]string
	tagRolesOpen    bool                // a unit's tag-key rows do not record their roles: prefixes are not known (endmembers.go)
	envIdx          envIndex            // the data files' environment entries, read on the first question naming one
	entryRows       readOnce[entryRows] // the manifest's entry rows as the reader shows them, read on the first question asking them
	// subtypes is a contract's or class's subtype-set completeness value (held_types.go): setClosed or the
	// open Reason; a declaration with no completeness row has none
	subtypes map[uint32]uint32
	// accessSets are a field's or package variable's writers and readers values (accessor_held.go), accessAbsent why
	// its unit's accessor sets are absent
	accessSets   map[uint32][2]uint32
	memberOf     []row // a field's declaration → its owner type's (member_of.go), appended to the load's rows
	accessAbsent map[uint32]model.Reason
	// candRecv is, per (dispatch node, repository candidate callable), the implementer type keys the stored
	// candidate rows name (DispatchCandidates.Recv, held_types.go): a narrowed call's types select its candidates by them
	candRecv map[[2]uint32][]model.KeyHash
	// candUntyped holds the (dispatch node, repository candidate callable) pairs stored with no implementer type key
	// (a class whose language states no type key: Python's): a narrowed call's types neither select nor exclude them
	candUntyped map[[2]uint32]bool
	// candNoBody is, per dispatch node, the implementer type keys of its repository candidates without a body (a
	// method promoted from an embedded interface field): no call-layer callable, held_types.go
	candNoBody map[uint32][]model.KeyHash
	// candFromElsewhere are the dispatch nodes with such a candidate whose method is promoted from another interface than the node's: it
	// runs what implements that one. Promoted from the node's own, it runs one of the node's other candidates.
	candFromElsewhere map[uint32]bool
	// candAbsent is, per dispatch node, its repository candidates in a unit whose link facts are absent (a unit that
	// failed alone): the call layer holds no callable for them, held_types.go
	candAbsent map[uint32][]absentCand
	Fwd        Adj
	Rev        Adj
	// Stats are the load's measurements.
	Stats Stats
	repo  map[unitKey]uint32
	// unresolvedList are the names the bodies give to what did not resolve (unresolvedNames), read once
	unresolvedOnce sync.Once
	unresolvedList []string
	// fallbacks are the fallback nodes' bases and completeness, valueSets the value sets they read (fallback.go)
	fallbacks map[uint32]fallbackInfo
	valueSets map[uint32]valueSetInfo
	// reach is the generation's reach run (ReachRecord); nil when the generation has none
	reach *model.ReachRecord
	// reachAbsent is why the generation's reach run failed at publication (reachDetail: what failed);
	// ReasonInvalid when it did not. When it did, an answer reading what the record builds is incomplete (runBreaks,
	// reachFailed, callerSetOpen)
	reachAbsent model.Reason
	reachDetail string
	// wiring is the generation's held wiring run (wiring_held.go); its zero value when the generation has none
	wiring wiringHeld
	// network is the held network run (network_held.go)
	network networkHeld
	payload payloadHeld // the payload hops' rows by receiving function (payload_held.go)
	closer  closerHeld
	join    *reachJoin // what a publication load keeps for JoinReach (reachjoin.go); nil on any other load, or joined
	roles   fileRolesMemo
	callers callerSitesMemo // each callable's caller sites (callerSites)
	kept    keptLanes       // the lanes questions keep for later ones (kept.go)
	// placeTexts are the places of the nodes breaks were counted at, by the node (placeText)
	placeTexts sync.Map
	// unparsedNaming are the unparsed places by what decides which can name a node (unparsedOf)
	unparsedNaming sync.Map
	// shown are the nodes that answers showed last (placed_nodes.go)
	shown  placedNodes
	made   keptMade   // what readers made once of the whole graph (reader.Kept)
	keyIdx keyIndexes // the key indexes of keyed starts (start_keys.go)
	// sim is the generation's held similarity layer (similarity.go); its zero value when the generation has none
	sim simHeld
	// ext are the call layer's external nodes by their kind and key: the call layer keeps one node per external
	// declaration, dispatch node and fallback node, and a key alone may name two of them
	ext      map[extKey]uint32
	declBase uint32
	// fileBase, unitBase and moduleBase are the first KindFile, KindUnit and KindModule node (structure.go): node
	// fileBase+i is the manifest's file row i, unitBase+u build unit u, moduleBase+m module row m; genNode is the
	// KindGeneration node
	fileBase, unitBase, moduleBase, genNode uint32
	// persist is the generation's held persisted-data run (persist_held.go)
	persist persistHeld
	// absentUnits are the generation's absent nodes: units with an absent portion or a failure, files a failure names,
	// then the generation's node for failures that name neither (structure.go)
	absentUnits []unitAbsence
	// hiddenUnits are the units holding a file whose declarations are not all known (model.HierarchyHidden)
	hiddenUnits []uint32
	ownIfaces   ownInterfaces
	back        calledBack  // what code outside could run on what it is handed (called_back.go)
	ownTypes    ownDeclared // the types of its own in languages where they are named as bases (own_declared.go)
	// closedHere are the dispatch nodes that holdOwnInterfaces closed, which link counts as open
	closedHere map[uint32]bool
	// behindLibrary is, per method of a library interface behind which a type of the program with that method may stand, what the gap of its
	// calls says (behind_library.go)
	behindLibrary map[uint32]string
	// behind is, per method of a library's interface, what of the program may run in its place (noteBehind); the others are what it is made from,
	// until openRuledInterfaces is done
	behind      map[uint32]*behindMethod
	turns       *turns
	turnMethods map[string]uint32
	turnsAsked  map[string]map[string]bool
	// printed is, per call that prints or encodes what it is given, which methods of the program that runs, and of what it is not known (printed.go)
	printed map[uint32]*printed
	// calledByLibrary is, per method that a library may call on a value it is handed, what the gap of its callers says (handed.go)
	calledByLibrary map[uint32]string
	printsUnstated  map[uint32]bool // by file row: it does not say what its calls print (model.UnitPrintsStated)
	// gapFns are the callables whose body holds a place the parser did not understand, and hiddenCode every file with a place
	// that may hide code, outside the bodies and in them (unparsedParts, unparsedBodies)
	gapFns     []uint32
	hiddenCode []unitAbsence
	// unparsed: a file of absentUnits is there for places the parser did not understand (unparsedParts)
	unparsed bool
	// callableReach are the callables not all code can name (nameReach), held where a unit has a file with hidden declarations
	// (hiddenUnits)
	callableReach map[uint32]nameReach
	// linkAbsent are the units whose link facts are absent (an unresolved library unit, a repository unit whose link
	// failed), as their rows of absentUnits, by unit row and by import path: a hop into one of their declarations
	// reaches facts no stored row holds (absentInto)
	linkAbsent     map[uint32]int
	linkAbsentPath map[string]int
	unitPaths      []string // per build unit its import path
	// scope is the scope the generation's run read the checkout under, and unread its trees that were not read: per
	// scope entry naming third-party code, build output or what is not code, the file rows it decided (scope.go)
	scope  store.Scope
	unread []unreadTree
	// oc marks the memory nodes of an other-code partition (the nodes a carried read stays on).
	oc []bool
	// unbound are the callables a call binds no entry row for although it calls them (valueCalledUnbound), made once
	// per load
	unbound map[uint32]bool
	// yieldCalls are the yield calls of the iterators only ranges call (yieldCallMarks), made at load and again by
	// JoinReach
	yieldCalls map[uint32]bool
	// below is the generation's held below run (below_held.go): the query-time call decisions read it
	below belowHeld
	// runs is the below run's run summary joined at each call (runs_held.go): the function values a call hands to
	// repository functions that run them after they return
	runs runsHeld
	// syncAt are the call values a catalogue label names as synchronising (syncLabels, held_n3.go)
	syncAt map[uint32]bool
	// loopRun are the callables a library call queues on its event loop (a LibQueued row run after the call returns:
	// callbackRows): when one returns, the loop runs on, code no stored row names
	loopRun map[uint32]bool
	// files: (unit, file ordinal) → path, rowPaths: per manifest file row its path, and pathRows: per path its rows
	// in row order, made once on first use (filesOnce); questions asked concurrently share them. A name predicate on
	// a path reads one per node it tests.
	files     map[[2]uint32]string
	rowPaths  []string
	pathRows  map[string][]uint32
	filesOnce sync.Once
	// compiledBy are the builds of each file row, read once on first use (compiledOnce; call_form.go)
	compiledOnce sync.Once
	compiledBy   map[uint32][]compiledRow
	// fileCallables are per file node the repository callables with a body declared in it, in node order, made at
	// load (structureColumns): a file's callables are read from its own entries (fileSpans)
	fileCallables map[uint32][]uint32
	// netHeld are the origins answers the network run's phases share while held (HoldNetworkOrigins); nil: none
	netHeld *netOrigins
	// entryRoles: the runner roles the entry table's registrations give callables, by key, made once (rolesOnce)
	entryRoles    map[model.KeyHash][]model.CallableRole
	functionsKept map[model.KeyHash][]uint32 // a module global → the function its only write keeps there (functionKept), read once
	functionsOnce sync.Once
	// testRoles: per (unit, callable row) the roles of its aggregate TestShapes rows (RoleNone left out), in row
	// order, made once with entryRoles (rolesOnce)
	testRoles map[[2]uint32][]model.CallableRole
	rolesOnce sync.Once
	// rowWork, when set, is told the stored rows a held attribute's read or index build touches (the growth test
	// TestHeldAttrs_costLinearInTableRows); nil otherwise
	rowWork func(n int)
	// unitIdent are the published units by identity, for the aggregate's unit edge rows (unitByIdentity), built on
	// first use (unitIdentOnce)
	unitIdent     map[unitIdentity]uint32
	unitIdentOnce sync.Once
	// entries is the set SetEntries made (nil: the call layer's entry flags). SetEntries publishes a new map and never
	// changes a published one, so a question running while it is called reads one whole set.
	entries atomic.Pointer[map[uint32]bool]
	// routeHandlers are the repository callables an HTTP route item's stored handler row names (routeHandlerMarks):
	// the router, library code, calls them with the request, so each is an entry of the program (OwnerEntry) and
	// its parameters are the request's input. Set once at load, read only after.
	routeHandlers map[uint32]bool
	// registeredFns are the repository callables a registration row names (registrationRows): entries of kind
	// Registered unless a route serves them. Set once at load, read only after.
	registeredFns map[uint32]bool
	byKey         map[model.KeyHash][]uint32 // repository callables by declaration key (in any unit)
	slice         sliceFacts                 // the library summaries by call site, read on first use (library_slice.go)
	advisories    advisoryHeld               // the advisories on library code by node (advisories.go), read at load
	// genShown is the generation node as a Section places it, made once (section.go, place): every answer with an
	// absence at the generation places it, and it carries every advisory without a place (2,848 on a large project)
	genShown genShownOnce
	spilled  *spillFile // set when the arrays live in a mapped scratch file (spill.go)
	obs      *observer  // the event sink of a held graph's queries (observe.go); nil when not held
}

type unitKey struct {
	unit uint32
	key  model.KeyHash
}

// Stats are a load's counts.
type Stats struct {
	Nodes      [kindCount]int
	Edges      [famCount]int
	Callables  int
	Absent     int
	LinkTables int
	// AggregatesAbsent counts the units whose aggregate portion is absent (a stored reason): their labels and
	// aggregate rows are not held
	AggregatesAbsent int
	// BodyWalks counts, per family, the walks over one callable's body the load makes to compute a fact its rows
	// need that derive does not store (spec 8 §10): each is per-body work done at every load instead of once at
	// derive. A family whose rows only re-shape stored rows counts none.
	BodyWalks [famCount]atomic.Int64
	// LookupSteps counts the entries the positional lookups examined: the nodes Inside reads, and the file rows and
	// callables a file's callables (fileSpans: at(file:line), a file's callables, enclosing) read. Each is the
	// callable's or the file's own size, never the generation's.
	LookupSteps atomic.Int64
	// WrapWork counts the steps of computing routes' middleware chains (FamWrappedBy): each router level of a route's
	// lineage and each pair of items whose registration order is compared. The wiring run computes them once at
	// publication and stores them in the wiring record, so a load that reads the record counts none.
	WrapWork atomic.Int64
	// FullPathWork counts the steps of computing wiring items' full paths (wiring_fullpath.go): each item path joined
	// under its router's prefixes and each maker's prefixes computed. The wiring run computes them once at publication
	// and stores them in the wiring record, so a load that reads the record counts none.
	FullPathWork atomic.Int64
}

// row is one edge before the CSR is built; from/to with pendingBit name a unit's pending declaration ends.
type row struct {
	from, to  uint32
	slot, aux uint32
	fam       graphaccess.Family
	kind      model.EdgeKind
	compl     model.Completeness
	reason    model.Reason
	flag      uint8
}

const pendingBit = uint32(1) << 31
