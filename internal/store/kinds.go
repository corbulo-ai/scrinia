package store

// Kind is a blob kind. Values are stored and never reused.
type Kind uint8

// Blob kinds.
const (
	KindInvalid         Kind = iota // zero value; never stored
	KindTypes                       // one build unit's resolve output (run cache): its language record, publish record, counters
	KindBody                        // one part of a build unit: files' declarations, bodies, the unit fragment
	KindManifest                    // one generation
	KindDirectory                   // one body part's directory: declarations, callables, postings, summary
	KindFragment                    // one translate sub-unit's output (run cache)
	KindDerived                     // reserved: per-unit derived facts (slices 4, 6)
	KindLinks                       // cross-function edges: a shard of one body part's outgoing, or of one source part's incoming into a unit; or a unit's field accessor sets
	KindCallLayer                   // one unit's call-layer portion (forward or reverse)
	KindIndex                       // one range part of the generation's value index
	KindProjectLinks                // reserved: cross-repository edges
	_                               // retired: the function summaries of the old derive across step
	KindPortion                     // a link unit's portions (method and value postings, node requests, index keys, values taken); a merged range part of one of them; or a node portion
	_                               // retired: the across facts of the old derive across step
	KindAcross                      // one body part's across facts (derive across): per body its SecAcross section
	KindAggregate                   // one unit's aggregate portion: counters over its own files and link rows
	_                               // retired: an insight record (the insight stage was removed)
	_                               // retired: an insight piece
	KindGenCallLayer                // the generation's call layer (a named record of the generation, written before its pointer is published)
	_                               // retired: the generation's graph index (nothing read it)
	KindGenReach                    // the generation's reach run (a named record of the generation, written before its pointer is published)
	KindGenWiring                   // the generation's wiring run (a named record of the generation, written before its pointer is published)
	KindGenSimilarity               // the generation's similarity layer (a named record of the generation, written before its pointer is published)
	KindGenBelow                    // the generation's below run (a named record of the generation, written before its pointer is published)
	KindGenNetwork                  // the generation's network run (a named record of the generation, written before its pointer is published)
	KindProjectManifest             // one project manifest: a project's repositories at their pinned generations and its module map (ProjectManifestRecord)
	KindExport                      // one build unit's export data (ExportRecord): what a sibling repository's resolve types its imports of the unit's package by
	KindGenLibraryCalls             // the generation's library-call facts (a named record of the generation, written before its pointer is published)
	KindGenAdvisories               // the generation's advisories (a named record of the generation, written before its pointer is published)
	KindGenCloser                   // the generation's closer run, read only: a generation published before the sync run (a named record of the generation, written before its pointer is published)
	KindUnitOutputs                 // a pack of unit outputs a generation's unit-output table names (unit_outputs.go): one SecUnitOutput per output
	KindGenSync                     // the generation's sync run (the closer run folded in; a named record of the generation, written before its pointer is published)
	KindGenPersist                  // the generation's persisted-data run (a named record of the generation, written before its pointer is published)
	KindGenValueFlow                // the generation's value flow (a named record of the generation, written before its pointer is published)
	KindGenStarts                   // the generation's program starts (a named record of the generation, written before its pointer is published)
)

var kindNames = [...]string{"invalid", "types", "body", "manifest", "directory", "fragment", "derived", "links",
	"call-layer", "index", "project-links", "retired", "portion", "retired", "across", "aggregate", "retired", "retired", "gen-call-layer", "retired", "gen-reach", "gen-wiring", "gen-similarity", "gen-below", "gen-network", "project-manifest", "export", "gen-library-calls", "gen-advisories", "gen-closer", "unit-outputs", "gen-sync", "gen-persist", "gen-value-flow", "gen-starts"}

func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "kind?"
}

// SectionKind is what a section holds. Values below SecLanguage are the store's and the model's; a language
// owns the values from SecLanguage up (their layout is covered by the language's version in the blob header).
type SectionKind uint16

