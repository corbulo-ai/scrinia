package link

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Construction rows (EdgeTConstructs): which ops make values of which repository named types, so the reach run can
// tell a dispatch candidate whose receiver type only test code makes from one production code makes (rapid type
// analysis, memgraph reachrun.go). A row runs from the op to the type's declaration, resolved as an owner-escape
// row's (namedTargets):
//   - a composite literal or new (ConstructObject: of the type, or a pointer to it), a zero value (Zero), a fresh
//     collection (ConstructCollection: its elements, zero or written), a conversion into a named type (Convert
//     Value), each with every named type the value holds in place: a struct's or array's members, an instance's
//     type arguments; never through a pointer, an interface or a function, whose values are made where they are;
//   - a construction in place (a call the language makes, OpImplicit, of a method by its own name, FuncRefMethod, on
//     the address of storage, never at a storage's end: a C++ constructor run on a variable, a member or a temporary
//     it builds in place), with every named type the storage holds in place;
//   - an instantiation of a generic callable (a function reference of an instance type), with the named types of
//     its type arguments: its body may make values of them (a library generic's: Open ReasonOutsideCode);
//   - a conversion to an interface (AuxBoxed): every named type the boxed value holds, in place or through a
//     pointer, a slice, a map or a channel element (AuxThroughPointer); its receiver (a decoder, reflection) may make
//     values of those behind a pointer;
//   - Open ReasonOutsideCode: a call whose callee may be library code (a library target, an opaque call, a call
//     through a function value), with the named types its result holds in place or through a pointer: the value is
//     made where no op is seen.
// The named types a struct type's declared fields hold in place are the containment rows' (EdgeTOwnerEscape
// AuxContained), not repeated here.

// constructs writes the construction rows of op i of body f.
func (l *linker) constructs(f *fn, i int) {
	o := &f.body.Ops
	t := o.Type[i]
	k := o.Kind[i]
	switch {
	case k == model.OpConstructObject && model.ObjectForm(o.Sub[i]) != model.ObjectValue:
		t = l.pointee(f, t) // a pointer to the fresh object
	case k == model.OpConstructCollection:
		l.constructRows(f, i, l.collectionElems(f, t), exact, model.ReasonInvalid)
		return
	case k == model.OpConvert && model.ConvertKind(o.Sub[i]) == model.ConvertToInterface:
		if v := uint32(o.A[i]); v < uint32(len(o.Kind)) {
			l.boxRows(f, i, l.boxed(f, o.Type[v]))
			l.convertedLibraryInterface(f, o.Type[v], t)
		}
		return
	case k == model.OpConstructObject, k == model.OpZero, k == model.OpConvert && model.ConvertKind(o.Sub[i]) == model.ConvertValue:
	case k == model.OpCall:
		r, ok := builtInPlace(f.body, i)
		if !ok {
			return
		}
		t = l.pointee(f, o.Type[r])
	default:
		return
	}
	l.constructRows(f, i, l.inPlace(f, t), exact, model.ReasonInvalid)
}

// convertedLibraryInterface records, for a conversion of a value of type src to interface type target, a library
// interface made a repository interface (the Go front end's ConvertToInterface of an interface value): its methods
// are posted as candidates of the repository interface's calls (methodPostings).
func (l *linker) convertedLibraryInterface(f *fn, src, target model.TypeIx) {
	s, ok := namedTypeSym(f, src)
	d, dok := namedTypeSym(f, target)
	library := func(pkg string) bool { return !l.lk.repo[pkg] || l.libraryPackage(pkg) }
	if !ok || !dok || !library(s.pkg) || library(d.pkg) {
		return
	}
	// a concrete library type is posted as any type the unit's code mentions; methodPostings posts the interfaces
	l.converted[[2]string{s.pkg, s.name}] = true
}

// namedTypeSym is the symbol of named type t of body f; false for any other type.
func namedTypeSym(f *fn, t model.TypeIx) (sym, bool) {
	ty := &f.body.Types
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed || ty.Sym[t] == model.NoSym {
		return sym{}, false
	}
	return f.tab.sym(ty.Sym[t]), true
}

// convertedType is a library interface a unit converts to a repository interface: its package (as the unit's symbols
// name it) and name.
type convertedType struct{ pkg, name string }

