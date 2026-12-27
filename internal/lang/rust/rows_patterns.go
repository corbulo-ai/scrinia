package rust

// rowsPatterns: patterns of let, match, if let, while let, for, parameters and closures. A refutable pattern is a
// test of the scrutinee (a variant, a literal, a range) followed by bindings of its parts.
var rowsPatterns = []row{
	kindRow(210, "tuple_pattern", modeled, none, stageBodies),
	kindRow(211, "slice_pattern", modeled, none, stageBodies),
	kindRow(212, "tuple_struct_pattern", modeled, none, stageBodies),
	kindRow(213, "struct_pattern", modeled, none, stageBodies),
	kindRow(214, "field_pattern", modeled, none, stageBodies),
	kindRow(215, "remaining_field_pattern", modeled, none, stageBodies),
	kindRow(216, "mut_pattern", modeled, none, stageBodies),
	kindRow(217, "range_pattern", modeled, none, stageBodies),
	kindRow(218, "ref_pattern", modeled, none, stageBodies),
	kindRow(219, "captured_pattern", modeled, none, stageBodies), // x @ pat
	kindRow(220, "reference_pattern", modeled, none, stageBodies),
	kindRow(221, "or_pattern", modeled, none, stageBodies),
	kindRow(222, "generic_pattern", modeled, none, stageBodies),
	kindRow(223, "negative_literal", modeled, none, stageBodies),
}
