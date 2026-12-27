package solidity

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// The raised values of an exceptional exit (Solidity documentation, "Error handling: Assert, Require, Revert and
// Exceptions"): the revert data a caller's try/catch or low-level call receives. Error(string) and Panic(uint256)
// are the language's builtin error types (named types of no package, like address); a custom error is the record
// type its declaration is (TypeDecl.Error), its parameters its fields; no data is an empty byte array.
var (
	tError     = elemT("Error")
	tPanic     = elemT("Panic")
	tEmptyData = elemT("bytes").withLoc("memory")
)

// panicAssert is assert's code (Panic 0x01: "If you use assert with an argument that evaluates to false").
const panicAssert = 1

// raise ends the block with the exceptional exit raising v (the Panic exit; the file states that it undoes the
// frame's state writes: model.UnitRaiseUndoesWrites).
func (x *bx) raise(n treesitter.Node, v model.ValIx) {
	x.b.Ops().Panic(x.site(n), syn, v)
}

// revertStmt is `revert;`, `revert(…)` and `revert Err(…);` (rows 94, 95): the exceptional exit with the revert data.
func (x *bx) revertStmt(n treesitter.Node) {
	var errNode *treesitter.Node
	var args []arg
	for _, c := range x.named(n) {
		if x.w.kind(c) == "revert_arguments" {
			args = append(args, x.callArgs(c)...)
			continue
		}
		switch u := x.unwrap(c); x.w.kind(u) {
		case "parenthesized_expression", "tuple_expression": // revert("…"): the grammar reads (…) as the error
			for _, s := range x.slots(u) {
				if s != nil {
					args = append(args, arg{n: *s})
				}
			}
		default:
			cc := c
			errNode = &cc
		}
	}
	x.raise(n, x.revertValue(n, errNode, args))
}

// revertValue is the data a revert raises: a custom error's record (errNode names it), Error(message) for one
// string argument, no data for none.
func (x *bx) revertValue(n treesitter.Node, errNode *treesitter.Node, args []arg) model.ValIx {
	if errNode != nil {
		ref, why := x.p.lookupType(x.f, x.tk.contract, x.path(*errNode))
		if why != model.ReasonInvalid || ref.kind != declError {
			if why == model.ReasonInvalid {
				why = model.ReasonTypeCheckError
			}
			name := trimSpace(x.w.text(*errNode))
			sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: ref.pkg, Name: name})
			x.b.Unresolved(model.UnresolvedType, name, why, x.site(*errNode), sym, model.NoOp)
			var in []model.ValIx
			for _, a := range args {
				in = append(in, x.expr(a.n))
			}
			return x.typedV(x.b.OpaqueValue(translate.OpaqueSpec{Row: translate.Row{No: rRevert}, Kind: model.OpaqueValue,
				Reason: why, Open: model.LayerValue, Site: x.site(*errNode), Sym: sym, Type: x.p.intern(nil, x.b)}, open(why), in...), nil)
		}
		return x.errorValue(n, ref, args)
	}
	switch len(args) {
	case 0:
		return x.typedV(x.b.Ops().Zero(x.head(n, tEmptyData)), tEmptyData)
	case 1:
		return x.errorString(n, x.exprWant(args[0].n, tString.withLoc("memory")))
	}
	x.fail("line %d: revert of %d arguments", x.w.line(n.Start()), len(args))
	return model.NoOp
}

// path is a written name or dotted path (an identifier, a member expression of identifiers).
func (x *bx) path(n treesitter.Node) string {
	n = x.unwrap(n)
	if x.w.kind(n) == "member_expression" {
		obj, _ := n.Field(x.fl.object)
		prop, _ := n.Field(x.fl.property)
		return x.path(obj) + "." + x.w.text(prop)
	}
	return trimSpace(x.w.text(n))
}

// errorString is Error(message): the message as the builtin error type (its ABI encoding).
func (x *bx) errorString(n treesitter.Node, msg model.ValIx) model.ValIx {
	return x.typedV(x.b.Ops().Convert(x.head(n, tError), model.ConvertValue, msg), tError)
}

// errorValue is Err(a, b) of a custom error (or Err({x: a})): a fresh record of the error's type whose parameters
// are written from the arguments, in declaration order (evaluated in written order).
func (x *bx) errorValue(n treesitter.Node, ref typeRef, args []arg) model.ValIx {
	return x.recordValue(n, ref, x.p.typeOfName(ref.file, ref.owner, ref.name), args, false)
}

