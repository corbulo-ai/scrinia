package solidity

import (
	"math/big"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Construct rows of inline assembly the translation names on its context rows.
const (
	rMemorySafe uint16 = 333
	rYulStorage uint16 = 334
	rYulCall    uint16 = 335
	rYulHalt    uint16 = 336
)

// yulOps are the EVM dialect's word functions the model has an operator for (Solidity documentation, "Yul", "EVM
// Dialect"): they wrap and never fail (div and mod by zero give zero), so no op carries a panic mark. shl and shr
// take the shift first: shl(s, v) is v << s.
var yulOps = map[string]model.OperatorKind{"add": model.OperatorAdd, "sub": model.OperatorSub, "mul": model.OperatorMul,
	"div": model.OperatorQuo, "mod": model.OperatorRem, "exp": model.OperatorExp, "and": model.OperatorAnd,
	"or": model.OperatorOr, "xor": model.OperatorXor, "shl": model.OperatorShl, "shr": model.OperatorShr,
	"lt": model.OperatorLt, "gt": model.OperatorGt, "eq": model.OperatorEq}

// yulEnv are the EVM dialect's environment functions that read what a Solidity name reads (Solidity documentation,
// "EVM Dialect"): their call names that declaration (order 3e's), with the same arguments.
var yulEnv = map[string][2]string{"caller": {"msg", "sender"}, "callvalue": {"msg", "value"}, "origin": {"tx", "origin"},
	"gasprice": {"tx", "gasprice"}, "gas": {"", "gasleft"}, "timestamp": {"block", "timestamp"}, "number": {"block", "number"},
	"chainid": {"block", "chainid"}, "coinbase": {"block", "coinbase"}, "basefee": {"block", "basefee"},
	"blobbasefee": {"block", "blobbasefee"}, "gaslimit": {"block", "gaslimit"}, "prevrandao": {"block", "prevrandao"},
	"difficulty": {"block", "difficulty"}, "blockhash": {"", "blockhash"}, "blobhash": {"", "blobhash"},
	"balance": {"address", "balance"}, "extcodehash": {"address", "codehash"}}

// yulNoResult are the EVM dialect's functions that return nothing.
var yulNoResult = map[string]bool{"mstore": true, "mstore8": true, "mcopy": true, "sstore": true, "tstore": true,
	"calldatacopy": true, "codecopy": true, "extcodecopy": true, "returndatacopy": true, "log0": true, "log1": true,
	"log2": true, "log3": true, "log4": true, "return": true, "stop": true, "selfdestruct": true, "revert": true,
	"invalid": true, "pop": true, "datacopy": true, "setimmutable": true}

// yulHalt are the functions ending the whole message call successfully (their catalogue rule never returns).
var yulHalt = map[string]bool{"return": true, "stop": true, "selfdestruct": true}

var tWord = tUint256

// assembly translates an inline assembly statement in place (Solidity documentation, "Inline Assembly"): its
// statements are ops of the enclosing body, in blocks of their own between a jump in and the block after, the
// region RegionAssembly (flag RegionMemorySafe when the statement writes ("memory-safe")). Its Yul variables are
// locals of the body, in the scopes of their Yul blocks; its functions are the callable's closures.
func (x *bx) assembly(n treesitter.Node) {
	var flags model.RegionFlags
	for _, c := range x.named(n) {
		if x.w.kind(c) == "assembly_flags" && strings.Contains(x.w.text(c), `"memory-safe"`) {
			flags |= model.RegionMemorySafe
			x.ctxRow(n, rMemorySafe)
		}
	}
	head, after := x.b.Block(), x.b.Block()
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, head)
	x.b.Start(head)
	x.yulStatements(x.named(n))
	if x.b.Live() {
		x.b.Ops().Jump(x.site(x.closing(n)), syn, model.EdgeCNext, after)
	}
	x.b.Ops().AddRegion(model.RegionAssembly, head, after, model.NoStr, flags, x.site(n))
	x.b.Start(after)
}

// yulStatements runs a Yul block's statements in a scope of their own; its function definitions are visible in
// the whole block (Yul hoists them).
func (x *bx) yulStatements(stmts []treesitter.Node) {
	x.push()
	fns := map[string]treesitter.Node{}
	for _, s := range stmts {
		if x.w.kind(s) == "yul_function_definition" {
			if nm, ok := s.NamedChild(0); ok {
				fns[x.w.text(nm)] = s
			}
		}
	}
	x.yulFns = append(x.yulFns, fns)
	var pend []treesitter.Node // targets of statements the grammar ended at a comma
	pendLet, pendStart := false, uint32(0)
	for _, s := range stmts {
		if x.err != nil {
			break
		}
		k := x.w.kind(s)
		if k != "yul_assignment" && k != "yul_variable_declaration" {
			if len(pend) > 0 {
				x.fail("line %d: a Yul statement ending at a comma", x.w.line(pendStart))
				break
			}
			x.yulStmt(s)
			continue
		}
		targets, value, has := x.yulTargets(s)
		if len(pend) == 0 {
			pendLet, pendStart = k == "yul_variable_declaration", s.Start()
		}
		pend = append(pend, targets...)
		if x.yulPending(s) {
			continue
		}
		x.yulBind(x.b.Site(int(pendStart), int(s.End())), pendLet, pend, value, has)
		pend = nil
	}
	if len(pend) > 0 {
		x.fail("line %d: a Yul statement ending at a comma", x.w.line(pendStart))
	}
	x.yulFns = x.yulFns[:len(x.yulFns)-1]
	x.pop()
}

