package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// textOrigin reads, for an access form (accessOf), what an operand is written with inside the function: a value is
// followed back through the uses of a local to the definition derive found exact for it, through each input of a
// merge (every definition reaching the use: they must all decide, and agree), and is decided where it is a literal.
// A statement's text is also read from the first operand of a concatenation (a + b, a template literal's parts)
// and from the format of a formatting call (a callee whose rule gives an operand a format role) up to its first
// value part (model.FormatLead): what is written at run time after a literal start does not change the statement's first keyword. A
// value computed any other way (a parameter, a call's result, a field) decides nothing.
type textOrigin struct {
	a     *fn
	calls Calls
	lib   *Library
	seen  map[uint32]bool // the values being followed: a cycle of merges decides nothing
}

// statement is the verb class of the SQL text v is written with (model.StatementAccess).
func (t *textOrigin) statement(v uint32) (model.EffectAccess, bool) {
	return t.each(v, func(u uint32) (model.EffectAccess, bool) {
		s, ok := t.leading(u, 0)
		if !ok {
			return model.AccessInvalid, false
		}
		return model.StatementAccess(s)
	})
}

// openMode is the direction of the open flags or mode v is: an integer literal's flag set (model.OpenFlagsAccess), a
// string literal's mode (model.OpenModeAccess). Of flags put together where they are given (C's O_WRONLY | O_CREAT), one that opens for
// writing decides, whatever the others are.
func (t *textOrigin) openMode(v uint32) (model.EffectAccess, bool) {
	b := t.a.b
	return t.each(v, func(u uint32) (model.EffectAccess, bool) {
		if b.Ops.Kind[u] == model.OpOperator && model.OperatorKind(b.Ops.Sub[u]) == model.OperatorOr {
			x, _ := t.openMode(uint32(b.Ops.A[u]))
			y, _ := t.openMode(uint32(b.Ops.B[u]))
			if x == model.AccessWrite || y == model.AccessWrite {
				return model.AccessWrite, true
			}
			return x, x == y && x == model.AccessRead
		}
		if b.Ops.Kind[u] != model.OpLiteral {
			return model.AccessInvalid, false
		}
		lit := uint32(b.Ops.A[u])
		if lit >= uint32(len(b.Lits.Kind)) {
			return model.AccessInvalid, false
		}
		if k := b.Lits.Kind[lit]; k == model.LitInt {
			return model.OpenFlagsAccess(b.Lits.Bits[lit])
		} else if s := b.Lits.Text[lit]; k == model.LitString && s != model.NoStr {
			return model.OpenModeAccess(b.Strings.At(s))
		}
		return model.AccessInvalid, false // a literal of another kind is no flag set or mode
	})
}

// literalIs is whether v is written with the string literal text at every definition reaching it (holds), or with
// another literal at every one (not holds); decided false when some definition is no string literal (a parameter, a
// computed text) or the definitions disagree (TextLabel: the event name a registration is given).
func (t *textOrigin) literalIs(v uint32, text string) (holds, decided bool) {
	b := t.a.b
	return eachDef(t, v, func(u uint32) (bool, bool) {
		if b.Ops.Kind[u] != model.OpLiteral {
			return false, false
		}
		lit := uint32(b.Ops.A[u])
		if lit >= uint32(len(b.Lits.Kind)) || b.Lits.Kind[lit] != model.LitString || b.Lits.Text[lit] == model.NoStr {
			return false, false
		}
		return b.Strings.At(b.Lits.Text[lit]) == text, true
	})
}

// each decides v by f at each definition it is written with (the exact definition of a local's use, every input of
// a merge), the answer when all agree.
func (t *textOrigin) each(v uint32, f func(u uint32) (model.EffectAccess, bool)) (model.EffectAccess, bool) {
	return eachDef(t, v, f)
}

