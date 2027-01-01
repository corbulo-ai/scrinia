package memgraph

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The schema of the held graph: which node kinds each family connects, the domain of each
// edge column, the attributes each node kind carries and the kinds each flag is set on. The model gives the enums
// and edge kinds; the declarations here are proven on every e2e fixture generation (CheckSchema, run by every
// e2e load), and every written query is checked against them (QuerySet.Check).

// kindSet is a set of node kinds, one bit per Kind.
type kindSet uint32

func kinds(ks ...Kind) kindSet {
	var s kindSet
	for _, k := range ks {
		s |= 1 << k
	}
	return s
}

const allKinds = kindSet(1<<kindCount-1) &^ 1

func (s kindSet) String() string {
	var out []string
	for k := KindInvalid + 1; k < kindCount; k++ {
		if s&(1<<k) != 0 {
			out = append(out, k.String())
		}
	}
	if len(out) == 0 {
		return "no kind"
	}
	return strings.Join(out, ", ")
}

// pair is a family's (from kind, to kind) in the stored direction.
type pair [2]Kind

// famDecl is one held family's declaration.
type famDecl struct {
	Pairs []pair
	// EdgeFamilies are the model edge families the Kind column holds (none: the column is not filled).
	EdgeFamilies []model.EdgeFamily
	// Kinds, when set, are exactly the edge kinds the Kind column holds, in place of EdgeFamilies. Implicit kinds may
	// be among them: a load join that re-shapes the column storing them (Succs.Kind) into edges of the family.
	Kinds []model.EdgeKind
	// AuxValues are the names of the values Aux holds as a value (aux), AuxBits the bits it carries (auxAll,
	// auxNone); AuxData, when set, says what Aux holds that has no names (a block, a reason, a hop index…).
	AuxValues, AuxBits map[string]uint32
	AuxData            string
	// AuxEnd: Aux's top byte is a model.LibraryEnd (the library family).
	AuxEnd bool
	// Slot, Flag, Compl: the column is filled (SlotMeans says what Slot is).
	Slot, Flag, Compl bool
	SlotMeans         string
	// What an answer's edge of the family carries: SlotInAnswer, Slot as an operand's position (query.Edge Slot);
	// PartInAnswer, Aux as a place in a text (auxPlaced, auxTemplate: Part); AuxInAnswer, when set, Aux's name (Form) on
	// a row of its kind.
	SlotInAnswer, PartInAnswer bool
	AuxInAnswer                func(kind model.EdgeKind, aux uint32) string
	// Binds: the family binds a call (push/pop and narrowing apply to it).
	Binds bool
	// NoFollow: no follow rule may step the family (no trajectory enters a fallback node from a call):
	// only a break's candidates and a predicate's has name it.
	NoFollow bool
	// Fanout: how many edges of the family one node may have in the stored direction, and what bounds it (a held
	// family with no class is a schema error).
	Fanout Fanout
	// UnitLocal: both ends of every edge of the family lie in one callable's body (its ops and blocks, the memory
	// nodes, sets, objects, result slots, passed and wiring nodes of its own tables, the callable itself and its
	// file: the rows localRows makes of one callable's tables), so only that callable's unit can hold an edge of it
	// at a node: a hop over it is incomplete for its starts' units' absence, never for another unit's, and a follow
	// stepping only such families crosses no unit (crossesUnits). CheckSchema proves it on every held graph.
	UnitLocal bool
}

// Fanout is a family's fan-out class: how many edges one node of it may have in the stored direction, and what bounds
// that number. No class is a set that grows with the program at a node that does not (unknowns expanded
// into edges: writer × reader, site × candidate), except ProgramWide, the stated debt of a family that does so today.
type Fanout struct {
	class fanClass
	k     int // Bounded's bound
}

type fanClass uint8

const (
	fanPerNode fanClass = iota + 1
	fanPerSite
	fanHubOnce
	fanBounded
	fanProgramWide
)