// yulStmt translates one Yul statement.
func (x *bx) yulStmt(s treesitter.Node) {
	switch x.w.kind(s) {
	case "assembly_flags", "comment":
	case "yul_block":
		x.yulStatements(x.named(s))
	case "yul_variable_declaration", "yul_assignment":
		targets, value, has := x.yulTargets(s)
		x.yulBind(x.site(s), x.w.kind(s) == "yul_variable_declaration", targets, value, has)
	case "yul_function_call":
		if v := x.yulCall(s); v != model.NoOp && x.typeOf(v) != nil && x.typeOf(v).k != kTuple {
			x.fail("line %d: a Yul expression statement leaving a value", x.w.line(s.Start()))
		}
	case "yul_if_statement":
		x.yulIf(s)
	case "yul_for_statement":
		x.yulFor(s)
	case "yul_switch_statement":
		x.yulSwitch(s)
	case "yul_function_definition":
		x.yulDefine(s)
	case "yul_leave":
		x.yulLeave(s)
	case "yul_break", "yul_continue":
		x.yulJump(s)
	case "yul_label":
		x.opaqueStmtWhy(s, x.w.rowOf[s.Kind()], model.ReasonUnsupportedConstruct) // a label of pre-0.5 assembly: no jumps follow it
	default:
		x.fail("line %d: a Yul %s statement", x.w.line(s.Start()), x.w.kind(s))
	}
}

// yulTargets is a let's or an assignment's named variables and its value (none: a let without one). The grammar
// (tree-sitter-solidity 1.2.13) ends a statement at a comma: `z, y := f()` is the statements `z,` and `y := f()`,
// `let a, b := f()` is `let a,` and `b := f()`; yulStatements joins them (pending targets).
func (x *bx) yulTargets(s treesitter.Node) (targets []treesitter.Node, value treesitter.Node, has bool) {
	if r, ok := s.Field(x.fl.right); ok && x.w.kind(s) == "yul_variable_declaration" {
		value, has = r, true
	}
	for _, c := range x.named(s) {
		switch {
		case has && c.Start() == value.Start() && c.End() == value.End():
		case x.w.kind(c) == "yul_identifier" || x.w.kind(c) == "yul_path":
			targets = append(targets, c)
		default:
			value, has = c, true
		}
	}
	if x.w.kind(s) == "yul_assignment" && has && len(targets) > 0 && x.w.kind(value) != "yul_function_call" {
		return targets, value, true
	}
	if x.w.kind(s) == "yul_assignment" && !has && len(targets) > 1 {
		// `a := b`: the value is a name, a path the grammar does not tell apart from a target
		return targets[:len(targets)-1], targets[len(targets)-1], true
	}
	return targets, value, has
}

// yulPending is a statement the grammar ended at a comma: its targets wait for the statement that completes them.
func (x *bx) yulPending(s treesitter.Node) bool {
	_, _, has := x.yulTargets(s)
	t := strings.TrimSpace(x.w.text(s))
	return !has && strings.HasSuffix(t, ",")
}

// yulBind is `let a := e`, `let a, b := f(…)` or `let a` (zero), and `a := e`, `a, b := f(…)`: words, the let's
// variables locals of the Yul block; an assignment's targets Yul or Solidity variables. at is the statement's
// span.
func (x *bx) yulBind(at model.Site, let bool, targets []treesitter.Node, value treesitter.Node, has bool) {
	vals := make([]model.ValIx, len(targets))
	switch {
	case has:
		vals = x.yulValues(value, len(targets))
	case let:
		for i, nm := range targets {
			vals[i] = x.typedV(x.b.Ops().Zero(x.head(nm, tWord)), tWord)
		}
	default:
		x.fail("an assignment without a value at %d", at.Start)
		return
	}
	for i, nm := range targets {
		if let {
			l := x.bind(x.w.text(nm), tWord, model.LocalVar, nm)
			x.b.Ops().Define(model.OpHead{Site: at, Prov: syn, Type: model.NoType}, model.AssignCopy, l.ix, x.yulWord(nm, vals[i]))
			continue
		}
		x.yulStore(at, nm, vals[i])
	}
}

// yulValues are the n words an expression yields: one, or a Yul function's results.
func (x *bx) yulValues(e treesitter.Node, n int) []model.ValIx {
	v := x.yulExpr(e)
	if n == 1 {
		return []model.ValIx{v}
	}
	out := make([]model.ValIx, n)
	for i := range n {
		out[i] = x.typedV(x.b.Ops().Extract(x.head(e, tWord), v, uint32(i)), tWord)
	}
	return out
}

