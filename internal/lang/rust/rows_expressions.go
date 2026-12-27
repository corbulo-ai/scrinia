package rust

// rowsExpressions: expressions.
var rowsExpressions = []row{
	kindRow(170, "call_expression", modeled, none, stageBodies),
	kindRow(171, "arguments", modeled, none, stageBodies),
	kindRow(172, "generic_function", modeled, none, stageBodies), // f::<T>: a callee with explicit type arguments
	kindRow(173, "field_expression", modeled, none, stageBodies),
	kindRow(174, "index_expression", modeled, none, stageBodies),
	kindRow(175, "unary_expression", modeled, none, stageBodies),
	kindRow(176, "binary_expression", modeled, none, stageBodies),
	kindRow(177, "assignment_expression", modeled, none, stageBodies),
	kindRow(178, "compound_assignment_expr", modeled, none, stageBodies),
	kindRow(179, "reference_expression", modeled, none, stageBodies),
	kindRow(180, "type_cast_expression", modeled, none, stageBodies),
	kindRow(181, "try_expression", modeled, none, stageBodies),
	kindRow(182, "await_expression", modeled, none, stageBodies),
	kindRow(183, "range_expression", modeled, none, stageBodies),
	kindRow(184, "parenthesized_expression", modeled, none, stageBodies),
	kindRow(185, "tuple_expression", modeled, none, stageBodies),
	kindRow(186, "unit_expression", modeled, none, stageBodies),
	kindRow(187, "array_expression", modeled, none, stageBodies),
	kindRow(188, "struct_expression", modeled, none, stageBodies),
	kindRow(189, "field_initializer_list", modeled, none, stageBodies),
	kindRow(190, "field_initializer", modeled, none, stageBodies),
	kindRow(191, "shorthand_field_initializer", modeled, none, stageBodies),
	kindRow(192, "base_field_initializer", modeled, none, stageBodies), // ..base: copy the remaining fields
	kindRow(193, "closure_expression", modeled, none, stageBodies),
	kindRow(194, "closure_parameters", modeled, none, stageBodies),
	kindRow(195, "scoped_identifier", modeled, none, stageBodies), // a path: a function, constant, variant or associated item
}
