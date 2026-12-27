package rust

import "github.com/corbulo-ai/scrinia/internal/model"

// rowsItems: the source file, modules, items and their parts (Rust Reference "Items").
var rowsItems = []row{
	kindRow(1, "source_file", declOnly, none, stageDecls),
	kindRow(2, "mod_item", declOnly, none, stageDecls),
	kindRow(3, "declaration_list", declOnly, none, stageDecls),
	kindRow(4, "foreign_mod_item", declOnly, none, stageDecls), // extern "C" { … }: foreign callees (R24)
	kindRow(5, "extern_crate_declaration", declOnly, none, stageDecls),
	kindRow(6, "use_declaration", declOnly, none, stageDecls),
	kindRow(7, "scoped_use_list", declOnly, none, stageDecls),
	kindRow(8, "use_list", declOnly, none, stageDecls),
	kindRow(9, "use_as_clause", declOnly, none, stageDecls),
	kindRow(10, "use_wildcard", declOnly, none, stageDecls),
	kindRow(11, "visibility_modifier", declOnly, none, stageDecls),
	kindRow(12, "attribute_item", declOnly, none, stageDecls),
	kindRow(13, "inner_attribute_item", declOnly, none, stageDecls),
	kindRow(14, "attribute", declOnly, none, stageDecls),
	kindRow(20, "function_item", modeled, none, stageBodies),
	kindRow(21, "function_signature_item", declOnly, none, stageDecls), // a trait method or foreign fn without a body
	kindRow(22, "function_modifiers", declOnly, none, stageDecls),
	kindRow(23, "extern_modifier", declOnly, none, stageDecls),
	kindRow(24, "parameters", modeled, none, stageBodies),
	kindRow(25, "parameter", modeled, none, stageBodies),
	kindRow(26, "self_parameter", modeled, none, stageBodies),
	kindRow(27, "variadic_parameter", declOnly, none, stageDecls), // C varargs of a foreign fn
	kindRow(30, "struct_item", declOnly, none, stageDecls),
	kindRow(31, "union_item", declOnly, none, stageDecls),
	kindRow(32, "enum_item", declOnly, none, stageDecls),
	kindRow(33, "enum_variant_list", declOnly, none, stageDecls),
	kindRow(34, "enum_variant", modeled, none, stageDecls), // a discriminant expression is evaluated (R20)
	kindRow(35, "field_declaration_list", declOnly, none, stageDecls),
	kindRow(36, "field_declaration", declOnly, none, stageDecls),
	kindRow(37, "ordered_field_declaration_list", declOnly, none, stageDecls),
	kindRow(40, "trait_item", declOnly, none, stageDecls),
	kindRow(41, "impl_item", declOnly, none, stageDecls),
	kindRow(42, "associated_type", declOnly, none, stageDecls),
	kindRow(43, "const_item", modeled, none, stageBodies), // its initialiser is a body (R20 evaluates it)
	kindRow(44, "static_item", modeled, none, stageBodies),
	kindRow(45, "type_item", declOnly, none, stageDecls),
	kindRow(46, "where_clause", declOnly, none, stageDecls),
	kindRow(47, "where_predicate", declOnly, none, stageDecls),
	kindRow(48, "type_parameters", declOnly, none, stageDecls),
	kindRow(49, "type_parameter", declOnly, none, stageDecls),
	kindRow(50, "const_parameter", declOnly, none, stageDecls),
	kindRow(51, "lifetime_parameter", declOnly, none, stageDecls),
	kindRow(52, "trait_bounds", declOnly, none, stageDecls),
	kindRow(53, "higher_ranked_trait_bound", declOnly, none, stageDecls),
	kindRow(54, "removed_trait_bound", declOnly, none, stageDecls), // ?Sized
	kindRow(55, "use_bounds", declOnly, none, stageDecls),
	kindRow(56, "for_lifetimes", declOnly, none, stageDecls),
	kindRow(57, "shebang", declOnly, none, stageDecls),
	kindRow(58, "line_comment", declOnly, none, stageDecls),
	kindRow(59, "block_comment", declOnly, none, stageDecls),
	kindRow(60, "doc_comment", declOnly, none, stageDecls),
	kindRow(61, "outer_doc_comment_marker", declOnly, none, stageDecls),
	kindRow(62, "inner_doc_comment_marker", declOnly, none, stageDecls),
	kindRow(63, "empty_statement", declOnly, none, stageBodies),
}

// rowsMacros: macro definitions and invocations. A macro_rules! definition is a declaration whose rules R14 expands
// at each invocation; its token trees carry no operation of their own.
var rowsMacros = []row{
	kindRow(70, "macro_definition", declOnly, none, stageExpand),
	kindRow(71, "macro_rule", declOnly, none, stageExpand),
	kindRow(72, "token_tree_pattern", declOnly, none, stageExpand),
	kindRow(73, "token_binding_pattern", declOnly, none, stageExpand),
	kindRow(74, "token_repetition_pattern", declOnly, none, stageExpand),
	kindRow(75, "fragment_specifier", declOnly, none, stageExpand),
	kindRow(76, "token_tree", declOnly, none, stageExpand),
	kindRow(77, "token_repetition", declOnly, none, stageExpand),
	kindRow(78, "metavariable", declOnly, none, stageExpand),
	// A macro with no expansion (a procedural macro, an unknown macro_rules! of a crate without stubs) is an opaque op.
	kindRow(79, "macro_invocation", notMod, model.ReasonUnexpandedMacro, stageExpand),
}
