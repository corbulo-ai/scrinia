package solidity

// rowsStatements: statements.
var rowsStatements = []row{
	kindRow(80, "statement", modeled, stageBodies),
	kindRow(81, "block_statement", modeled, stageBodies),
	kindRow(82, "unchecked", modeled, stageBodies), // unchecked { … }: arithmetic wraps instead of reverting
	kindRow(83, "variable_declaration_statement", modeled, stageBodies),
	kindRow(84, "variable_declaration", modeled, stageBodies),
	kindRow(85, "variable_declaration_tuple", modeled, stageBodies),
	kindRow(86, "expression_statement", modeled, stageBodies),
	kindRow(87, "if_statement", modeled, stageBodies),
	kindRow(88, "for_statement", modeled, stageBodies),
	kindRow(89, "while_statement", modeled, stageBodies),
	kindRow(90, "do_while_statement", modeled, stageBodies),
	kindRow(91, "continue_statement", modeled, stageBodies),
	kindRow(92, "break_statement", modeled, stageBodies),
	kindRow(93, "return_statement", modeled, stageBodies),
	kindRow(94, "revert_statement", modeled, stageBodies),
	kindRow(95, "revert_arguments", modeled, stageBodies),
	kindRow(96, "try_statement", modeled, stageBodies),
	kindRow(97, "catch_clause", modeled, stageBodies),
	kindRow(98, "emit_statement", modeled, stageBodies),
	kindRow(99, "assembly_statement", modeled, stageBodies),
	kindRow(100, "assembly_flags", declOnly, stageBodies),
}
