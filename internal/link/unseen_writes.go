package link

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Writes of a type's fields that no op names. A field's writer set is closed only when every op that may
// write it is a row: a field write names the field, a whole store of a named type its type (whole.go). Two ops write
// fields and name neither: a call link resolves to nothing, whose callee may write what it is handed, and a store of a
// type parameter's value, which writes whatever the parameter is bound to. Each has an owner-escape row here, on the
// types it reaches, so their sets are open (accessors.go), as reflection's and unsafe access's are.

// unseenCall writes the owner-escape rows of call op i of body f that resolves to nothing, for reason r. What the
// repository's own code writes has rows wherever it is called from, so the row stands for code outside it, which writes
// a field it can name or set by reflection (ExportNotSetOutside: neither) of any type it is given a way to: one row per
// repository named type the receiver or an argument is, or holds by value, pointer or element (AuxThroughPointer: a way
// it can be written through, or as a type argument, whose generic type may hold it behind one whatever the reference
// to it allows). A generic callee also stores a whole value, every field of it, in a cell it is handed itself
// (AuxWholeStored: cellTypes, argTypes).
func (l *linker) unseenCall(f *fn, i int, r model.Reason) {
	o := &f.body.Ops
	sp := o.Extra[i]
	seen := map[model.FullRef]uint32{}
	var order []model.FullRef
	mark := func(tg target, aux uint32) {
		end := l.ref(tg, 0)
		if _, ok := seen[end]; !ok {
			order = append(order, end)
		}
		seen[end] |= aux
	}
	for _, v := range append([]model.Operand{o.B[i]}, f.body.Operands[sp.Off:sp.Off+sp.N]...) {
		if uint32(v) >= uint32(len(o.Kind)) {
			continue
		}
		readOnly := l.readOnly(f, v)
		for _, tg := range append(l.cellTypes(f, v), l.argTypes(f, v)...) {
			mark(tg, model.AuxUnseen|model.AuxWholeStored)
		}
		for _, h := range heldTypes(&f.body.Types, &f.body.TypeMembers, f.tab, o.Type[v]) {
			for _, tg := range l.lk.resolve(nil, h.s) {
				if !tg.repo {
					continue
				}
				aux := model.AuxUnseen
				if h.indirect && !readOnly || h.arg {
					aux |= model.AuxThroughPointer
				}
				mark(tg, aux)
			}
		}
	}
	for _, end := range order {
		l.counts.Add(run.CountOwnerEscapes, r.String(), 1)
		l.add(edge{kind: model.EdgeTOwnerEscape, src: self(f, uint32(i)), dst: end, aux: seen[end], prov: open, reason: r})
	}
}

// readOnly reports whether value v of body f is a reference nothing is written through (Rust's &T).
func (l *linker) readOnly(f *fn, v model.Operand) bool {
	ty := &f.body.Types
	t := f.body.Ops.Type[v]
	return t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer && ty.Flags[t]&model.TypeReadOnly != 0
}

// genericStore writes the rows of op i of body f, a reference to a generic callable or a call of one, that may store a
// whole value of a type parameter, every field of which the store writes. A repository callable that may
// (ExportStoresTypeParam): an owner-escape row (AuxWholeStored) to each repository type a type argument holds in place,
// the arguments being the reference's own and, for a call of a generic type's method, the receiver's. A library's:
// libraryStore.
func (l *linker) genericStore(f *fn, i int, isCallee bool) {
	o := &f.body.Ops
	ref, t := uint32(i), o.Type[i]
	call := o.Kind[i] == model.OpCall
	if call {
		if ref = uint32(o.A[i]); ref >= uint32(len(o.Kind)) || o.Kind[ref] != model.OpFuncRef {
			return
		}
		t = model.NoType
		if v := uint32(o.B[i]); v < uint32(len(o.Kind)) {
			t = l.pointee(f, o.Type[v])
		}
	}
	s := f.tab.sym(model.SymIx(o.A[ref]))
	if !l.lk.repo[s.pkg] {
		l.libraryStore(f, i, ref, s, isCallee)
		return
	}
	args := l.typeArgStructs(f, t)
	if len(args) == 0 && call && (t == model.NoType || f.body.Types.Kind[t] != model.TypeInstance) {
		// a language that does not state a call's type arguments (Rust): the types the operands' cells hold
		args = l.bindable(f, i, ref, s)
	}
	if len(args) == 0 {
		return
	}
	for _, tg := range l.lk.resolve(nil, s) {
		if tg.repo && l.lk.r.Exports.Flags[tg.row]&model.ExportStoresTypeParam != 0 {
			l.storedRows(f, i, args)
			return
		}
	}
}

// bindable are the repository types a type parameter of the repository callable s, called by op i of body f through
// reference ref, may be bound to with a cell of one in reach: those the cells of the operands it may bind hold
// (toParams, cellTypes). The receiver of a method declared on a repository type is that type, bound to no parameter.
func (l *linker) bindable(f *fn, i int, ref uint32, s sym) []target {
	var out []target
	if !l.concrete(s.pkg, s.recv) {
		out = append(out, l.cellTypes(f, f.body.Ops.B[i])...)
	}
	for _, v := range toParams(f, i, ref) {
		out = append(out, l.cellTypes(f, v)...)
	}
	return out
}

