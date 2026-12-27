package run

import (
	"fmt"
	"math/bits"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Counter is a typed coverage counter of a step: what it counts is the id, never its label. Its step, printed
// name, how the counts of several units reduce, and whether it counts only the writes of the run that did the work
// are properties of the id (counterSpecs).
type Counter uint16

// Reduction is how the counts of several units of a step combine.
type Reduction uint8

// Reductions.
const (
	ReduceInvalid Reduction = iota // zero value; never used
	ReduceSum                      // the counts add
	ReduceMax                      // the largest count is kept
)

// Counters. A counter with a detail (an enum value's name, a blob kind, a tag key) prints its name with the
// detail in place of %s; the detail only prints and never decides anything.
const (
	CounterInvalid Counter = iota // zero value; never stored

	// derive
	CountNeverReturning     // repository callables that never return
	CountNoReturnFailed     // never-returns units failed, by class and reason
	CountDerivePartsFailed  // derive parts failed, by class and reason
	CountDerivedBytes       // derived blob bytes
	CountDerivedFlate       // derived blob bytes compressed by flate level 1
	CountDeriveLargestGroup // work units of the largest function group
	CountBodies             // bodies derived
	CountBodiesAbsent       // bodies absent, by reason
	CountBodiesTruncated    // bodies derived from a truncated body
	CountOpsDerived         // ops of the derived bodies
	CountDeriveWork         // work units charged
	CountDeriveLargestBody  // work units of the largest body
	CountMerges             // merges of local versions
	CountMergesLoopCarried  // loop-carried merges
	CountMergesIrreducible  // merges at an entry of an irreducible cycle
	CountDefUse             // def→use rows, by reason
	CountGuards             // guard rows
	CountPredicates         // predicate rows, by kind
	CountPredicatesUntyped  // untyped predicates, by reason
	CountControlDeps        // control dependences
	CountCleanupEdges       // defer cleanup edges, by completeness
	CountRecoverEdges       // recover edges
	CountReturns            // return rows, by origin
	CountNaturalLoops       // natural loops
	CountInductionVariables // induction variables

	// link units
	CountLinkRows              // link rows of a unit
	CountEdges                 // edges, by kind and completeness
	CountEdgesOpen             // edges open, by reason
	CountLinkShards            // links blobs (shards) a link unit wrote
	CountOwnerEscapes          // owner-escape rows from conversions, by reason
	CountWriterSets            // field writer sets, closed or open by reason
	CountReaderSets            // field reader sets, closed or open by reason
	CountAccessorUnitsFailed   // accessor units failed, by class and reason
	CountMergeRangesFailed     // merge range units failed, by class and reason
	CountNodesUnitsFailed      // nodes and node range units failed, by class and reason
	CountCallsUnitsFailed      // calls units failed, by class and reason
	CountLargestShardRows      // rows of the largest links shard
	CountLinkBlobs             // blobs, by kind
	CountLinkBlobBytes         // blob bytes, by kind
	CountLinkBlobFlate         // blob bytes compressed by flate level 1, by kind
	CountLinkLargestBlob       // bytes of the largest blob, by kind
	CountLinkBlobsWritten      // blobs a link unit wrote in this run
	CountLinkBytesWritten      // bytes a link unit wrote in this run
	CountCallSitesOpaque       // opaque call sites
	CountAnonymousFieldAccess  // field accesses of anonymous structs
	CountLocalElemAccess       // element accesses of a local collection
	CountChanNoIdentity        // channel operations without a channel identity
	CountFuncValueExact        // function-value call sites exact
	CountIndirectCallSites     // indirect call sites: each has a fallback row
	CountIfaceUnnamedReceiver  // interface call sites on an unnamed receiver interface
	CountNoDeclaration         // call sites to a repository name with no declaration
	CountIfaceOpen             // interface call sites open, by reason
	CountIfaceClosed           // interface call sites closed
	CountIfaceLiteral          // interface call sites on an interface type literal
	CountIfaceNoMethodRow      // interface call sites whose interface's surface has no row of the method
	CountCatalogueLabels       // catalogue labels, by kind
	CountCatalogueMatched      // call sites matched by the catalogue
	CountCatalogueOpaqueByName // opaque call sites matched by the catalogue by name
	CountStructTags            // struct tags a catalogue rule names, by tag key
	CountCatalogueKeys         // catalogue keys looked up
	CountArgsPastParams        // call arguments past a repository callee's last parameter (no rest parameter): bound to none
	CountImplicitOpen          // ops that may run a callable their operand's type chooses, on a value of no listed named type: Open

	// link layer
	CountLayerPairsExact   // call layer pairs exact
	CountLayerPairsOpen    // call layer pairs open
	CountFallbackNodes     // fallback nodes built
	CountLayerCallables    // call layer callables
	CountCallersClosed     // callables with a closed caller set
	CountCallersOpen       // callables with an open caller set, by reason
	CountLayerBlobsWritten // blobs the calls units wrote in this run
	CountLayerBytesWritten // bytes the calls units wrote in this run

	// failed units of link (each fails alone; its outputs are Absent)
	CountLinkScansFailed        // link scans failed, by class and reason
	CountLinkUnitsFailed        // link units failed, by class and reason
	CountCallablesLinkAbsent    // callables absent from the call layer because their link or calls unit failed, by unit
	CountCallRowsIntoFailedLink // call rows into a unit whose link failed (kept, Open)
	CountImportsUnpublished     // build units named by another but not published (no record), by import path
	CountCutsExact              // never-returns cut rows that cut, by how the call leaves
	CountCutsOpen               // never-returns cut rows that are Open and cut nothing, by reason (a hook: its kind)

	// call layer: dispatch nodes and the call rows it has no node for
	CountDispatchNodes       // interface-method and structural dispatch nodes
	CountDispatchCandidates  // their candidates, each stored once
	CountCallRowsNotCallable // call rows whose source is not a callable of the unit
	CountCallRowsUnpublished // call rows into a unit not published
	CountCallRowsNoBody      // call rows to a declaration without a body (no call-layer node)

	// derive across: part units, function groups and the facts they store
	CountAcrossUnitsFailed   // derive across part units failed, by class and reason
	CountAcrossGroups        // function groups derive across settled
	CountAcrossGroupsFailed  // function groups that failed alone (their bodies Absent), by reason
	CountAcrossUnresolved    // function groups recorded unresolved at their work budget (their bodies Absent, Budget), by label
	CountAcrossAbsent        // bodies whose across facts are Absent, by reason
	CountAcrossGaps          // gap rows, by reason
	CountAcrossHops          // read rows: per read and variable it uses, the nearest memory node
	CountAcrossReads         // reading ops by completeness: exact, closed, open <Reason>
	CountAcrossMerges        // memory merges
	CountAcrossObjects       // objects the origins name, by kind
	CountAcrossSetBytes      // bytes of the interned origin sets (a trie node four 32-bit words, a set one and its reason)
	CountAcrossFactsBytes    // bytes of the across blobs
	CountAcrossCallableBytes // bodies by their across section's bytes, in power-of-two buckets
	CountAcrossCallableMax   // bytes of the largest across section of one body
	CountAcrossWorkMax       // work units of the largest function group, its label the detail (the run keeps the largest)
	CountAcrossWiringItems   // wiring items, by kind and completeness
	CountConstructs          // construction rows (EdgeTConstructs), by reason (none: an op seen making the value)

	// what a publish unit wrote of its parts in this run (run.Unit.Wrote)
	CountPartBlobsWritten // blobs a publish unit wrote in this run
	CountPartBytesWritten // bytes a publish unit wrote in this run

	// link's parameter classes (link.ParamStep)
	CountNarrowedCalls // member calls on parameters whose classes the callers fix, linked to those classes' methods
	CountNarrowedReads // member reads on parameters whose classes library rules fix, linked to those classes' fields

	CountCaptureBodiesSearched // bodies link searched for a member's creation op (link.captures)
	CountLinkLookupRows        // rows link read to answer its per-unit lookups, by lookup (imported units, import rows, creation ops, method sets)
	CountDispatchNodesOpen     // dispatch nodes (CountDispatchNodes) that are Open, by reason

	// a dependent language's emit (kit/front emitDependent): what this run's emit did, so the rounds and the
	// compiler processes a run took are on every run's report, however short its rounds
	CountEmitRounds    // emit rounds this run took
	CountEmitProcesses // compiler processes this run's emit started
	CountEmitFiles     // files this run's emit emitted (its records reused aside)

	CountPublishedNames // packages whose published names link read (link.publishedNames): recorded as lookups, no rule's key

	counterEnd // one past the last counter; never stored
)

type counterSpec struct {
	stage   model.Stage
	name    string // printed name; %s marks where the detail prints
	reduce  Reduction
	written bool // counts what the run that did the work wrote: the run report's (Unit.Wrote), never an output's
}

var counterSpecs = map[Counter]counterSpec{
	CountNeverReturning:     {model.StageDerive, "repository callables that never return", ReduceSum, false},
	CountNoReturnFailed:     {model.StageDerive, "never-returns units failed: %s", ReduceSum, false},
	CountDerivePartsFailed:  {model.StageDerive, "derive parts failed: %s", ReduceSum, false},
	CountDerivedBytes:       {model.StageDerive, "derived bytes", ReduceSum, false},
	CountDerivedFlate:       {model.StageDerive, "derived bytes flate level 1", ReduceSum, false},
	CountDeriveLargestGroup: {model.StageDerive, "work units of the largest group", ReduceMax, false},
	CountBodies:             {model.StageDerive, "bodies", ReduceSum, false},
	CountBodiesAbsent:       {model.StageDerive, "bodies absent: %s", ReduceSum, false},
	CountBodiesTruncated:    {model.StageDerive, "bodies of a truncated body", ReduceSum, false},
	CountOpsDerived:         {model.StageDerive, "ops derived", ReduceSum, false},
	CountDeriveWork:         {model.StageDerive, "work units", ReduceSum, false},
	CountDeriveLargestBody:  {model.StageDerive, "work units of the largest body", ReduceMax, false},
	CountMerges:             {model.StageDerive, "merges", ReduceSum, false},
	CountMergesLoopCarried:  {model.StageDerive, "merges loop-carried", ReduceSum, false},
	CountMergesIrreducible:  {model.StageDerive, "merges irreducible", ReduceSum, false},
	CountDefUse:             {model.StageDerive, "def→use %s", ReduceSum, false},
	CountGuards:             {model.StageDerive, "guards", ReduceSum, false},
	CountPredicates:         {model.StageDerive, "predicates %s", ReduceSum, false},
	CountPredicatesUntyped:  {model.StageDerive, "predicates untyped: %s", ReduceSum, false},
	CountControlDeps:        {model.StageDerive, "control dependences", ReduceSum, false},
	CountCleanupEdges:       {model.StageDerive, "defer cleanup edges %s", ReduceSum, false},
	CountRecoverEdges:       {model.StageDerive, "recover edges", ReduceSum, false},
	CountReturns:            {model.StageDerive, "returns %s", ReduceSum, false},
	CountNaturalLoops:       {model.StageDerive, "natural loops", ReduceSum, false},
	CountInductionVariables: {model.StageDerive, "induction variables", ReduceSum, false},

	CountLinkRows:              {model.StageLink, "link rows", ReduceSum, false},
	CountEdges:                 {model.StageLink, "edges %s", ReduceSum, false},
	CountEdgesOpen:             {model.StageLink, "edges open: %s", ReduceSum, false},
	CountLinkShards:            {model.StageLink, "link shards written", ReduceSum, false},
	CountOwnerEscapes:          {model.StageLink, "owner-escape rows: %s", ReduceSum, false},
	CountWriterSets:            {model.StageLink, "field writer sets %s", ReduceSum, false},
	CountReaderSets:            {model.StageLink, "field reader sets %s", ReduceSum, false},
	CountAccessorUnitsFailed:   {model.StageLink, "accessor units failed: %s", ReduceSum, false},
	CountMergeRangesFailed:     {model.StageLink, "merge ranges failed: %s", ReduceSum, false},
	CountNodesUnitsFailed:      {model.StageLink, "nodes units failed: %s", ReduceSum, false},
	CountCallsUnitsFailed:      {model.StageLink, "calls units failed: %s", ReduceSum, false},
	CountLargestShardRows:      {model.StageLink, "largest shard rows", ReduceMax, false},
	CountLinkBlobs:             {model.StageLink, "%s blobs", ReduceSum, false},
	CountLinkBlobBytes:         {model.StageLink, "%s bytes (raw)", ReduceSum, false},
	CountLinkBlobFlate:         {model.StageLink, "%s bytes flate level 1", ReduceSum, false},
	CountLinkLargestBlob:       {model.StageLink, "%s largest blob bytes", ReduceMax, false},
	CountLinkBlobsWritten:      {model.StageLink, "blobs written this run (link)", ReduceSum, true},
	CountLinkBytesWritten:      {model.StageLink, "bytes written this run (link)", ReduceSum, true},
	CountCallSitesOpaque:       {model.StageLink, "call sites opaque", ReduceSum, false},
	CountAnonymousFieldAccess:  {model.StageLink, "field accesses of anonymous structs (no field node)", ReduceSum, false},
	CountLocalElemAccess:       {model.StageLink, "element accesses of a local collection (slice 6)", ReduceSum, false},
	CountChanNoIdentity:        {model.StageLink, "channel operations without a channel identity (slice 6)", ReduceSum, false},
	CountFuncValueExact:        {model.StageLink, "function-value call sites exact", ReduceSum, false},
	CountIndirectCallSites:     {model.StageLink, "indirect call sites (a fallback row each)", ReduceSum, false},
	CountIfaceUnnamedReceiver:  {model.StageLink, "interface call sites on an unnamed receiver interface", ReduceSum, false},
	CountNoDeclaration:         {model.StageLink, "call sites to a repository name with no declaration", ReduceSum, false},
	CountIfaceOpen:             {model.StageLink, "interface call sites open: %s", ReduceSum, false},
	CountIfaceClosed:           {model.StageLink, "interface call sites closed", ReduceSum, false},
	CountIfaceLiteral:          {model.StageLink, "interface call sites on an interface type literal", ReduceSum, false},
	CountIfaceNoMethodRow:      {model.StageLink, "interface call sites without the method in the interface's surface (no implementer rows)", ReduceSum, false},
	CountCatalogueLabels:       {model.StageLink, "catalogue labels %s", ReduceSum, false},
	CountCatalogueMatched:      {model.StageLink, "call sites matched by the catalogue", ReduceSum, false},
	CountCatalogueOpaqueByName: {model.StageLink, "opaque call sites matched by the catalogue by name", ReduceSum, false},
	CountStructTags:            {model.StageLink, "struct tags a catalogue rule names: %s", ReduceSum, false},
	CountCatalogueKeys:         {model.StageLink, "catalogue keys looked up", ReduceSum, false},
	CountPublishedNames:        {model.StageLink, "packages whose published names were looked up", ReduceSum, false},
	CountArgsPastParams:        {model.StageLink, "call arguments past the callee's last parameter (no rest parameter: bound to none)", ReduceSum, false},
	CountImplicitOpen:          {model.StageLink, "ops that may run a callable of an operand of no listed named type (Open)", ReduceSum, false},

	CountLayerPairsExact:   {model.StageLink, "call layer pairs Exact", ReduceSum, false},
	CountLayerPairsOpen:    {model.StageLink, "call layer pairs Open", ReduceSum, false},
	CountFallbackNodes:     {model.StageLink, "fallback nodes", ReduceSum, false},
	CountLayerCallables:    {model.StageLink, "call layer callables", ReduceSum, false},
	CountCallersClosed:     {model.StageLink, "callables with a closed caller set", ReduceSum, false},
	CountCallersOpen:       {model.StageLink, "callables with an open caller set: %s", ReduceSum, false},
	CountLayerBlobsWritten: {model.StageLink, "blobs written this run (call layer)", ReduceSum, true},
	CountLayerBytesWritten: {model.StageLink, "bytes written this run (call layer)", ReduceSum, true},

	CountLinkScansFailed:        {model.StageLink, "link scans failed: %s", ReduceSum, false},
	CountLinkUnitsFailed:        {model.StageLink, "link units failed: %s", ReduceSum, false},
	CountCallablesLinkAbsent:    {model.StageLink, "callables absent from the call layer (link or calls unit failed): %s", ReduceSum, false},
	CountCallRowsIntoFailedLink: {model.StageLink, "call rows into a unit whose link failed (Open)", ReduceSum, false},
	CountImportsUnpublished:     {model.StageDerive, "build units named by another but not published (their resolve failed): %s", ReduceSum, false},
	CountCutsExact:              {model.StageDerive, "never-returns cut rows that cut: %s", ReduceSum, false},
	CountCutsOpen:               {model.StageDerive, "never-returns cut rows Open (no cut): %s", ReduceSum, false},

	CountDispatchNodes:       {model.StageLink, "call layer dispatch nodes", ReduceSum, false},
	CountDispatchCandidates:  {model.StageLink, "call layer dispatch node candidates", ReduceSum, false},
	CountCallRowsNotCallable: {model.StageLink, "call rows whose source is not a callable", ReduceSum, false},
	CountCallRowsUnpublished: {model.StageLink, "call rows into a unit not published", ReduceSum, false},
	CountCallRowsNoBody:      {model.StageLink, "call rows to a declaration without a body", ReduceSum, false},

	CountAcrossUnitsFailed:   {model.StageAcross, "across part units failed: %s", ReduceSum, false},
	CountAcrossGroups:        {model.StageAcross, "across function groups", ReduceSum, false},
	CountAcrossGroupsFailed:  {model.StageAcross, "across function groups failed: %s", ReduceSum, false},
	CountAcrossUnresolved:    {model.StageAcross, "across function groups unresolved at their work budget (%s)", ReduceSum, false},
	CountAcrossAbsent:        {model.StageAcross, "across bodies Absent: %s", ReduceSum, false},
	CountAcrossGaps:          {model.StageAcross, "across gaps: %s", ReduceSum, false},
	CountAcrossHops:          {model.StageAcross, "across hops", ReduceSum, false},
	CountAcrossReads:         {model.StageAcross, "across reads: %s", ReduceSum, false},
	CountAcrossMerges:        {model.StageAcross, "across memory merges", ReduceSum, false},
	CountAcrossObjects:       {model.StageAcross, "across objects: %s", ReduceSum, false},
	CountAcrossSetBytes:      {model.StageAcross, "across origin set bytes", ReduceSum, false},
	CountAcrossFactsBytes:    {model.StageAcross, "across blob bytes", ReduceSum, false},
	CountAcrossCallableBytes: {model.StageAcross, "across bodies with across facts of %s bytes", ReduceSum, false},
	CountAcrossCallableMax:   {model.StageAcross, "across facts bytes of the largest body", ReduceMax, false},
	CountAcrossWorkMax:       {model.StageAcross, "across work units of the largest group (%s)", ReduceMax, false},
	CountAcrossWiringItems:   {model.StageAcross, "across wiring items: %s", ReduceSum, false},
	CountConstructs:          {model.StageLink, "construction rows: %s", ReduceSum, false},

	CountPartBlobsWritten:      {model.StagePublish, "blobs written this run (parts)", ReduceSum, true},
	CountPartBytesWritten:      {model.StagePublish, "bytes written this run (parts)", ReduceSum, true},
	CountNarrowedCalls:         {model.StageLink, "member calls narrowed to the classes their receiver parameter's callers pass", ReduceSum, false},
	CountNarrowedReads:         {model.StageLink, "member reads narrowed to the library classes a rule passes their base parameter", ReduceSum, false},
	CountCaptureBodiesSearched: {model.StageLink, "bodies searched for a nested member's creation op", ReduceSum, false},
	CountLinkLookupRows:        {model.StageLink, "rows read by link lookups: %s", ReduceSum, false},
	CountDispatchNodesOpen:     {model.StageLink, "call layer dispatch nodes Open: %s", ReduceSum, false},

	CountEmitRounds:    {model.StageResolve, "emit rounds this run", ReduceSum, true},
	CountEmitProcesses: {model.StageResolve, "emit processes started this run", ReduceSum, true},
	CountEmitFiles:     {model.StageResolve, "files emitted this run", ReduceSum, true},
}

// Valid reports whether c is a declared counter.
func (c Counter) Valid() bool { _, ok := counterSpecs[c]; return ok }

// Stage is the step c counts in.
func (c Counter) Stage() model.Stage { return counterSpecs[c].stage }

// Reduce is how c's counts of several units combine.
func (c Counter) Reduce() Reduction { return counterSpecs[c].reduce }

// Written reports whether c counts the writes of the run that did the work: a unit records it with Unit.Wrote, the
// run report reads it from the unit's Result, and no unit output and no generation stores it (an output is a
// function of its inputs, the same whichever run computed it).
func (c Counter) Written() bool { return counterSpecs[c].written }

// Counts reports whether a stored coverage row (its step and label) is a row of c: Label's inverse over c's own
// printed name, so a reader of a generation's coverage table names the counter by its id, never by a substring of
// its own. The detail is returned to be printed; it decides nothing.
func (c Counter) Counts(stage model.Stage, label string) (detail string, ok bool) {
	spec, valid := counterSpecs[c]
	if !valid || spec.stage != stage {
		return "", false
	}
	pre, post, hasDetail := strings.Cut(spec.name, "%s")
	if !hasDetail {
		return "", label == spec.name
	}
	if len(label) < len(pre)+len(post) || !strings.HasPrefix(label, pre) || !strings.HasSuffix(label, post) {
		return "", false
	}
	return label[len(pre) : len(label)-len(post)], true
}

// Label prints c with its detail.
func (c Counter) Label(detail string) string {
	name := counterSpecs[c].name
	if strings.Contains(name, "%s") {
		return fmt.Sprintf(name, detail)
	}
	return name
}

// CountKey is one counted row: a counter and its detail.
type CountKey struct {
	Counter Counter
	Detail  string
}

// Counts accumulates a unit's counters; each row combines by its counter's reduction.
type Counts map[CountKey]int64

// Add counts n more of c with detail (a Max counter keeps the larger).
func (m Counts) Add(c Counter, detail string, n int64) {
	k := CountKey{c, detail}
	if c.Reduce() == ReduceMax {
		m[k] = max(m[k], n)
		return
	}
	m[k] += n
}

// Merge adds the rows of o to m by their reductions.
func (m Counts) Merge(o Counts) {
	for k, n := range o {
		m.Add(k.Counter, k.Detail, n)
	}
}

// Keys are m's rows in a fixed order: by counter, then detail.
func (m Counts) Keys() []CountKey {
	keys := make([]CountKey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Counter != keys[j].Counter {
			return keys[i].Counter < keys[j].Counter
		}
		return keys[i].Detail < keys[j].Detail
	})
	return keys
}

// Lines are m's rows as coverage lines, sorted by label.
func (m Counts) Lines() []CoverageLine {
	lines := make([]CoverageLine, 0, len(m))
	for _, k := range m.Keys() {
		lines = append(lines, CoverageLine{Stage: k.Counter.Stage(), Label: k.Counter.Label(k.Detail), N: m[k],
			Written: k.Counter.Written()})
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Label < lines[j].Label })
	return lines
}

// Bucket names the power-of-two bucket of a count for the report: "0", "1", "2-3", "4-7", ….
func Bucket(n uint64) string {
	if n == 0 {
		return "0"
	}
	k := bits.Len64(n) - 1
	lo, hi := uint64(1)<<k, uint64(1)<<(k+1)-1
	if lo == hi {
		return fmt.Sprint(lo)
	}
	return fmt.Sprintf("%d-%d", lo, hi)
}