var (
	// PerNode is one edge per row the from-node's own unit states (an operand's uses, a block's successors).
	PerNode = Fanout{class: fanPerNode}
	// PerSite is a set bounded by what the code states at the from-node's site: its operands, its own closed callee
	// set, its collection's declared fields, its function's variables.
	PerSite = Fanout{class: fanPerSite}
	// HubOnce is edges only into or out of a shared node (an origin set, a class, a field declaration, an interface):
	// each writer and reader is linked to it once (W + R edges), never the W × R pairs a trajectory through it may
	// enumerate.
	HubOnce = Fanout{class: fanHubOnce}
	// ProgramWide is a set that grows with the program at a node that does not (site × a pool the program grows). No
	// family is meant to keep it: it is the declared debt of a family that stores it today (programWideDebt in
	// schema_fanout_test.go lists them; each fix declares its family's class and removes it there).
	ProgramWide = Fanout{class: fanProgramWide}
)

// Bounded is at most k edges out of every node (CheckSchema fails on a node over k).
func Bounded(k int) Fanout { return Fanout{class: fanBounded, k: k} }

// Declared reports whether the class is set.
func (f Fanout) Declared() bool { return f.class != 0 }

// Bound is Bounded's k, and whether the class is Bounded.
func (f Fanout) Bound() (int, bool) { return f.k, f.class == fanBounded }

func (f Fanout) String() string {
	switch f.class {
	case fanPerNode:
		return "PerNode"
	case fanPerSite:
		return "PerSite"
	case fanHubOnce:
		return "HubOnce"
	case fanBounded:
		return fmt.Sprintf("Bounded(%d)", f.k)
	case fanProgramWide:
		return "ProgramWide"
	}
	return "undeclared"
}

// FamilyFanout is family f's declared fan-out class.
func FamilyFanout(f graphaccess.Family) Fanout { return familyDecls[f].Fanout }

func (d famDecl) auxValue(n string) (uint32, bool) {
	v, ok := d.AuxValues[n]
	return v, ok
}

func (d famDecl) from() kindSet {
	var s kindSet
	for _, p := range d.Pairs {
		s |= kinds(p[0])
	}
	return s
}

func (d famDecl) to() kindSet {
	var s kindSet
	for _, p := range d.Pairs {
		s |= kinds(p[1])
	}
	return s
}

// leaving and reached are the kinds of the node an edge read in direction adj leaves and reaches.
func (d famDecl) leaving(adj Adjacency) kindSet {
	if adj == Out {
		return d.from()
	}
	return d.to()
}

func (d famDecl) reached(adj Adjacency) kindSet {
	if adj == Out {
		return d.to()
	}
	return d.from()
}

func roleNames() map[string]uint32 {
	m := map[string]uint32{}
	for n, r := range operandRoleVocab() {
		m[n] = uint32(r)
	}
	return m
}

// invokeValues are FamInvoke's Aux values: 0 on an argument row, the row's Pass on a delivery a library row states
// with no source operand (spec 8 §4.1), Unstated where the rule states nothing it passes, Accumulated on the row from
// the invoked callable's own result slot (a fold's accumulator), Computed on an argument row whose parameter is not the
// operand itself.
func invokeValues() map[string]uint32 {
	m := map[string]uint32{"Argument": 0, "Unstated": AuxUnstated, "Accumulated": AuxAccumulated, "Computed": AuxComputed}
	for n, p := range passVocab() {
		m[n] = uint32(p)
	}
	return m
}

var (
	argBits  = map[string]uint32{"ArgRestElement": AuxArgRestElement, "ArgSpreadElement": AuxArgSpreadElement, "OpenRow": AuxOpenRow, "Unbound": AuxUnbound}
	callBits = map[string]uint32{"Defer": model.AuxDefer, "Spawn": model.AuxSpawn, "Alternative": model.AuxAlternative,
		"Creation": model.AuxCreation, "Address": model.AuxAddress, "Contained": model.AuxContained,
		"ThroughPointer": model.AuxThroughPointer, "Bound": model.AuxBound, "Iterate": model.AuxIterate, "Yield": model.AuxYield,
		"Part": model.AuxPart, "PartCall": model.AuxPartCall, "VersionAssumed": model.AuxVersionAssumed, "Implicit": model.AuxImplicit, "EveryMember": model.AuxEveryMember,
		"Narrowed": model.AuxNarrowed, "OwnLibrary": model.AuxOwnLibrary}
	linkFamilies = []model.EdgeFamily{model.FamilyValue, model.FamilyCall, model.FamilyType, model.FamilyWiring, model.FamilyContain}
	valueCall    = []model.EdgeFamily{model.FamilyValue, model.FamilyCall}
)