// toParams are the arguments of call op i of body f whose parameter, as the type of reference ref declares it, reaches a
// cell of a type parameter; every argument where that type states no parameters.
func toParams(f *fn, i int, ref uint32) []model.Operand {
	b := f.body
	ty := &b.Types
	sp := b.Ops.Extra[i]
	args := b.Operands[sp.Off : sp.Off+sp.N]
	t := b.Ops.Type[ref]
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeFunc {
		return args
	}
	var takes []model.TypeIx // the declared parameters' types, in order
	ps := ty.Members[t]
	for m := ps.Off; m < ps.Off+ps.N; m++ {
		if b.TypeMembers.Kind[m] == model.MemberParam {
			takes = append(takes, b.TypeMembers.Type[m])
		}
	}
	if len(takes) != len(args) { // a rest parameter's arguments: which parameter takes one is not told apart here
		if !slices.ContainsFunc(takes, func(t model.TypeIx) bool { _, below := holdsTypeParam(b, t); return below }) {
			return nil
		}
		return args
	}
	var out []model.Operand
	for k, v := range args {
		if _, below := holdsTypeParam(b, takes[k]); below {
			out = append(out, v)
		}
	}
	return out
}

// concrete reports whether name is a type of repository package pkg other than an interface (whose methods may run on a
// value of any type).
func (l *linker) concrete(pkg, name string) bool {
	if name == "" {
		return false
	}
	ts := l.lk.resolve(nil, sym{kind: model.SymType, pkg: pkg, name: name})
	return len(ts) > 0 && !slices.ContainsFunc(ts, func(t target) bool {
		e := &l.lk.r.Exports
		return !t.repo || e.Kind[t.row] != model.DeclTypeDecl || model.TypeDeclKind(e.Sub[t.row]) == model.TypeDeclInterface
	})
}

// typeArgStructs are the repository types the type arguments of instance type t of body f hold in place; none for a type
// that is no instance.
func (l *linker) typeArgStructs(f *fn, t model.TypeIx) []target {
	ty := &f.body.Types
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeInstance {
		return nil
	}
	var out []target
	sp := ty.Members[t]
	for m := sp.Off; m < sp.Off+sp.N && int(m) < len(f.body.TypeMembers.Kind); m++ {
		if f.body.TypeMembers.Kind[m] == model.MemberTypeArg {
			out = append(out, l.inPlaceStructs(f, f.body.TypeMembers.Type[m])...)
		}
	}
	return out
}

func (l *linker) storedRows(f *fn, i int, ts []target) {
	for _, tg := range ts {
		l.counts.Add(run.CountOwnerEscapes, model.ReasonNoPointsTo.String(), 1)
		l.add(edge{kind: model.EdgeTOwnerEscape, src: self(f, uint32(i)), dst: l.ref(tg, 0), aux: model.AuxWholeStored, prov: open,
			reason: model.ReasonNoPointsTo})
	}
}

// libraryStore is genericStore for reference ref to generic library callable s. A call whose rules state everything it
// does writes the elements they say it writes (slices.Reverse): it is a writer of every field of the types those cells
// hold, a row as an element store's (memberRows). One whose rules do not may store into any cell its operands reach
// directly; and the callable taken as a value, into any of its type arguments' (storedRows).
func (l *linker) libraryStore(f *fn, i int, ref uint32, s sym, isCallee bool) {
	o := &f.body.Ops
	call := o.Kind[i] == model.OpCall
	if !call && (isCallee || len(l.typeArgStructs(f, o.Type[ref])) == 0) {
		return
	}
	es := l.rules(catalog.Callee{Pkg: s.pkg, Recv: s.recv, Name: s.name}).Entries
	stated := boxesNothing(es)
	if !call {
		if ends := writtenBelow(es); !stated || len(ends) > 0 {
			l.storedRows(f, i, l.typeArgStructs(f, o.Type[ref]))
		}
		return
	}
	sp := o.Extra[i]
	args := f.body.Operands[sp.Off : sp.Off+sp.N]
	if !stated {
		var ts []target
		for _, v := range append([]model.Operand{o.B[i]}, toParams(f, i, ref)...) {
			ts = append(ts, append(l.cellTypes(f, v), l.argTypes(f, v)...)...)
		}
		l.storedRows(f, i, ts)
		return
	}
	for _, e := range writtenBelow(es) {
		switch {
		case e.Kind == model.PositionArg && int(e.Index) < len(args):
			l.memberRows(f, i, l.cellsBelow(f, args[e.Index]), true)
		case e.Kind == model.PositionReceiver:
			l.memberRows(f, i, l.cellsBelow(f, o.B[i]), true)
		}
	}
}

// cellTypes are the repository types whose whole values can be written through value v of body f (cellsBelow, but
// through a reference nothing is written through).
func (l *linker) cellTypes(f *fn, v model.Operand) []target {
	if uint32(v) >= uint32(len(f.body.Ops.Kind)) || l.readOnly(f, v) {
		return nil
	}
	return l.cellsBelow(f, v)
}