// sortedConverted are the converted library interfaces, sorted (methodPostings posts them in this order).
func sortedConverted(m map[[2]string]bool) []convertedType {
	out := make([]convertedType, 0, len(m))
	for k := range m {
		out = append(out, convertedType{k[0], k[1]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].pkg != out[j].pkg {
			return out[i].pkg < out[j].pkg
		}
		return out[i].name < out[j].name
	})
	return out
}

// boxed are the named types a value of type t of body f boxed into an interface holds, in place or through a
// pointer, a slice, a map or a channel element: whoever receives the box (a decoder, reflection) may make values of
// them there and store them through it. The named types' own fields are the containment rows' (reachrta.go).
func (l *linker) boxed(f *fn, t model.TypeIx) []boxedType {
	ty, m := &f.body.Types, &f.body.TypeMembers
	var out []boxedType
	seen := map[boxedType]bool{}
	stack := []boxedType{{t: t}}
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if it.t == model.NoType || int(it.t) >= len(ty.Kind) || seen[it] {
			continue
		}
		seen[it] = true
		switch ty.Kind[it.t] {
		case model.TypeNamed, model.TypeInstance:
			out = append(out, it)
		case model.TypeStruct, model.TypeTuple:
			sp := ty.Members[it.t]
			for i := sp.Off; i < sp.Off+sp.N && int(i) < len(m.Kind); i++ {
				stack = append(stack, boxedType{m.Type[i], it.behind})
			}
		case model.TypeArray:
			stack = append(stack, boxedType{ty.Elem[it.t], it.behind})
		case model.TypePointer, model.TypeSlice, model.TypeChan:
			stack = append(stack, boxedType{ty.Elem[it.t], true})
		case model.TypeMap:
			stack = append(stack, boxedType{ty.Key[it.t], true}, boxedType{ty.Elem[it.t], true})
		case model.TypeInvalid, model.TypeBasic, model.TypeFunc, model.TypeInterface, model.TypeParam, model.TypeUnresolved,
			model.TypeUnion, model.TypeIntersection, model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
		}
	}
	return out
}

// boxedType is a named type a boxed value holds, and whether through a pointer, a slice, a map or a channel element.
type boxedType struct {
	t      model.TypeIx
	behind bool
}

// boxRows writes the construction rows of boxing op i of body f (AuxBoxed, with AuxThroughPointer for a type held
// behind a pointer): the box's receiver may make values of a type behind a pointer, and of every type the fields of
// a type the box holds reach through a pointer (reachrta.go).
func (l *linker) boxRows(f *fn, i int, ts []boxedType) {
	for _, bt := range ts {
		aux := model.AuxBoxed
		if bt.behind {
			aux |= model.AuxThroughPointer
		}
		for _, tg := range l.namedTargets(f, bt.t) {
			if !tg.repo {
				continue
			}
			l.counts.Add(run.CountConstructs, "Boxed", 1)
			l.add(edge{kind: model.EdgeTConstructs, src: self(f, uint32(i)), dst: l.ref(tg, 0), aux: aux, prov: exact})
		}
	}
}

// typeArgConstructs writes the construction rows of an instantiation at function reference op i of body f: each
// named type its type arguments hold in place, made by the generic body when it runs (a value of a type parameter
// names no type: no row of its own). A library generic's are Open ReasonOutsideCode: made where no op is seen.
func (l *linker) typeArgConstructs(f *fn, i int) {
	o, ty := &f.body.Ops, &f.body.Types
	t := o.Type[i]
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeInstance {
		return
	}
	prov, reason := exact, model.ReasonInvalid
	if s := f.tab.sym(ty.Sym[t]); !l.lk.repo[s.pkg] {
		prov, reason = open, model.ReasonOutsideCode
	}
	var ts []model.TypeIx
	sp := ty.Members[t]
	for m := sp.Off; m < sp.Off+sp.N && int(m) < len(f.body.TypeMembers.Kind); m++ {
		if f.body.TypeMembers.Kind[m] == model.MemberTypeArg {
			ts = append(ts, l.inPlace(f, f.body.TypeMembers.Type[m])...)
		}
	}
	l.constructRows(f, i, ts, prov, reason)
}

