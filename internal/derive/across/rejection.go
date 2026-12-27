package across

import (
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A promise's rejection reason is a declared cell of the promise (catalog.Cell.Rejection, the cell every rule's
// rejection endpoint names: catalog.RejectionsAsCell). The rules write it (Promise.reject, a then's new promise) and
// pass it to the handlers they invoke (onRejected); an await of a promise reads it, and what it reads is what the
// await raises when the promise rejects: the enclosing catch receives it (caught), as it receives an explicit raise.

// awaitReads gives each live await whose awaited value's static type is the rejection cell's owner type (a promise)
// the reads under its operand at the await (operand slot 0) of the promise's fulfilled value — its elements, in a
// language whose element memory is keyed by no type (model.UnitUntypedElems: catalog.PartElem, what resolve, an async
// return and a then's callback write) — and of the rejection cell. The fulfilled value's read is first: it is the
// await's own read, what the await gives (its completeness is promised's).
func (a *fn) awaitReads(lib *Library) {
	a.rejection = nil
	if lib.rejectionKey == (model.KeyHash{}) {
		return
	}
	k, declared := a.cellKey(lib, lib.rejectionKey)
	if !declared {
		return
	}
	o := &a.b.Ops
	for i, kind := range o.Kind {
		a.w.Add(1)
		if kind != model.OpAwait || !a.live[i] || !a.valid(o.A[i]) || !a.ownedBy(a.seenThrough(o.A[i]), lib.rejectionPkg, lib.rejectType) {
			continue
		}
		a.rejection = &k
		if a.sem&model.UnitUntypedElems != 0 {
			a.libAcc[i] = append(a.libAcc[i], access{op: uint32(i), form: formPart, key: a.typed(model.PartitionElem, model.NoType),
				base: o.A[i], at: uint32(i), slot: 0, cell: model.NoType})
		}
		a.libAcc[i] = append(a.libAcc[i], access{op: uint32(i), form: formPart, key: k, base: o.A[i], at: uint32(i), slot: 0, cell: model.NoType})
	}
}

// promised reports whether the value await op i awaits is decided a promise, so that what the await gives is the
// fulfilled value its read of the promise's elements finds (awaitReads), and not the value itself or what the then of
// some other thenable passes: the translation proved it (an Exact await: a call of an async callable of the
// program), or every object its operand can be is one a promise's maker made — an object the program makes, or a
// call's fresh result (every callee's rule says so: freshResult; or a library made it: libraryFresh) — whose static
// type is the promise type. A value typed a promise by a declaration alone is not decided (the language does not
// check it at run time).
func (a *fn) promised(i int, calls Calls, lib *Library, on madeOn) bool {
	o := &a.b.Ops
	if o.Prov[i].Compl == model.CompletenessExact {
		return true
	}
	on, ok := on.ask(madeAt{op: i, promise: true})
	if !ok {
		return false
	}
	s := a.of(o.A[i])
	if _, open := a.org.ss.isOpen(s); open || a.org.ss.len(s) == 0 {
		return false
	}
	for _, m := range a.org.ss.at(s) {
		a.w.Add(1)
		obj := a.org.os.rows[m]
		switch {
		case obj.kind == model.ObjAlloc, obj.kind == model.ObjResult && obj.flags&model.ObjFresh != 0:
		case obj.kind == model.ObjResult && int(obj.op) < len(o.Kind) && o.Kind[obj.op] == model.OpCall &&
			a.libraryFresh(int(obj.op), calls, lib, on):
		default:
			return false
		}
		if !a.valid(model.Operand(obj.op)) || !a.ownedBy(o.Type[obj.op], lib.rejectionPkg, lib.rejectType) {
			return false
		}
	}
	return true
}

// ownedBy reports whether type t is the named type pkg.typ, or an instance of it (Promise<T>).
func (a *fn) ownedBy(t model.TypeIx, pkg, typ string) bool {
	if k := a.kind(t); k != model.TypeNamed && k != model.TypeInstance {
		return false
	}
	s := a.b.Types.Sym[t]
	if s == model.NoSym || int(s) >= len(a.b.Syms.Kind) {
		return false
	}
	return a.str(a.b.Syms.Pkg[s]) == pkg && a.str(a.b.Syms.Name[s]) == typ
}

// rejectionsCaught is the union of what each live await raising into catch block blk reads of its promise's rejection
// cell (awaitReads): an await in a block whose raise the region protecting it routes there (derive.CatcherOf). A read
// whose value is Open adds nothing: the catch's given object already stands for what is not known.
func (a *fn) rejectionsCaught(s setID, blk uint32) setID {
	if a.rejection == nil {
		return s
	}
	o := a.org
	for i, kind := range a.b.Ops.Kind {
		a.w.Add(1)
		if kind != model.OpAwait || !a.live[i] || derive.CatcherOf(a.b, a.opBlock[i]) != int(blk) {
			continue
		}
		for xi, x := range a.m.acc[i] {
			a.w.Add(1)
			if x.write || x.key != *a.rejection {
				continue
			}
			v := o.xv[i][xi]
			if _, open := o.ss.isOpen(v); !open {
				s = o.ss.union(s, v)
			}
		}
	}
	return s
}
