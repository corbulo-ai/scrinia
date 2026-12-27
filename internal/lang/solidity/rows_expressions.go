package solidity

// rowsExpressions: expressions.
var rowsExpressions = []row{
	kindRow(120, "expression", modeled, stageBodies),
	kindRow(121, "binary_expression", modeled, stageBodies),
	kindRow(122, "unary_expression", modeled, stageBodies),
	kindRow(123, "update_expression", modeled, stageBodies),
	kindRow(124, "ternary_expression", modeled, stageBodies),
	kindRow(125, "assignment_expression", modeled, stageBodies),
	kindRow(126, "augmented_assignment_expression", modeled, stageBodies),
	kindRow(127, "call_expression", modeled, stageBodies),
	kindRow(128, "call_argument", modeled, stageBodies),
	kindRow(129, "call_struct_argument", modeled, stageBodies), // f({a: 1}) named arguments, and {value: v} options
	kindRow(130, "member_expression", modeled, stageBodies),
	kindRow(131, "array_access", modeled, stageBodies),
	kindRow(132, "slice_access", modeled, stageBodies),
	kindRow(133, "struct_expression", modeled, stageBodies),
	kindRow(134, "struct_field_assignment", modeled, stageBodies),
	kindRow(135, "tuple_expression", modeled, stageBodies),
	kindRow(136, "inline_array_expression", modeled, stageBodies),
	kindRow(137, "parenthesized_expression", modeled, stageBodies),
	kindRow(138, "new_expression", modeled, stageBodies),
	kindRow(139, "type_cast_expression", modeled, stageBodies),
	kindRow(140, "payable_conversion_expression", modeled, stageBodies),
	kindRow(141, "meta_type_expression", modeled, stageBodies), // type(T): its min, max, name, interfaceId, creationCode
}
