package model

// AdvisoryRecord is the generation's advisories: each advisory of the run's OSV report (the dependency
// advisory lane's osv-scanner report over the checkout's lockfiles) against a locked dependency version, stored as a
// fact on the library code it names — the affected callables where the advisory names symbols (Go's
// ecosystem_specific.imports[].symbols: their declarations, L3), the library units of the package it names whole, or of
// the module when it names no package — and the repository's calls that reach it through their library summaries. A target the generation does not hold (its package is not a unit, its symbol is not declared, the
// version is not held) is a row with no unit and the reason, never dropped. Advisory rows are in the report's order
// (ecosystem, package, version, first id); every child row names its advisory row; target rows are sorted by
// (Advisory, Package, Symbol, Unit).
type AdvisoryRecord struct {
	Head AdvisoryHead // its size, or that the run failed
	// advisories
	Ecosystem        []StrIx // the OSV ecosystem ("Go")
	Module           []StrIx // the dependency as the library units name it (UnitTable.Library.Module; "std" for Go's stdlib)
	Version          []StrIx // its version as the library units name it ("v1.5.1"; "go1.22.5" for Go's stdlib)
	Severity         []StrIx // the highest CVSS base score of the advisory's records; NoStr when none scores it
	DatabaseSeverity []StrIx // a GitHub advisory severity a record states (LOW, MODERATE, HIGH, CRITICAL); NoStr when none
	// child tables
	Names   AdvisoryNames   // ids, aliases and fixed versions
	Targets AdvisoryTargets // where the advisory sits in the generation
	Reach   AdvisoryReach   // the repository's calls that reach a target, or may
	Strings Strings         // the record's strings; on an Absent record, what failed: its one string
}

// AdvisoryHead states the record's size, or that the run failed.
type AdvisoryHead struct {
	Advisories uint32 // advisory rows
	Absent     Reason // why the run failed alone at publication; ReasonInvalid when it succeeded
}

// AdvisoryNameKind is what an advisory's name row is.
type AdvisoryNameKind uint8

// Advisory name kinds.
const (
	AdvisoryNameInvalid AdvisoryNameKind = iota // zero value; never stored
	AdvisoryNameID                              // a record id of the advisory (OSV joins aliasing records into one advisory)
	AdvisoryNameAlias                           // an alias of its records that is not one of its ids (CVE, GHSA, …)
	AdvisoryNameFixed                           // a version its records' ranges name as fixing it
)

// AdvisoryNames are an advisory's ids, aliases and fixed versions, in the report's order within each kind.
type AdvisoryNames struct {
	Advisory []uint32           // the advisory row
	Kind     []AdvisoryNameKind // an id, an alias or a fixed version
	Name     []StrIx            // the name or version
}

// AdvisoryTargetKind is what an advisory names in a dependency.
type AdvisoryTargetKind uint8

// Advisory target kinds.
const (
	AdvisoryTargetInvalid  AdvisoryTargetKind = iota // zero value; never stored
	AdvisoryTargetModule                             // the advisory names no package: every unit of the module version
	AdvisoryTargetPackage                            // a package named whole (an import with no symbol): its units
	AdvisoryTargetCallable                           // a symbol ("F", "T.M") of a package: the callable of each unit declaring it
)

// AdvisoryTargets are where each advisory sits: a callable's declaration (Unit and Callable), a library unit (Unit),
// or nothing the generation holds (Unit NoIndex, with Reason: MissingDependency when the version is not held,
// LibraryBodyNotImported when its package is not a unit (no repository code imports it), Configuration when no unit of
// the package declares the symbol).
type AdvisoryTargets struct {
	Advisory []uint32             // the advisory row
	Kind     []AdvisoryTargetKind // a module, a package or a callable
	Package  []StrIx              // the import path; NoStr for a module target
	Symbol   []StrIx              // the symbol as OSV names it; NoStr for a module or package target
	Unit     []uint32             `none:"index"` // a row of the manifest's unit table (origin library); NoIndex when the generation holds none
	Callable []KeyHash            // the callable's declaration key (a callable target declared); zero otherwise
	Reason   []Reason             // why the generation holds no such target; ReasonInvalid when Unit is set
}

// AdvisoryReach are the repository's call sites into library code that reach an advisory's target:
// Reached when the call's callee is an affected callable, or its library summary followed one; open (Reached false)
// when only the summary's named calls include one, or the advisory names the callee's package (or module) as a whole.
// Rows are sorted by (Advisory, Unit, Callable, Op).
type AdvisoryReach struct {
	Advisory []uint32  // the advisory row
	Unit     []uint32  // the calling callable's unit (origin repository)
	Callable []KeyHash // the calling callable
	Op       []OpIx    // the call op
	Reached  []uint8   // 1: reached; 0: possibly reached (open)
	Via      []StrIx   // the affected callable or package the call's summary meets ("<package>.<name>", or the package)
}
