package store

import "github.com/corbulo-ai/scrinia/internal/model"

// RepoExports are every unit's exports, sorted by (package path, receiver, name, ordinal, unit).
type RepoExports struct {
	Path    []model.StrIx
	Recv    []model.StrIx
	Name    []model.StrIx
	Ord     []uint32
	Unit    []uint32 // row of the repository unit table
	Key     []model.KeyHash
	Kind    []model.DeclKind
	Sub     []uint8
	Params  []uint32
	Results []uint32
	Flags   []uint32
}

// RepoExportNames are the touched units' callables by the names their files' modules export them under
// (model.ScanExportNames), one row per (export, name), sorted by export row, then name: the members of a module's
// namespace object that are callables.
type RepoExportNames struct {
	Export []uint32 // row of RepoExports
	Name   []model.StrIx
}

// RepoTypes are the named types of the touched units' surfaces, sorted by (package, name), each with its methods and,
// an interface, whether its implementer set is closed (by its own method set).
type RepoTypes struct {
	Pkg       []model.StrIx
	Name      []model.StrIx   // the symbol's name, prefixed by its local owner ("f.pair")
	Decl      []model.KeyHash // its declaration key (ScanMethodSets.Decl)
	Flags     []model.SurfaceFlags
	Closed    []uint8        // an interface whose implementer set is closed
	Reason    []model.Reason // why an open set is open
	MethFirst []uint32
	MethCount []uint32
	ProtFirst []uint32 // first row of its protocols (RepoProtocols)
	ProtCount []uint32
	// BasePkg and BaseName are a class's extends base (ScanMethodSets.BasePkg; NoStr for none): a member its method
	// sets lack is read on through the base's (link's memberOf)
	BasePkg  []model.StrIx
	BaseName []model.StrIx
}

// RepoProtocols are named types' protocol rows (model.ScanProtocols): what an OpOverloadable op on a value of the
// type runs, by (op kind, sub-kind, member, target type), and the callable's symbol, resolved where it is called.
type RepoProtocols struct {
	Op     []model.OpKind
	Sub    []uint8
	Member []model.StrIx
	To     []model.KeyHash
	Pkg    []model.StrIx
	Recv   []model.StrIx
	Name   []model.StrIx
	Ord    []uint32
}

// RepoMethods are named types' methods: the method key (name, qualifier, signature) and the declaration a call
// dispatched to it reaches.
type RepoMethods struct {
	Name   []model.StrIx // method name, qualified by its package when unexported ("p.m")
	Sig    []model.KeyHash
	Shape  []model.MethodShape // the shapes its signature has
	Ptr    []uint8             // only in the pointer method set
	Unit   []uint32
	Key    []model.KeyHash
	Recv   []model.StrIx // the declaring receiver type, for names
	Method []model.StrIx // the declaring method name
	Tree   []model.StrIx // an interface method's signature tree (model.ScanMethodSets.Tree); NoStr otherwise
}

// RepoRecord is the lookup record a link unit (and the summary code, for a member unit) resolves names with: over
// the units of the paths its scan touches only. Built in memory, never stored.
type RepoRecord struct {
	Units       model.LinkUnits // the touched units in canonical order, then library and missing packages
	Exports     RepoExports
	ExportNames RepoExportNames // the names the modules of the touched units export their callables under
	Types       RepoTypes
	Methods     RepoMethods
	Protocols   RepoProtocols
	Modules     RepoModules // the module paths repository units declare under beyond their import paths
	Strings     model.Strings
}

// RepoModules are the module paths of the touched repository units other than their import paths (a member file of
// a language that names declarations by file, link's modules), each with its unit's row of Units.
type RepoModules struct {
	Path []model.StrIx
	Unit []uint32
}

// ScanOutput is one link scan unit's output (section SecScanOutput), a fixed head: the address of its scan (a
// KindPortion blob, section SecLinkScan holding the model.LinkScan), the scan's export and method-set digests (what
// the link keys of the units touching it hold), the digest of its callables' keys in unit-wide index order (what
// the calls keys of the units calling it hold) and its number of callables.
type ScanOutput struct {
	Scan          Addr
	Exports       model.KeyHash
	Methods       model.KeyHash
	Callables     model.KeyHash
	CallableCount uint32
}

// LinkOutput is one unit's link output (section SecLinkOutput), a fixed head: per body part its outgoing links
// shards and its directory blob, the address of its portion blob (KindPortion: method and value postings, node
// requests, index keys, values taken and their digests; its tables, model.LinkOutputTables; its incoming list,
// IncomingList), and its counters. Everything with a row per edge, callable or target unit is in the blob.
type LinkOutput struct {
	Parts     OutputParts
	Portions  Addr
	Aggregate Addr // its aggregate portion (KindAggregate)
	Counts    CounterRows
	Strings   model.Strings
}

// OutputParts are per body part of the unit its outgoing links shards and its directory blob.
type OutputParts struct {
	Links      []Addr   // every part's outgoing links shards, part by part, each part's in key order
	LinkShards []uint32 // per part: how many of Links are its shards (at least one)
	Directory  []Addr
}

// IncomingList is one link unit's incoming list (section SecIncoming of its portion blob), or, merged, the incoming
// directory: the incoming links blobs written into a target unit by a source unit, sorted by the target's key (the
// digest of its identity), then source in canonical unit order, part and shard. Units names the targets and sources.
type IncomingList struct {
	Key     []model.KeyHash // the target's incoming key
	Target  []uint32        // the target unit: a row of Units
	Source  []uint32        // the writing unit: a row of Units
	Part    []uint32        // the source unit's body part
	Shard   []uint32        // the shard of the (target, part)'s rows, in key order
	Addr    []Addr
	Units   model.LinkUnits
	Strings model.Strings
}

// UnitDirectory is one body part's directory (section SecUnitDir of a KindDirectory blob): the declarations of its
// files, its callables (with their unit-wide index), postings and summary counters. Content-addressed per part, so
// an edit rewrites the directory of the part it touches only.
type UnitDirectory struct {
	Head      UnitHead
	Decls     model.UnitDecls
	Callables model.DirCallables
	Postings  model.UnitPostings
	Summary   CoverageRows
	Strings   model.Strings
}

// AccessorOutput is one accessor group's output (section SecAccessors): per member unit, in the group's member order
// (the reader places them by its own group: a member's row in some run's units is no fact of the output), the
// address of its field accessor sets' blob, the address of the group's type-escape portion, and the sets' counters.
type AccessorOutput struct {
	FieldSets []Addr
	Escapes   Addr
	Counts    CounterRows
	Strings   model.Strings
}
