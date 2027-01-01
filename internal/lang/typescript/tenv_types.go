package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// tsubst instantiates type parameters by name: a generic declaration's parameters to the arguments of an instance
// or to the types a call infers. Type parameters are named by their declaring module and name only (a fragment
// does not record which declaration owns one), so a substitution applies to one declaration's signature at a time.
type tsubst map[string]model.TypeIx

// fragTypeKey memoises the conversion of a fragment's type without substitution.
type fragTypeKey struct {
	fr *tfrag
	t  model.TypeIx
}

// ftype is fragment fr's type t in the body's tables, its type parameters replaced by sub. A type parameter sub
// does not name stays a type parameter (a call may infer it).
func (f *fn) ftype(fr *tfrag, t model.TypeIx, sub tsubst) model.TypeIx {
	if t == model.NoType || int(t) >= len(fr.f.Types.Kind) {
		return f.unknown()
	}
	if len(sub) == 0 {
		k := fragTypeKey{fr: fr, t: t}
		if v, ok := f.ftypes[k]; ok {
			return v
		}
		v := f.convertType(fr, t, nil)
		f.ftypes[k] = v
		return v
	}
	return f.convertType(fr, t, sub)
}

func (f *fn) convertType(fr *tfrag, t model.TypeIx, sub tsubst) model.TypeIx {
	return typeImporter{tb: f.tb, unknown: f.unknown, value: func(sym translate.SymSpec) (model.TypeIx, bool) {
		v, _ := f.valueOf(sym)
		return v, f.established(v)
	}}.convert(fr, t, sub, nil)
}

// typeImporter writes the types of a declaration fragment into tables: a body's (with value, the declared type of a
// value a type query names) or a type surface's (value nil: such a query stays unresolved).
type typeImporter struct {
	tb interface {
		translate.Tables
		OptString(string) model.StrIx
	}
	unknown func() model.TypeIx
	value   func(sym translate.SymSpec) (model.TypeIx, bool)
}

// convert writes fragment fr's type t, its type parameters bound by sub, as deep as the type is written. done holds
// the types of fr this conversion has written (nil: none yet), so a part shared by several is written once; a part
// met again while it is still being written (noType in done) is a type containing itself, which an interned table
// never holds, and is not established.
func (ti typeImporter) convert(fr *tfrag, t model.TypeIx, sub tsubst, done map[model.TypeIx]model.TypeIx) model.TypeIx {
	ts := &fr.f.Types
	if t == model.NoType || int(t) >= len(ts.Kind) {
		return ti.unknown()
	}
	if v, ok := done[t]; ok {
		if v == model.NoType {
			return ti.unknown()
		}
		return v
	}
	if done == nil {
		done = map[model.TypeIx]model.TypeIx{}
	}
	done[t] = model.NoType
	v := ti.write(fr, t, sub, done)
	done[t] = v
	return v
}

// write is convert's writing of type t, its parts converted first.
func (ti typeImporter) write(fr *tfrag, t model.TypeIx, sub tsubst, done map[model.TypeIx]model.TypeIx) model.TypeIx {
	ts := &fr.f.Types
	if ts.Kind[t] == model.TypeUnresolved && ts.Elem[t] != model.NoType && ti.value != nil {
		return ti.convert(fr, ts.Elem[t], sub, done) // a mapped type with the members of another (mappedType)
	}
	sp := spec(ts.Kind[t])
	sp.Basic, sp.Bits, sp.Flags, sp.Len = ts.Basic[t], ts.Bits[t], ts.Flags[t], ts.Len[t]
	if ts.Sym[t] != model.NoSym {
		sym := fr.sym(ts.Sym[t])
		if sp.Kind == model.TypeParam {
			if v, ok := sub[sym.Name]; ok {
				return v
			}
		}
		if sp.Kind == model.TypeUnresolved && valueKinds[sym.Kind] && ti.value != nil {
			if v, ok := ti.value(sym); ok {
				return v // typeof v: the declared type of value v (a type query the declaration did not evaluate)
			}
		}
		sp.Sym = ti.tb.Sym(sym)
	}
	if ts.Elem[t] != model.NoType {
		sp.Elem = ti.convert(fr, ts.Elem[t], sub, done)
	}
	if ts.Key[t] != model.NoType {
		sp.Key = ti.convert(fr, ts.Key[t], sub, done)
	}
	if l := ts.Lit[t]; l != model.NoLit && int(l) < len(fr.f.Lits.Kind) {
		sp.Lit = ti.tb.Lit(fr.f.Lits.Kind[l], fr.f.Lits.Bits[l], fr.str(fr.f.Lits.Text[l]))
	}
	ms := &fr.f.TypeMembers
	span := ts.Members[t]
	for j := span.Off; j < span.Off+span.N && int(j) < len(ms.Kind); j++ {
		sp.Members = append(sp.Members, model.MemberSpec{Kind: ms.Kind[j], Name: ti.tb.OptString(fr.str(ms.Name[j])),
			Type: ti.convert(fr, ms.Type[j], sub, done), Tag: model.NoStr, Flags: ms.Flags[j]})
	}
	return ti.tb.Type(sp)
}

