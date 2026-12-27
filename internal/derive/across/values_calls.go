package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// deterministicCall reports whether call op i is one value with another call of its callee and operands: a plain
// call whose one closed link row names a library callee whose rule, read at the version required, is
// deterministic, its callee returned; no dispatch node or method the library calls on an operand. In a language
// whose declared types the run time does not check, link's row may instead be one Open row resting on such a type
// (UncheckedType): every operand proven primitive settles it.
func (a *fn) deterministicCall(n *numbering, i int) (catalog.Callee, bool) {
	op := model.OpIx(i)
	if model.CallMode(a.b.Ops.Sub[i]) != model.CallPlain || n.calls.Dispatch[op] || len(n.calls.Registered[op]) > 0 {
		return catalog.Callee{}, false
	}
	var keys []model.KeyHash
	keys = append(keys, n.calls.LibCall[op]...)
	for _, r := range n.calls.Open[op] {
		a.w.Add(1)
		if r.Reason != model.ReasonUncheckedType || r.Gap.Kind != GapCallee || a.sem&model.UnitUndefined == 0 {
			return catalog.Callee{}, false
		}
		keys = append(keys, r.Gap.Ref)
	}
	if len(keys) != 1 {
		return catalog.Callee{}, false
	}
	c, ok := n.calls.Callees[keys[0]]
	if !ok || c.Assumed {
		return catalog.Callee{}, false
	}
	rule, _ := n.lib.Rule(c.Name)
	if rule == nil || rule.Summary == nil || rule.Summary.Deterministic == "" {
		return catalog.Callee{}, false
	}
	if a.sem&model.UnitUndefined == 0 {
		return c.Name, true // the language checks the operands' declared types
	}
	proven := true
	model.ValueOperands(a.b, i, func(v model.OpIx, slot uint32) {
		a.w.Add(1)
		if slot != 0 && !a.provenPrimitive(uint32(v)) { // slot 0 is the callee value
			proven = false
		}
	})
	return c.Name, proven
}

// plainUse reports whether op i is a use of a local that is no cell: its value is its definition's, by derive's
// def→use rows.
func (a *fn) plainUse(i int) bool {
	return a.b.Ops.Kind[i] == model.OpUse && !a.storage[model.LocalIx(a.b.Ops.A[i])]
}

// provenPrimitive reports whether value v is a primitive by how the code makes it, never by a declared type (the
// run time does not check one): a literal of a primitive type, an operator's result, an implicit coercion's, or a
// use of a local whose one Exact definition is such a value. Calling a deterministic library function on it runs
// no code of the program (no toString, valueOf or getter).
func (a *fn) provenPrimitive(v uint32) bool {
	o := &a.b.Ops
	for range o.Kind { // a chain of uses is at most one per op
		a.w.Add(1)
		if int(v) >= len(o.Kind) {
			return false // a merge: several definitions
		}
		switch k := o.Kind[v]; {
		case k == model.OpUse && !a.storage[model.LocalIx(o.A[v])]:
			def, ok := a.exactDefs()[v]
			if !ok {
				return false
			}
			v = def
		case k == model.OpLiteral:
			return a.primitiveType(o.Type[v])
		default:
			return k == model.OpOperator || k == model.OpConvert && model.ConvertKind(o.Sub[v]) == model.ConvertCoerce
		}
	}
	return false
}

// exactDefs are the body's Use ops' definitions, for the def→use rows derive found Exact (computed once).
func (a *fn) exactDefs() map[uint32]uint32 {
	if a.defs == nil {
		a.defs = map[uint32]uint32{}
		d := a.d
		for r, to := range d.DefUse.To {
			a.w.Add(1)
			if d.DefUse.Reason[r] == model.DefUseExact && d.DefUse.From[r] != model.NoIndex {
				a.defs[uint32(to)] = d.DefUse.From[r]
			}
		}
	}
	return a.defs
}

// runsCode reports whether op i may run a callable of the program its operands' types choose (OpOverloadable): a
// conversion, an operator method, an accessor, an iteration protocol. In a language whose declared types the run
// time does not check (UnitUndefined), an operator of the front end's Overloadable mark runs none when every operand
// is a primitive by how the code makes it (provenPrimitive, following each use to its one Exact definition, which
// the front end does not): ToPrimitive and ToNumeric of a primitive call nothing (ECMA-262 §7.1.1), so a < b of
// two such values is a value of its operands like a === b. Not an operator that reads state no access states (in)
// or a loose comparison (stateOperators).
func (a *fn) runsCode(i int) bool {
	o := &a.b.Ops
	if o.Flags[i]&model.OpOverloadable == 0 || a.readsFulfilled(i) {
		// an await of a value typed a promise reads its fulfilled value (awaitReads): an object given at the await,
		// whose read decides what it is (a gap when the operand is not decided a promise: decideGaps)
		return false
	}
	if a.sem&model.UnitUndefined == 0 || o.Kind[i] != model.OpOperator || stateOperators[model.OperatorKind(o.Sub[i])] {
		return true
	}
	primitive := true
	model.ValueOperands(a.b, i, func(v model.OpIx, _ uint32) {
		primitive = primitive && a.provenPrimitive(uint32(v))
	})
	return !primitive
}

// primitiveType reports a type whose values are primitives: a primitive basic type or a literal type of one.
func (a *fn) primitiveType(t model.TypeIx) bool {
	k := a.kind(t)
	if k == model.TypeLiteral {
		return a.primitiveType(a.b.Types.Elem[t])
	}
	return k == model.TypeBasic && undefinedPrimitives[a.b.Types.Basic[t]]
}

// undefinedPrimitives are the basic kinds of the primitive values of a language with an undefined value.
var undefinedPrimitives = map[model.BasicKind]bool{model.BasicFloat: true, model.BasicString: true, model.BasicBool: true,
	model.BasicBigInt: true, model.BasicUntypedNil: true, model.BasicUndefined: true, model.BasicUntypedString: true,
	model.BasicUntypedFloat: true, model.BasicUntypedInt: true, model.BasicUntypedBool: true}
