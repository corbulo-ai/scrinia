package typescript

import "github.com/corbulo-ai/scrinia/internal/model"

// moduleFormat is a file's module system as Node decides it: the extension forces it,
// else the nearest package.json "type".
type moduleFormat uint8

const (
	formatNone    moduleFormat = iota // not forced by the extension
	formatESM                         // an ES module
	formatCJS                         // a CommonJS module
	formatUnknown                     // the nearest package.json does not parse
)

var formatNames = map[moduleFormat]string{formatNone: "none", formatESM: "esm", formatCJS: "cjs", formatUnknown: "unknown"}

// form is the syntactic form of one dependency a file states.
type form uint8

const (
	formImport           form = iota + 1 // import … from 'm', import 'm'
	formImportType                       // import type … from 'm' (erased)
	formImportRequire                    // import x = require('m')
	formExport                           // export … from 'm'
	formExportType                       // export type … from 'm' (erased)
	formRequire                          // require('m') (CommonJS, convention: whether require is the global is stage 2)
	formDynamicImport                    // import('m')
	formReferencePath                    // /// <reference path="…" />
	formReferenceTypes                   // /// <reference types="…" />
	formJSXRuntime                       // the JSX runtime module the configuration names: an implicit import of a file with JSX (jsx_runtime.go)
	formJSXRuntimePragma                 // the same, the file's @jsxImportSource or @jsxRuntime automatic pragma choosing the automatic runtime (Spec: the pragma's import source, or "")
	formRequireResolve                   // require.resolve('m'): the path of the module m resolves to, which nothing loads here (a module path handed to a loader: Temporal's workflowsPath)
)

var formNames = map[form]string{formImport: "import", formImportType: "import-type", formImportRequire: "import-require",
	formExport: "export", formExportType: "export-type", formRequire: "require", formDynamicImport: "dynamic-import",
	formReferencePath: "reference-path", formReferenceTypes: "reference-types", formJSXRuntime: "jsx-runtime",
	formJSXRuntimePragma: "jsx-runtime-pragma", formRequireResolve: "require-resolve"}

// typeOnly reports a form erased by every emitter: its target is a types-only dependency.
func (f form) typeOnly() bool {
	return f == formImportType || f == formExportType || f == formReferenceTypes || f == formReferencePath
}

// requireMode reports a form resolved with the "require" condition (CommonJS syntax).
func (f form) requireMode() bool {
	return f == formRequire || f == formImportRequire || f == formRequireResolve
}

// binding is one name a dependency binds: Imported is the member ("default", "*" for the namespace, "module" for
// the whole module value a require or import-equals binds, "..." for an object rest); Local is the binding (for a
// re-export, the exported name; "" for export *).
type binding struct {
	Imported, Local string
	TypeOnly        bool // a specifier marked type (import { type X })
}

// fact is one dependency a file states: its form, specifier and bindings.
type fact struct {
	Form     form
	Spec     string // the specifier, decoded; "" when Dynamic
	Dynamic  bool   // the specifier is an expression (open: named at run time)
	Bindings []binding
	Attrs    []attr // import attributes (with { type: 'json' })
	Start    uint32 // byte range of the statement or call
	End      uint32
	Line     uint32 // 1-based line of Start
	Row      uint16 // the construct row that recorded it
	Ambient  bool   // an import inside a declare module 'x' body: it binds names in that module's scope only
	Created  bool   // a require call of the require function made in place: createRequire(import.meta.url)('m')
	// Maker is, for a require call of a module-level const the module made its require function into
	// (const req = createRequire(__filename); req('m')), that const's name ("" for any other call)
	Maker string
}

// attr is one import attribute.
type attr struct{ Key, Value string }

// export is one name a file's ES export syntax declares (CommonJS exports and export surfaces are stage 2).
type export struct {
	Name     string // exported name ("default" for export default, "export=" for export =)
	Kind     string // function, class, variable, type, interface, enum, namespace, expression, assignment, local:<name>
	TypeOnly bool   // a type-only name (interface, type alias, a declare'd or type-marked export)
	Start    uint32
	End      uint32
	Line     uint32
	Row      uint16
}

// directive is a tool directive: a #! line, a triple-slash lib reference, a @ts- or @jsx pragma, a directive
// prologue string, or a generated-code tag.
type directive struct {
	Name, Value string
	Start, End  uint32
	Line        uint32
}

// gap is a syntax gap (U5): an ERROR or MISSING node, with the innermost statement holding it, whose facts are not
// recorded.
type gap struct {
	Start, End uint32
	Line       uint32
	Missing    string // the missing node's kind; "" for an ERROR node
	Statement  string // kind of the innermost statement holding the gap ("program" at the top level)
}

// header is what one file's syntax says that resolution needs: dialect, dependencies, ES export names,
// directives, syntax gaps, and the C heap its parse used.
type header struct {
	Dialect    model.DialectID
	Facts      []fact
	Exports    []export
	Directives []directive
	Gaps       []gap
	Ambients   []ambient        // declarations visible without an import (and top-level ones, global in a script)
	Types      []typeUse        // what the top-level declarations name in their types
	CJS        bool             // the top level uses CommonJS: module.exports, exports.x or require
	Rows       map[uint16]int64 // construct rows that fired
	TreeBytes  int64            // C heap the tree retained (measured, never stored)
	PeakBytes  int64            // C heap high-water mark of the parse (measured, never stored)
	ParseError string           // the file could not be parsed at all
}