// argTypes are the repository types value v of body f holds as a type argument: the generic type holding one may have a
// cell of it that a reference nothing is written through still lets a callee store into (Rust's &RefCell<T>).
func (l *linker) argTypes(f *fn, v model.Operand) []target {
	if uint32(v) >= uint32(len(f.body.Ops.Kind)) {
		return nil
	}
	var out []target
	for _, h := range heldTypes(&f.body.Types, &f.body.TypeMembers, f.tab, f.body.Ops.Type[v]) {
		if !h.arg {
			continue
		}
		for _, tg := range l.lk.resolve(nil, h.s) {
			if tg.repo {
				out = append(out, tg)
			}
		}
	}
	return out
}

// writtenBelow are the inputs a library callee's rules say it writes memory below.
func writtenBelow(es []*catalog.Entry) []catalog.Endpoint {
	var out []catalog.Endpoint
	add := func(e catalog.Endpoint) {
		if e.Kind != model.PositionResult {
			out = append(out, e)
		}
	}
	for _, e := range es {
		if e.Summary == nil {
			continue
		}
		for _, w := range e.Summary.Flows {
			add(w.To)
		}
		for _, w := range e.Summary.Writes {
			add(w)
		}
		for _, c := range e.Summary.Conditional {
			if c.Write != nil {
				add(*c.Write)
			}
		}
	}
	return out
}

// storesTypeParam reports whether body b may store a whole value of one of its type parameters in a cell something
// else can hold: an op stores one (wholeOps, a copy of elements), or b hands a value reaching a cell of one (through a
// pointer, a slice, a map or a channel) to a generic callable or to a call resolved to nothing, which may.
func storesTypeParam(b *model.Body) bool {
	o := &b.Ops
	typeOf := func(v model.Operand) model.TypeIx {
		if uint32(v) >= uint32(len(o.Kind)) {
			return model.NoType
		}
		return o.Type[v]
	}
	stored := func(v model.Operand) bool { holds, _ := holdsTypeParam(b, typeOf(v)); return holds }
	reaches := func(v model.Operand) bool { _, below := holdsTypeParam(b, typeOf(v)); return below }
	for i, k := range o.Kind {
		if (k == model.OpStore || k == model.OpGlobalWrite) && stored(o.B[i]) ||
			(k == model.OpFieldWrite || k == model.OpElemWrite) && stored(o.C[i]) || k == model.OpCopyElems && reaches(o.A[i]) {
			return true
		}
		if k != model.OpCall && k != model.OpOpaqueCall {
			continue
		}
		if k == model.OpCall {
			ref := uint32(o.A[i])
			if ref >= uint32(len(o.Kind)) || o.Kind[ref] != model.OpFuncRef {
				continue // a function value: what it may be is code of its own, whose stores are counted there
			}
			if inst, _ := holdsTypeParam(b, o.Type[ref]); !inst && !reaches(o.B[i]) {
				continue // not generic in b's parameters
			}
		}
		sp := o.Extra[i]
		if reaches(o.B[i]) || slices.ContainsFunc(b.Operands[sp.Off:sp.Off+sp.N], reaches) {
			return true
		}
	}
	return false
}

// holdsTypeParam reports whether a value of type t of b holds a type parameter's value in place, and whether it
// reaches a cell of one through a pointer, a slice, a map or a channel. An instance's arguments count both ways: what
// it holds of them is its declaration's.
func holdsTypeParam(b *model.Body, t model.TypeIx) (inPlace, below bool) {
	ty, m := &b.Types, &b.TypeMembers
	type item struct {
		t        model.TypeIx
		indirect bool
	}
	seen := map[item]bool{}
	stack := []item{{t: t}}
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if it.t == model.NoType || int(it.t) >= len(ty.Kind) || seen[it] {
			continue
		}
		seen[it] = true
		switch ty.Kind[it.t] {
		case model.TypeParam:
			inPlace, below = inPlace || !it.indirect, below || it.indirect
		case model.TypePointer, model.TypeSlice, model.TypeChan:
			stack = append(stack, item{ty.Elem[it.t], true})
		case model.TypeMap:
			stack = append(stack, item{ty.Key[it.t], true}, item{ty.Elem[it.t], true})
		case model.TypeArray:
			stack = append(stack, item{ty.Elem[it.t], it.indirect})
		case model.TypeStruct, model.TypeInstance:
			sp := ty.Members[it.t]
			for k := sp.Off; k < sp.Off+sp.N; k++ {
				stack = append(stack, item{m.Type[k], it.indirect})
				if ty.Kind[it.t] == model.TypeInstance {
					stack = append(stack, item{m.Type[k], true})
				}
			}
		case model.TypeInvalid, model.TypeUnresolved, model.TypeNamed, model.TypeBasic, model.TypeFunc, model.TypeInterface, model.TypeTuple,
			model.TypeUnion, model.TypeIntersection, model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
			// no cell of a type parameter's
		}
	}
	return inPlace, below
}