// Section kinds.
const (
	SecInvalid           SectionKind = iota // zero value
	SecFile                                 // a model.FileFragment
	SecBody                                 // a model.Body
	SecUnit                                 // a model.UnitFragment
	SecPublish                              // a UnitRecord: what publication needs of a build unit
	SecManifest                             // a ManifestRecord
	SecSizes                                // a SizeRecord
	SecCensus                               // the discover census
	SecDerived                              // a model.Derived: one body's derived facts
	SecDerivedOf                            // a DerivedOf
	SecLink                                 // a model.TypeSurface: a unit's method sets for link
	SecLinks                                // a model.LinkTable
	SecLinkScan                             // a model.LinkScan
	SecLinkOutput                           // a LinkOutput
	SecUnitDir                              // a UnitDirectory
	SecCallLayer                            // a model.CallPortion
	SecGenIndex                             // a model.GenIndex
	_                                       // retired: the link summary code's summary section
	SecFieldSets                            // a model.FieldAccessorSets
	_                                       // retired: the link summary code's unit output
	_                                       // retired: the link summary code's wiring section
	_                                       // retired: the link summary code's concurrency section
	SecDerivedRecord                        // a DerivedRecord
	SecNoReturnScan                         // a NoReturnScan
	SecNoReturnExport                       // a model.NoReturnExport
	SecNoReturnPartFacts                    // a model.NoReturnPartFacts (key: the part's position)
	SecMethodPostings                       // a model.MethodPostings
	SecValuePostings                        // a model.ValuePostings
	SecNodeRequests                         // a model.NodeRequests
	SecNodePortion                          // a model.NodePortion
	SecTypeEscapes                          // a model.TypeEscapes
	SecAccessors                            // an AccessorOutput
	SecIndexKeys                            // a model.IndexKeys
	SecValuesTaken                          // a model.ValuesTaken
	SecCalls                                // a CallsOutput
	SecNodesOutput                          // a NodesOutput
	SecPortionDigests                       // a model.PortionDigests
	SecScanOutput                           // a ScanOutput
	SecLinkTables                           // a model.LinkOutputTables
	SecIncoming                             // an IncomingList
	_                                       // retired: the old step's function summary
	_                                       // retired: the old step's across facts
	_                                       // retired: the old step's dispatch node summary
	_                                       // retired: never stored (the digest portion is in SecAcrossOutput)
	_                                       // retired: the old step's unit output
	_                                       // retired: the old step's function cycle
	SecAcross                               // a model.AcrossFacts: one body's across facts (keyed like its body)
	SecAcrossOf                             // an AcrossOf: the body part an across blob derives
	SecAcrossOutput                         // an AcrossOutput: one derive across part unit's output
	SecAggregate                            // a model.AggregatePortion
	_                                       // retired: an InsightRecord of the removed insight stage
	_                                       // retired: an InsightPieces of the removed insight stage
	_                                       // retired: an EffectPiece of the removed insight stage
	_                                       // retired: an EdgePiece of the removed insight stage
	_                                       // retired: a CallsPiece of the removed insight stage
	_                                       // retired: a FunctionsPiece of the removed insight stage
	_                                       // retired: a KeyReadPiece of the removed insight stage
	_                                       // retired: a TestPiece of the removed insight stage
	SecLayoutPostings                       // a model.LayoutPostings
	SecConstPostings                        // a model.ConstPostings
	SecGenCallLayer                         // a model.CallLayer
	_                                       // retired: a graph index
	SecHierarchyPostings                    // a model.HierarchyPostings
	SecGenReach                             // a model.ReachRecord
	SecGenWiring                            // a model.WiringRecord
	SecGenSimilarity                        // a model.SimilarityRecord
	SecGenBelow                             // a model.BelowRecord
	SecGenNetwork                           // a model.NetworkRecord
	SecProjectManifest                      // a ProjectManifestRecord
	SecExport                               // an ExportRecord
	SecGenLibraryCalls                      // a model.LibraryCallRecord
	SecGenAdvisories                        // a model.AdvisoryRecord
	SecNames                                // the names a generation's sections are read by (names.go): text, not a table set; in its manifest
	SecGenCloser                            // a model.CloserRecord
	SecUnitOutput                           // one unit's output in a KindUnitOutputs pack: its bytes, verbatim
	SecGenSync                              // a model.SyncRecord
	SecGenPersist                           // a model.PersistRecord
	SecGenValueFlow                         // a model.ValueFlowRecord
	SecGenStarts                            // a model.StartRecord
	SecLanguage          SectionKind = 100  // first language-owned kind
)
