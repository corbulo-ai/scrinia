package rust

import "github.com/corbulo-ai/scrinia/internal/model"

// rowsStatements: statements, blocks and control expressions (Rust is expression-oriented: a block, if, match or
// loop yields a value).
var rowsStatements = []row{
	kindRow(130, "block", modeled, none, stageBodies),
	kindRow(131, "expression_statement", modeled, none, stageBodies),
	kindRow(132, "let_declaration", modeled, none, stageBodies),
	kindRow(133, "if_expression", modeled, none, stageBodies),
	kindRow(134, "else_clause", modeled, none, stageBodies),
	kindRow(135, "let_condition", modeled, none, stageBodies),
	kindRow(136, "let_chain", modeled, none, stageBodies),
	kindRow(137, "match_expression", modeled, none, stageBodies),
	kindRow(138, "match_block", modeled, none, stageBodies),
	kindRow(139, "match_arm", modeled, none, stageBodies),
	kindRow(140, "match_pattern", modeled, none, stageBodies),
	kindRow(141, "while_expression", modeled, none, stageBodies),
	kindRow(142, "loop_expression", modeled, none, stageBodies),
	kindRow(143, "for_expression", modeled, none, stageBodies),
	kindRow(144, "label", modeled, none, stageBodies),
	kindRow(145, "break_expression", modeled, none, stageBodies),
	kindRow(146, "continue_expression", modeled, none, stageBodies),
	kindRow(147, "return_expression", modeled, none, stageBodies),
	kindRow(148, "unsafe_block", modeled, none, stageBodies),
	kindRow(149, "async_block", modeled, none, stageBodies),
	kindRow(150, "const_block", modeled, none, stageBodies),
	// Unstable syntax (nightly only): gen blocks, try blocks and yield have no stable semantics to model.
	kindRow(151, "gen_block", notMod, model.ReasonUnsupportedConstruct, stageBodies),
	kindRow(152, "try_block", notMod, model.ReasonUnsupportedConstruct, stageBodies),
	kindRow(153, "yield_expression", notMod, model.ReasonUnsupportedConstruct, stageBodies),
}