// familyDecls declares every held family. The pairs are the ones the e2e fixture generations hold (CheckSchema
// proves no edge falls outside them); parent is loaded by no pass today and has no pairs.
var familyDecls = map[graphaccess.Family]famDecl{
	// FamOperand's Flag: 1 on the row of its user's last operand position (the edge predicate slotIsLast)
	graphaccess.FamOperand: {Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindBlock}}, AuxValues: roleNames(), Slot: true, Flag: true,
		SlotMeans: "the operand position", SlotInAnswer: true, AuxInAnswer: func(_ model.EdgeKind, aux uint32) string {
			return model.OperandRole(aux).String()
		}, UnitLocal: true},
	graphaccess.FamDefUse: {Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}}, AuxData: "the row's Reason", Compl: true, UnitLocal: true},
	graphaccess.FamMerge:  {Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}}, AuxData: "the input's block", Slot: true, SlotMeans: "the input position", UnitLocal: true},
	graphaccess.FamLink: {Fanout: PerNode, Pairs: []pair{{KindDecl, KindDecl}, {KindDecl, KindValue}, {KindElems, KindValue}, {KindSlot, KindValue},
		{KindValue, KindCallable}, {KindValue, KindDecl}, {KindValue, KindElems}, {KindValue, KindValue}},
		EdgeFamilies: linkFamilies, AuxBits: callBits, AuxData: "a call row's bits, or an argument row's index with its flags", Compl: true},
	graphaccess.FamCall: {Fanout: PerSite, Pairs: []pair{{KindCallable, KindCallable}}, EdgeFamilies: []model.EdgeFamily{model.FamilyCall}, AuxBits: callBits,
		Slot: true, SlotMeans: "the call site", Compl: true, Flag: true}, // Flag: a dispatch candidate row's model.CandidateReach
	graphaccess.FamOrigins: {Fanout: PerNode, Pairs: []pair{{KindValue, KindSet}}, Slot: true, SlotMeans: "the operand position", SlotInAnswer: true, UnitLocal: true},
	graphaccess.FamMembers: {Fanout: HubOnce, Pairs: []pair{{KindSet, KindObject}}, UnitLocal: true},
	graphaccess.FamHops: {Fanout: PerNode, Pairs: []pair{{KindValue, KindMemory}},
		AuxData: "the row's Given", Flag: true, UnitLocal: true},
	graphaccess.FamPrev:        {Fanout: Bounded(1), Pairs: []pair{{KindMemory, KindMemory}}, Flag: true, UnitLocal: true},
	graphaccess.FamMemMerge:    {Fanout: PerNode, Pairs: []pair{{KindMemory, KindMemory}}, AuxData: "the input's block", Slot: true, SlotMeans: "the input position", UnitLocal: true},
	graphaccess.FamCallEffects: {Fanout: PerSite, Pairs: []pair{{KindValue, KindMemory}}, UnitLocal: true},
	graphaccess.FamExits:       {Fanout: PerSite, Pairs: []pair{{KindBlock, KindMemory}}, UnitLocal: true},
	graphaccess.FamLibrary: {Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindLibPassed}}, AuxEnd: true, AuxData: "the row's To in the low 22 bits", Slot: true,
		AuxBits: map[string]uint32{"Part": AuxLibPart, "Element": AuxLibElement}, SlotMeans: "the operand slot", SlotInAnswer: true, Compl: true, UnitLocal: true},
	// a wiring item or a join of the registration order → what precedes it; a join's row names its input position
	graphaccess.FamWiring: {Fanout: PerNode, Pairs: []pair{{KindWiring, KindWiring}, {KindWiring, KindWiringMerge}, {KindWiringMerge, KindWiring},
		{KindWiringMerge, KindWiringMerge}}, Slot: true, SlotMeans: "a join's input position (0 for an item's row)", UnitLocal: true},
	graphaccess.FamControl: {Fanout: PerNode, Pairs: []pair{{KindBlock, KindBlock}, {KindBlock, KindValue}, {KindBlock, KindCallable}, {KindCallable, KindValue}},
		Kinds: controlKinds, AuxValues: sideNames(), AuxData: controlAux, Slot: true, SlotMeans: controlSlot, Compl: true,
		SlotInAnswer: true, AuxInAnswer: controlForm},
	graphaccess.FamLayout: {Fanout: PerNode, Pairs: []pair{{KindType, KindType}}},
	graphaccess.FamNarrow: {Fanout: PerSite, Pairs: []pair{{KindValue, KindType}}},
	FamMemDef:             {Fanout: PerNode, Pairs: []pair{{KindValue, KindMemory}}, Slot: true, SlotMeans: "the defined variable", UnitLocal: true},
	FamReturn: {Fanout: PerNode, Pairs: []pair{{KindValue, KindSlot}}, AuxData: "the return block", Slot: true, SlotMeans: "the result position",
		Flag: true, UnitLocal: true},
	FamCapture:    {Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}}, Slot: true, SlotMeans: "the capture position"},
	FamMade:       {Fanout: Bounded(1), Pairs: []pair{{KindValue, KindObject}}, UnitLocal: true},
	FamLocalDef:   {Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}}, UnitLocal: true},
	FamLocalEntry: {Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}}, UnitLocal: true},
	FamRet: {Fanout: PerSite, Pairs: []pair{{KindSlot, KindValue}}, EdgeFamilies: valueCall, AuxBits: map[string]uint32{"OpenRow": AuxOpenRow}, Slot: true,
		SlotMeans: "the call site", Compl: true, Binds: true, Flag: true}, // Flag: a dispatch candidate's model.CandidateReach
	FamArg: {Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}}, EdgeFamilies: valueCall, AuxBits: argBits, Slot: true, SlotMeans: "the call site",
		Compl: true, Binds: true, Flag: true}, // Flag: a dispatch candidate's model.CandidateReach
	FamLibFlow: {Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindMemory}}, Slot: true, SlotMeans: "the result slot", SlotInAnswer: true, Compl: true, PartInAnswer: true,
		AuxBits: map[string]uint32{"Placed": auxPlaced, "Template": auxTemplate, "MemberOpen": auxMemberOpen}, AuxData: "the source's place in the text the call composes"},
	FamMemValue:     {Fanout: PerNode, Pairs: []pair{{KindValue, KindMemory}, {KindLibPassed, KindMemory}}, EdgeFamilies: []model.EdgeFamily{model.FamilyValue}},
	FamPackValue:    {Fanout: PerNode, Pairs: []pair{{KindValue, KindMemory}}, EdgeFamilies: []model.EdgeFamily{model.FamilyValue}},
	FamElemsCopy:    {Fanout: PerNode, Pairs: []pair{{KindMemory, KindMemory}}, EdgeFamilies: []model.EdgeFamily{model.FamilyValue}},
	FamInBlock:      {Fanout: Bounded(1), Pairs: []pair{{KindValue, KindBlock}}, Slot: true, SlotMeans: "the op's position in its block", SlotInAnswer: true, UnitLocal: true},
	FamGuardOf:      {Fanout: PerNode, Pairs: []pair{{KindBlock, KindBlock}}, Kinds: sideKinds, AuxData: "the successor taken (its position)", UnitLocal: true},
	FamNearestGuard: {Fanout: Bounded(1), Pairs: []pair{{KindBlock, KindBlock}}, Kinds: sideKinds, AuxData: "the successor taken (its position)", UnitLocal: true},
	FamExitGuard:    {Fanout: PerNode, Pairs: []pair{{KindCallable, KindBlock}, {KindValue, KindBlock}}, Kinds: sideKinds, AuxData: "the successor taken (its position)"},
	FamGuardSubject: {Fanout: PerNode, Pairs: []pair{{KindBlock, KindValue}}, AuxBits: map[string]uint32{"IterTest": guardIterTest}, UnitLocal: true},
	FamLibLoad: {Fanout: PerNode, Pairs: []pair{{KindMemory, KindValue}, {KindMemory, KindLibPassed}, {KindLibPassed, KindValue}},
		Slot: true, SlotMeans: "the call", Compl: true},
	FamElemsWrite: {Fanout: PerNode, Pairs: []pair{{KindMemory, KindElems}, {KindValue, KindElems}}, EdgeFamilies: []model.EdgeFamily{model.FamilyValue}, Compl: true},
	FamRecover: {Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}, {KindBlock, KindValue}, {KindCallable, KindValue}}, Compl: true,
		AuxBits: map[string]uint32{"OpenRow": AuxOpenRow}},
	FamYield: {Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}}, Slot: true, SlotMeans: "the yield argument's position (0 the key, 1 the element)",
		Compl: true},
	FamHandler: {Fanout: PerNode, Pairs: []pair{{KindWiring, KindCallable}}, AuxValues: func() map[string]uint32 {
		m := map[string]uint32{}
		for n, k := range wiringVocab() {
			m[n] = uint32(k)
		}
		return m
	}()},
	FamRouterOperand:  {Fanout: PerNode, Pairs: []pair{{KindWiring, KindValue}}, Slot: true, SlotMeans: "the operand slot", SlotInAnswer: true},
	FamMakes:          {Fanout: PerNode, Pairs: []pair{{KindWiring, KindValue}}},
	FamHandlerOperand: {Fanout: PerNode, Pairs: []pair{{KindWiring, KindValue}, {KindWiring, KindDecl}}, Slot: true, SlotMeans: "the operand slot (0: a module's global)", SlotInAnswer: true},
	FamOrderEntry:     {Fanout: PerNode, Pairs: []pair{{KindWiring, KindWiring}}},
	FamCellBind:       {Fanout: PerSite, Pairs: []pair{{KindMemory, KindDecl}}, Slot: true, SlotMeans: "the call site", Compl: true, Binds: true},
	FamLibCell: {Fanout: PerNode, Pairs: []pair{{KindMemory, KindValue}, {KindMemory, KindLibPassed}}, Slot: true, SlotMeans: "the library call", Compl: true,
		AuxBits: map[string]uint32{"External": AuxLibExternal}},
	FamInvokeResult: {Fanout: PerSite, Pairs: []pair{{KindSlot, KindMemory}, {KindSlot, KindValue}}, EdgeFamilies: []model.EdgeFamily{model.FamilyValue}, Slot: true,
		SlotMeans: "the call site", Compl: true, Binds: true},
	FamInvoke: {Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}, {KindLibPassed, KindValue}, {KindSlot, KindValue}}, EdgeFamilies: []model.EdgeFamily{model.FamilyValue},
		AuxValues: invokeValues(), AuxBits: map[string]uint32{"ArgRestElement": AuxArgRestElement,
			"ArgSpreadElement": AuxArgSpreadElement}, Slot: true, SlotMeans: "the call site",
		Compl: true, Binds: true},
	FamDeclRead:      {Fanout: HubOnce, Pairs: []pair{{KindDecl, KindValue}, {KindElems, KindValue}}, EdgeFamilies: []model.EdgeFamily{model.FamilyValue}, Compl: true},
	FamFallbackOf:    {Fanout: Bounded(1), Pairs: []pair{{KindValue, KindFallback}}, EdgeFamilies: []model.EdgeFamily{model.FamilyCall}, AuxBits: callBits, Compl: true, NoFollow: true},
	FamFallbackReads: {Fanout: PerNode, Pairs: []pair{{KindFallback, KindValueSet}}},
	FamSetValue:      {Fanout: HubOnce, Pairs: []pair{{KindValueSet, KindCallable}}},
	FamDom:           {Fanout: Bounded(1), Pairs: []pair{{KindBlock, KindBlock}}, UnitLocal: true},
	FamPostDom:       {Fanout: Bounded(1), Pairs: []pair{{KindBlock, KindBlock}}, UnitLocal: true},
	FamLoop:          {Fanout: PerSite, Pairs: []pair{{KindBlock, KindBlock}}, UnitLocal: true},
	FamImplements:    {Fanout: HubOnce, Pairs: []pair{{KindDecl, KindDecl}}, Flag: true},
	FamClassMethod:   {Fanout: PerNode, Pairs: []pair{{KindDecl, KindDecl}}, Flag: true},
	FamEffectOperand: {Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindLibPassed}}, AuxValues: effectRoleValues(), Slot: true,
		SlotMeans: "the operand slot (1 the receiver, 3+i argument i, a packed element by PackedSlot)", SlotInAnswer: true,
		AuxInAnswer: func(_ model.EdgeKind, aux uint32) string { return model.EffectRole(aux).String() }},
	FamOwns:       {Fanout: PerNode, Pairs: []pair{{KindCallable, KindValue}, {KindCallable, KindBlock}}, UnitLocal: true},
	FamInFile:     {Fanout: Bounded(1), Pairs: []pair{{KindCallable, KindFile}}, UnitLocal: true},
	FamInUnit:     {Fanout: Bounded(1), Pairs: []pair{{KindFile, KindUnit}}},
	FamRequires:   {Fanout: PerNode, Pairs: []pair{{KindModule, KindModule}}, Compl: true},
	FamEntryInput: {Fanout: PerNode, Pairs: []pair{{KindValue, KindMemory}}, AuxBits: map[string]uint32{"EntryNoCaller": AuxEntryNoCaller}, Slot: true, SlotMeans: "the parameter's value", Compl: true, Binds: true},
}

