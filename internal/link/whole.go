package link

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// wholeOps are the ops that move a whole value into or out of a cell: a store or a load through a pointer, a field's,
// a package variable's or an element's write or read, and the elements an append or a copy moves. A value of a struct type moved whole writes (or reads) every
// member of the struct, and of every struct it holds in place, with no field op per member.
var wholeOps = map[model.OpKind]bool{model.OpStore: true, model.OpFieldWrite: true, model.OpGlobalWrite: true, model.OpElemWrite: true,
	model.OpLoad: true, model.OpFieldRead: true, model.OpGlobalRead: true, model.OpElemRead: true,
	model.OpAppend: true, model.OpCopyElems: true}

// wholeValue writes the declaration-wide member rows of whole-value op i of body f, in the form a member copy writes
// them (copyMembers, AuxEveryMember): for each repository named type holding members that the moved value holds in
// place — the value's own type, the element type of an array, the field types of an anonymous struct, as deep as they
// go — a field write row from the op to the type's declaration (a write) or a field read row from it (a read). Such a
// type is a struct, or a defined type whose underlying type holds a named type in place (ExportHoldsInPlace: its
// declaration's containment rows name what it holds). Link's accessor sets count a row on every field of a struct
// type; a reader reaches the rows of a type held in place by another through the containment rows (escape.go
// containment). A value whose type is not known at the op (none stated, unresolved, a type parameter) moves no
// member a declaration names: it has no row.
func (l *linker) wholeValue(f *fn, i int) {
	o := &f.body.Ops
	k := o.Kind[i]
	sc, ok := model.OpSchemaOf(k)
	if !ok {
		return
	}
	write := !sc.Result
	t := model.NoType
	if k == model.OpAppend || k == model.OpCopyElems {
		// its elements are written whole, over old ones too (append(s[:0], s[1:]...)), and read whole where they are
		// another collection's
		from := o.B[i]
		if sp := o.Extra[i]; k == model.OpAppend {
			from = model.NoOperand
			if o.Flags[i]&model.OpSpread != 0 && sp.N > 0 {
				from = f.body.Operands[sp.Off+sp.N-1]
			}
		}
		l.memberRows(f, i, l.cellsBelow(f, o.A[i]), true)
		l.memberRows(f, i, l.cellsBelow(f, from), false)
		return
	}
	if write {
		for j, s := range []model.OperandSlot{sc.A, sc.B, sc.C} {
			if s.Kind == model.OperandVal && s.Role == model.RoleStored {
				if v := uint32([]model.Operand{o.A[i], o.B[i], o.C[i]}[j]); v < uint32(len(o.Kind)) {
					t = o.Type[v]
				}
			}
		}
	} else {
		t = o.Type[i]
	}
	l.memberRows(f, i, l.inPlaceStructs(f, t), write)
}

// memberRows writes the declaration-wide member rows from (to, for a read) op i of body f of the types ts.
func (l *linker) memberRows(f *fn, i int, ts []target, write bool) {
	for _, t := range ts {
		end := l.ref(t, 0)
		if write {
			l.add(edge{kind: model.EdgeVFieldWrite, src: self(f, uint32(i)), dst: end, aux: model.AuxEveryMember, prov: exact})
		} else {
			l.add(edge{kind: model.EdgeVFieldRead, src: end, dst: self(f, uint32(i)), aux: model.AuxEveryMember, prov: exact})
		}
	}
}

// cellsBelow are the repository types whose whole values the cells directly below value v of body f hold (what a pointer
// points at, a slice's, an array's or a map's elements, behind a pointer too).
func (l *linker) cellsBelow(f *fn, v model.Operand) []target {
	if uint32(v) >= uint32(len(f.body.Ops.Kind)) {
		return nil
	}
	ty := &f.body.Types
	below := func(t model.TypeIx, kinds ...model.TypeKind) (model.TypeIx, bool) {
		if t == model.NoType || int(t) >= len(ty.Kind) || !slices.Contains(kinds, ty.Kind[t]) {
			return t, false
		}
		return ty.Elem[t], true
	}
	t, ptr := below(f.body.Ops.Type[v], model.TypePointer)
	t, elem := below(t, model.TypeSlice, model.TypeMap, model.TypeArray)
	if !ptr && !elem {
		return nil
	}
	return l.inPlaceStructs(f, t)
}