// recordValue is errorValue of one declaration tf of ref's name (an event may be overloaded).
func (x *bx) recordValue(n treesitter.Node, ref typeRef, tf *typeFact, args []arg, ambiguous bool) model.ValIx {
	x.ctxRow(n, rConversion)
	t := &st{k: kUser, ref: ref}
	vals := map[int]model.ValIx{}
	for k, a := range args {
		i := k
		if a.name != "" {
			i = -1
			for j, f := range tf.Fields {
				if f.Name == a.name {
					i = j
				}
			}
		}
		if i < 0 || i >= len(tf.Fields) {
			x.fail("line %d: error %s has no parameter for argument %d", x.w.line(n.Start()), ref.name, k)
			return model.NoOp
		}
		vals[i] = x.exprWant(a.n, x.p.stText(tf.Fields[i].Type, ref.file, ref.owner, "memory"))
	}
	h := x.head(n, t)
	if ambiguous {
		h.Prov = open(model.ReasonNotBuilt)
	}
	if len(vals) == len(tf.Fields) {
		h.Flags |= model.OpAllSet
	}
	o := x.typedV(x.b.Ops().ConstructObject(h, model.ObjectValue), t)
	for i, f := range tf.Fields {
		v, ok := vals[i]
		if !ok {
			continue
		}
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: x.p.pkg(ref.file), Recv: recvOf(ref), Name: f.Name})
		x.b.Ops().FieldWrite(x.stmt(n, syn), model.AssignCopy, o, sym, v)
	}
	return o
}

// check is require(c), require(c, message), require(c, Err(…)) and assert(c): the arguments are evaluated (both, as
// for any function: the message even when c holds), then a false c takes the exceptional exit raising the message
// as Error(string), the custom error, no data (require without a message), or Panic(0x01) (assert).
func (x *bx) check(n treesitter.Node, isAssert bool) model.ValIx {
	x.ctxRow(n, rRequire)
	args := x.callArgs(n)
	if len(args) == 0 || len(args) > 2 || isAssert && len(args) != 1 {
		x.fail("line %d: require or assert of %d arguments", x.w.line(n.Start()), len(args))
		return model.NoOp
	}
	c := x.exprWant(args[0].n, tBool)
	msg := model.NoOp
	if len(args) == 2 {
		msg = x.exprWant(args[1].n, tString.withLoc("memory"))
	}
	ok, fail := x.b.Block(), x.b.Block()
	x.b.Ops().Branch(x.site(args[0].n), syn, c, ok, fail)
	x.b.Start(fail)
	var raised model.ValIx
	switch {
	case isAssert:
		code := x.intLit(n, tUint256, panicAssert)
		h := x.head(n, tPanic)
		h.Flags |= model.OpImplicit
		raised = x.typedV(x.b.Ops().Convert(h, model.ConvertValue, code), tPanic)
	case msg == model.NoOp:
		raised = x.typedV(x.b.Ops().Zero(x.head(n, tEmptyData)), tEmptyData)
	case x.typeOf(msg) != nil && x.typeOf(msg).k == kUser && x.typeOf(msg).ref.kind == declError:
		raised = msg
	default:
		raised = x.errorString(n, msg)
	}
	x.raise(n, raised)
	x.b.Start(ok)
	return model.NoOp
}

// selfdestruct is selfdestruct(a) (suicide before 0.5): the builtin call (it sends the contract's balance to a, and
// before Cancun, EIP-6780, deletes its code), which ends the whole message call successfully, in every version of the EVM:
// nothing after it runs, in this function or its callers (Solidity documentation, "Deactivate and Self-destruct"; the
// catalogue's rule of the builtin says how it leaves).
func (x *bx) selfdestruct(n, callee treesitter.Node) model.ValIx {
	var vals []model.ValIx
	for _, a := range x.callArgs(n) {
		vals = append(vals, x.exprWant(a.n, elemT("address payable")))
	}
	ft := &st{k: kFunc, mems: []*st{elemT("address payable")}}
	sym := x.b.Sym(translate.SymSpec{Kind: model.SymFunction, Pkg: BuiltinPackage, Name: trimSpace(x.w.text(callee))})
	fr := x.b.Ops().FuncRef(model.OpHead{Site: x.site(callee), Prov: resolved, Type: x.p.intern(ft, x.b)}, model.FuncRefFunction, sym, model.NoOp)
	h := x.head(n, tVoid)
	h.Prov = resolved
	x.typedV(x.b.Ops().Call(h, model.CallPlain, fr, model.NoOp, vals...), tVoid)
	x.ctxRow(n, rSelfdestruct)
	x.b.Ops().NoReturn(x.site(n), resolved)
	x.b.Ensure() // what follows is unreachable
	return model.NoOp
}

// trimSpace is text with its white space collapsed.
func trimSpace(s string) string { return strings.Join(strings.Fields(s), " ") }