// familyDecl is f's declaration; a family with none declares nothing (no pairs: no query may step it).
func familyDecl(f graphaccess.Family) famDecl { return familyDecls[f] }

// Node attributes: the predicate fields each kind carries (holdsNode returns false for a field on any other kind;
// CheckSchema proves it on every fixture node).
var (
	valueK    = kinds(KindValue)
	memoryK   = kinds(KindMemory)
	ownerK    = kinds(KindCallable, KindValue, KindBlock, KindMemory, KindObject, KindSet, KindWiring, KindWiringMerge, KindSlot, KindLibPassed, KindClass, KindPred)
	attrKinds = map[string]kindSet{
		"ops": valueK, "notOps": valueK, "sources": valueK, "origin": valueK, "origins": valueK, "merge": valueK,
		"iterSources": valueK, "yieldCall": valueK,
		"mem": memoryK, "parts": memoryK, "private": memoryK, "carried": memoryK, "defOps": memoryK, "defNone": memoryK, "defHasNot": memoryK, "defHas": memoryK,
		"exits": kinds(KindBlock), "repo": kinds(KindCallable),
		"wiringEntry": kinds(KindWiring), "wiringEntries": kinds(KindWiring), "wiringKinds": kinds(KindWiring),
		"ownerEntry": ownerK, "ownerOpen": ownerK, "ownerLoop": ownerK,
	}
)