// eachDef is each over answers of any type.
func eachDef[T comparable](t *textOrigin, v uint32, f func(u uint32) (T, bool)) (T, bool) {
	var none T
	a := t.a
	a.w.Add(1)
	if t.seen[v] {
		return none, false
	}
	t.seen[v] = true
	defer delete(t.seen, v)
	nops := uint32(len(a.b.Ops.Kind))
	if v >= nops {
		m := v - nops
		if m >= uint32(len(a.d.Merges.In)) {
			return none, false
		}
		sp := a.d.Merges.In[m]
		if sp.N == 0 || sp.Off+sp.N > uint32(len(a.d.In.Value)) {
			return none, false
		}
		var ans T
		found := false
		for _, in := range a.d.In.Value[sp.Off : sp.Off+sp.N] {
			a.w.Add(1)
			if in == model.NoIndex {
				return none, false // no definition along that edge
			}
			d, ok := eachDef(t, in, f)
			if !ok || found && d != ans {
				return none, false
			}
			ans, found = d, true
		}
		return ans, true
	}
	if def, ok := t.def(v); ok {
		return eachDef(t, def, f)
	}
	return f(v)
}

// def is the definition a use of a local (not a cell) is written with, when derive found one exact; false for any
// other value.
func (t *textOrigin) def(v uint32) (uint32, bool) {
	a := t.a
	o := &a.b.Ops
	if o.Kind[v] != model.OpUse {
		return 0, false
	}
	if l := model.LocalIx(o.A[v]); int(l) < len(a.storage) && a.storage[l] {
		return 0, false // a cell: what it holds at the use is a memory question
	}
	def, ok := a.exactDefs()[v]
	return def, ok
}

// leading is the literal text value u starts with: a string literal's whole text, a concatenation's first operand's,
// a converted value's, a formatting call's format up to its first verb; depth bounds the chain (a body's ops).
func (t *textOrigin) leading(u uint32, depth int) (string, bool) {
	a := t.a
	o := &a.b.Ops
	a.w.Add(1)
	if depth > len(o.Kind) || u >= uint32(len(o.Kind)) {
		return "", false
	}
	if def, ok := t.def(u); ok {
		if def >= uint32(len(o.Kind)) {
			return "", false // a merge: each input is decided on its own (each)
		}
		return t.leading(def, depth+1)
	}
	k := o.Kind[u]
	if k == model.OpLiteral {
		lit := uint32(o.A[u])
		if lit < uint32(len(a.b.Lits.Kind)) && a.b.Lits.Kind[lit] == model.LitString && a.b.Lits.Text[lit] != model.NoStr {
			return a.b.Strings.At(a.b.Lits.Text[lit]), true
		}
		return "", false
	}
	if k == model.OpOperator && model.OperatorKind(o.Sub[u]) == model.OperatorAdd || k == model.OpConvert {
		return t.leading(uint32(o.A[u]), depth+1)
	}
	if k != model.OpCall {
		return "", false // computed another way: its text is not written here
	}
	f, syntax, ok := t.format(int(u))
	if !ok {
		return "", false
	}
	s, ok := t.leading(f, depth+1)
	if !ok {
		return "", false
	}
	return model.FormatLead(syntax, s) // the constant text before the first value part
}

// format is the operand of call i its callee's rules give a format role (fmt.Sprintf's format, EffectFormat; Rust's
// format!'s, EffectFormatBraces), with that role, when the call's every ruled callee states one of one role at the
// same operand.
func (t *textOrigin) format(i int) (uint32, model.EffectRole, bool) {
	a := t.a
	slot, syntax, found := uint32(0), model.EffectRoleInvalid, false
	for _, key := range t.calls.ruledCallees(model.OpIx(i)) {
		a.w.Add(1)
		rule, _ := t.lib.Rule(t.calls.Callees[key].Name)
		if rule == nil {
			return 0, 0, false
		}
		at := false
		for _, r := range rule.Roles {
			a.w.Add(1)
			if !model.FormatRole(r.Role.Role) {
				continue
			}
			slots := a.operandSlots(i, r.Role.At, &catalog.Summary{Params: r.Role.At.Index + 1})
			if len(slots) != 1 || found && (slots[0] != slot || r.Role.Role != syntax) {
				return 0, 0, false
			}
			slot, syntax, found, at = slots[0], r.Role.Role, true, true
		}
		if !at {
			return 0, 0, false
		}
	}
	if !found {
		return 0, 0, false
	}
	v, ok := a.b.CallOperand(model.OpIx(i), slot)
	return uint32(v), syntax, ok
}