// yulStore writes word v to the variable path t names.
func (x *bx) yulStore(at model.Site, t treesitter.Node, v model.ValIx) {
	segs := x.yulSegs(t)
	if len(segs) != 1 {
		x.opaqueStmtWhy(t, x.w.rowOf[t.Kind()], model.ReasonUnsupportedConstruct, v) // x.slot := … of a storage pointer
		return
	}
	l, ok := x.lookupLocal(segs[0])
	if !ok {
		x.fail("line %d: Yul assignment to %s, no local", x.w.line(t.Start()), segs[0])
		return
	}
	v = x.yulAs(t, v, l.t)
	x.b.Ops().Assign(model.OpHead{Site: at, Prov: syn, Type: model.NoType}, semantics(l.t, x.typeOf(v), true), l.ix, v)
	x.markWritten(l)
}

// yulAs converts a word to type t where it is written (a Solidity local keeps its type): a value type by value; a
// reference made from a word is a pointer made from an integer (Open UnsafeAccess).
func (x *bx) yulAs(at treesitter.Node, v model.ValIx, t *st) model.ValIx {
	vt := x.typeOf(v)
	if t == nil || vt == nil || sameType(t, vt) {
		return v
	}
	h := x.implicit(at, t)
	kind := model.ConvertValue
	if t.isRef() {
		kind, h.Prov = model.ConvertTypeOnly, open(model.ReasonUnsafeAccess)
	}
	return x.typedV(x.b.Ops().Convert(h, kind, v), t)
}

// yulWord is v as a word: a bool, a narrower value or a reference converted (implicitly) where a word is used.
func (x *bx) yulWord(at treesitter.Node, v model.ValIx) model.ValIx {
	t := x.typeOf(v)
	if v == model.NoOp || t == nil || t.is("uint256") {
		return v
	}
	kind := model.ConvertValue
	if t.isRef() {
		kind = model.ConvertTypeOnly // a reference's word is its position
	}
	return x.typedV(x.b.Ops().Convert(x.implicit(at, tWord), kind, v), tWord)
}

// yulFor is `for { init } cond { post } { body }`: the init block's variables are visible in the rest; the test
// yulSwitch is `switch e case l { … } … default { … }`: the value against each case literal in order (Eq, branch),
// yulExpr is a Yul expression's value: a literal, a variable (a Yul or Solidity local, a Solidity constant), a
// path (x.slot, x.offset, x.length), a call.
func (x *bx) yulExpr(e treesitter.Node) model.ValIx {
	switch x.w.kind(e) {
	case "yul_decimal_number", "yul_hex_number":
		v, ok := new(big.Int).SetString(x.w.text(e), 0)
		if !ok {
			x.fail("line %d: Yul number %s", x.w.line(e.Start()), x.w.text(e))
			return model.NoOp
		}
		return x.bigLit(x.head(e, tWord), tWord, v)
	case "yul_boolean":
		v := int64(0)
		if x.w.text(e) == "true" {
			v = 1
		}
		return x.bigLit(x.head(e, tWord), tWord, big.NewInt(v))
	case "yul_string_literal", "yul_hex_string_literal":
		return x.yulBytesLit(e)
	case "yul_identifier":
		return x.yulName(e)
	case "yul_path":
		if segs := x.yulSegs(e); len(segs) == 1 {
			return x.yulName(e)
		}
		return x.yulPath(e)
	case "yul_function_call":
		v := x.yulCall(e)
		if v == model.NoOp {
			x.fail("line %d: a Yul call used as a value returns nothing", x.w.line(e.Start()))
		}
		return v
	}
	x.fail("line %d: a Yul %s expression", x.w.line(e.Start()), x.w.kind(e))
	return model.NoOp
}

// yulPath is x.slot or x.offset of a state variable (its place in this contract's layout: Open OutsideCode, a
// yulDefined reports a Yul function of the name in an enclosing block.
func (x *bx) yulDefined(name string) bool {
	for i := len(x.yulFns) - 1; i >= 0; i-- {
		if _, ok := x.yulFns[i][name]; ok {
			return true
		}
	}
	return false
}

// yulCall is a call: of a Yul function (its closure), or of an EVM builtin.
func (x *bx) yulCall(c treesitter.Node) model.ValIx {
	fn, _ := c.Field(x.fl.function)
	var args []treesitter.Node
	for _, a := range x.named(c) {
		if a.Start() != fn.Start() || a.End() != fn.End() {
			args = append(args, a)
		}
	}
	// the grammar parses a call of a builtin it does not list as a call of a Yul function (clz, newer than the
	// grammar: EIP-7939; codecopy and datacopy, missing from its list): a name no enclosing block defines as a Yul
	// function is the dialect's builtin (a Yul function of the name in scope is called instead)
	name := x.w.text(fn)
	if x.w.kind(fn) == "yul_identifier" && x.yulDefined(name) {
		return x.yulUserCall(c, fn, name, args)
	}
	return x.yulBuiltin(c, fn, name, args)
}

// translateYulFunc builds a Yul function's body: its parameters, its results starting at zero, its block; leave and