// flagTable names every flag and the kinds it is set on (TestFlagTable holds it to flags.go's bits; CheckSchema
// proves the kinds on every fixture node).
var flagTable = []struct {
	Name  string
	Flag  Flag
	Kinds kindSet
}{
	{"ZeroIn", FlagZeroIn, valueK}, {"Gap", FlagGap, valueK}, {"LibMade", FlagLibMade, kinds(KindValue, KindLibPassed)}, {"Absent", FlagAbsent, valueK},
	{"CellRead", FlagCellRead, valueK}, {"EntryRead", FlagEntryRead, valueK}, {"OpenDispatch", FlagOpenDispatch, valueK},
	{"Global", FlagGlobal, kinds(KindDecl)}, {"Outside", FlagOutside, kinds(KindDecl, KindType, KindElems)},
	{"WritersOpen", FlagWritersOpen, kinds(KindDecl)}, {"PartCallBound", FlagPartCallBound, kinds(KindDecl)},
	{"LibConst", FlagLibConst, valueK}, {"Deferred", FlagDeferred, valueK}, {"ConfigKey", FlagConfigKey, valueK},
	{"ConfigDynamic", FlagConfigDynamic, valueK}, {"RecoverOpen", FlagRecoverOpen, kinds(KindBlock)},
	{"Indirect", FlagIndirect, valueK}, {"CalledIndirectly", FlagCalledIndirectly, kinds(KindValue, KindSlot, KindCallable)},
	{"ReadersClosed", FlagReadersClosed, kinds(KindDecl, KindElems)}, {"LibBelow", FlagLibBelow, kinds(KindValue, KindLibPassed)},
	{"LibWriteHeld", FlagLibWriteHeld, valueK}, {"HeldInPlace", FlagHeldInPlace, valueK},
	{"WritersClosed", FlagWritersClosed, kinds(KindDecl, KindElems)}, {"ImplicitCall", FlagImplicitCall, valueK},
	{"MapMiss", FlagMapMiss, valueK}, {"BodilessCandidate", FlagBodilessCandidate, valueK}, {"NoValue", FlagNoValue, valueK}, {"LibAbsent", FlagLibAbsent, valueK},
	{"DynamicName", FlagDynamicName, kinds(KindWiring)}, {"Constant", FlagConstant, kinds(KindDecl)}, {"ConstOutside", FlagConstOutside, kinds(KindDecl)},
	{"ReadOnly", FlagReadOnly, kinds(KindDecl)}, {"AwaitPromise", FlagAwaitPromise, valueK}, {"AwaitRead", FlagAwaitRead, valueK}, {"Thenable", FlagThenable, valueK},
	{"CallsBackOpen", FlagCallsBackOpen, valueK}, {"AbsentCandidate", FlagAbsentCandidate, valueK},
	{"InputOutside", FlagInputOutside, valueK}, {"InputUnrecorded", FlagInputUnrecorded, valueK}, {"GivenOutside", FlagGivenOutside, valueK},
}

