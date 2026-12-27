package link

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// positionalOpen is why call op i's arguments do not bind its callee's parameters by position (ReasonNotBuilt),
// or ReasonInvalid when they do: one argument per parameter, a variadic one receiving the one slice the call packs
// or spreads (model.Packed, OpSpread; the implicit nil literal when it packs nothing). They do not when an argument
// is spread among the others (a CallArgs row: its elements bind the following parameters, however many it holds),
// or when the callee is variadic and the call passes its trailing arguments one by one (they become the elements
// of the variadic parameter's value). An argument past the callee's last parameter binds to none (values counts
// it): the others bind by position.
func positionalOpen(b *model.Body, i int, ref uint32) model.Reason {
	if b.FirstSpread(model.OpIx(i)) >= 0 {
		return model.ReasonInvalid // its arguments bind as values states (AuxFromSpread)
	}
	o, ty := &b.Ops, &b.Types
	t := o.Type[ref]
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeFunc {
		return model.ReasonInvalid
	}
	if ty.Flags[t]&model.TypeVariadic != 0 {
		if _, packed := b.Packed(model.OpIx(i)); !packed && o.Flags[i]&model.OpSpread == 0 && !b.PacksNothing(model.OpIx(i)) {
			return model.ReasonNotBuilt
		}
	}
	return model.ReasonInvalid
}

// values links a call's arguments to the parameters of a repository callee (one row per parameter: a variadic
// parameter receives the one slice translate passes for it; each argument at or after a rest parameter's position
// is an element of the rest parameter's fresh collection, AuxRestElement; from a call's first spread argument on,
// one candidate row per parameter, AuxFromSpread), its receiver, and its results. An
// argument past the last parameter of a callee without a rest parameter binds to none (the callee can reach it
// only through an opaque arguments object): no row, counted.
func (l *linker) values(f *fn, i int, t target, args []model.Operand, recv uint32, prov model.Provenance, reason model.Reason) {
	if !t.repo {
		return
	}
	e := &l.lk.r.Exports
	params, results := e.Params[t.row], e.Results[t.row]
	rest := ^uint32(0)
	if e.Flags[t.row]&model.ExportRest != 0 && params > 0 {
		rest = params - 1
	}
	nops := uint32(len(f.body.Ops.Kind))
	lead := f.body.Ops.Extra[i].N - uint32(len(args)) // args may omit leading operands (a method expression's receiver)
	spread := uint32(len(args))                       // the first spread argument's position among args; len(args) when none
	if k := f.body.FirstSpread(model.OpIx(i)); k >= 0 {
		spread = uint32(k) - lead
	}
	keyword := uint32(len(args)) // the first keyword argument's position among args; len(args) when none
	if k := f.body.FirstKeyword(model.OpIx(i)); k >= 0 {
		keyword = uint32(k) - lead
	}
	for j, a := range args {
		if uint32(a) >= nops || uint32(j) >= spread || uint32(j) >= keyword {
			continue
		}
		// The hop starts at the call site: the argument is the call's operand at the position in aux. A trajectory
		// that enters the callee here leaves it by the result hop that ends at the same call op.
		switch pos := uint32(j); {
		case pos >= rest:
			// pos fits ArgIndexMask: a body holds at most the MaxOpsPerCallable fuse's ops (4 Mi), far below it.
			l.add(edge{kind: model.EdgeVArgParam, src: self(f, uint32(i)), dst: l.ref(t, rest), aux: pos | model.AuxRestElement, prov: prov, reason: reason})
		case pos < params:
			l.add(edge{kind: model.EdgeVArgParam, src: self(f, uint32(i)), dst: l.ref(t, pos), aux: pos, prov: prov, reason: reason})
		default:
			l.counts.Add(run.CountArgsPastParams, "", 1)
		}
	}
	if spread < uint32(len(args)) {
		// From the spread on, positions are not known: one candidate row per parameter at or after it (the rest
		// parameter's when the spread lies past it), naming the spread's position.
		sprov := prov
		if sprov.Compl == model.CompletenessExact {
			sprov.Compl = model.CompletenessClosedSet
		}
		for p := min(spread, rest); p < params; p++ {
			aux := spread | model.AuxFromSpread
			if p >= rest {
				aux |= model.AuxRestElement
			}
			l.add(edge{kind: model.EdgeVArgParam, src: self(f, uint32(i)), dst: l.ref(t, p), aux: aux, prov: sprov, reason: reason})
		}
	}
	if keyword < min(spread, uint32(len(args))) {
		// A keyword argument binds the parameter its name names, which no row stores: each binds one of the
		// parameters past the positional arguments (the rest parameter's last), a candidate row per parameter.
		kprov := prov
		if kprov.Compl == model.CompletenessExact {
			kprov.Compl = model.CompletenessClosedSet
		}
		for j := keyword; j < min(spread, uint32(len(args))); j++ {
			if uint32(args[j]) >= nops {
				continue
			}
			for p := keyword; p < params; p++ {
				l.add(edge{kind: model.EdgeVArgParam, src: self(f, uint32(i)), dst: l.ref(t, p), aux: j, prov: kprov, reason: reason})
			}
		}
	}
	if recv != uint32(model.NoOp) && recv < nops {
		l.add(edge{kind: model.EdgeVReceiverParam, src: self(f, uint32(i)), dst: l.ref(t, model.SubReceiver), prov: prov, reason: reason})
	}
	for k := uint32(0); k < results; k++ {
		l.add(edge{kind: model.EdgeVResultCall, src: l.ref(t, k), dst: self(f, uint32(i)), aux: k, prov: prov, reason: reason})
	}
}

// baseArgs links the arguments of call op i that are written for the constructors of base types (model.ArgBaseConstructor), each to the
// parameter it is for, whichever constructor the call runs; false where the call has none. One for a base outside the repository binds no
// parameter held here: no row.
func (l *linker) baseArgs(f *fn, i int) bool {
	a := &f.body.CallArgs
	found := false
	for r, op := range a.Op {
		if int(op) != i || a.Form[r] != model.ArgBaseConstructor {
			continue
		}
		found = true
		if a.Base[r] == model.NoSym {
			continue
		}
		for _, t := range l.lk.resolve(nil, f.tab.sym(a.Base[r])) {
			if t.repo && a.Param[r] < l.lk.r.Exports.Params[t.row] {
				l.add(edge{kind: model.EdgeVArgParam, src: self(f, uint32(i)), dst: l.ref(t, a.Param[r]), aux: a.Index[r], prov: exact})
			}
		}
	}
	return found
}
