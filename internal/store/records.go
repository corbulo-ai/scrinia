package store

import "github.com/corbulo-ai/scrinia/internal/model"

// UnitRecord is what publication needs of one build unit (section SecPublish of its types blob): its identity,
// its parts, and its rows of the generation-wide tables, each sorted as the tables are.
type UnitRecord struct {
	Head      UnitHead
	Parts     PartRows
	Files     FileRows
	Callables CallableRows
	Decls     DeclRows
	Coverage  CoverageRows
	External  ExternalImports
	Imports   ImportRows
	// NotImported are the import paths only the library unit's code not imported uses (a body the slice
	// did not select, an initialisation not imported), sorted: their packages are not planned, so the generation
	// holds none of their code; empty for a repository unit.
	NotImported []model.StrIx
	Generated   model.GeneratedFrom
	Failed      FailedRows
	Export      ExportRef // the unit's export data blob (KindExport), settled like its parts; zero when none
	Strings     model.Strings
}

// GeneratedTable is every generated-from row of the generation (in the manifest), in unit and file order.
type GeneratedTable struct {
	Unit   []uint32
	File   []uint32 // the generated file's ordinal in its unit
	Input  []model.StrIx
	Basis  []model.Basis
	Compl  []model.Completeness
	Reason []model.Reason
}

// ExternalTable is every unit's external imports (in the manifest), in unit and path order: the module row each
// belongs to (NoIndex when none) and why it is Open.
type ExternalTable struct {
	Unit   []uint32
	Path   []model.StrIx
	Dep    []uint32 `none:"index"` // row of ManifestRecord.Modules; NoIndex when none
	Compl  []model.Completeness
	Reason []model.Reason
}

// ImportRows are the repository build units holding the declarations this unit's code names from outside its own
// files, by identity (the unit table's sort key: import path, configuration, variant, directory), sorted and
// without the unit itself: for each unit it imports, the units owning that unit's files, and the units owning the
// files it selects but does not own (a test variant's package files, a file an earlier configuration owns). Set by
// the language's resolve plan.
type ImportRows struct {
	ImportPath []model.StrIx
	Config     []model.StrIx
	Variant    []model.StrIx
	Dir        []model.StrIx
}

// ExternalImports are the unit's imports resolved outside the repository's wired code, sorted by
// path: a package of a dependency (served by the stub artifact or by nothing), a vendored package, a module of the
// checkout no requirement of the unit's module wires, and the standard library at another release than the
// artifact's. Each names the module it belongs to at the unit's selected version, or why there is none.
type ExternalImports struct {
	Path []model.StrIx // import path
	// Module, Exact and Required are the stub's standing: Module the stub's path@version (the version the package's
	// declarations were read at), NoStr when no stub serves the import; Exact how that version stands to the
	// required one (StubExact, StubSameMajor, StubOther); Required the version the unit's module requires, NoStr
	// when it requires none.
	Module   []model.StrIx
	Exact    []uint8
	Required []model.StrIx
	// DepKind is the kind of the module row the import belongs to (ModuleInvalid when none); a repository module is
	// named by DepManifest, a dependency by DepEcosystem, DepName, DepVersion (NoStr when not selected) and
	// DepLocation (NoStr for a registry dependency).
	DepKind      []model.ModuleKind
	DepManifest  []model.StrIx
	DepEcosystem []model.StrIx
	DepName      []model.StrIx
	DepVersion   []model.StrIx
	DepLocation  []model.StrIx
	// Compl and Reason: Exact when the module's requirement selects the version exactly; Open with the selection's
	// reason, or ReasonUndeclaredDependency when no requirement of the unit's module covers the import (the build
	// tool would refuse it).
	Compl  []model.Completeness
	Reason []model.Reason
}

// How a stub's version stands to the version the unit's module requires (ExternalImports.Exact).
const (
	// StubOther: another major line, or the module requires no version: facts Open (StubVersion).
	StubOther uint8 = iota
	// StubExact: the stub is of the required version.
	StubExact
	// StubSameMajor: another version of the required major line: a catalogue rule of the callee is applied and its
	// rows marked (model.LibVersionAssumed); a callee with no rule is Open (StubVersion), unless
	// it is of the language's own library, which keeps its functions through a major line.
	StubSameMajor
)

// UnitHead identifies a build unit.
type UnitHead struct {
	ImportPath model.StrIx // the package's identity (model.PackageID): its import path, with its directory when shared
	Config     model.StrIx // configuration
	Variant    model.StrIx // variant (prod, test, xtest)
	Name       model.StrIx // package name
	Dir        model.StrIx // directory of its files (two modules may declare one import path)
	Lang       uint16      // language id
	Module     model.StrIx // the manifest of the repository module the unit belongs to; NoStr when none
	// Origin is where the unit's code comes from; for CodeOriginLibrary, Library names the dependency
	// version the slice was imported from, for CodeOriginRepository every field of Library is NoStr.
	Origin  model.CodeOrigin
	Library LibraryRef
}

