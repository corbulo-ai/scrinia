package solidity

// rowsYul: inline assembly (Yul), translated rather than opaque (S11).
var rowsYul = []row{
	kindRow(160, "yul_block", modeled, stageBodies),
	kindRow(161, "yul_variable_declaration", modeled, stageBodies),
	kindRow(162, "yul_assignment", modeled, stageBodies),
	kindRow(163, "yul_function_call", modeled, stageBodies),
	kindRow(164, "yul_evm_builtin", modeled, stageBodies),
	kindRow(165, "yul_if_statement", modeled, stageBodies),
	kindRow(166, "yul_for_statement", modeled, stageBodies),
	kindRow(167, "yul_switch_statement", modeled, stageBodies),
	kindRow(168, "yul_function_definition", modeled, stageBodies),
	kindRow(169, "yul_leave", modeled, stageBodies),
	kindRow(170, "yul_break", modeled, stageBodies),
	kindRow(171, "yul_continue", modeled, stageBodies),
	kindRow(172, "yul_label", modeled, stageBodies),
	kindRow(173, "yul_identifier", modeled, stageBodies),
	kindRow(174, "yul_path", modeled, stageBodies), // x.slot, x.offset: a Solidity variable's storage position
	kindRow(175, "yul_decimal_number", modeled, stageBodies),
	kindRow(176, "yul_hex_number", modeled, stageBodies),
	kindRow(177, "yul_string_literal", modeled, stageBodies),
	kindRow(178, "yul_hex_string_literal", modeled, stageBodies),
	kindRow(179, "yul_boolean", modeled, stageBodies),
}
