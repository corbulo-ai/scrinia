package typescript

// Lowerings of stage 3b. Each lower_*.go file holds the constructs one 3b builder
// owns, written here as their stage-3a placeholders: every placeholder evaluates what its construct's operands
// evaluate (so the closures, calls and reads inside keep their ops) and records the construct as not modeled
// (UnsupportedConstruct) where its own semantics would be, so nothing is dropped silently (JSX, classes,
// decorators, enums and namespaces are built: lower_jsx*.go, lower_class*.go, lower_decorator*.go,
// lower_accessor.go, lower_enum.go). A 3b builder replaces
// the bodies of its file's functions and keeps their signatures; it translates through fn's helpers:
//
//	expr, stmt, stmts, condition                 evaluate an expression, a statement, a list, a branch test
//	ident, assignIdent, writeBinding, readBinding  bindings (phase B) as values and stores
//	targetOf, readTarget, writeTarget             assignment targets with their base and key evaluated once
//	memberOf, fieldRead, elemOf, elemRead         member and element accesses (callee naming by declared type)
//	callArgs, calleeOf, finishCall                calls
//	block, blockIn, ensure, jump, branch, push, pop, leave   control (protected regions follow f.prot)
//	shortCircuit, nullish, operator               value merges, the nullish test, operators typed by kind
//	opaqueValue, opaqueStmt, opaque               not-modeled records counted by row and reason
//	typed, head, headMarks, stmtHead, site        op heads (every value op through typed)
//	unknown, basic, named, sliceOf, meta, none    types; bindingType, staticType for declared and inferred ones
//	row, kindRow                                  construct rows (each fired row counts)
