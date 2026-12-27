package solidity

// rowsUnits: the source unit, pragmas, imports and the declarations of contracts, interfaces, libraries and their
// members (Solidity documentation, "Layout of a Solidity Source File", "Structure of a Contract").
var rowsUnits = []row{
	kindRow(1, "source_file", declOnly, stageDecls),
	kindRow(2, "pragma_directive", declOnly, stageDecls), // the version range decides checked arithmetic (S2)
	kindRow(3, "solidity_pragma_token", declOnly, stageDecls),
	kindRow(4, "any_pragma_token", declOnly, stageDecls),
	kindRow(5, "pragma_value", declOnly, stageDecls),
	kindRow(6, "solidity_version", declOnly, stageDecls),
	kindRow(7, "solidity_version_comparison_operator", declOnly, stageDecls),
	kindRow(8, "import_directive", declOnly, stageDecls),
	kindRow(9, "comment", declOnly, stageDecls),
	kindRow(10, "contract_declaration", declOnly, stageDecls),
	kindRow(11, "interface_declaration", declOnly, stageDecls),
	kindRow(12, "library_declaration", declOnly, stageDecls),
	kindRow(13, "contract_body", declOnly, stageDecls),
	kindRow(14, "inheritance_specifier", modeled, stageBodies), // base constructor arguments are evaluated
	kindRow(15, "layout_specifier", modeled, stageDecls),       // layout at <expr>: the storage base slot (S8)
	kindRow(16, "using_directive", declOnly, stageDecls),
	kindRow(17, "using_alias", declOnly, stageDecls),
	kindRow(18, "user_definable_operator", declOnly, stageDecls),
	kindRow(19, "any_source_type", declOnly, stageDecls),
	kindRow(20, "struct_declaration", declOnly, stageDecls),
	kindRow(21, "struct_body", declOnly, stageDecls),
	kindRow(22, "struct_member", declOnly, stageDecls),
	kindRow(23, "enum_declaration", declOnly, stageDecls),
	kindRow(24, "enum_body", declOnly, stageDecls),
	kindRow(25, "enum_value", declOnly, stageDecls),
	kindRow(26, "event_definition", declOnly, stageDecls),
	kindRow(27, "event_parameter", declOnly, stageDecls),
	kindRow(28, "error_declaration", declOnly, stageDecls),
	kindRow(29, "error_parameter", declOnly, stageDecls),
	kindRow(30, "user_defined_type_definition", declOnly, stageDecls),
	kindRow(31, "constant_variable_declaration", modeled, stageBodies), // a file-level constant: its value (S13)
	kindRow(32, "state_variable_declaration", modeled, stageBodies),    // its initialiser runs in the constructor
	kindRow(33, "visibility", declOnly, stageDecls),
	kindRow(34, "state_mutability", declOnly, stageDecls),
	kindRow(35, "state_location", declOnly, stageDecls),
	kindRow(36, "override_specifier", declOnly, stageDecls),
	kindRow(37, "virtual", declOnly, stageDecls),
	kindRow(38, "immutable", declOnly, stageDecls),
	kindRow(40, "function_definition", modeled, stageBodies),
	kindRow(41, "modifier_definition", modeled, stageBodies),
	kindRow(42, "constructor_definition", modeled, stageBodies),
	kindRow(43, "fallback_receive_definition", modeled, stageBodies),
	kindRow(44, "modifier_invocation", modeled, stageBodies), // a modifier applied to a function (S5)
	kindRow(45, "function_body", modeled, stageBodies),
	kindRow(46, "return_type_definition", declOnly, stageDecls),
	kindRow(47, "parameter", modeled, stageBodies),
	kindRow(48, "return_parameter", modeled, stageBodies), // a named return variable starts at zero
}

// rowsTypes: type syntax.
var rowsTypes = []row{
	kindRow(60, "type_name", declOnly, stageDecls),
	kindRow(61, "primitive_type", declOnly, stageDecls),
	kindRow(62, "user_defined_type", declOnly, stageDecls),
	kindRow(63, "type_alias", declOnly, stageDecls),
}
