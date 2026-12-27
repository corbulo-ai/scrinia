package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Context rows this stage's code emits (stored in ConstructID: never renumber).
const (
	rImportTypeOnly   uint16 = 300 // import type … from: the whole statement is erased
	rImportSpecType   uint16 = 301 // import { type X }: one specifier is erased, the statement stays
	rExportTypeOnly   uint16 = 302 // export type { … } from
	rExportSpecType   uint16 = 303 // export { type X } from
	rExportAll        uint16 = 304 // export * from
	rExportDeclared   uint16 = 305 // export <declaration>: its declared names are exported
	rExportLocal      uint16 = 306 // export { a as b }: a local binding exported under a name
	rExportDefault    uint16 = 307 // export default <declaration or expression>: the name default
	rExportAssignment uint16 = 308 // export = v (TypeScript's CommonJS export)
	rPrologue         uint16 = 310 // a directive prologue string ("use strict", "use client")
	rReference        uint16 = 311 // a /// <reference …/> directive comment
	rRequireLiteral   uint16 = 312 // require('m'): a CommonJS dependency (convention until bindings check require)
	rRequireBinding   uint16 = 313 // const x = require('m') / { a } = require('m') / require('m').p at module level
	rRequireDynamic   uint16 = 314 // require(expr): the module is named at run time
	rImportLiteral    uint16 = 315 // import('m'): a dependency loaded when the call runs
	rImportDynamic    uint16 = 316 // import(expr): the module is named at run time
	rSyntaxGap        uint16 = 317 // an ERROR or MISSING node: a syntax gap limited to its statement
	rRequireResolve   uint16 = 318 // require.resolve('m'): the path of the module m resolves to (a module reference)
)

// rowsContexts: rows selected by an anonymous token or a shape of a kind, where it changes the meaning, and the syntax gap.
var rowsContexts = []row{
	contextRow(rImportTypeOnly, "import_statement", "type-only", []string{"type"}, inTyped, declOnly, none, stageNow),
	contextRow(rImportSpecType, "import_specifier", "type-only", []string{"type"}, inTyped, declOnly, none, stageNow),
	contextRow(rExportTypeOnly, "export_statement", "type-only", []string{"type"}, inTyped, declOnly, none, stageNow),
	contextRow(rExportSpecType, "export_specifier", "type-only", []string{"type"}, inTyped, declOnly, none, stageNow),
	contextRow(rExportAll, "export_statement", "export all", []string{"*"}, inAll, declOnly, none, stageNow),
	contextRow(rExportDeclared, "export_statement", "declaration", nil, inAll, declOnly, none, stageNow),
	contextRow(rExportLocal, "export_statement", "local binding", nil, inAll, declOnly, none, stageNow),
	contextRow(rExportDefault, "export_statement", "default", []string{"default"}, inAll, declOnly, none, stageNow),
	contextRow(rExportAssignment, "export_statement", "export assignment", []string{"="}, inTyped, declOnly, none, stageNow),
	contextRow(309, "export_statement", "global namespace (UMD)", []string{"as", "namespace"}, inTyped, declOnly, none, stageNow).declares(),
	contextRow(rPrologue, "expression_statement", "directive prologue", nil, inAll, declOnly, none, stageNow),
	contextRow(rReference, "comment", "triple-slash reference", nil, inAll, declOnly, none, stageNow),
	contextRow(rRequireLiteral, "call_expression", "require of a literal", nil, inAll, declOnly, none, stageNow),
	contextRow(rRequireBinding, "variable_declarator", "module-level require binding", nil, inAll, declOnly, none, stageNow),
	contextRow(rRequireDynamic, "call_expression", "require of an expression", nil, inAll, notMod, model.ReasonDynamicName, stageNow),
	contextRow(rImportLiteral, "import", "dynamic import of a literal", nil, inAll, declOnly, none, stageNow),
	contextRow(rImportDynamic, "import", "dynamic import of an expression", nil, inAll, notMod, model.ReasonDynamicName, stageNow),
	{Row: rowName(rSyntaxGap, "syntax gap", notMod, model.ReasonParseRecovery), grammars: inAll},
	contextRow(rRequireResolve, "call_expression", "require.resolve of a literal", nil, inAll, modeled, none, stageNow),
	contextRow(320, "for_in_statement", "in", []string{"in"}, inAll, modeled, none, stageBodies),
	contextRow(321, "for_in_statement", "of", []string{"of"}, inAll, modeled, none, stageBodies),
	contextRow(322, "for_in_statement", "for await", []string{"await", "of"}, inAll, modeled, none, stageBodies),
	contextRow(323, "lexical_declaration", "let", []string{"let"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(324, "lexical_declaration", "const", []string{"const"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(325, "variable_declaration", "var (hoisted)", []string{"var"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(328, "public_field_definition", "accessor", []string{"accessor"}, inTyped, modeled, none, stageDeclared).declares(),
	contextRow(329, "public_field_definition", "static", []string{"static"}, inTyped, modeled, none, stageDeclared).declares(),
	contextRow(330, "field_definition", "static", []string{"static"}, inJS, modeled, none, stageDeclared).declares(),
	contextRow(331, "method_definition", "get", []string{"get"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(332, "method_definition", "set", []string{"set"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(333, "method_definition", "static", []string{"static"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(334, "method_definition", "async", []string{"async"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(335, "method_definition", "generator", []string{"*"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(336, "function_declaration", "async", []string{"async"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(337, "function_expression", "async", []string{"async"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(338, "arrow_function", "async", []string{"async"}, inAll, modeled, none, stageDeclared).declares(),
	contextRow(339, "unary_expression", "typeof", []string{"typeof"}, inAll, modeled, none, stageBodies),
	contextRow(340, "unary_expression", "void", []string{"void"}, inAll, modeled, none, stageBodies),
	contextRow(341, "unary_expression", "delete", []string{"delete"}, inAll, modeled, none, stageBodies),
	contextRow(342, "binary_expression", "logical && ||", []string{"&&", "||"}, inAll, modeled, none, stageBodies),
	contextRow(343, "binary_expression", "nullish ??", []string{"??"}, inAll, modeled, none, stageBodies),
	contextRow(344, "binary_expression", "loose equality == !=", []string{"==", "!="}, inAll, modeled, none, stageBodies),
	contextRow(345, "binary_expression", "instanceof", []string{"instanceof"}, inAll, modeled, none, stageBodies),
	contextRow(346, "binary_expression", "in", []string{"in"}, inAll, modeled, none, stageBodies),
	contextRow(347, "augmented_assignment_expression", "logical assignment &&= ||= ??=", []string{"&&=", "||=", "??="}, inAll, modeled, none, stageBodies),
	contextRow(348, "yield_expression", "delegate yield*", []string{"*"}, inAll, modeled, none, stageBodies),
	contextRow(349, "meta_property", "new.target", []string{"target"}, inAll, notMod, model.ReasonUnsupportedConstruct, stageBodies),
	contextRow(350, "meta_property", "import.meta", []string{"meta"}, inAll, modeled, none, stageCatalogue),
	contextRow(351, "ambient_declaration", "declare", []string{"declare"}, inTyped, declOnly, none, stageNow).declares(),
	contextRow(rJSXRuntimeImport, "jsx_element", "implicit import of the JSX runtime", nil, inJSX, declOnly, none, stageNow),
}

// rowName is the translate row of a construct that is no grammar kind.
func rowName(no uint16, name string, st translate.Status, r model.Reason) translate.Row {
	return translate.Row{No: no, Name: name, Status: st, Reason: r}
}