// outsideConstructs writes the Open construction rows of call op i of body f whose callee may be library code: the
// named types its result holds in place or through a pointer.
func (l *linker) outsideConstructs(f *fn, i int) {
	t := f.body.Ops.Type[i]
	ts := l.inPlace(f, t)
	if p := l.pointee(f, t); p != t {
		ts = append(ts, l.inPlace(f, p)...)
	}
	l.constructRows(f, i, ts, open, model.ReasonOutsideCode)
}

// constructRows writes a construction row from op i of body f to each repository declaration of the named types ts.
func (l *linker) constructRows(f *fn, i int, ts []model.TypeIx, prov model.Provenance, reason model.Reason) {
	for _, t := range ts {
		for _, tg := range l.namedTargets(f, t) {
			if !tg.repo {
				continue
			}
			l.counts.Add(run.CountConstructs, reason.String(), 1)
			l.add(edge{kind: model.EdgeTConstructs, src: self(f, uint32(i)), dst: l.ref(tg, 0), prov: prov, reason: reason})
		}
	}
}

// builtInPlace reports call i of b a construction in place (constructs), with its receiver: the address of the
// storage built.
func builtInPlace(b *model.Body, i int) (uint32, bool) {
	o := &b.Ops
	if o.Flags[i]&model.OpImplicit == 0 || o.Flags[i]&model.OpStorageEnd != 0 {
		return 0, false
	}
	fr, r := uint32(o.A[i]), uint32(o.B[i])
	if fr >= uint32(len(o.Kind)) || r >= uint32(len(o.Kind)) || o.Kind[fr] != model.OpFuncRef || model.FuncRefForm(o.Sub[fr]) != model.FuncRefMethod {
		return 0, false
	}
	if k := o.Kind[r]; k == model.OpAddrLocal || k == model.OpAddrField || k == model.OpAddrGlobal || k == model.OpAddrElem {
		return r, true
	}
	return 0, false
}

// pointee is the type pointer type t of body f points to; t itself when it is no pointer.
func (l *linker) pointee(f *fn, t model.TypeIx) model.TypeIx {
	ty := &f.body.Types
	if t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		return ty.Elem[t]
	}
	return t
}

// collectionElems are the named types a fresh collection of type t of body f holds in place in its elements (and a
// map's keys): its elements are made with it.
func (l *linker) collectionElems(f *fn, t model.TypeIx) []model.TypeIx {
	ty := &f.body.Types
	if t == model.NoType || int(t) >= len(ty.Kind) {
		return nil
	}
	if k := ty.Kind[t]; k == model.TypeSlice || k == model.TypeArray || k == model.TypeChan {
		return l.inPlace(f, ty.Elem[t])
	} else if k == model.TypeMap {
		return append(l.inPlace(f, ty.Key[t]), l.inPlace(f, ty.Elem[t])...)
	}
	return l.inPlace(f, t)
}

// inPlace are the named types (and instances) a value of type t of body f is or holds in place: t itself, a struct's
// or array's members, an instance's type arguments, transitively; not through a pointer, a slice, a map, a channel,
// an interface or a function.
func (l *linker) inPlace(f *fn, t model.TypeIx) []model.TypeIx {
	ty, m := &f.body.Types, &f.body.TypeMembers
	var out []model.TypeIx
	seen := map[model.TypeIx]bool{}
	stack := []model.TypeIx{t}
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if t == model.NoType || int(t) >= len(ty.Kind) || seen[t] {
			continue
		}
		seen[t] = true
		switch ty.Kind[t] {
		case model.TypeNamed:
			out = append(out, t)
		case model.TypeInstance:
			out = append(out, t)
			sp := ty.Members[t]
			for i := sp.Off; i < sp.Off+sp.N && int(i) < len(m.Kind); i++ {
				if m.Kind[i] == model.MemberTypeArg {
					stack = append(stack, m.Type[i])
				}
			}
		case model.TypeStruct, model.TypeIntersection, model.TypeTuple: // a call's results are a tuple of them
			sp := ty.Members[t]
			for i := sp.Off; i < sp.Off+sp.N && int(i) < len(m.Kind); i++ {
				stack = append(stack, m.Type[i])
			}
		case model.TypeArray:
			stack = append(stack, ty.Elem[t])
		case model.TypeInvalid, model.TypeBasic, model.TypePointer, model.TypeSlice, model.TypeMap, model.TypeChan,
			model.TypeFunc, model.TypeInterface, model.TypeParam, model.TypeUnresolved, model.TypeUnion,
			model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
		}
	}
	return out
}