// LibraryRef names the dependency version a library unit was imported from: its ecosystem as its language names it
// ("go"), its module, the locked version and the lock's content hash the fetched source was checked against.
type LibraryRef struct {
	Ecosystem, Module, Version, Hash model.StrIx
}

// PartRows are a unit's parts in order: each a KindBody blob cached as a run sub-unit until published.
type PartRows struct {
	Addr []Addr   // content address
	Key  []Addr   // run-cache key of the part's sub-unit
	Size []uint64 // bytes
}

// FileRows are the unit's owned files, in the order the language gives them; a file's ordinal is its row.
type FileRows struct {
	Path     []model.StrIx
	Part     []uint32 // the unit's part holding the file
	Class    []model.CodeClass
	Size     []uint32
	Content  []model.Hash
	Lines    []uint32
	NonBlank []uint32
	// Dialect is the name of the dialect of its language the file's content says it is written in
	// (lang.UnitFile.Dialect), "" where it says none. Empty in a record written before dialects were recorded.
	Dialect []model.StrIx
}

// CallableRows are the unit's callables with bodies, sorted by name.
type CallableRows struct {
	Name []model.StrIx // the callable's name in its unit ("f", "T.M", "f.func1", "p.go.init#1", "init:p.go")
	File []uint32      // file ordinal
	Row  []uint32      // row of the file fragment's Callables table: the body section's key
	Part []uint32      // the unit's part
	Line []uint32      // 1-based line of the callable's start
}

// DeclRows are the unit's declarations by stable key, sorted by key.
type DeclRows struct {
	Key  []model.KeyHash
	File []uint32 // file ordinal
	Decl []uint32 // row of the file fragment's Decls table
}

// CoverageRows are the unit's coverage counters by label.
type CoverageRows struct {
	Label []model.StrIx
	N     []int64
}

// ManifestRecord is one generation (the KindManifest blob's one section).
type ManifestRecord struct {
	Head      ManifestHead
	Units     UnitTable
	Parts     PartTable
	In        InTable
	Links     LinkShardTable
	Rev       LinkShardTable // every unit's reverse call-layer shards (UnitTable.RevFirst, RevCount)
	Index     RangeTable     // the value index's range parts (KindIndex, SecGenIndex)
	Consts    RangeTable     // the constant postings' range parts (KindPortion, SecConstPostings), by type key
	Generated GeneratedTable // every generated file with the input it was generated from
	External  ExternalTable  // every unit's external imports with the module row each belongs to
	// Modules are the repository's modules and the dependency versions they build with, Requirements what each
	// repository module requires: the languages' module portions, merged (mergeModules).
	Modules      model.Modules
	Requirements model.Requirements
	// Build is how the modules' configurations say they are compiled and tested, Compiled what each file is compiled
	// with
	Build        model.BuildSettings
	Packages     model.PackageBuilds
	Programs     model.Programs          // what the modules make
	Features     model.FeatureLinks      // what turns the modules' features on
	Addresses    model.DeclaredAddresses // the addresses programs declare of themselves
	Compiled     model.CompiledWith
	Scripts      model.Scripts         // the commands the modules' manifests name
	Outputs      model.Outputs         // where the modules' configurations write what they compile
	Settings     model.ManagerSettings // what the package managers' files say of the scripts they run
	NodeRanges   RangeTable            // the node range parts (KindPortion, SecNodePortion), by node-request key
	Layouts      RangeTable            // the layout postings' range parts (KindPortion, SecLayoutPostings), by type key
	Hierarchy    RangeTable            // the hierarchy postings' range parts (KindPortion, SecHierarchyPostings), by declaration key
	Values       RangeTable            // the value postings' range parts (KindPortion, SecValuePostings), by posting key: the value sets the fallback nodes select from
	Files        FileTable
	Scope        ScopeTable // the scope the run read the checkout under (FileTable.Scope, ScopeEntry)
	Entries      EntryTable // every entry of the generation: the parts' entry portions, merged
	Makers       MakerTable // per callable handed a router, the wiring item that made it: the parts' portions, merged
	Coverage     CoverageTable
	UnitCoverage UnitCoverageTable
	Failures     FailureTable // every run unit that failed alone
	// Languages names the run's languages and formats (UnitTable.Lang, FileTable.Lang): a reader names a language
	// without the language packages that declare its id (languages.go).
	Languages LanguageTable
	// Dialects are the dialects the run's languages declare a profile for (FileTable.Dialect names a row).
	Dialects DialectTable
	// Aggregate is the generation aggregate: the fold of every unit's aggregate portion (UnitTable.Aggregate), rows
	// of one key summed. A unit whose portion is absent (UnitTable.AggregateAbsent) is not in it.
	Aggregate GenerationAggregate
	Strings   model.Strings
}

