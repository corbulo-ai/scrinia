package across

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// recordParts writes AcrossLibrary.Part (spec 7 S-7): for each call whose effect rows give its operands the roles of
// a text it composes (its result 0), the place of each argument among the value parts of that text, on the library
// rows from that argument into result 0; NoPart on every other row. Read from the call's own operands only, never a trajectory:
//   - a format (EffectFormat, EffectFormatBraces): when the format operand is a string literal of this body whose
//     value parts are all plain in the syntax its role states (model.FormatPieces) and the call passes exactly one
//     argument per value part after it, argument k after the format is part k and the format's row is PartTemplate;
//     otherwise no argument's place is stated;
//   - written in operand order (EffectTextPart, fmt.Sprint): when every such operand is a string (fmt puts a space
//     between two operands neither of which is a string, which a type the body does not state as string may be),
//     the k-th is part k;
//   - joined onto or resolved against a base (EffectBase, then EffectPathElement or EffectURL operands): the base is
//     part 0 and the others follow in operand order;
//   - joined with slashes (EffectPathElement alone): the elements in operand order;
//   - joined with a separator (EffectSeparator, strings.Join): the elements are a slice's, whose number and order the
//     call does not state: no place is stated.
func (a *fn) recordParts(x *model.AcrossFacts) {
	l := &x.Library
	l.Part = make([]uint32, len(l.Call))
	for r := range l.Part {
		a.w.Add(1)
		l.Part[r] = model.NoPart
	}
	roles := map[model.OpIx]map[uint32]model.EffectRole{}
	e := &x.Effects
	for r, c := range e.Call {
		a.w.Add(1)
		if e.Operand[r] == model.NoIndex || e.Field[r] != model.NoStr {
			continue
		}
		if textRoles[e.Role[r]] {
			if roles[c] == nil {
				roles[c] = map[uint32]model.EffectRole{}
			}
			roles[c][e.Operand[r]] = e.Role[r]
		}
	}
	byCall := map[model.OpIx][]int{}
	for r, c := range l.Call {
		a.w.Add(1)
		if l.End[r] == model.EndResult && l.To[r] == 0 && l.From[r] != model.NoIndex { // the text is the call's result 0
			byCall[c] = append(byCall[c], r)
		}
	}
	calls := make([]model.OpIx, 0, len(roles))
	for c := range roles {
		a.w.Add(1)
		calls = append(calls, c)
	}
	sort.Slice(calls, func(i, j int) bool { return calls[i] < calls[j] })
	for _, c := range calls {
		a.w.Add(1)
		place := a.textPlaces(c, roles[c])
		for _, r := range byCall[c] {
			a.w.Add(1)
			if p, ok := place[l.From[r]]; ok {
				l.Part[r] = p
			}
		}
	}
}

// textRoles are the roles an operand of a call composing a text has (an EffectURL operand composes one only with a
// base: new URL(path, base)).
var textRoles = map[model.EffectRole]bool{model.EffectFormat: true, model.EffectFormatBraces: true, model.EffectTextPart: true, model.EffectPathElement: true,
	model.EffectSeparator: true, model.EffectBase: true, model.EffectURL: true}

// textPlaces are the places (AcrossLibrary.Part) of call op c's operand slots, given its text roles by slot; an
// empty map when the call states none.
func (a *fn) textPlaces(c model.OpIx, roles map[uint32]model.EffectRole) map[uint32]uint32 {
	slots := make([]uint32, 0, len(roles))
	has := map[model.EffectRole]bool{}
	for s, r := range roles {
		a.w.Add(1)
		slots = append(slots, s)
		has[r] = true
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i] < slots[j] })
	out := map[uint32]uint32{}
	switch {
	case has[model.EffectFormat] || has[model.EffectFormatBraces]:
		var f uint32
		var syntax model.EffectRole
		for _, s := range slots {
			a.w.Add(1)
			if model.FormatRole(roles[s]) {
				f, syntax = s, roles[s]
			}
		}
		x, ok := a.b.CallOperand(c, f)
		if !ok {
			return out
		}
		format, ok := a.constString(x)
		if !ok {
			return out
		}
		pieces, ok := model.FormatPieces(syntax, format)
		if !ok {
			return out
		}
		args := a.argumentsAfter(c, f)
		if len(args) != len(pieces)-1 {
			return out // a verb with no argument, or an argument with no verb: fmt writes a %!… note in the text
		}
		out[f] = model.PartTemplate
		for k, s := range args {
			a.w.Add(1)
			out[s] = uint32(k)
		}
	case has[model.EffectSeparator]:
	case has[model.EffectTextPart]:
		for _, s := range slots {
			a.w.Add(1)
			x, ok := a.b.CallOperand(c, s)
			if !ok || !a.isString(x) {
				return map[uint32]uint32{}
			}
			out[s] = uint32(len(out))
		}
	default:
		for _, s := range slots {
			a.w.Add(1)
			if roles[s] == model.EffectBase {
				out[s] = 0
			}
		}
		for _, s := range slots {
			a.w.Add(1)
			if r := roles[s]; r == model.EffectPathElement || r == model.EffectURL && has[model.EffectBase] {
				out[s] = uint32(len(out))
			}
		}
		if !has[model.EffectPathElement] && !has[model.EffectBase] {
			return map[uint32]uint32{} // an EffectURL operand alone composes nothing
		}
	}
	return out
}

// argumentsAfter are the operand slots of call op c's arguments after the one in slot f, in order: a packed
// variadic slice's elements in its place (model.PackedSlot).
func (a *fn) argumentsAfter(c model.OpIx, f uint32) []uint32 {
	n := uint32(len(a.extra(int(c))))
	p, packed := a.b.Packed(c)
	var out []uint32
	for k := f - 3 + 1; k < n; k++ {
		a.w.Add(1)
		if packed && k == n-1 && a.extra(int(c))[k] == model.Operand(p) {
			for e := range a.b.PackedElems(c) {
				a.w.Add(1)
				out = append(out, model.PackedSlot(n, uint32(e)))
			}
			continue
		}
		out = append(out, 3+k)
	}
	return out
}

// isString reports whether operand x's type is a basic string (seen through a conversion to an interface).
func (a *fn) isString(x model.Operand) bool {
	o := &a.b.Ops
	for a.valid(x) && o.Kind[x] == model.OpConvert && model.ConvertKind(o.Sub[x]) == model.ConvertToInterface {
		a.w.Add(1)
		x = o.A[x]
	}
	if !a.valid(x) {
		return false
	}
	t := o.Type[x]
	return int(t) < len(a.b.Types.Kind) && a.b.Types.Kind[t] == model.TypeBasic && a.b.Types.Basic[t] == model.BasicString
}
