package typescript

// Row numbers the code of this stage emits (stored in ConstructID: never renumber).
const (
	rProgram             uint16 = 1
	rComment             uint16 = 2
	rHashBang            uint16 = 3
	rImportStatement     uint16 = 5
	rImportClause        uint16 = 6
	rNamedImports        uint16 = 7
	rImportSpecifier     uint16 = 8
	rNamespaceImport     uint16 = 9
	rImportAttribute     uint16 = 10
	rImportRequireClause uint16 = 11
	rExportStatement     uint16 = 14
	rExportClause        uint16 = 15
	rExportSpecifier     uint16 = 16
	rNamespaceExport     uint16 = 17
)

// rowsModule: the module, its trivia and directives, imports and exports (LANG2 §2.2 groups Module, Imports,
// Exports). Import and export statements are declarations (D11 DeclImport, D12 exported names); the dynamic
// import() is a call (stage 3).
var rowsModule = []row{
	kindRow(rProgram, "program", inAll, declOnly, none, stageNow),
	kindRow(rComment, "comment", inAll, declOnly, none, stageNow),
	kindRow(rHashBang, "hash_bang_line", inAll, declOnly, none, stageNow),
	kindRow(4, "html_comment", inAll, declOnly, none, stageBodies),
	kindRow(rImportStatement, "import_statement", inAll, declOnly, none, stageNow),
	kindRow(rImportClause, "import_clause", inAll, declOnly, none, stageNow),
	kindRow(rNamedImports, "named_imports", inAll, declOnly, none, stageNow),
	kindRow(rImportSpecifier, "import_specifier", inAll, declOnly, none, stageNow),
	kindRow(rNamespaceImport, "namespace_import", inAll, declOnly, none, stageNow),
	kindRow(rImportAttribute, "import_attribute", inAll, declOnly, none, stageNow),
	kindRow(rImportRequireClause, "import_require_clause", inTyped, declOnly, none, stageNow),
	kindRow(12, "import_alias", inTyped, declOnly, none, stageNow).declares(),
	kindRow(13, "import", inAll, modeled, none, stageBodies),
	kindRow(rExportStatement, "export_statement", inAll, declOnly, none, stageNow),
	kindRow(rExportClause, "export_clause", inAll, declOnly, none, stageNow),
	kindRow(rExportSpecifier, "export_specifier", inAll, declOnly, none, stageNow),
	kindRow(rNamespaceExport, "namespace_export", inAll, declOnly, none, stageNow),
}

// rowsDecls: callables, signatures, classes, type declarations, variables and parameters.
var rowsDecls = []row{
	kindRow(20, "function_declaration", inAll, modeled, none, stageDeclared).declares(),
	kindRow(21, "generator_function_declaration", inAll, modeled, none, stageDeclared).declares(),
	kindRow(22, "function_expression", inAll, modeled, none, stageDeclared).declares(),
	kindRow(23, "generator_function", inAll, modeled, none, stageDeclared).declares(),
	kindRow(24, "arrow_function", inAll, modeled, none, stageDeclared).declares(),
	kindRow(25, "method_definition", inAll, modeled, none, stageDeclared).declares(),
	kindRow(26, "class_static_block", inAll, modeled, none, stageDeclared).declares(),
	kindRow(30, "function_signature", inTyped, declOnly, none, stageNow).declares(),
	kindRow(31, "method_signature", inTyped, declOnly, none, stageNow).declares(),
	kindRow(32, "abstract_method_signature", inTyped, declOnly, none, stageNow).declares(),
	kindRow(33, "call_signature", inTyped, declOnly, none, stageNow).declares(),
	kindRow(34, "construct_signature", inTyped, declOnly, none, stageNow).declares(),
	kindRow(35, "index_signature", inTyped, declOnly, none, stageNow).declares(),
	kindRow(36, "property_signature", inTyped, declOnly, none, stageNow).declares(),
	kindRow(40, "class_declaration", inAll, modeled, none, stageDeclared).declares(),
	kindRow(41, "abstract_class_declaration", inTyped, modeled, none, stageDeclared).declares(),
	kindRow(42, "class", inAll, modeled, none, stageDeclared).declares(),
	kindRow(43, "class_body", inAll, modeled, none, stageDeclared).declares(),
	kindRow(44, "class_heritage", inAll, declOnly, none, stageNow).declares(),
	kindRow(45, "extends_clause", inTyped, declOnly, none, stageNow).declares(),
	kindRow(46, "implements_clause", inTyped, declOnly, none, stageNow).declares(),
	kindRow(47, "public_field_definition", inTyped, modeled, none, stageDeclared).declares(),
	kindRow(48, "field_definition", inJS, modeled, none, stageDeclared).declares(),
	kindRow(49, "decorator", inAll, modeled, none, stageDeclared).declares(),
	kindRow(50, "accessibility_modifier", inTyped, declOnly, none, stageNow).declares(),
	kindRow(51, "override_modifier", inTyped, declOnly, none, stageNow).declares(),
	kindRow(55, "interface_declaration", inTyped, declOnly, none, stageNow).declares(),
	kindRow(56, "interface_body", inTyped, declOnly, none, stageNow).declares(),
	kindRow(57, "extends_type_clause", inTyped, declOnly, none, stageNow).declares(),
	kindRow(58, "type_alias_declaration", inTyped, declOnly, none, stageNow).declares(),
	kindRow(59, "enum_declaration", inTyped, modeled, none, stageDeclared).declares(),
	kindRow(60, "enum_body", inTyped, modeled, none, stageDeclared).declares(),
	kindRow(61, "enum_assignment", inTyped, modeled, none, stageDeclared).declares(),
	kindRow(62, "internal_module", inTyped, modeled, none, stageDeclared).declares(),
	kindRow(63, "module", inTyped, declOnly, none, stageNow).declares(),
	kindRow(64, "ambient_declaration", inTyped, declOnly, none, stageNow).declares(),
	kindRow(68, "lexical_declaration", inAll, modeled, none, stageDeclared).declares(),
	kindRow(69, "variable_declaration", inAll, modeled, none, stageDeclared).declares(),
	kindRow(70, "variable_declarator", inAll, modeled, none, stageDeclared).declares(),
	kindRow(71, "using_declaration", inAll, modeled, none, stageBodies),
	kindRow(74, "formal_parameters", inAll, modeled, none, stageDeclared).declares(),
	kindRow(75, "required_parameter", inTyped, modeled, none, stageDeclared).declares(),
	kindRow(76, "optional_parameter", inTyped, modeled, none, stageDeclared).declares(),
}