// GenerationAggregate is the fold of the units' aggregate portions: their counter tables with the rows of one key
// summed, each sorted by its key columns with one row per key.
type GenerationAggregate struct {
	Files  model.AggregateFiles
	Calls  model.CallCensus
	Counts model.AggregateCounts // the units' fixed counts, summed
	Demand model.Demand          // the units' demanded library callees, sites summed
}

// UnitCoverageTable is each unit's coverage (not-modeled records by reason, failures, truncations, …): the
// per-scope profile readers gate on, by unit number.
type UnitCoverageTable struct {
	Unit  []uint32
	Label []model.StrIx
	N     []int64
}

// ManifestHead identifies a generation and the blobs it needs beside the parts.
type ManifestHead struct {
	Project    model.StrIx
	Repository model.StrIx
	Commit     model.StrIx
	Format     uint16 // FormatVersion that wrote it
	Model      uint32 // model.ModelVersion
	Indexed    uint32 // files the census indexed (the next generation's sharp-drop and empty-census guard reads it)
}

// UnitTable has one row per published build unit, sorted by import path, configuration, variant; a row number is
// the unit number of refs in this generation.
type UnitTable struct {
	ImportPath []model.StrIx
	Config     []model.StrIx
	Variant    []model.StrIx
	Dir        []model.StrIx
	Lang       []uint16
	Module     []uint32 `none:"index"` // the unit's repository module: a row of ManifestRecord.Modules; NoIndex when none
	// Origin and Library: the unit's origin (UnitHead.Origin) and, for a library unit, the dependency version it was
	// imported from (NoStr columns for a repository unit).
	Origin    []model.CodeOrigin
	Library   []LibraryRef
	PartFirst []uint32 // first row of the unit's parts in PartTable
	PartCount []uint32
	Files     []uint32
	Callables []uint32
	Bytes     []uint64 // bytes of the unit's parts
	CallFwd   []Addr   // the unit's forward call-layer portion
	RevFirst  []uint32 // the unit's reverse call-layer shards: its first row of ManifestRecord.Rev
	RevCount  []uint32
	// CallAbsent is why the unit's call-layer portions are absent (its link or its calls unit failed: its callables'
	// callers and callees read Absent with this reason); ReasonInvalid when they exist.
	CallAbsent []model.Reason
	// Nodes is the unit's node portion (the nodes of the repository interfaces it declares, KindPortion,
	// SecNodePortion), zero when it declares none; NodesAbsent why it is absent (its nodes unit failed: its nodes read
	// Open with this reason and no candidates), ReasonInvalid when it exists or it declares none.
	Nodes       []Addr
	NodesAbsent []model.Reason
	// LinkAbsent is why the unit's link facts are absent (its link scan or link unit failed: its parts have no
	// links or directory blobs and it has no call-layer portions; reads of them return an *AbsentError);
	// ReasonInvalid when they exist.
	LinkAbsent []model.Reason
	// FieldSets is the unit's field accessor sets' blob (section SecFieldSets of a KindLinks blob); FieldSetsAbsent
	// why it is absent (its accessor unit failed: every set reads Absent with this reason), ReasonInvalid when it
	// exists.
	FieldSets       []Addr
	FieldSetsAbsent []model.Reason
	// Aggregate is the unit's aggregate portion (KindAggregate, SecAggregate: counters over its own files and link
	// rows); AggregateAbsent why it is absent (its link scan or link unit failed: its counters are unknown, never
	// zero), ReasonInvalid when it exists.
	Aggregate       []Addr
	AggregateAbsent []model.Reason
	// Export is the unit's export data blob (KindExport, SecExport); zero when the language publishes none for it
	// (a test variant, a unit that does not type-check, a language without export data).
	Export []Addr
}

// PartTable lists every part of the generation, unit by unit, with the derived blob of each.
type PartTable struct {
	Addr    []Addr
	Size    []uint64
	Unit    []uint32
	Derived []Addr // the part's KindDerived blob; zero when its derive part failed
	// DerivedAbsent is, per part, why its derived facts are absent (its derive part failed: every body's facts
	// read Absent with this reason); ReasonInvalid when the blob exists.
	DerivedAbsent []model.Reason
	// LinkFirst and LinkCount are the part's outgoing KindLinks shards: a run of ManifestRecord.Links, in key order.
	LinkFirst []uint32
	LinkCount []uint32
	Directory []Addr // the part's KindDirectory blob
	Across    []Addr // the part's KindAcross blob; zero when its derive across unit failed
	// AcrossAbsent is, per part, why its across facts are absent (its derive across unit failed: every body's facts
	// read Absent with this reason); ReasonInvalid when the blob exists.
	AcrossAbsent []model.Reason
}

