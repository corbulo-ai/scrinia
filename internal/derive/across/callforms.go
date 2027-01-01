package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// functionArg reports whether operand x is a function value as the call site states it (catalog.LastFunc): a
// function or arrow expression, a function's reference, or a value whose static type is a function type; known false
// when its type may have a call signature or is not stated. A literal and a value of a basic, literal, collection,
// map, channel, pointer or tuple type is none.
func (a *fn) functionArg(x model.Operand) (isFn, known bool) {
	if !a.valid(x) {
		return false, false
	}
	switch op := a.b.Ops.Kind[x]; {
	case op == model.OpClosure || op == model.OpFuncRef || a.functionTyped(x):
		return true, true
	case op == model.OpLiteral:
		return false, true
	}
	switch a.kind(a.seenThrough(x)) {
	case model.TypeBasic, model.TypeLiteral, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan, model.TypePointer,
		model.TypeTuple:
		return false, true
	case model.TypeInvalid, model.TypeNamed, model.TypeFunc, model.TypeStruct, model.TypeInterface, model.TypeParam,
		model.TypeInstance, model.TypeUnresolved, model.TypeUnion, model.TypeIntersection, model.TypeMeta,
		model.TypeMemberType, model.TypeVariant:
	}
	return false, false
}

// What an argument is by the op that makes it, or by its type: the ops that never make a list; the type kinds that are one,
// and that never are; the basic types a list may have.
var (
	unlistedOps   = map[model.OpKind]bool{model.OpConstructObject: true, model.OpLiteral: true, model.OpClosure: true, model.OpFuncRef: true}
	listKinds     = map[model.TypeKind]bool{model.TypeSlice: true, model.TypeArray: true, model.TypeTuple: true}
	unlistedKinds = map[model.TypeKind]bool{model.TypeLiteral: true, model.TypeFunc: true, model.TypeStruct: true}
	// what makes a map, a struct or a function here (sq.Eq{…}), and the type kinds that may hold a text and do not say so
	madeWhole = map[model.OpKind]bool{model.OpConstructObject: true, model.OpConstructCollection: true, model.OpClosure: true, model.OpFuncRef: true}
	anyKinds  = map[model.TypeKind]bool{model.TypeInvalid: true, model.TypeInterface: true, model.TypeParam: true, model.TypeUnresolved: true, model.TypeUnion: true}
	anyBasics = map[model.BasicKind]bool{model.BasicAny: true, model.BasicUnknown: true, model.BasicObject: true}
)

// listArg reports whether operand x is an array or a tuple as the call site states it: known false when its type may be
// one or is not stated.
func (a *fn) listArg(x model.Operand) (is, known bool) {
	if !a.valid(x) {
		return false, false
	}
	op := a.b.Ops.Kind[x]
	if op == model.OpConstructCollection {
		return true, true
	}
	if unlistedOps[op] {
		return false, true
	}
	t := a.seenThrough(x)
	k := a.kind(t)
	if listKinds[k] {
		return true, true
	}
	return false, unlistedKinds[k] || k == model.TypeBasic && !anyBasics[a.b.Types.Basic[t]]
}

// lastFunc is the last argument of call op i that is a function value (functionArg), found from the last argument
// back past those that are none. known is false when an argument after the one found is not known to be none, or
// a spread stands for arguments the call site does not count.
func (a *fn) lastFunc(i int) (k int, found, known bool) {
	args := a.extra(i)
	spread := a.b.FirstSpread(model.OpIx(i))
	for k := len(args) - 1; k >= 0; k-- {
		a.w.Add(1)
		if spread >= 0 && k >= spread {
			return 0, false, false
		}
		isFn, known := a.functionArg(args[k])
		switch {
		case !known:
			return 0, false, false
		case isFn:
			return k, true, true
		}
	}
	return 0, false, true
}

// formHolds reports whether argument-form condition c holds at call op i (catalog.Positions.Holds), for an argument
// named by index or counted from the end (lastFunc); known false when the call site does not establish the form.
func (a *fn) formHolds(i int, c *catalog.Condition) (holds, known bool) {
	args := a.extra(i)
	k := int(c.Subject.Index)
	// a keyword argument (Python's) binds a parameter by its name, never a position: the positional arguments are
	// those before the first keyword one, and an argument the condition names by its keyword is passed when the
	// call passes that keyword
	positional := len(args)
	if fk := a.b.FirstKeyword(model.OpIx(i)); fk >= 0 && fk < positional {
		positional = fk
	}
	passed := k < positional
	if kw := c.Subject.Keyword; kw != "" && !passed && c.Subject.Index != catalog.LastFuncIndex {
		if at, ok := a.b.KeywordArg(model.OpIx(i), kw); ok && int(at) < len(args) {
			k, passed = int(at), true
		}
	}
	if c.Subject.Index == catalog.LastFuncIndex {
		var found bool
		if k, found, known = a.lastFunc(i); !known {
			return false, false
		}
		passed = found
	} else if sp := a.b.FirstSpread(model.OpIx(i)); sp >= 0 && k >= sp {
		return false, false // the spread may or may not pass it
	}
	switch c.Form {
	case catalog.FormPassed:
		return passed, true
	case catalog.FormAbsent:
		return !passed, true
	case catalog.FormFunction, catalog.FormNotFunction:
		if !passed {
			return false, true
		}
		isFn, known := a.functionArg(args[k])
		if !known {
			return false, false
		}
		return isFn == (c.Form == catalog.FormFunction), true
	case catalog.FormNotList, catalog.FormList:
		if !passed {
			return false, true
		}
		isList, known := a.listArg(args[k])
		return known && isList == (c.Form == catalog.FormList), known
	case catalog.FormTrue, catalog.FormNotTrue:
		if !passed {
			return c.Form == catalog.FormNotTrue, true
		}
		l, literal := a.b.AsLiteral(model.OpIx(args[k]))
		if !literal {
			return false, false // a variable decides it
		}
		lits, n := &a.b.Lits, l.Lit()
		isTrue := int(n) < len(lits.Kind) && lits.Kind[n] == model.LitBool && lits.Bits[n] == 1
		return isTrue == (c.Form == catalog.FormTrue), true
	case catalog.FormSet, catalog.FormNotSet:
		if !passed {
			return c.Form == catalog.FormNotSet, true
		}
		set, known := a.memberSet(args[k], c.Subject.Field)
		return known && set == (c.Form == catalog.FormSet), known
	case catalog.FormText:
		if !passed {
			return false, true
		}
		return a.textArg(args[k])
	case catalog.FormInvalid:
	}
	return false, false
}

