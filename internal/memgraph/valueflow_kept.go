package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/catalog/imports"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A property of no declaration (an object literal's, an untyped object's) is no place of the value-flow run (kept properties): a read names a property, not the object holding it, so which reads read
// it is no fact the index holds. Written into an object the function makes and keeps (no other code gets the
// object), its reads are the function's own reads of that object, which derive across's origin sets already name:
// the value goes on through them. Written into any other object, the value escapes, for the reason the object leaves
// the function by; a read of such a property elsewhere is Open (valueExpr: no declaration to read).

// typeScript is the language whose library and syntax call methods by the names of imports.LanguageCalls.
var typeScript = []string{"TypeScript/JavaScript"}

// propertyWrite handles field write op i of f when it writes a property of no declaration: what it stores escapes
// unless every object it is written into is one f makes and keeps.
func (vf *valueFlow) propertyWrite(f *fnInfo, i uint32) {
	gr := vf.gr
	name, named := gr.memberName(f.value(i))
	if named && imports.LanguageCalls(name) && gr.ownIn(f.fileNode, typeScript) {
		vf.into(vf.operand(f, i, 2), vf.escTo(model.ReasonOutsideCode)) // the language calls it, of any object: JSON.stringify({toJSON: f})
	}
	decl := false
	gr.Fwd.Edges(f.value(i), graphaccess.FamLink, func(k uint32) {
		decl = decl || gr.Fwd.Kind[k] == model.EdgeVFieldWrite && gr.Kinds[gr.Fwd.To[k]] == KindDecl
	})
	if decl {
		return
	}
	why := model.ReasonInvalid
	if !named {
		why = model.ReasonNotBuilt // a property of no name (a computed key): no read names it
	}
	if why == model.ReasonInvalid {
		some := false
		vf.originRows(f, i, func(operand uint32, s model.SetID) {
			if operand != 0 {
				return
			}
			for _, m := range cellbind.Members(f.x, s) {
				some = true
				if r := vf.keptWhy(f, m); r != model.ReasonInvalid && (why == model.ReasonInvalid || escapeBefore(r, why)) {
					why = r
				}
			}
		})
		if !some {
			why = model.ReasonNotBuilt // written into no object the function's facts name
		}
	}
	if why != model.ReasonInvalid {
		vf.into(vf.operand(f, i, 2), vf.escTo(why))
	}
}

// originRows visits f's origin rows of op i: their operand and set.
func (vf *valueFlow) originRows(f *fnInfo, i uint32, visit func(operand uint32, s model.SetID)) {
	or := &f.x.Origins
	for k, op := range or.Op {
		if uint32(op) == i {
			visit(or.Operand[k], or.Set[k])
		}
	}
}

// keptWhy is why object m of f may be held beyond f (ReasonInvalid: f made it and keeps it), worked out once per
// function: an object f does not make (a parameter's, a read's, a capture's, a call's result) is held by other code
// (NoPointsTo); one f makes leaves it by any use of it but the base of a property read or write and the receiver of a
// call — handed as an argument to code with no facts (that call's reason) or to a repository callee, whose reads of
// its properties are Open (NoPointsTo), stored anywhere, captured, sent, or returned (to callers not all stated:
// OutsideCode; else NoPointsTo).
func (vf *valueFlow) keptWhy(f *fnInfo, m uint32) model.Reason {
	held, ok := vf.kept[f]
	if !ok {
		held = vf.heldBeyond(f)
		vf.kept[f] = held
		vf.bytes += int64(16 * (len(held) + 1))
	}
	if cellbind.Foreign(f.x, m) {
		return model.ReasonNoPointsTo
	}
	return held[m]
}

// looksAt reports whether the function that call op of f names only looks at what it is given in operand slot, and
// gives nothing of it back (imports.LookedAt, GivesNothingBack).
func looksAt(f *fnInfo, op, slot uint32) bool {
	if slot == model.OperandSelf || slot < firstArgument {
		return false
	}
	pkg, name := outsideCallee(f, op)
	all, first := imports.LookedAt(pkg, name)
	return imports.GivesNothingBack(pkg) && (all || first && slot == firstArgument)
}

// heldBeyond is, per object f makes that leaves it, why (keptWhy).
func (vf *valueFlow) heldBeyond(f *fnInfo) map[uint32]model.Reason {
	gr := vf.gr
	out := map[uint32]model.Reason{}
	leaves := func(s model.SetID, why model.Reason) {
		for _, m := range cellbind.Members(f.x, s) {
			if was, ok := out[m]; !ok || escapeBefore(why, was) {
				out[m] = why
			}
		}
	}
	o, or := &f.b.Ops, &f.x.Origins
	for k, op := range or.Op {
		operand := or.Operand[k]
		switch kd := o.Kind[op]; {
		case (kd == model.OpFieldRead || kd == model.OpFieldWrite) && operand == 0:
			// the object whose property is read or written
		case (kd == model.OpCall || kd == model.OpOpaqueCall) && operand <= 1:
			// the callee value, or the object a method is called on
		case kd == model.OpCall && looksAt(f, uint32(op), operand):
			// given to a function that only looks at it (JSON.stringify({ … })): it stays in f
		case (kd == model.OpCall || kd == model.OpOpaqueCall) && operand != model.OperandSelf:
			v := f.value(uint32(op))
			why := model.ReasonNoPointsTo
			if kd == model.OpOpaqueCall || gr.Flags[v]&FlagIndirect == 0 && len(staticCallees(gr, v)) == 0 {
				why = callReason(gr, v, model.ReasonOutsideCode)
			}
			leaves(or.Set[k], why)
		case operand == model.OperandSelf || kd == model.OpDefine || kd == model.OpAssign || kd == model.OpUse ||
			kd == model.OpMerge || kd == model.OpConvert || kd == model.OpTypeAssert || kd == model.OpExtract || kd == model.OpOperator:
			// the op's own value; a local's definition or read, a join, a conversion or assertion, a comparison: the
			// object stays in f
		default:
			leaves(or.Set[k], model.ReasonNoPointsTo)
		}
	}
	owner := gr.Owner[f.value(0)]
	why := model.ReasonNoPointsTo
	if vf.callerReason(owner) != model.ReasonInvalid {
		why = model.ReasonOutsideCode
	}
	for _, s := range f.x.Returns.Set {
		leaves(s, why)
	}
	return out
}

// staticCallees are the callables call node v's stored rows name, through its dispatch nodes' candidates; no
// creation row, and no method a library calls on an operand (EdgeKCallback): the call's own callees.
func staticCallees(gr *Graph, v uint32) []uint32 {
	var out []uint32
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || gr.Fwd.Kind[e] == model.EdgeKCallback || callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation != 0 || gr.Kinds[x] != KindCallable {
			return
		}
		if gr.Fn(x) {
			out = append(out, x)
			return
		}
		gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) {
			if t := gr.Fwd.To[r]; gr.Fn(t) {
				out = append(out, t)
			}
		})
	})
	return out
}