// sym is the fragment's symbol x.
func (fr *tfrag) sym(x model.SymIx) translate.SymSpec {
	s := &fr.f.Syms
	return translate.SymSpec{Kind: s.Kind[x], Pkg: fr.str(s.Pkg[x]), Name: fr.str(s.Name[x]), Recv: fr.str(s.Recv[x]), Ord: s.Ord[x]}
}

// typeParams are the names of declaration l's type parameters, in order.
func (l tloc) typeParams() []string {
	var out []string
	for _, c := range l.fr.children(model.DeclIx(l.row)) {
		if l.fr.f.Decls.Kind[c] == model.DeclTypeParam {
			out = append(out, l.fr.str(l.fr.f.Decls.Name[c]))
		}
	}
	return out
}

// bounds are the constraints of declaration l's type parameters that are a named type or an instance of one and
// mention no type parameter: what a call that instantiates such a parameter by nothing (no type argument, no
// argument inferring it) takes it as. TypeScript fixes an uninferred type parameter to its default, else its
// constraint; the fragment records the constraint, which the default satisfies (create<T extends INestApplication =
// INestApplication>(): Promise<T> yields a promise of INestApplication).
func (f *fn) bounds(l tloc) tsubst {
	var out tsubst
	for _, c := range l.fr.children(model.DeclIx(l.row)) {
		d := &l.fr.f.Decls
		if d.Kind[c] != model.DeclTypeParam || d.Type[c] == model.NoType {
			continue
		}
		t := f.ftype(l.fr, d.Type[c], nil)
		sp, ok := f.tb.specs[t]
		if !ok || sp.Kind != model.TypeNamed && sp.Kind != model.TypeInstance || len(f.typeParamsIn(t)) > 0 {
			continue
		}
		if out == nil {
			out = tsubst{}
		}
		out[l.fr.str(d.Name[c])] = t
	}
	return out
}

// bind is the substitution of declaration l's type parameters by args (in order; parameters without an argument
// are left to inference).
func (l tloc) bind(args []model.TypeIx) tsubst {
	if len(args) == 0 {
		return nil
	}
	sub := tsubst{}
	for i, n := range l.typeParams() {
		if i < len(args) {
			sub[n] = args[i]
		}
	}
	return sub
}

// typeArgs are an instance type's arguments (none for any other type).
func (f *fn) typeArgs(t model.TypeIx) []model.TypeIx {
	sp, ok := f.tb.specs[t]
	if !ok || sp.Kind != model.TypeInstance {
		return nil
	}
	var out []model.TypeIx
	for _, m := range sp.Members {
		if m.Kind == model.MemberTypeArg {
			out = append(out, m.Type)
		}
	}
	return out
}

// established reports a type that says something about the value: neither unresolved nor any/unknown.
func (f *fn) established(t model.TypeIx) bool {
	sp, ok := f.tb.specs[t]
	if !ok {
		return false
	}
	switch sp.Kind {
	case model.TypeUnresolved, model.TypeInvalid, model.TypeParam:
		return false
	case model.TypeBasic:
		return sp.Basic != model.BasicAny && sp.Basic != model.BasicUnknown
	case model.TypeArray, model.TypeChan, model.TypeFunc, model.TypeInstance, model.TypeInterface, model.TypeIntersection, model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta, model.TypeNamed, model.TypePointer, model.TypeSlice, model.TypeStruct, model.TypeTuple, model.TypeUnion, model.TypeVariant:
	}
	return true
}

// resultType is a function type's result (not established for any other type).
func (f *fn) resultType(t model.TypeIx) model.TypeIx {
	if sp, ok := f.tb.specs[t]; ok && sp.Kind == model.TypeFunc {
		for _, m := range sp.Members {
			if m.Kind == model.MemberResult {
				return m.Type
			}
		}
	}
	return f.unknown()
}

// valueKinds are the symbol kinds of values (a type query typeof v names one).
var valueKinds = map[model.SymKind]bool{model.SymGlobal: true, model.SymFunction: true, model.SymConstant: true}
