package typescript

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Utility types with concrete operands (LANG2 note §1.2): lib.es5's Partial, Required, Readonly, Pick, Omit,
// Record, NonNullable, ReturnType, Parameters and Awaited are mapped or conditional types the declarations leave
// unevaluated; with operands whose types are established they reduce to what a member access, an element read or
// a call needs. A utility of an operand not established stays not established.

// reduce is t with a utility type at its top reduced (t itself for any other type), a utility of a utility as deep as
// it is written. A utility met again while it is being reduced (a type query of a value whose type is the query) stays
// as it is.
func (f *fn) reduce(t model.TypeIx) model.TypeIx {
	var seen []model.TypeIx
	for {
		t = f.query(t)
		sp, ok := f.tb.specs[t]
		if !ok || sp.Kind != model.TypeInstance {
			return t
		}
		s := f.tb.syms[sp.Sym]
		args := f.typeArgs(t)
		if s.Pkg != "globalThis" || s.Recv != "" || len(args) == 0 || slices.Contains(seen, t) {
			return t
		}
		seen = append(seen, t)
		switch s.Name {
		case "Required", "Readonly", "Pick", "Omit", "NoInfer":
			t = args[0] // their members are the operand's (a picked or omitted member is a type error, not a guess)
		case "NonNullable":
			t = f.nonNull(args[0])
		case "Awaited":
			r, ok := f.awaited(args[0])
			if !ok {
				return f.unknown()
			}
			t = r
		case "ReturnType":
			return f.resultType(f.lastSignature(args[0]))
		case "Parameters":
			sig := f.lastSignature(args[0])
			if sig == model.NoType {
				return f.unknown()
			}
			tu := spec(model.TypeTuple)
			for _, p := range paramTypes(f, sig) {
				tu.Members = append(tu.Members, f.w.member(model.MemberSlot, "", p, 0))
			}
			return f.tb.Type(tu)
		default:
			return t
		}
	}
}

// partialOf is the operand of Partial<T> (ok false for any other type): its members are T's, each maybe undefined.
func (f *fn) partialOf(t model.TypeIx) (model.TypeIx, bool) {
	sp, ok := f.tb.specs[t]
	if !ok || sp.Kind != model.TypeInstance {
		return model.NoType, false
	}
	s := f.tb.syms[sp.Sym]
	if args := f.typeArgs(t); s.Pkg == "globalThis" && s.Recv == "" && s.Name == "Partial" && len(args) == 1 {
		return args[0], true
	}
	return model.NoType, false
}

// recordValue is the value type of Record<K, V> or of a type with a string index signature (ok false otherwise):
// what a member no declaration names, or a computed key, reads.
func (f *fn) recordValue(t model.TypeIx) (model.TypeIx, bool) {
	t = f.reduce(t)
	sp, ok := f.tb.specs[t]
	if !ok {
		return model.NoType, false
	}
	switch sp.Kind {
	case model.TypeInstance:
		s := f.tb.syms[sp.Sym]
		if args := f.typeArgs(t); s.Pkg == "globalThis" && s.Recv == "" && s.Name == "Record" && len(args) == 2 {
			return args[1], true
		}
		if s.Pkg != f.m.path {
			return f.indexSignature(f.typeDecls(s), f.typeArgs(t))
		}
	case model.TypeNamed:
		if s := f.tb.syms[sp.Sym]; s.Pkg != f.m.path {
			return f.indexSignature(f.typeDecls(s), nil)
		}
	case model.TypeInterface:
		for _, m := range sp.Members {
			if ms := f.tb.specs[m.Type]; m.Kind == model.MemberIndexSignature && ms.Kind == model.TypeMap {
				return ms.Elem, true
			}
		}
	case model.TypeInvalid, model.TypeBasic, model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan,
		model.TypeFunc, model.TypeStruct, model.TypeParam, model.TypeTuple, model.TypeUnion, model.TypeUnresolved,
		model.TypeIntersection, model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
	}
	return model.NoType, false
}

// isRecord reports Record<K, V> (reduced).
func (f *fn) isRecord(t model.TypeIx) bool {
	sp, ok := f.tb.specs[f.reduce(t)]
	if !ok || sp.Kind != model.TypeInstance {
		return false
	}
	s := f.tb.syms[sp.Sym]
	return s.Pkg == "globalThis" && s.Recv == "" && s.Name == "Record"
}

// query is the type a type query typeof v stands for (a TypeUnresolved naming value v): v's declared type (of the
// module: its declaration's; elsewhere: valueOf); t itself for any other type.
func (f *fn) query(t model.TypeIx) model.TypeIx {
	sp, ok := f.tb.specs[t]
	if !ok || sp.Kind != model.TypeUnresolved || sp.Sym == model.NoSym {
		return t
	}
	s := f.tb.syms[sp.Sym]
	if !valueKinds[s.Kind] {
		return t
	}
	if s.Pkg != f.m.path {
		v, _ := f.valueOf(s)
		return v
	}
	if b, ok := f.m.b.moduleBinding(s.Name, spValue); ok && s.Recv == "" {
		if d, ok := f.m.of[b]; ok && f.m.decls[d].kind == model.DeclCallable {
			return f.w.declType(d)
		}
		return f.bindingType(b)
	}
	return t
}

// copySource is the source value v of a member copy at node n (a spread, an object rest pattern's source): when its
// type is a utility instance, v converted (implicitly, nothing runs) to the type whose members the copy reads, so
// the copy's every-member row names that declaration and no other. Partial, Required, Readonly and NoInfer map each
// member of their operand (lib.es5: { [P in keyof T]...: T[P] }): the operand's members. Pick, Omit and Record
// state a key set no declaration names: the type is not established, and the row is Open. Any other value is v.
func (f *fn) copySource(n nid, v model.ValIx) model.ValIx {
	t := f.vt[v]
	to := t
	for { // a utility of a utility, as deep as it is written: each step takes the operand, a part of the type
		sp, ok := f.tb.specs[to]
		if !ok || sp.Kind != model.TypeInstance {
			break
		}
		s := f.tb.syms[sp.Sym]
		args := f.typeArgs(to)
		if s.Pkg != "globalThis" || s.Recv != "" || len(args) == 0 {
			break
		}
		switch s.Name {
		case "Partial", "Required", "Readonly", "NoInfer":
			to = args[0]
			continue
		case "Pick", "Omit", "Record":
			to = f.unknown()
		}
		break
	}
	if to == t {
		return v
	}
	h := f.head(n, to, syntaxExact)
	h.Flags = model.OpImplicit
	return f.typed(f.b.Ops().Convert(h, model.ConvertTypeOnly, v), to)
}
