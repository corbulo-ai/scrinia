package memgraph

import (
	"errors"
	"fmt"
	"sort"
)

// The record holding table (slice 4's acceptance): every struct record of the model (the "Records and
// other types" of model/REFERENCE.md) once, as held (the families and predicate fields of the written queries that
// read what it loads into), not held yet (the step that will hold it) or reader-less (why no question reads it).
// TestRecordHoldingTable holds it to the model's record list and the held rows to the queries' names.

type holdState uint8

const (
	held holdState = iota + 1
	notHeldYet
	readerLess
)

type recordHolding struct {
	Record string
	State  holdState
	Names  []string // held: the family names and predicate fields of the written queries that read it
	Note   string   // not held yet: the step; reader-less: the reason
}

var recordHoldings = []recordHolding{
	{"AcrossFacts", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"AcrossHead", held, []string{"all"}, ""},
	{"AcrossGaps", held, []string{"all"}, ""},
	{"AcrossPartitions", held, []string{"mem-value", "lib-load", "private"}, ""},
	{"AcrossMemMerges", held, []string{"mem-merge"}, ""},
	{"AcrossMemIn", held, []string{"mem-merge"}, ""},
	{"AcrossHops", held, []string{"hops", "mem", "all", "none"}, ""},
	{"AcrossPrev", held, []string{"prev", "mem", "mem-value", "elems-write"}, ""},
	{"AcrossCalls", readerLess, nil, "loaded as the call-effects family, read by no written query"},
	{"AcrossExits", held, []string{"exits"}, ""},
	{"AcrossCallPairs", held, []string{"exits"}, ""},
	{"ObjectTable", held, []string{"made", "members", "all"}, ""},
	{"SetTable", held, []string{"members"}, ""},
	{"AcrossOrigins", held, []string{"origins", "lib-written", "exposure"}, ""},
	{"AcrossReturns", held, []string{"cell-call"}, ""},
	{"AcrossReads", held, []string{"decl-read", "lib-load", "none"}, ""},
	{"AcrossClosed", readerLess, nil, "read by no code of memgraph or graphaccess; no step 4.5-4.14 holds it"},
	{"AcrossNarrow", held, []string{"narrow"}, ""},
	{"AcrossCalleePanics", held, []string{"mayPanic"}, ""},
	{"AcrossNoUnwind", held, []string{"unwound-from", "recover"}, ""},
	{"AcrossValueClasses", held, []string{"member", "identity"}, ""},
	{"AcrossResolve", held, []string{"all"}, ""},
	{"AcrossFuncValues", held, []string{"arg", "ret"}, ""},
	{"AcrossLibrary", held, []string{"library", "lib-flow", "lib-load", "library-cell", "lib-written", "all", "sourceLabels", "inputSources"}, ""},
	{"AcrossLibraryFacts", readerLess, nil, "written as an attribute of its call (libFact), read by no written query"},
	{"AcrossFactConds", readerLess, nil, "written with the fact it conditions (libFact), read by no written query"},
	{"AcrossWiringMerges", held, []string{"wiring"}, ""},
	{"AcrossWiringMergeIn", held, []string{"wiring"}, ""},
	{"AcrossEvents", held, []string{"event"}, ""},
	{"AcrossAccessPaths", held, []string{"accessPath"}, ""},
	{"AcrossWiring", held, []string{"wiring", "handler", "handler-operand", "router-operand", "makes", "order-entry", "wiringEntries", "wiringKinds", "all", "entryMethod", "entryPath"}, ""},
	{"AggregatePortion", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"UnitEdges", readerLess, nil, "loaded with the unit's aggregate portion (gr.aggs) and read only by the aggregate primitive (reader.Aggregate, implementing query.Reader.Aggregate, table edges): each row a group node, never traversed, so no written query names it"},
	{"EdgeSites", readerLess, nil, "loaded with the unit's aggregate portion (gr.aggs) and read only by the aggregate primitive (reader.Aggregate, table edges): the member edges of the unit edge rows' groups, never traversed, so no written query names it"},
	{"FunctionMetrics", held, []string{"callableKind", "params", "fanOut"}, ""},
	{"AggregateFiles", readerLess, nil, "loaded with the unit's aggregate portion (gr.aggs) and read only by the aggregate primitive (reader.Aggregate, implementing query.Reader.Aggregate, table files): each row a group node, so no written query names it"},
	{"CallCensus", readerLess, nil, "loaded with the unit's aggregate portion (gr.aggs) and read only by the aggregate primitive (reader.Aggregate, implementing query.Reader.Aggregate, table calls): each row a group node, so no written query names it"},
	{"EffectRows", held, []string{"labels", "sourceLabels"}, ""},
	{"EffectSites", held, []string{"labels"}, ""},
	{"InputReads", held, []string{"inputSources"}, ""},
	{"Demand", readerLess, nil, "the generation's demand list: read from the store by index-build -demand, never loaded into the held graph, so no written query names it"},
	{"LibraryCallRecord", readerLess, nil, "the generation's library summaries at the calls: read from the store at the call site into the libSlice attributes the GraphQL interface shows (the summaries' meaning enters the graph as their catalogue rules' hops), never loaded into the held graph"},
	{"LibraryCallHead", readerLess, nil, "the record's size, read by its own check"},
	{"LibrarySummaryFlows", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryWrites", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryCallbacks", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryCallbackArgs", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryCallbackResults", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryEffects", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryCalls", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryOpen", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryConditions", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryStores", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibrarySummaryValues", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibraryEntries", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"LibraryCallArgs", readerLess, nil, "rows of LibraryCallRecord, read with it"},
	{"AdvisoryRecord", held, []string{"advisories", "advisoryAbsent"}, ""},
	{"AdvisoryHead", readerLess, nil, "the record's size, read by its own check"},
	{"AdvisoryNames", readerLess, nil, "an advisory's ids, aliases and fixed versions: read into the advisoryFact attribute shown on answers (the GraphQL interface), tested by no written query"},
	{"AdvisoryTargets", held, []string{"advisories", "advisoryAbsent"}, ""},
	{"AdvisoryReach", held, []string{"advisories", "advisoryOpen"}, ""},
	{"StartRecord", readerLess, nil, "the functions the programs of the configuration files start: read into the programs answer (reader.Programs), so no written query names it"},
	{"StartHead", readerLess, nil, "the record's size and its absence, read by its own check and the programs answer"},
	{"Starts", readerLess, nil, "rows of StartRecord, read with it"},
	{"CommandStarts", readerLess, nil, "rows of StartRecord, read with it"},
	{"TestRuns", readerLess, nil, "rows of StartRecord, read with it"},
	{"TestPackages", readerLess, nil, "rows of StartRecord, read with it"},
	{"Uses", readerLess, nil, "rows of StartRecord, read with it"},
	{"UseSecrets", readerLess, nil, "rows of StartRecord, read with it"},
	{"HeldSecrets", readerLess, nil, "rows of StartRecord, read with it"},
	{"Publishes", readerLess, nil, "rows of StartRecord, read with it"},
	{"PublishCredentials", readerLess, nil, "rows of StartRecord, read with it"},
	{"PublishGaps", readerLess, nil, "rows of StartRecord, read with it"},
	{"ChainCalls", readerLess, nil, "rows of StartRecord, read with it"},
	{"ChainGaps", readerLess, nil, "rows of StartRecord, read with it"},
	{"ContainerCalls", readerLess, nil, "rows of StartRecord, read with it"},
	{"ContainerFiles", readerLess, nil, "rows of StartRecord, read with it"},
	{"ContainerGaps", readerLess, nil, "rows of StartRecord, read with it"},
	{"ContainerSets", readerLess, nil, "rows of StartRecord, read with it"},
	{"SettingBranches", readerLess, nil, "rows of StartRecord, read with it"},
	{"SettingChanges", readerLess, nil, "rows of StartRecord, read with it"},
	{"SettingGaps", readerLess, nil, "rows of StartRecord, read with it"},
	{"SettingReads", readerLess, nil, "rows of StartRecord, read with it"},
	{"StartPlaces", readerLess, nil, "rows of StartRecord, read with it"},
	{"StartUnfollowed", readerLess, nil, "rows of StartRecord, read with it"},
	{"CommandRuns", readerLess, nil, "rows of StartRecord, read with it"},
	{"CommandRunPlaces", readerLess, nil, "rows of StartRecord, read with it"},
	{"StartGaps", readerLess, nil, "rows of StartRecord, read with it"},
	{"StartBuilds", readerLess, nil, "rows of StartRecord, read with it"},
	{"FeatureSets", readerLess, nil, "rows of StartRecord, read with it"},
	{"StartBuildGaps", readerLess, nil, "rows of StartRecord, read with it"},
	{"UnclassifiedLibraries", readerLess, nil, "loaded with the unit's aggregate portion (gr.aggs) and read only by the aggregate primitive (reader.Aggregate, implementing query.Reader.Aggregate, table unclassified): each row a group node, so no written query names it"},
	{"KeyReads", held, []string{"keyRead"}, ""},
	{"TagKeys", held, []string{"tagKey"}, ""},
	{"TestShapes", held, []string{"callableRole", "asserts", "doubles", "sleeps"}, ""},
	{"AggregateCounts", held, []string{"exported", "testFiles", "testFilesWithoutCase", "testCases"}, ""},
	{"Attributes", readerLess, nil, "the file's attribute table (FileFragment) has no read from a published generation outside store/ (indexer request, proof/slice-4.5-4.10.txt)"},
	{"Blocks", held, []string{"exits", "in-block", "return"}, ""},
	{"Succs", held, []string{"guard-of"}, ""},
	{"Body", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"FileFragment", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"OpHead", readerLess, nil, "a builder input of the indexer, never stored"},
	{"BodyBuilder", readerLess, nil, "a builder, not a stored record"},
	{"Succ", readerLess, nil, "a builder input of the indexer, never stored"},
	{"Incoming", readerLess, nil, "a builder input of the indexer, never stored"},
	{"FileBuilder", readerLess, nil, "a builder, not a stored record"},
	{"DeclSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"AttributeRef", readerLess, nil, "a builder input of the indexer, never stored"},
	{"TrySpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"SurfaceBuilder", readerLess, nil, "a builder, not a stored record"},
	{"SurfaceMethod", readerLess, nil, "a builder input of the indexer, never stored"},
	{"ProtocolSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"TypeSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"MemberSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"OpaqueSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"UnresolvedSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"UnitBuilder", readerLess, nil, "a builder, not a stored record"},
	{"CallLayer", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"CallLayerHead", readerLess, nil, "sizes and build time of the record, read by no code"},
	{"ReachRecord", held, []string{"ownerOpen", "escapes", "creation-call"}, ""},
	{"ReachHead", readerLess, nil, "the record's size, read by its own check"},
	{"BelowRecord", held, []string{"below"}, ""},
	{"BelowHead", readerLess, nil, "the record's size and its absence, read by its own check and the generation's absence"},
	{"WiringRecord", held, []string{"on-router", "mounted-by", "handler", "router", "routerRoot", "fileRole"}, ""},
	{"WiringHead", readerLess, nil, "the record's size, read by its own check"},
	{"NetworkRecord", held, []string{"network", "network-sent", "unmapped"}, ""},
	{"NetworkHead", readerLess, nil, "the record's size, read by its own check"},
	{"NetworkPayloads", held, []string{"payload"}, ""},
	{"CloserRecord", held, []string{"mayPanic"}, ""}, // a generation published before the sync run: Op.closer and closerOpen read it
	{"CloserHead", readerLess, nil, "the record's size and its absence, read by its own check and the sends' closerOpen"},
	{"SyncRecord", held, []string{"mayPanic", "event", "held", "held-entry"}, ""}, // and the closer and closerOpen attributes Op.closer shows
	{"ValueFlowRecord", notHeldYet, nil, "the value-flow reader switches (below's value calls, its channel aliases, the questions' callees; the reach run reads it at publication): CLOSEOUT item 1"},
	{"ValueFlowHead", readerLess, nil, "the record's size and its absence, read by its own check"},
	{"SyncHead", readerLess, nil, "the record's size and its absence, read by its own check and the sends' closerOpen"},
	{"PersistRecord", held, []string{"collection-field", "store-touch", "store-use", "store-ref", "store-flow", "store-tx"}, ""}, // and the collections' and fields' attributes (persist_held.go)
	{"PersistHead", readerLess, nil, "the record's size and its absence, read by its own check and the node bases"},
	{"SimilarityRecord", held, []string{"member", "shape", "basis", "key", "count", "complete"}, ""},
	{"SimilarityHead", readerLess, nil, "the record's size, read by its own check"},
	{"CallLayerBase", readerLess, nil, "per-unit first node, read by no code"},
	{"CallLayerNodes", held, []string{"repo", "ownerEntry", "ownerOpen", "all", "none", "decl", "callee", "recvType", "reached",
		"outside", "testReached", "untestedConfident"}, ""},
	{"CallLayerEdges", held, []string{"call"}, ""},
	{"CallPortion", readerLess, nil, "a per-unit portion merged into the CallLayer at publish; the reader reads the merged CallLayer"},
	{"PortionHead", readerLess, nil, "a per-unit portion merged into the CallLayer at publish; the reader reads the merged CallLayer"},
	{"PortionNodes", readerLess, nil, "a per-unit portion merged into the CallLayer at publish; the reader reads the merged CallLayer"},
	{"PortionExt", readerLess, nil, "a per-unit portion merged into the CallLayer at publish; the reader reads the merged CallLayer"},
	{"PortionEdges", readerLess, nil, "a per-unit portion merged into the CallLayer at publish; the reader reads the merged CallLayer"},
	{"GenIndex", readerLess, nil, "a store index (link/postings) the reader reaches only through graphaccess"},
	{"Callables", readerLess, nil, "the file's Callables table has no read outside store/ (indexer request, proof/slice-4.5-4.10.txt); roles are read from TestShapes through rolesOf, nesting and lines from DerivedHead"},
	{"CallArgs", held, []string{"arg"}, ""},
	{"Expansions", held, []string{"writtenBy", "macro", "expansion", "macroFile", "macroLine"}, ""},
	{"Discards", held, []string{"discarded"}, ""},
	{"Prints", held, []string{"printsUnknown", "printed"}, ""},
	{"InterfaceTurns", readerLess, nil, "read once when the graph is held, to open the calls of library interfaces that a type of the program may stand behind (behind_library.go); the answer is their callee gap"},
	{"Conds", readerLess, nil, "presence conditions live in the file fragment, which has no read of a published generation outside store/ (indexer request R-a); the reading query is written and checked as blocked (step 4.13, e2e/testdata/held/blocked/b13-build-cond.json)"},
	{"Decls", held, []string{"decl", "field", "member-of"}, ""},
	{"DerivedHead", held, []string{"all", "deriveStatus", "deriveReason", "cyclomatic", "nesting", "endLine"}, ""},
	{"BlockTree", held, []string{"dom", "postdom"}, ""},
	{"GuardTable", held, []string{"guard-of", "nearest-guard"}, ""},
	{"PredTable", held, []string{"guard-subject", "pred", "predSubject", "predCovers"}, ""},
	{"MergeTable", held, []string{"merge"}, ""},
	{"MergeInputs", held, []string{"merge", "all"}, ""},
	{"DefUses", held, []string{"def-use"}, ""},
	{"ReturnTable", held, []string{"returnOrigin"}, ""},
	{"LoopTable", held, []string{"induction"}, ""},
	{"RecoverCovers", held, []string{"recoverCover"}, ""},
	{"LoopMembers", held, []string{"loop"}, ""},
	{"CleanupSteps", readerLess, nil, "read at load into the cflow rows and the cflow cleanupOpen break; the path questions that follow them (the path questions) take common.json's cflow-rules as a rule list, which this check's descriptions do not name"},
	{"CleanupOpen", readerLess, nil, "read at load into the cflow rows and the cflow cleanupOpen break; the path questions that follow them (the path questions) take common.json's cflow-rules as a rule list, which this check's descriptions do not name"},
	{"DeferBefore", held, []string{"recover"}, ""},
	{"ReceiverOps", held, []string{"receiver", "ownReceiver", "ownInstance", "internalCall", "receiverWritten"}, ""},
	{"ExitGuards", held, []string{"exit-guard"}, ""},
	{"Derived", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"UseTable", held, []string{"operand"}, ""},
	{"CutTable", held, []string{"noReturn"}, ""},
	{"CaptureTable", readerLess, nil, "read by no code of memgraph or graphaccess; no step 4.5-4.14 holds it"},
	{"DispatchNode", readerLess, nil, "published into the call layer; the reader reaches it only through CallLayer's call rows"},
	{"DispatchCandidates", held, []string{"narrow"}, ""},
	{"FallbackReads", held, []string{"fallback-reads", "setOf"}, ""},
	{"Edges", readerLess, nil, "generation-level edge table of links blobs and indexes; the reader reads LinkEdges and CallLayer instead"},
	{"BodyEdges", held, []string{"recover"}, ""},
	{"EffectOperands", held, []string{"effect-operand", "labels"}, ""},
	{"EffectAccesses", held, []string{"writes", "reads"}, ""},
	{"FieldAccessorSets", held, []string{"all", "none", "writers", "readers"}, ""},
	{"TypeEscapes", readerLess, nil, "read by no code of memgraph or graphaccess; no step 4.5-4.14 holds it"},
	{"FileHeader", readerLess, nil, "the file class is read from the manifest's file table (fileClass); the header's path hints have no read outside store/ (indexer request)"},
	{"BuildUnitHeader", readerLess, nil, "the unit's import path is read from the manifest's unit table (UnitName): the package part of every decl key"},
	{"GeneratedFrom", readerLess, nil, "read by no code of memgraph or graphaccess; no step 4.5-4.14 holds it"},
	{"Span", readerLess, nil, "a column type, not a record"},
	{"LinkUnits", readerLess, nil, "the unit-import table of a links blob, consumed while resolving link refs; no rows of its own"},
	{"FullRef", readerLess, nil, "a column type, not a record"},
	{"LinkRef", readerLess, nil, "a column type, not a record"},
	{"LinkEdges", held, []string{"link", "all", "none"}, ""},
	{"OutputEdges", readerLess, nil, "published into the call layer; the reader reaches it only through CallLayer's call rows"},
	{"LinkNames", held, []string{"calleeOverload", "callee"}, "its package, type and name are the call layer's (decl, callee, recvType); its overload key is held from here"},
	{"LinkPublished", held, []string{"calleePublished", "callee"}, ""},
	{"LinkTable", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"ScanHead", readerLess, nil, "a link-stage scan input of the indexer, never read by the reader"},
	{"ScanExports", readerLess, nil, "a link-stage scan input of the indexer, never read by the reader"},
	{"ScanCallables", readerLess, nil, "a link-stage scan input of the indexer, never read by the reader"},
	{"ScanValues", readerLess, nil, "a link-stage scan input of the indexer, never read by the reader"},
	{"ScanRefs", readerLess, nil, "a link-stage scan input of the indexer, never read by the reader"},
	{"LinkScan", readerLess, nil, "a link-stage scan input of the indexer, never read by the reader"},
	{"ScanExportNames", readerLess, nil, "a link-stage scan input of the indexer, never read by the reader"},
	{"ScanProtocols", readerLess, nil, "a link-stage scan input of the indexer, never read by the reader"},
	{"ScanMethodSets", readerLess, nil, "a link-stage scan input of the indexer, never read by the reader"},
	{"OutputNames", readerLess, nil, "link-stage names of external declarations: the reader holds them as the call layer's Pkg/Recv/Name (decl, callee, recvType)"},
	{"IndexKeys", readerLess, nil, "a store index (link/postings) the reader reaches only through graphaccess"},
	{"UnitDecls", readerLess, nil, "a store index (link/postings) the reader reaches only through graphaccess"},
	{"UnitPostings", readerLess, nil, "a store index (link/postings) the reader reaches only through graphaccess"},
	{"DirCallables", readerLess, nil, "a store index (link/postings) the reader reaches only through graphaccess"},
	{"OutputLabels", readerLess, nil, "the link output's label table has no read outside store/; its effect labels are held from the aggregate's EffectRows/EffectSites and AcrossFacts.Effects (labels): indexer request in proof/slice-4.5-4.10.txt"},
	{"OutputLookups", readerLess, nil, "catalogue lookup digests for incremental redo, never traversed"},
	{"OutputTags", readerLess, nil, "the link output's tag table has no read outside store/; the tag keys are held from the aggregate's TagKeys (tagKey)"},
	{"LinkOutputTables", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"Lits", held, []string{"lit", "litKind", "belowZero"}, ""},
	{"Locals", held, []string{"local", "localSlot", "localFlags"}, ""},
	{"NoReturnExport", readerLess, nil, "derive's input across units: its outcome per call is the body's CutTable, held as noReturn"},
	{"NoReturnPartFacts", readerLess, nil, "derive's input per body part: its outcome per call is the body's CutTable, held as noReturn"},
	{"Ops", held, []string{"ops", "notOps", "sources", "origin", "origins", "merge", "iterSources", "all", "mayPanic", "opSub", "callMode", "opType", "opBasic", "paramPos", "line", "expanded"}, ""},
	{"ConstructID", readerLess, nil, "a column type, not a record"},
	{"Opaques", held, []string{"sources"}, ""},
	{"OperandSlot", readerLess, nil, "code-side metadata, never stored"},
	{"OpSchema", readerLess, nil, "code-side metadata, never stored"},
	{"EnumNames", readerLess, nil, "code-side metadata: what the store writes a generation's names section from"},
	{"Position", readerLess, nil, "a column type, not a record"},
	{"RuleRef", readerLess, nil, "a column type, not a record"},
	{"MethodPostings", readerLess, nil, "the method postings section has no read from a published generation outside store/ (indexer request, proof/slice-4.5-4.10.txt)"},
	{"ValuePostings", held, []string{"set-value"}, ""},
	{"ConstPostings", held, []string{"constOf"}, ""},
	{"NodeRequests", readerLess, nil, "a link-stage table of the indexer, never read by the reader"},
	{"NodePortion", held, []string{"implements", "subtypes"}, ""},
	{"Implementers", held, []string{"implements", "subtypes"}, ""},
	{"HierarchyPostings", held, []string{"class-method", "subtypes"}, ""},
	{"ValuesTaken", readerLess, nil, "a store index (link/postings) the reader reaches only through graphaccess"},
	{"PortionDigests", readerLess, nil, "row digests for incremental redo, never traversed"},
	{"LayoutPostings", readerLess, nil, "loaded as the layout family, read by no written query"},
	{"Primitive", readerLess, nil, "code-side metadata, never stored"},
	{"Protocols", readerLess, nil, "part of TypeSurface, which has no read from a published generation outside store/ (indexer request, proof/slice-4.5-4.10.txt)"},
	{"Provenance", readerLess, nil, "a column type, not a record: its completeness is carried on edges, read by no predicate key"},
	{"Ref", readerLess, nil, "a column type, not a record"},
	{"Regions", held, []string{"region", "regionFlags"}, ""},
	{"Site", readerLess, nil, "a column type, not a record"},
	{"StableKey", readerLess, nil, "the input of a KeyHash, hashed at index time"},
	{"Strings", readerLess, nil, "a string pool read through At, no rows of its own"},
	{"Interner", readerLess, nil, "a builder, not a stored record"},
	{"TypeSurface", readerLess, nil, "a unit's resolve output (SecLink), read only by store.Unit at publish: it has no read from a published generation outside store/ (indexer request, proof/slice-4.5-4.10.txt)"},
	{"SurfaceTypes", readerLess, nil, "part of TypeSurface, which has no read from a published generation outside store/ (indexer request, proof/slice-4.5-4.10.txt)"},
	{"SurfaceMethods", readerLess, nil, "part of TypeSurface, which has no read from a published generation outside store/ (indexer request, proof/slice-4.5-4.10.txt)"},
	{"Syms", held, []string{"all", "none", "recvType", "constant", "opType", "field", "memberKind", "memberFlags"}, ""},
	{"Types", held, []string{"opType", "opBasic", "recvType"}, ""},
	{"TypeMembers", readerLess, nil, "members of a body's own anonymous types (fields, params, results): no question reads them; a named type's members are read as the layout family (LayoutPostings)"},
	{"TypeKeys", readerLess, nil, "a builder, not a stored record"},
	{"InitOrder", readerLess, nil, "loaded as whether the unit states an order (gr.initOrdered), read by no written query (checked as blocked: e2e/testdata/held/blocked/b13-init-order.json)"},
	{"TypeLayouts", readerLess, nil, "published as LayoutPostings; the reader reads the postings"},
	{"UnitFragment", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"Unresolveds", readerLess, nil, "a file's import rows are read when deployments are asked, and its UnresolvedInherited rows into the exported functions' gaps (reader.UnseenMembers), so no written query names them; the bodies' are read by no code"},
	{"Stamp", readerLess, nil, "a version stamp, read by no code"},
	{"CatalogueStamps", readerLess, nil, "a version stamp, read by no code"},
	{"WireMaps", readerLess, nil, "read by no code of memgraph or graphaccess; no step 4.5-4.14 holds it"},
	{"ConfigBinds", readerLess, nil, "read by no code of memgraph or graphaccess; no step 4.5-4.14 holds it"},
	{"DataEntries", readerLess, nil, "data-file entries: read into the lists of programs and deployments and the values of a ConfigRead (Graph.dataRows), so no written query names it"},
	{"DataRefs", readerLess, nil, "data-file references: read into the lists of programs and deployments and the values of a ConfigRead (Graph.dataRows), so no written query names it"},
	{"DataScopes", readerLess, nil, "data-file scopes: read into the lists of programs and deployments and the values of a ConfigRead (Graph.dataRows), so no written query names it"},
	{"Visibilities", held, []string{"visibility", "visibleIn"}, ""},
	{"StateEffects", held, []string{"stateEffect"}, ""},
	{"Overrides", notHeldYet, nil, "declared overrides; first read by link's dispatch-node order"},
	{"StorageSlots", readerLess, nil, "where a type keeps its variables: read from its file when a question asks it (reader.StorageLayout), named by no written query"},
	{"StorageBases", readerLess, nil, "the first slot a type states, read with StorageSlots"},
	{"UsingFor", notHeldYet, nil, "member attachments; first read by call resolution"},
	{"StorageSlotSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"UsingForSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"DataEntrySpec", readerLess, nil, "a row type of DataEntries, read with it"},
	{"SchemaSteps", readerLess, nil, "a file's schema steps: read by the persisted-data run, never held"},
	{"SchemaConstraints", readerLess, nil, "the constraints of a file's schema steps, read with them"},
	{"SchemaStepSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"SchemaConstraintSpec", readerLess, nil, "a builder input of the indexer, never stored"},
	{"DataRefSpec", readerLess, nil, "a row type of DataRefs, read with it"},
	{"Modules", held, []string{"moduleName", "ecosystem", "version", "moduleKind", "languageVersion", "toolchain", "languageRecorded"}, ""},
	{"Requirements", held, []string{"requires"}, ""},
	{"BuildSettings", readerLess, nil, "what the modules' configurations state of how they are built: read into the builds answer (reader.Builds), so no written query names it"},
	{"CompiledWith", readerLess, nil, "what each file is compiled with, read into the builds answer and into the builds of a call"},
	{"PackageBuilds", readerLess, nil, "whether the builds of a package check overflow, read into Op.overflowIn (reader.OverflowBuilds), so no written query names it"},
	{"DeclaredAddresses", readerLess, nil, "the addresses programs declare of themselves: read into the answer programAddresses (reader.ProgramAddresses), so no written query names it"},
	{"FeatureLinks", readerLess, nil, "what turns the features of the modules on: read when the generation is published, by link.PlaceStarts, and into the answers that ask which features a build has (featureset), so no written query names it"},
	{"Programs", readerLess, nil, "the programs the modules make; read when the generation is published, by link.PlaceStarts, by no code of memgraph"},
	{"Scripts", readerLess, nil, "the modules' scripts: read when the generation is published, by link.PlaceStarts, and into the answer packageScripts (reader.PackageFiles), so no written query names them"},
	{"Outputs", readerLess, nil, "where the modules are compiled to; read when the generation is published, by link.PlaceStarts, by no code of memgraph"},
	{"ManagerSettings", readerLess, nil, "what the modules' package managers are told: read when the generation is published, by link.PlaceStarts, and into the answer managerSettings, without the values (reader.PackageFiles), so no written query names it"},
	{"ModuleFacts", readerLess, nil, "a container struct whose tables are rows of their own records"},
	{"Profile", readerLess, nil, "what a language does where languages differ: read at load from the manifest's language and dialect tables into the languageProfile attributes of a file, which the GraphQL interface shows (Overview.languageProfile), so no written query names it"},
}

// checkHoldings checks the table against the model's record list and the names the written queries use: every
// record exactly one row, no row of another name, a held row's every name used by a query, every other row a note.
func checkHoldings(records []string, used map[string]bool) error {
	var errs []error
	rows := map[string]*recordHolding{}
	for i := range recordHoldings {
		r := &recordHoldings[i]
		if rows[r.Record] != nil {
			errs = append(errs, fmt.Errorf("S11: record %s has two rows", r.Record))
		}
		rows[r.Record] = r
	}
	want := map[string]bool{}
	for _, r := range records {
		want[r] = true
		if rows[r] == nil {
			errs = append(errs, fmt.Errorf("S11: model record %s has no row in the holding table", r))
		}
	}
	names := make([]string, 0, len(rows))
	for n := range rows {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		r := rows[n]
		switch {
		case !want[n]:
			errs = append(errs, fmt.Errorf("S11: row %s names no model record", n))
		case r.State == held && len(r.Names) == 0:
			errs = append(errs, fmt.Errorf("S11: held record %s names no family or field", n))
		case r.State == held:
			for _, x := range r.Names {
				if !used[x] {
					errs = append(errs, fmt.Errorf("S11: held record %s: %s is named by no written query", n, x))
				}
			}
		case r.State == notHeldYet || r.State == readerLess:
			if r.Note == "" || len(r.Names) > 0 {
				errs = append(errs, fmt.Errorf("S11: record %s: a row not held states its step or reason and no names", n))
			}
		default:
			errs = append(errs, fmt.Errorf("S11: record %s: no state", n))
		}
	}
	return errors.Join(errs...)
}