// textArg reports whether operand x is a text as the call site states it: known false where its type may hold one and does not say so, as an
// interface's does.
func (a *fn) textArg(x model.Operand) (is, known bool) {
	if !a.valid(x) {
		return false, false
	}
	if l, literal := a.b.AsLiteral(model.OpIx(x)); literal && int(l.Lit()) < len(a.b.Lits.Kind) {
		return a.b.Lits.Kind[l.Lit()] == model.LitString, true
	}
	if madeWhole[a.b.Ops.Kind[a.madeBy(x)]] { // its type may be known by its name alone
		return false, true
	}
	t := a.seenThrough(x)
	k := a.kind(t)
	if k == model.TypeNamed || k == model.TypeInstance { // what a declared type is built on
		if t = a.b.Types.Elem[t]; t == model.NoType || int(t) >= len(a.b.Types.Kind) {
			return false, false
		}
		k = a.kind(t)
	}
	if k == model.TypeBasic {
		return a.b.Types.Basic[t] == model.BasicString, !anyBasics[a.b.Types.Basic[t]]
	}
	return false, !anyKinds[k]
}

// madeBy is the operation that makes value x, seen through what converts it to an interface.
func (a *fn) madeBy(x model.Operand) model.Operand {
	o := &a.b.Ops
	for steps := 0; steps < len(o.Kind) && o.Kind[x] == model.OpConvert && model.ConvertKind(o.Sub[x]) == model.ConvertToInterface && a.valid(o.A[x]); steps++ {
		a.w.Add(1)
		x = o.A[x]
	}
	return x
}

// memberSet reports whether argument x is an options object whose member name holds (catalog.FormSet): known false when x is
// no object written at the call, when a spread or a computed key may give the member, or when its value is no constant. A
// list, a function and a constant have no such member.
func (a *fn) memberSet(x model.Operand, name string) (set, known bool) {
	if !a.valid(x) {
		return false, false
	}
	kind := a.b.Ops.Kind[x]
	if kind == model.OpLiteral {
		return false, true
	}
	if kind == model.OpConstructObject {
		w, found, decided := a.literalMember(x, name)
		if !decided || !found {
			return false, decided
		}
		return a.isTrue(a.b.Ops.C[w])
	}
	if is, known := a.listArg(x); is && known {
		return false, true
	}
	is, known := a.functionArg(x)
	return false, is && known
}

// isTrue reports whether constant x counts as true in a condition: true, and a text that is not empty. known false for any other value.
func (a *fn) isTrue(x model.Operand) (is, known bool) {
	if a.nilConstant(x) {
		return false, true
	}
	l, literal := a.b.AsLiteral(model.OpIx(x))
	if !a.valid(x) || !literal {
		return false, false
	}
	lits, n := &a.b.Lits, l.Lit()
	if int(n) >= len(lits.Kind) {
		return false, false
	}
	if lits.Kind[n] == model.LitBool {
		return lits.Bits[n] == 1, true
	}
	s, ok := a.constString(x)
	return ok && s != "", ok
}

// formUndecided reports whether call op i does not establish a condition on its form that rule's summary or
// wiring states (catalog.SummaryConditions, catalog.Wiring.Conditions).
func (a *fn) formUndecided(i int, rule *Rule) bool {
	pos := callPositions{a: a, i: i}
	if rule.Summary != nil && catalog.Undecided(catalog.SummaryConditions(rule.Summary), pos) {
		return true
	}
	for _, wr := range rule.Wiring {
		a.w.Add(1)
		if catalog.Undecided(wr.Wiring.Conditions(), pos) {
			return true
		}
	}
	return false
}

// callableOf is the declaration key of the callable op makes a value of: a closure's from the group's closure rows
// (Function.Closures), never guessed from its symbol; a function's or method's from its symbol (callableKey). Zero
// when the group has no closure of the symbol's ordinal.
func (a *fn) callableOf(op uint32) model.KeyHash {
	s := model.SymIx(a.b.Ops.A[op])
	if a.b.Ops.Kind[op] != model.OpClosure {
		return a.callableKey(s)
	}
	if int(s) >= len(a.b.Syms.Kind) {
		return model.KeyHash{}
	}
	return a.closures[a.b.Syms.Ord[s]]
}

// Holds is the condition's truth at the call (fn.formHolds).
func (c callPositions) Holds(cond *catalog.Condition) (holds, known bool) {
	return c.a.formHolds(c.i, cond)
}

// valuePositions is the mapping of a rule of a function type at a call of a value of that type: the rule's
// receiver is the value called (operand slot 0), its arguments the call's.
type valuePositions struct{ callPositions }

func (v valuePositions) Of(e catalog.Endpoint, s *catalog.Summary) []uint32 {
	if e.Kind == model.PositionReceiver {
		return []uint32{0}
	}
	return v.callPositions.Of(e, s)
}