// wholeReads writes the declaration-wide member read rows of op i of body f that reads a whole value with no cell
// moved: a comparison (==, !=) of two values, a map key (an element read or write's key) and a conversion
// read every member of the operand's value, and of every struct it holds in place, as a whole read through a cell
// does (wholeValue): a field read row, AuxEveryMember, from each such type's declaration to the op. An operand of a
// type holding no struct in place (a number, a pointer, a string) reads no member and has no row. A conversion to
// another struct type (T(u), the same fields) also makes a value of it whose every field no field op of T wrote: it
// has the write row of each struct type its result holds in place that its operand does not. A conversion of
// a pointer ((*T)(p)) makes the object one of both types: what is written through either is read through the other, so
// both have the write row. A conversion that runs a callable of the program (OpOverloadable) has that one's writes.
func (l *linker) wholeReads(f *fn, i int) {
	o := &f.body.Ops
	var vs []model.Operand
	switch k := o.Kind[i]; {
	case k == model.OpOperator && wholeOperators[model.OperatorKind(o.Sub[i])]:
		vs = []model.Operand{o.A[i], o.B[i]}
	case k == model.OpElemRead || k == model.OpElemWrite:
		vs = []model.Operand{o.B[i]} // the key (an index reads no struct member)
	case k == model.OpConvert:
		vs = []model.Operand{o.A[i]}
	}
	seen := map[model.FullRef]bool{}
	for _, v := range vs {
		if uint32(v) >= uint32(len(o.Kind)) {
			continue
		}
		for _, ts := range l.inPlaceStructs(f, o.Type[v]) {
			if end := l.ref(ts, 0); !seen[end] {
				seen[end] = true
				l.add(edge{kind: model.EdgeVFieldRead, src: end, dst: self(f, uint32(i)), aux: model.AuxEveryMember, prov: exact})
			}
		}
	}
	if o.Kind[i] == model.OpConvert && model.ConvertKind(o.Sub[i]) == model.ConvertValue && o.Flags[i]&model.OpOverloadable == 0 {
		made := slices.DeleteFunc(l.inPlaceStructs(f, o.Type[i]), func(t target) bool { return seen[l.ref(t, 0)] })
		l.memberRows(f, i, made, true)
		if v := o.A[i]; uint32(v) < uint32(len(o.Kind)) {
			from, to := l.cellsBelow(f, v), l.cellsBelow(f, model.Operand(i))
			if len(from) > 0 && len(to) > 0 && l.ref(from[0], 0) != l.ref(to[0], 0) {
				l.memberRows(f, i, append(from, to...), true)
			}
		}
	}
}

// wholeReadOps are the ops wholeReads reads operands of; wholeOperators the operators comparing whole values.
var (
	wholeReadOps   = map[model.OpKind]bool{model.OpOperator: true, model.OpElemRead: true, model.OpElemWrite: true, model.OpConvert: true}
	wholeOperators = map[model.OperatorKind]bool{model.OperatorEq: true, model.OperatorNe: true}
)

// inPlaceStructs are the repository types holding members (a struct, a defined type holding a named type in place)
// that a value of type t of body f holds in place.
func (l *linker) inPlaceStructs(f *fn, t model.TypeIx) []target {
	var out []target
	ty, m := &f.body.Types, &f.body.TypeMembers
	ex := &l.lk.r.Exports
	seen := map[model.TypeIx]bool{}
	stack := []model.TypeIx{t}
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if t == model.NoType || int(t) >= len(ty.Kind) {
			continue // no type is stated at the op (a language without static types): nothing to move by type
		}
		if seen[t] {
			continue
		}
		seen[t] = true
		switch ty.Kind[t] {
		case model.TypeNamed, model.TypeInstance:
			for _, x := range l.namedTargets(f, t) {
				if !x.repo || ex.Kind[x.row] != model.DeclTypeDecl {
					continue
				}
				if sub := model.TypeDeclKind(ex.Sub[x.row]); sub == model.TypeDeclStruct ||
					sub == model.TypeDeclDefined && ex.Flags[x.row]&model.ExportHoldsInPlace != 0 {
					out = append(out, x)
				}
			}
		case model.TypeArray:
			stack = append(stack, ty.Elem[t])
		case model.TypeStruct:
			sp := ty.Members[t]
			for k := sp.Off; k < sp.Off+sp.N; k++ {
				stack = append(stack, m.Type[k])
			}
		case model.TypeInvalid, model.TypeUnresolved, model.TypeParam, model.TypeBasic, model.TypePointer, model.TypeSlice, model.TypeMap, model.TypeChan, model.TypeFunc,
			model.TypeInterface, model.TypeTuple, model.TypeUnion, model.TypeIntersection, model.TypeLiteral, model.TypeMeta,
			model.TypeMemberType, model.TypeVariant:
			// a reference, a scalar or no value held in place: no member of a struct is moved
		}
	}
	return out
}