// InTable lists the incoming links blobs: rows whose other end is in Target, produced by Part of unit Source,
// sorted by target unit then source.
type InTable struct {
	Target []uint32
	Source []uint32
	Part   []uint32 // the source unit's part (local index)
	Shard  []uint32 // the shard of the (target, source part)'s rows, in key order
	Addr   []Addr
}

// LinkShardTable lists shards: the outgoing links shards of every part (PartTable.LinkFirst, LinkCount), or the
// reverse call-layer shards of every unit (UnitTable.RevFirst, RevCount).
type LinkShardTable struct {
	Addr []Addr
}

// RangeTable lists the range parts of a merged structure in key order, each with its key range (KeyRange: the keys
// whose first Depth bits are Prefix's), so a reader finds a key's part by binary search. A part whose unit failed has
// a zero address and its reason in Absent (a lookup of a key in it is Absent, never "no rows").
type RangeTable struct {
	Addr   []Addr
	Prefix []model.KeyHash
	Depth  []uint8
	Absent []model.Reason
}

// DerivedRecord is a derive part unit's output: its derived blob (cached as a Publish sub-unit until published)
// and its counters for the report.
type DerivedRecord struct {
	Head    DerivedRef
	Counts  CounterRows
	Strings model.Strings
}

// DerivedOf is the first section of a derived blob: the body part whose facts it holds.
type DerivedOf struct {
	Part Addr
}

// DerivedRef names a derived blob: its address and its run-cache key. A derive part that failed has none: Absent
// is the failure's reason (ReasonInvalid when the blob exists).
type DerivedRef struct {
	Addr   Addr
	Key    Addr
	Absent model.Reason
}

// CoverageTable is the generation's coverage report (ST5) by step and label.
type CoverageTable struct {
	Stage []model.Stage
	Label []model.StrIx
	N     []int64
}

// FileTable is every file of the census, sorted by path, then unit (in the manifest: the generation path table): a
// published file once per unit owning it, every other file once with Unit, Part and File NoIndex — skipped (Skip
// says why) or indexed but unpublished (Skip SkipIndexed: its unit failed; the failure table names it).
type FileTable struct {
	Path     []model.StrIx
	Unit     []uint32
	Part     []uint32 // row of PartTable
	File     []uint32 // the file's ordinal in its unit: the key of its sections
	Skip     []model.FileSkip
	Lang     []model.LanguageID // the language or format that claims it; 0 for none
	Class    []model.CodeClass
	Size     []uint32
	Content  []model.Hash
	Lines    []uint32
	NonBlank []uint32
	// Scope is what the run's scope says the file is, and ScopeEntry the row of ManifestRecord.Scope that decided it
	// (NoIndex: no entry names the file).
	Scope      []model.FileScope
	ScopeEntry []uint32 `none:"index"`
	// Conventions: the roles each file's path states by convention (discover.RoleConventions); RolesStated: 1 where
	// the generation records them, 0 in one written before (whose column reads zero).
	Conventions []model.FileRoles
	RolesStated uint8
	// Dialect is the row of ManifestRecord.Dialects of the dialect the file is written in, where its language
	// declares dialects and the file's content or its path says which (lang.Dialects); NoIndex for every other
	// file, whose profile is its language's (a header compiled as each file including it is; a file whose content
	// admits several; a file of a language of one dialect). Empty in a generation written before dialects were
	// recorded.
	Dialect []uint32 `none:"index"`
	Strings model.Strings
}

// SizeRecord counts stored bytes, for the report: per blob kind (raw, and compressed with flate at level 1 as the
// durable-storage estimate) and per section column. What a unit wrote in its run is not here: a unit's output is a
// function of its inputs (run.Unit.Wrote reports the writes).
type SizeRecord struct {
	Blobs   SizeBlobRows
	Columns SizeColumnRows
	Strings model.Strings
}

// SizeBlobRows count blobs by kind.
type SizeBlobRows struct {
	Kind  []Kind
	Count []uint64
	Raw   []uint64
	Flate []uint64
	Max   []uint64
}

// SizeColumnRows count rows and bytes per stored column (Body.Ops.Site, …).
type SizeColumnRows struct {
	Name  []model.StrIx
	Rows  []uint64
	Bytes []uint64
}
