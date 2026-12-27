package golang

import "github.com/corbulo-ai/scrinia/internal/model"

// resolveRecord is the result of one resolve unit, stored as the typesRecord section of its types blob.
type resolveRecord struct {
	ImportPath string             // import path (x_test for an external test package)
	Dir        string             // package directory
	Variant    string             // prod, test or xtest
	Config     string             // configuration
	Context    bool               // checked as the context of an importer's configuration
	Package    string             // package name
	GoVersion  string             // language version it was checked at
	Files      []string           // files checked
	Owned      []string           // files whose facts come from this unit
	Imports    []importRecord     // resolution of every import
	Errors     []typeError        // syntax and type errors
	CgoStd     bool               // a cgo configuration typed with the cgo-off standard library (S1-11)
	NoStd      bool               // the artifact holds no standard library for this platform
	ExportData []byte             // types-only export data, position-free
	ExportHash string             // SHA-256 of ExportData: what importers' keys use
	Translate  *stats             // translation counters of the unit's owned files
	Surface    *model.TypeSurface // the unit's type surface for link
	// Library are the held library functions and methods the unit's code uses (the demand list), sorted and
	// distinct; none for a library unit
	Library []libraryUse
}

// libraryUse is one held library callable a repository unit's code uses: its library module version, package, receiver
// type name ("" for a function) and name.
type libraryUse struct {
	Module, Version, Hash, Pkg, Recv, Name string
	// Config is the configuration of the library unit the check loads, which is not the using unit's when one unit
	// serves both (unitFor: a unit is made once for every configuration its files are the same under).
	Config string
}

type importRecord struct {
	Path   string // import path
	Kind   string // std, unit, cgo, unsafe, unresolved
	Unit   string // providing unit's import path and configuration
	Basis  string // evidence
	Compl  string // completeness
	Reason string // why unresolved
	Detail string // what was tried
}

type typeError struct {
	File    string // file
	Offset  int    // byte offset in the file
	Soft    bool   // the type checker could continue normally
	Syntax  bool
	Message string // the error text
}