func flagKinds(f Flag) kindSet {
	for _, x := range flagTable {
		if x.Flag == f {
			return x.Kinds
		}
	}
	return 0
}

func flagName(f Flag) string {
	for _, x := range flagTable {
		if x.Flag == f {
			return x.Name
		}
	}
	return fmt.Sprintf("flag %#x", uint32(f))
}

// endNames are the end names a query may state, with what each means (the Section and the interface serve them).
var endNames = map[string]string{
	"literal":         "a constant written in the program",
	"zero_value":      "the zero value of the type",
	"absent_argument": "an argument a library call's rule reads and the call does not pass (omitted, an empty variadic list)",
	"allocation":      "an object the program makes",
	"function":        "a function taken as a value",
	"entry_input":     "what an entry's caller outside the program passes",
	"library_result":  "a value a library call makes",
	"external_source": "a value a library call reads from outside the program; its source kind (file, network, " +
		"environment, clock, random, subprocess, store) is the end's source attribute",
	"global_outside": "a declaration outside the repository",
	"declaration":    "a field or package variable of the repository the value is read from (a question that stops there)",
	"configuration":  "a configuration value read by a constant key",
	"runtime_panic":  "a panic the runtime raises",
	"no_caller":      "a parameter no repository call binds",
	"address":        "the address of a repository field the program takes (a pointer into the object holding the field)",
	"unreached":      "a value of code no path from its function's entry reaches (after a call that never returns): it is never computed",
	"unbound_method": "a method's receiver at a call of the method read as a value with no receiver bound: " +
		"this is undefined there, no receiver value arrives",
	"called":        "the value is called",
	"condition":     "the value decides a branch",
	"panic":         "the value is a panic's value",
	"discarded":     "nothing reads the value",
	"tested":        "a condition tests the value",
	"returned":      "a return statement returns the value",
	"written":       "the value is written to a field, an element or a package variable",
	"invoked":       "a library call invokes the function value",
	"library_input": "a library call is given an object holding the value; the library's rule says nothing of the value",
	"route":         "an HTTP route item",
	"middleware":    "a middleware callable in front of a route",
	"target":        "a node a path question asks to reach: some path reaches it (the claim some-path)",
	"escape":        "a node where a path gets out without passing the question's barrier (the claim every-path)",
	"sink":          "a node an origins or reach question was asked to arrive at (query.Flow Sinks): the flow arrives at it",
	"block":         "a block of a function's control flow (the blocks a flow question answers)",
	"limited":       "a call that gives what it makes a limit on how long to wait (a context with a timeout)",
	"computed":      "what an operation computes (a sum, a product), where the question is of the value itself and not of what it is made from",
	"event":         "an operation acting on a synchronisation object (an object's events)",
}

