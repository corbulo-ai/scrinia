package across

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A value a library made. A call through a declared library type rests on that type (link's Open row, UncheckedType:
// a TypeScript method of a library interface), as the run time does not check it: the value may be one the program
// made to fit the type. A value the library made itself is the library's — its exported object, a fresh result of
// one of its calls, the fulfilled value of such a promise — so the library's declared type of it is the one the run
// time has, and the catalogue's rule of the declared method is the one that runs.

// madeOn are the questions a libraryMade chain is asking, outermost first: a chain of library calls, each made on the
// value the one before made (a factory read from a module, its call, the await of its promise), is followed back as
// far as the code writes it. A question met again on the chain (a call whose receiver is, through a loop, its own
// result) rests on itself: it is not decided.
type madeOn []madeAt

// madeAt is one question of a chain: whether op's result is a library's fresh object, or whether await op's operand
// is a promise.
type madeAt struct {
	op      int
	promise bool
}

// ask is on with question q, false when q is already on it.
func (on madeOn) ask(q madeAt) (madeOn, bool) {
	if slices.Contains(on, q) {
		return on, false
	}
	return append(slices.Clip(on), q), true
}

// uncheckedRule is the rule of call op i's one Open row resting on a declared library type (UncheckedType, naming a
// callee) when the call has no closed library row; nil for none.
func (a *fn) uncheckedRule(i int, calls Calls, lib *Library) *Rule {
	op := model.OpIx(i)
	if len(calls.LibCall[op]) > 0 || len(calls.Open[op]) != 1 {
		return nil
	}
	o := calls.Open[op][0]
	if o.Reason != model.ReasonUncheckedType || o.Gap.Kind != GapCallee {
		return nil
	}
	c, ok := calls.Callees[o.Gap.Ref]
	if !ok {
		return nil
	}
	r, _ := lib.Rule(c.Name)
	return r
}

// libraryMade reports whether operand x is one value a library made: a package variable read naming a library's
// declaration through an import (its exported object, Calls.LibraryGlobals, model.SymImported), or — its origin set closed and one object — a library
// call's fresh result (libraryFresh), or the fulfilled value an await gives of a promise decided one (awaitsPromise)
// that such a call made.
func (a *fn) libraryMade(x model.Operand, calls Calls, lib *Library, on madeOn) bool {
	o := &a.b.Ops
	if !a.valid(x) {
		return false
	}
	if o.Kind[x] == model.OpGlobalRead && calls.LibraryGlobals[model.OpIx(x)] {
		// the library's exported object, read through a binding the program cannot write (an import); a global the
		// program can write (a script global such as Promise) may hold whatever the program put there
		s := model.SymIx(o.A[x])
		return int(s) < len(a.b.Syms.Flags) && a.b.Syms.Flags[s]&model.SymImported != 0
	}
	obj, ok := a.oneObject(x)
	if !ok || obj.kind != model.ObjResult || int(obj.op) >= len(o.Kind) {
		return false
	}
	k := o.Kind[obj.op]
	if k == model.OpCall {
		return a.libraryFresh(int(obj.op), calls, lib, on)
	}
	if k != model.OpAwait {
		return false // a result of no call or await: no library made it here
	}
	p := o.A[obj.op]
	return a.readsFulfilled(int(obj.op)) && a.promised(int(obj.op), calls, lib, on) && a.valid(p) && o.Kind[p] == model.OpCall &&
		a.libraryFresh(int(p), calls, lib, on)
}

// libraryFresh reports whether call op c's result is a fresh object a library made: every callee's rule says so and
// every row of the call is closed (freshResult), or its one row rests on a declared library type whose rule says so
// and its receiver is a value the library made (libraryMade).
func (a *fn) libraryFresh(c int, calls Calls, lib *Library, on madeOn) bool {
	if a.fresh[[2]uint32{uint32(c), 0}] && len(calls.Open[model.OpIx(c)]) == 0 {
		return true
	}
	r := a.uncheckedRule(c, calls, lib)
	if r == nil || r.Summary == nil || len(r.Summary.Results) == 0 || !r.Summary.Results[0].Fresh {
		return false
	}
	in, ok := on.ask(madeAt{op: c})
	return ok && a.libraryMade(a.b.Ops.B[c], calls, lib, in)
}

// decideGaps settles the gaps the origin sets decide, after the solve (libraryMade and promised read them): it
// replaces the row of a call whose one row rests on a declared library type (UncheckedType) and whose receiver is a
// value the library made (libraryMade) by the gaps its rule leaves, as a closed call's (ruledGaps: an undecided form,
// an incomplete rule) — the rule of the declared method is the one that runs — and adds
// one row (UncheckedType, no callee) per await reading a promise's fulfilled value (awaitReads) whose operand is not
// decided a promise (promised): the operand may be a thenable whose then, code the index has no facts of, gives the
// value. Rows stay in op order.
func (a *fn) decideGaps(calls Calls, lib *Library, gaps *model.AcrossGaps) {
	type gap struct {
		op     model.OpIx
		reason model.Reason
		callee model.KeyHash
	}
	var rows []gap
	for r, op := range gaps.Op {
		a.w.Add(1)
		i := int(op)
		if gaps.Reason[r] == model.ReasonUncheckedType && a.b.Ops.Kind[i] == model.OpCall && a.uncheckedRule(i, calls, lib) != nil &&
			a.libraryMade(a.b.Ops.B[i], calls, lib, nil) {
			// the call is the declared callee's, as a closed row's: the gaps its rule leaves at this call site
			for _, why := range a.ruledGaps(i, calls.Callees[gaps.Callee[r]], lib) {
				a.w.Add(1)
				rows = append(rows, gap{op, why, gaps.Callee[r]})
			}
			continue
		}
		rows = append(rows, gap{op, gaps.Reason[r], gaps.Callee[r]})
	}
	for i := range a.b.Ops.Kind {
		a.w.Add(1)
		if a.live[i] && a.readsFulfilled(i) && !a.promised(i, calls, lib, nil) {
			rows = append(rows, gap{model.OpIx(i), model.ReasonUncheckedType, model.KeyHash{}})
		}
	}
	sort.SliceStable(rows, func(x, y int) bool { return rows[x].op < rows[y].op })
	gaps.Op, gaps.Reason, gaps.Callee = gaps.Op[:0], gaps.Reason[:0], gaps.Callee[:0]
	for _, g := range rows {
		a.w.Add(1)
		gaps.Op, gaps.Reason, gaps.Callee = append(gaps.Op, g.op), append(gaps.Reason, g.reason), append(gaps.Callee, g.callee)
	}
}

// oneObject is the one object operand x can be: ok false when its origin set is open or holds another number.
func (a *fn) oneObject(x model.Operand) (object, bool) {
	s := a.of(x)
	if _, open := a.org.ss.isOpen(s); open || a.org.ss.len(s) != 1 {
		return object{}, false
	}
	return a.org.os.rows[a.org.ss.at(s)[0]], true
}

// readsFulfilled reports whether await op i reads a promise's fulfilled value (awaitReads: its first access).
func (a *fn) readsFulfilled(i int) bool {
	xs := a.libAcc[i]
	return a.b.Ops.Kind[i] == model.OpAwait && len(xs) > 0 && xs[0].key.kind == model.PartitionElem
}
