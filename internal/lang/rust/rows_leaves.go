package rust

// rowsLeaves: names and literals.
var rowsLeaves = []row{
	kindRow(240, "identifier", modeled, none, stageBodies),
	kindRow(241, "field_identifier", modeled, none, stageBodies),
	kindRow(242, "shorthand_field_identifier", modeled, none, stageBodies),
	kindRow(243, "self", modeled, none, stageBodies),
	kindRow(244, "super", declOnly, none, stageDecls),
	kindRow(245, "crate", declOnly, none, stageDecls),
	kindRow(246, "mutable_specifier", declOnly, none, stageDecls),
	kindRow(247, "integer_literal", modeled, none, stageBodies),
	kindRow(248, "float_literal", modeled, none, stageBodies),
	kindRow(249, "char_literal", modeled, none, stageBodies),
	kindRow(250, "boolean_literal", modeled, none, stageBodies),
	kindRow(251, "string_literal", modeled, none, stageBodies),
	kindRow(252, "raw_string_literal", modeled, none, stageBodies),
	kindRow(253, "string_content", declOnly, none, stageBodies),
	kindRow(254, "escape_sequence", declOnly, none, stageBodies),
}