// breakKinds are the fixed list: shape_unknown is made by similarity.go, alias_unknown by alias.go and
// no_such_argument by reader.go withShort.
var breakKinds = map[string]bool{"no_rule": true, "store_call_not_read": true, "open_dispatch": true, "not_modelled": true, "open_caller_set": true,
	"accessor_set": true, "absent": true, "cell": true, "state_at_call": true, "write_source": true, "dynamic_name": true,
	"no_stored_hop": true, "shape_unknown": true, AliasBreakKind: true, NoSuchArgumentBreak: true}

// predKinds are the kinds a node matching p can be: its kinds (or every kind) narrowed by the carriers of each set
// attribute field and of each flag in All. It reports each field that left no kind (S3).
func predKinds(p *NodePred) (ks kindSet, bad []string) {
	ks = allKinds
	if len(p.Kinds) > 0 {
		ks = kinds(p.Kinds...)
	}
	narrow := func(field string, set bool) {
		if c := fieldCarriers(field); set && ks&c == 0 {
			bad = append(bad, fmt.Sprintf("%s (carried by %s) on %s", field, c, ks))
		} else if set {
			ks &= c
		}
	}
	narrow("ops", len(p.Ops) > 0)
	narrow("notOps", len(p.NotOps) > 0)
	narrow("sources", len(p.Sources) > 0)
	narrow("origin", p.Origin != Any)
	narrow("origins", len(p.Origins) > 0)
	narrow("merge", p.Merge != Any)
	narrow("iterSources", len(p.IterSources) > 0)
	narrow("yieldCall", p.YieldCall != Any)
	narrow("mem", len(p.Mem) > 0)
	narrow("parts", len(p.Parts) > 0)
	narrow("private", p.Private != Any)
	narrow("carried", p.Carried != Any)
	narrow("defOps", len(p.DefOps) > 0)
	narrow("defNone", p.DefNone != 0)
	narrow("defHasNot", len(p.DefHasNot) > 0)
	narrow("defHas", len(p.DefHas) > 0)
	narrow("exits", len(p.Exits) > 0)
	narrow("repo", p.Repo != Any)
	narrow("wiringEntry", p.WiringEntry != Any)
	narrow("wiringEntries", len(p.WiringEntries) > 0)
	narrow("wiringKinds", len(p.WiringKinds) > 0)
	narrow("ownerEntry", p.OwnerEntry != Any)
	narrow("ownerOpen", p.OwnerOpen != Any)
	narrow("ownerLoop", p.OwnerLoop != Any)
	ks, bad = namesKinds(p, ks, bad)
	if p.In != nil {
		ks, bad = inKinds(p.In, ks, bad)
	}
	for i := range p.Attrs {
		h := p.Attrs[i].Attr
		if ks&h.carriers() == 0 {
			bad = append(bad, fmt.Sprintf("%s (carried by %s) on %s", h.Name, h.carriers(), ks))
			continue
		}
		ks &= h.carriers()
	}
	if p.Not != nil {
		inner, ibad := predKinds(p.Not)
		for _, b := range ibad {
			bad = append(bad, "not: "+b)
		}
		switch {
		case len(p.Not.Kinds) > 0: // it holds on every kind it does not list too
		case ks&inner == 0:
			bad = append(bad, fmt.Sprintf("not (its fields carried by %s) on %s", inner, ks))
		default:
			ks &= inner
		}
	}
	for b := Flag(1); b < flagLimit; b <<= 1 {
		if p.All&b != 0 {
			c := flagKinds(b)
			if ks&c == 0 {
				bad = append(bad, fmt.Sprintf("all %s (set on %s) on %s", flagName(b), c, ks))
				continue
			}
			ks &= c
		}
	}
	for b := Flag(1); b < flagLimit; b <<= 1 {
		if p.None&b != 0 && ks&flagKinds(b) == 0 {
			bad = append(bad, fmt.Sprintf("none %s (set on %s) on %s", flagName(b), flagKinds(b), ks))
		}
	}
	for b := Flag(1); b < flagLimit; b <<= 1 {
		if p.DefNone&b != 0 && valueK&flagKinds(b) == 0 {
			bad = append(bad, fmt.Sprintf("defNone %s (set on %s): the defining op's value", flagName(b), flagKinds(b)))
		}
	}
	return ks, bad
}
