package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// absentLit is the absent-value literal kind of value v (LitNil or LitUndefined), or LitInvalid.
func (p *predBuilder) absentLit(v uint32) model.LitKind {
	o := &p.b.Ops
	if v >= p.s.nops || o.Kind[v] != model.OpLiteral {
		return model.LitInvalid
	}
	if k := p.b.Lits.Kind[o.A[v]]; k == model.LitNil || k == model.LitUndefined {
		return k
	}
	return model.LitInvalid
}

// absenceTests are the predicate kinds of a comparison with an absent-value literal, by operator and
// literal, and whether the operator is the negated one. A strict comparison tests the one absent value it names; a
// loose one tests nil and undefined alike. No language is named: the rows follow from the operator and literal kinds.
var absenceTests = map[model.OperatorKind]struct {
	nil, undefined model.PredKind
	negated        bool
}{
	model.OperatorEq:      {model.PredIsNil, model.PredIsUndefined, false},
	model.OperatorNe:      {model.PredIsNil, model.PredIsUndefined, true},
	model.OperatorLooseEq: {model.PredIsNullish, model.PredIsNullish, false},
	model.OperatorLooseNe: {model.PredIsNullish, model.PredIsNullish, true},
}

// covers is which absent values a test of kind k on subject v excludes. A nullish or truth test
// excludes them all by its own meaning. A nil or undefined test excludes them all in a language with one absent
// value; in a language with an undefined value distinct from nil it does so only by v's declared type, when that
// type holds no value of the other absent kind and is established; otherwise the other one remains.
func (p *predBuilder) covers(k model.PredKind, v uint32) model.AbsentCover {
	if k == model.PredIsNullish || k == model.PredTruthy {
		return model.CoversAll
	}
	other, test := otherAbsent[k]
	if !test {
		return model.CoverInvalid
	}
	if p.sem&model.UnitUndefined == 0 {
		return model.CoversAll
	}
	if v >= p.s.nops || mayHold(p.b, p.b.Ops.Type[v], other, p.w) || other == model.BasicUndefined && p.mayBeOmitted(v) {
		return model.CoversNone
	}
	return model.CoversDeclared
}

// otherAbsent is, per test of one absent value, the type of the other absent value a language with both can hold.
var otherAbsent = map[model.PredKind]model.BasicKind{model.PredIsNil: model.BasicUndefined, model.PredIsUndefined: model.BasicUntypedNil}

// mayBeOmitted reports whether value v, through its exact definitions, is an optional parameter, a member read or
// an element read: a value the language leaves undefined when the caller omits it or the object lacks it, while
// the type the body states for it is the present value's type only.
func (p *predBuilder) mayBeOmitted(v uint32) bool {
	o := &p.b.Ops
	for steps := 0; v < p.s.nops && steps <= len(o.Kind); steps++ {
		p.w.Add(1)
		k := o.Kind[v]
		if k != model.OpUse {
			return k == model.OpParam && model.ParamKind(o.Sub[v]) == model.ParamOptional || k == model.OpFieldRead || k == model.OpElemRead
		}
		d, ok := p.exactDef(v)
		if !ok {
			return false
		}
		v = d
	}
	return false
}

// mayHold reports whether a value of type t may be of the absent basic kind other, by the type as declared; a
// type not established (none, any, unknown, a type parameter, an unresolved type, an intersection) may. A named
// type may too: its row does not say whether it is a type alias, which can stand for a union with that value.
// Union terms are followed with an explicit stack (no recursion), each step charged to the work fuse.
func mayHold(b *model.Body, t model.TypeIx, other model.BasicKind, w *work) bool {
	ts := &b.Types
	stack := []model.TypeIx{t}
	for len(stack) > 0 {
		w.Add(1)
		t, stack = stack[len(stack)-1], stack[:len(stack)-1]
		if t == model.NoType || int(t) >= len(ts.Kind) {
			return true
		}
		switch ts.Kind[t] {
		case model.TypeBasic:
			if b := ts.Basic[t]; b == other || b == model.BasicAny || b == model.BasicUnknown {
				return true
			}
		case model.TypeLiteral:
			stack = append(stack, ts.Elem[t])
		case model.TypeUnion:
			sp := ts.Members[t]
			stack = append(stack, b.TypeMembers.Type[sp.Off:sp.Off+sp.N]...)
		case model.TypeNamed, model.TypeInstance, model.TypeParam, model.TypeUnresolved, model.TypeIntersection,
			model.TypeMemberType, model.TypeInvalid:
			return true
		case model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeFunc,
			model.TypeStruct, model.TypeInterface, model.TypeTuple, model.TypeMeta, model.TypeVariant:
		}
	}
	return false
}
