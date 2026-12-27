package rust

import "github.com/corbulo-ai/scrinia/internal/model"

// rowsContexts: contexts of a kind, selected by an anonymous token or a shape, where the meaning changes.
var rowsContexts = []row{
	// Callables and items.
	contextRow(300, "function_item", "async", []string{"async"}, modeled, none, stageBodies),
	contextRow(301, "function_item", "const fn", []string{"const"}, modeled, none, stageBodies),
	contextRow(302, "function_item", "unsafe fn", []string{"unsafe"}, modeled, none, stageBodies),
	contextRow(303, "function_item", "extern ABI (callable from foreign code)", []string{"extern"}, modeled, none, stageBodies),
	contextRow(304, "impl_item", "trait impl", []string{"for"}, declOnly, none, stageDecls),
	contextRow(305, "impl_item", "negative impl (impl !Trait for T)", []string{"!"}, declOnly, none, stageDecls),
	contextRow(306, "impl_item", "unsafe impl", []string{"unsafe"}, declOnly, none, stageDecls),
	contextRow(307, "static_item", "static mut", nil, modeled, none, stageBodies),
	contextRow(308, "mod_item", "out-of-line module (mod m;)", []string{";"}, declOnly, none, stageDecls),
	contextRow(309, "trait_item", "unsafe trait", []string{"unsafe"}, declOnly, none, stageDecls),
	contextRow(310, "let_declaration", "let else", []string{"else"}, modeled, none, stageBodies),
	// an extern type (`type X;` in an extern block): with a visibility the grammar reads `pub type X` as a syntax
	// error before the `;`, without one as an associated type
	contextRow(311, "empty_statement", "extern type (pub type X; in an extern block)", nil, declOnly, none, stageDecls),
	contextRow(312, "associated_type", "extern type (type X; in an extern block)", nil, declOnly, none, stageDecls),
	// Attributes whose meaning the language defines (a framework's attribute is a catalogue rule).
	contextRow(320, "attribute_item", "cfg / cfg_attr (presence condition)", nil, declOnly, none, stageDecls),
	contextRow(321, "attribute_item", "test / bench (test runner entry)", nil, declOnly, none, stageDecls),
	contextRow(322, "attribute_item", "derive", nil, declOnly, none, stageExpand),
	contextRow(323, "attribute_item", "path (module file)", nil, declOnly, none, stageDecls),
	contextRow(324, "attribute_item", "no_mangle / export_name (callable from foreign code)", nil, declOnly, none, stageDecls),
	contextRow(325, "attribute_item", "proc-macro attribute (unexpanded)", nil, notMod, model.ReasonUnexpandedMacro, stageCatalogue),
	// Operators.
	contextRow(340, "unary_expression", "dereference *", []string{"*"}, modeled, none, stageBodies),
	contextRow(341, "unary_expression", "negation -", []string{"-"}, modeled, none, stageBodies),
	contextRow(342, "unary_expression", "not !", []string{"!"}, modeled, none, stageBodies),
	contextRow(343, "binary_expression", "short-circuit && ||", []string{"&&", "||"}, modeled, none, stageBodies),
	contextRow(344, "reference_expression", "mutable borrow &mut", nil, modeled, none, stageBodies),
	contextRow(345, "reference_expression", "raw borrow &raw", []string{"raw"}, modeled, none, stageBodies),
	contextRow(346, "range_expression", "inclusive ..=", []string{"..="}, modeled, none, stageBodies),
	contextRow(347, "closure_expression", "move closure", []string{"move"}, modeled, none, stageBodies),
	contextRow(348, "closure_expression", "async closure", []string{"async"}, modeled, none, stageBodies),
	contextRow(349, "async_block", "async move", []string{"move"}, modeled, none, stageBodies),
	contextRow(350, "break_expression", "break with a value", nil, modeled, none, stageBodies),
	contextRow(351, "block", "tail expression (the block's value)", nil, modeled, none, stageBodies),
	contextRow(352, "call_expression", "tuple struct or variant constructor", nil, modeled, none, stageBodies),
	contextRow(353, "call_expression", "method call (receiver.method)", nil, modeled, none, stageBodies),
	contextRow(354, "match_arm", "guard", []string{"if"}, modeled, none, stageBodies),
	// Macros of the standard library modelled by the language (R10); other macros expand (R14) or stay opaque.
	contextRow(370, "macro_invocation", "vec!", nil, modeled, none, stageBodies),
	contextRow(371, "macro_invocation", "format! / format_args!", nil, modeled, none, stageBodies),
	contextRow(372, "macro_invocation", "print! / println! / eprint! / eprintln!", nil, modeled, none, stageBodies),
	contextRow(373, "macro_invocation", "write! / writeln!", nil, modeled, none, stageBodies),
	contextRow(374, "macro_invocation", "panic! / unreachable! / todo! / unimplemented!", nil, modeled, none, stageBodies),
	contextRow(375, "macro_invocation", "assert! / assert_eq! / assert_ne!", nil, modeled, none, stageBodies),
	contextRow(376, "macro_invocation", "debug_assert! family (debug builds only)", nil, modeled, none, stageBodies),
	contextRow(377, "macro_invocation", "matches!", nil, modeled, none, stageBodies),
	contextRow(378, "macro_invocation", "env! / option_env! / include_str! / include_bytes! / concat! / stringify! / line! / file! / cfg!", nil, modeled, none, stageBodies),
	contextRow(379, "macro_invocation", "dbg!", nil, modeled, none, stageBodies),
	contextRow(380, "macro_invocation", "macro_rules! of the repository (expanded)", nil, modeled, none, stageExpand),
	contextRow(381, "macro_invocation", "thread_local!", nil, modeled, none, stageBodies),
	contextRow(382, "macro_invocation", "std::ptr::addr_of! / addr_of_mut!", nil, modeled, none, stageBodies),
}
