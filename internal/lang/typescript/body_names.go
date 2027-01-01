package typescript

import (
	"math"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// mlook is a member access resolved on its receiver's type (catalogue keys): the
// declaring type the member is named on, the member's declaration and type when they are found.
type mlook struct {
	ok        bool           // the receiver's type is established (a member is named on it, resting on that type)
	pkg, recv string         // the declaring type ("" for a member of a type no declaration names: a type literal)
	decl      int            // the member's declaration in the module (-1: none)
	fds       []tloc         // its declarations in another module, a stub or the Standard types (overloads in order)
	sigs      []model.TypeIx // each declaration's type, instantiated by the receiver's type arguments
	typ       model.TypeIx
	method    bool // a method (a function member read is its function, unbound)
	accessor  bool // an accessor: a read or write runs its getter or setter
	added     bool // another file's ambient module adds the member to the type (merge.go): its declaration is known, its type is not
	// own is decl's class alone among the module's classes printing its owner (a class a callable declares, beside
	// another of its name): the member's symbol names decl's ordinal (SymOverload), so it names that member only
	own bool
	// beyond: no declaration in reach declares the member, and the type's hierarchy reaches a base no declaration in
	// reach describes (a base of a base, declared in a module the translated module imports nothing of): the member
	// may be the base's, which link reads through the type's method set (memberOf)
	beyond bool
}

// symOf is the symbol of the member name r found, of kind: memberSym's, naming decl's ordinal when r.own.
func (f *fn) symOf(r mlook, kind model.SymKind, name string) translate.SymSpec {
	if st, ok := f.ownStatic(r); ok {
		return st
	}
	s := memberSym(kind, r.pkg, r.recv, name)
	if ord, ok := f.besideStatic(r, name); ok {
		s.Ord, s.Flags = ord, s.Flags|model.SymOverload
	}
	if r.own {
		s.Ord, s.Flags = f.m.decls[r.decl].rowOrd(), s.Flags|model.SymOverload
	}
	return s
}

// besideStatic is the ordinal of the instance member r found, where its class has a static member of the same name: the name alone is of
// both.
func (f *fn) besideStatic(r mlook, name string) (uint32, bool) {
	if !r.method {
		return 0, false
	}
	if r.decl >= 0 {
		d := &f.m.decls[r.decl]
		return d.rowOrd(), f.memberDecl(d.recv, name, true) >= 0
	}
	for _, l := range r.fds {
		p := l.fr.f.Decls.Parent[l.row]
		if p != model.NoDecl && len((tloc{fr: l.fr, row: int(p)}).members(name, true)) > 0 && (l.flags()&model.DeclHasBody != 0 || len(r.fds) == 1) {
			return l.fr.f.Decls.Ord[l.row], true
		}
	}
	return 0, false
}

// ownStatic is the symbol of the declaration r found, where it is a static member of a class of the program: a method or a field of its
// own, not the one of the same name that the class's instances have. A static of a library keeps the name its rules have (typeof URL.parse).
func (f *fn) ownStatic(r mlook) (translate.SymSpec, bool) {
	if !strings.HasPrefix(r.recv, "typeof ") || r.accessor {
		return translate.SymSpec{}, false
	}
	if r.decl >= 0 {
		s := symOf(f.m.path, &f.m.decls[r.decl])
		s.Flags |= model.SymOverload | model.SymStatic // no object of the class chooses it
		return s, f.m.decls[r.decl].flags&model.DeclStatic != 0
	}
	if !repositoryPkg(r.pkg) || f.g.p.libraryModule(r.pkg) {
		return translate.SymSpec{}, false
	}
	for _, body := range []bool{true, false} { // of a method with overloads, the one that has the code
		for _, l := range r.fds {
			if fl := l.flags(); fl&model.DeclStatic != 0 && (!body || fl&model.DeclHasBody != 0) {
				s := l.symSpec()
				s.Flags |= model.SymOverload | model.SymStatic // no object of the class chooses it
				return s, true
			}
		}
	}
	return translate.SymSpec{}, false
}

// lookup resolves member name of a value of type t: an array's on Array (ReadonlyArray when read-only), a
// primitive's on its wrapper interface (String, Number, Boolean, BigInt, Symbol), a function's on Function, a
// named type's on its declaration (own members, then the bases it extends, breadth-first in declaration order; an
// alias by its expansion; an intersection by its parts in order; a union by its terms without null and undefined
// when they agree), a class value's static side, a type literal's own members (named on the first type alias
// that led to it). ok is false for a value of no established type.
func (f *fn) lookup(t model.TypeIx, name string) mlook {
	return f.lookupIn(t, name, translate.SymSpec{}, nil)
}

// expansion is the declarations one lookup or call signature is expanding, outermost first: a named type's
// declaration (an alias, a value's declared type, a callable type's declaration) with the size of the type
// arguments it is expanded with. A declaration met again inside its own expansion is followed only with smaller
// arguments (type J<T> = T & E expands J again for J<X> inside J<J<X>>): arguments are parts of the code's finite
// types, so every chain ends where the code's does. Met again with arguments no smaller, it is the circular
// reference TypeScript refuses (TS2456, a type alias circularly references itself), and that branch finds nothing.
type expansion []expanding

// expanding is one declaration of an expansion.
type expanding struct {
	decl tname
	size int // typeSize of its type arguments, summed
}

// enter is ex with declaration decl expanded by type arguments args; ok is false when decl is being expanded already
// with arguments no larger.
func (f *fn) enter(ex expansion, decl tname, args []model.TypeIx) (expansion, bool) {
	size := 0
	for _, a := range args {
		size = satAdd(size, f.typeSize(a))
	}
	for i := len(ex) - 1; i >= 0; i-- {
		if ex[i].decl == decl {
			if size >= ex[i].size {
				return ex, false
			}
			break
		}
	}
	return append(slices.Clip(ex), expanding{decl: decl, size: size}), true
}

// typeSize is the number of type terms t is written with: t and each part (element, key, member, type argument),
// a part shared by several counted at each (memoised; the body's interned types never contain themselves).
func (f *fn) typeSize(t model.TypeIx) int {
	if n, ok := f.sizes[t]; ok {
		return n
	}
	n := 1
	sp := f.tb.specs[t]
	for _, x := range []model.TypeIx{sp.Elem, sp.Key} {
		if x != model.NoType {
			n = satAdd(n, f.typeSize(x))
		}
	}
	for _, m := range sp.Members {
		n = satAdd(n, f.typeSize(m.Type))
	}
	if f.sizes == nil {
		f.sizes = map[model.TypeIx]int{}
	}
	f.sizes[t] = n
	return n
}

// satAdd is a+b, saturating at the largest int (a size only compares).
func satAdd(a, b int) int {
	if a > math.MaxInt-b {
		return math.MaxInt
	}
	return a + b
}

// lookupIn looks member name up on type t, inside the declarations' expansions ex (expansion: the parts of a type are
// followed as deep as they are written, a declaration's expansion until it would repeat).
func (f *fn) lookupIn(t model.TypeIx, name string, alias translate.SymSpec, ex expansion) mlook {
	no := mlook{decl: -1, typ: f.unknown()}
	if pt, ok := f.partialOf(t); ok {
		r := f.lookupIn(pt, name, alias, ex)
		if f.established(r.typ) {
			r.typ = f.unionType(r.typ, f.basic(model.BasicUndefined))
		}
		return r
	}
	if v, ok := f.recordValue(t); ok && f.isRecord(t) {
		return mlook{ok: true, pkg: "globalThis", recv: "Record", decl: -1, typ: v}
	}
	t = f.reduce(t)
	sp, ok := f.tb.specs[t]
	if !ok {
		return no
	}
	switch sp.Kind {
	case model.TypeSlice:
		n := "Array"
		if sp.Flags&model.TypeReadOnly != 0 {
			n = "ReadonlyArray"
		}
		return f.lookupNamed(globalType(n), []model.TypeIx{sp.Elem}, name, false, ex)
	case model.TypeTuple:
		return f.lookupNamed(globalType("Array"), []model.TypeIx{f.unknown()}, name, false, ex)
	case model.TypeBasic:
		if n, ok := basicInterfaces[sp.Basic]; ok {
			return f.lookupNamed(globalType(n), nil, name, false, ex)
		}
	case model.TypeLiteral:
		return f.lookupIn(sp.Elem, name, alias, ex)
	case model.TypeFunc:
		return f.lookupNamed(globalType("Function"), nil, name, false, ex)
	case model.TypeNamed, model.TypeInstance:
		s, ok := f.tb.syms[sp.Sym]
		if !ok {
			return no
		}
		if f.env().mergedGlobal(s.Pkg, s.Recv, s.Name) {
			// a file's declaration of a global type is the global type: its members are the merged global's. One that a module adds
			// (declare global) is that module's declaration
			if s.Recv != "" {
				own := f.ownLookup
				if s.Pkg != f.m.path {
					own = func(_, name string, static bool, ex expansion) mlook {
						return f.lookupNamed(s, f.typeArgs(t), name, static, ex)
					}
				}
				if r := own(joinRecv(s.Recv, s.Name), name, false, ex); r.ok && (r.decl >= 0 || len(r.fds) > 0) {
					return r
				}
			}
			s = translate.SymSpec{Kind: s.Kind, Pkg: "globalThis", Name: s.Name}
		}
		if s.Pkg == f.m.path {
			if r, ok := f.localClassMember(s, name); ok {
				return r
			}
			return f.ownLookup(joinRecv(s.Recv, s.Name), name, false, ex)
		}
		if rs, ok := f.w.runtimeClass(s); ok {
			// a declaration file's class: the member that runs is its run-time module's class's
			if r := f.lookupNamed(rs, f.typeArgs(t), name, false, ex); r.ok && (r.decl >= 0 || len(r.fds) > 0) {
				return r
			}
		}
		return f.lookupNamed(s, f.typeArgs(t), name, false, ex)
	case model.TypeMeta:
		es, ok := f.tb.specs[sp.Elem]
		if !ok || es.Kind != model.TypeNamed {
			return no
		}
		s := f.tb.syms[es.Sym]
		if s.Pkg == f.m.path {
			return f.ownLookup(joinRecv(s.Recv, s.Name), name, true, ex)
		}
		return f.lookupNamed(s, nil, name, true, ex)
	case model.TypeIntersection:
		var first mlook
		found := false
		var types []model.MemberSpec // of a property several terms have, each its own type: the value is of all of them
		for i, m := range sp.Members {
			r := f.lookupIn(m.Type, name, alias, ex)
			has := r.ok && (r.decl >= 0 || len(r.fds) > 0 || r.added || f.established(r.typ))
			switch {
			case has && !found:
				first, found = r, true
				if r.method || r.accessor {
					return r
				}
			case !found && (i == 0 || !first.ok):
				first = r
			}
			if has && !r.method && f.established(r.typ) && !slices.ContainsFunc(types, func(t model.MemberSpec) bool { return t.Type == r.typ }) {
				types = append(types, f.w.member(model.MemberTerm, "", r.typ, 0))
			}
		}
		if len(types) > 1 {
			all := spec(model.TypeIntersection)
			all.Members = types
			first.typ = f.tb.Type(all)
		}
		return first
	case model.TypeUnion:
		return f.unionLookup(sp, name, alias, ex)
	case model.TypeInterface:
		return f.literalLookup(sp, name, alias, ex)
	case model.TypeInvalid, model.TypePointer, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeStruct,
		model.TypeParam, model.TypeUnresolved, model.TypeMemberType, model.TypeVariant:
	}
	return no
}

var basicInterfaces = map[model.BasicKind]string{model.BasicString: "String", model.BasicFloat: "Number",
	model.BasicBool: "Boolean", model.BasicBigInt: "BigInt", model.BasicSymbol: "Symbol"}

// globalType is the identity of the global type name.
func globalType(name string) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymType, Pkg: "globalThis", Name: name}
}

// unionLookup looks member name up on a union's terms other than null and undefined (an access through them throws,
// so the member is the other terms'): one term is that term's member; several are the first term's when every term
// names the same member with the same type, otherwise not established. Terms naming the member on different
// declaring types (P | Q of classes declaring or inheriting m apart) agree on no declaration: one term's member
// would name a dispatch that excludes the others' (P's virtual node holds no method Q runs), so a method with the
// same type on every term is named as an object type's is, by its name (memberSym): the call is open, never one
// term's dispatch. A member that is an accessor on some term but not the same member on every term (P's getter, Q's
// field) may run that accessor: an accessor named by its name only, never the first term's plain field. Any other
// member (a field, an accessor every term shares) is the first term's.
func (f *fn) unionLookup(sp model.TypeSpec, name string, alias translate.SymSpec, ex expansion) mlook {
	var terms []model.TypeIx
	for _, m := range sp.Members {
		if b, ok := f.tb.specs[m.Type]; ok && b.Kind == model.TypeBasic && (b.Basic == model.BasicUntypedNil || b.Basic == model.BasicUndefined) {
			continue
		}
		terms = append(terms, m.Type)
	}
	if len(terms) == 0 {
		return mlook{decl: -1, typ: f.unknown()}
	}
	looks := make([]mlook, len(terms))
	accessor := false
	for i, t := range terms {
		looks[i] = f.lookupIn(t, name, alias, ex)
		accessor = accessor || looks[i].ok && looks[i].accessor
	}
	first := looks[0]
	same, agree := true, true
	for _, r := range looks[1:] {
		agree = agree && first.ok && r.ok && r.typ == first.typ && f.established(r.typ)
		same = same && r.pkg == first.pkg && r.recv == first.recv && r.decl == first.decl && slices.Equal(r.fds, first.fds) &&
			r.method == first.method && r.accessor == first.accessor
	}
	switch {
	case len(terms) > 1 && accessor && (!agree || !same):
		// a term's accessor runs its getter or setter when the value is of that term (ECMA-262 OrdinaryGet,
		// OrdinarySet): the access may run code, on no one term's declaring type
		typ := f.unknown()
		if agree {
			typ = first.typ
		}
		return mlook{ok: true, decl: -1, typ: typ, accessor: true}
	case same && first.ok && first.added:
		return first // one declaration, whose type is not read (merge.go)
	case !agree:
		return mlook{decl: -1, typ: f.unknown()}
	case !same && first.method && !first.accessor:
		return mlook{ok: true, decl: -1, typ: first.typ, method: true}
	}
	return first
}

// literalLookup finds member name among a type literal's members (then the interfaces it embeds): named on the
// alias that led to it, or on no declaring type.
func (f *fn) literalLookup(sp model.TypeSpec, name string, alias translate.SymSpec, ex expansion) mlook {
	r := mlook{ok: true, decl: -1, typ: f.unknown()}
	if alias.Name != "" {
		r.pkg, r.recv = alias.Pkg, joinRecv(alias.Recv, alias.Name)
	}
	for _, m := range sp.Members {
		if (m.Kind == model.MemberField || m.Kind == model.MemberMethod) && f.tb.strs[m.Name] == name {
			r.typ, r.method = m.Type, m.Kind == model.MemberMethod
			return r
		}
	}
	for _, m := range sp.Members {
		if m.Kind == model.MemberEmbedded {
			if e := f.lookupIn(m.Type, name, translate.SymSpec{}, ex); e.ok && (e.decl >= 0 || len(e.fds) > 0 || e.added) {
				return e
			}
		}
	}
	return r
}

// lookupNamed looks member name up on the declarations of named type sym (instantiated with args): their own
// members, then the bases they extend, breadth-first in declaration order. static looks up a class's static
// side, named typeof C. A type no declaration in reach describes is still the declaring type of its members
// (link follows the bases); the member's type is then not established.
func (f *fn) lookupNamed(sym translate.SymSpec, args []model.TypeIx, name string, static bool, ex expansion) mlook {
	owner := joinRecv(sym.Recv, sym.Name)
	if static {
		owner = "typeof " + owner
	}
	res := mlook{ok: true, pkg: sym.Pkg, recv: owner, decl: -1, typ: f.unknown()}
	if v, ok := strings.CutPrefix(sym.Name, "typeof "); ok && !static {
		return f.valueLookup(translate.SymSpec{Pkg: sym.Pkg, Recv: sym.Recv, Name: v}, name, ex)
	}
	type item struct {
		sym  translate.SymSpec
		args []model.TypeIx
		ns   string // the namespace path of the type naming it (a name inside a namespace means its member)
	}
	queue, seen := []item{{sym, args, ""}}, map[tname]bool{}
	for len(queue) > 0 { // each identity is visited once: the declarations are finite
		it := queue[0]
		queue = queue[1:]
		key := tname{pkg: it.sym.Pkg, recv: it.sym.Recv, name: it.sym.Name}
		if seen[key] {
			continue
		}
		seen[key] = true
		parts := f.typeDecls(it.sym)
		if len(parts) == 0 && it.sym == sym {
			if r, ok := f.ownerMembers(it.sym, name); ok {
				return r
			}
		}
		if len(parts) == 0 && it.sym.Recv == "" && it.ns != "" {
			// a namespace declared in several files: inside it a name means the merged namespace's member first
			for ns := it.ns; ns != "" && len(parts) == 0; ns = parentPath(ns) {
				if ps := f.typeDecls(translate.SymSpec{Pkg: it.sym.Pkg, Recv: ns, Name: it.sym.Name}); len(ps) > 0 {
					parts, it.sym = ps, translate.SymSpec{Kind: it.sym.Kind, Pkg: it.sym.Pkg, Recv: ns, Name: it.sym.Name}
				}
			}
		}
		if len(parts) == 0 && it.sym != sym && repositoryPkg(it.sym.Pkg) {
			res.beyond = true // a base the declarations in reach do not describe
		}
		for _, p := range parts {
			sub := p.bind(it.args)
			if p.kind() == model.DeclTypeDecl && model.TypeDeclKind(p.sub()) == model.TypeDeclAlias {
				in, ok := f.enter(ex, tname{pkg: it.sym.Pkg, recv: it.sym.Recv, name: it.sym.Name}, it.args)
				if !ok {
					continue // the alias inside its own expansion: a circular alias
				}
				r := f.lookupIn(f.ftype(p.fr, p.typ(), sub), name, it.sym, in)
				if r.ok && (len(r.fds) > 0 || r.added || f.established(r.typ)) {
					return r
				}
				continue
			}
			if ms := p.members(name, static); len(ms) > 0 {
				res.fds, res.recv = ms, owner
				if it.sym != sym || p.kind() == model.DeclNamespace {
					// an inherited member is the base's; a namespace's function names the namespace (§2)
					res.pkg, res.recv = it.sym.Pkg, joinRecv(it.sym.Recv, it.sym.Name)
				}
				for _, m := range ms {
					res.sigs = append(res.sigs, f.ftype(p.fr, m.typ(), sub))
				}
				res.typ = res.sigs[0]
				res.method = ms[0].kind() == model.DeclCallable && !accessorKinds[model.CallableKind(ms[0].sub())]
				if res.accessor = ms[0].isAccessor(); res.accessor && ms[0].kind() == model.DeclCallable {
					res.typ = f.resultType(res.typ)
				}
				return res
			}
		}
		if r, ok := f.addedMember(it.sym, name); ok && !static {
			return r
		}
		if t, ok := f.indexSignature(parts, it.args); ok && !static {
			res.typ = t // a member no declaration names, read through the type's string index signature
			return res
		}
		if static {
			continue // a class's statics are its own and its base classes', named on the class's static side
		}
		for _, p := range parts {
			for _, b := range p.bases() {
				bt := f.ftype(p.fr, b, p.bind(it.args))
				if bs, ok := f.tb.specs[bt]; ok && (bs.Kind == model.TypeNamed || bs.Kind == model.TypeInstance) {
					queue = append(queue, item{f.tb.syms[bs.Sym], f.typeArgs(bt), it.sym.Recv})
				} else if ok && bs.Kind == model.TypeSlice {
					queue = append(queue, item{globalType("Array"), []model.TypeIx{bs.Elem}, ""})
				}
			}
		}
	}
	return res
}

var accessorKinds = map[model.CallableKind]bool{model.CallableGetter: true, model.CallableSetter: true}

// valueLookup looks member name up on the declared type of value v (the typeof v of a declare var/const whose type
// is a type literal: its members are named on typeof v).
func (f *fn) valueLookup(v translate.SymSpec, name string, ex expansion) mlook {
	if f.isClass(v) { // typeof C: the class itself, its static side
		if v.Pkg == f.m.path {
			return f.ownLookup(joinRecv(v.Recv, v.Name), name, true, ex)
		}
		return f.lookupNamed(v, nil, name, true, ex)
	}
	for _, l := range f.env().decls(v.Pkg, v.Recv, v.Name) {
		if l.kind() == model.DeclVariable {
			in, ok := f.enter(ex, tname{pkg: v.Pkg, recv: v.Recv, name: "typeof " + v.Name}, nil)
			if !ok {
				break // a value whose declared type is a query of itself
			}
			return f.lookupIn(f.ftype(l.fr, l.typ(), nil), name, translate.SymSpec{Pkg: v.Pkg, Recv: v.Recv, Name: "typeof " + v.Name}, in)
		}
	}
	return mlook{ok: true, pkg: v.Pkg, recv: joinRecv(v.Recv, "typeof "+v.Name), decl: -1, typ: f.unknown()}
}

// isClass reports whether sym names a class.
func (f *fn) isClass(sym translate.SymSpec) bool {
	if sym.Pkg == f.m.path {
		td := f.typeDeclOf(joinRecv(sym.Recv, sym.Name))
		return td >= 0 && f.m.decls[td].kind == model.DeclTypeDecl && f.m.decls[td].sub == uint8(model.TypeDeclClass)
	}
	return slices.ContainsFunc(f.typeDecls(sym), func(l tloc) bool {
		return l.kind() == model.DeclTypeDecl && model.TypeDeclKind(l.sub()) == model.TypeDeclClass
	})
}

// typeDecls are the declarations of named type sym in reach: interfaces, classes, aliases and namespaces.
func (f *fn) typeDecls(sym translate.SymSpec) []tloc {
	var out []tloc
	for _, l := range f.env().decls(sym.Pkg, sym.Recv, sym.Name) {
		if l.kind() == model.DeclTypeDecl || l.kind() == model.DeclNamespace {
			out = append(out, l)
		}
	}
	return out
}

// members are type declaration l's members named name (a field, or a method's overloads in order) on its
// instance side (static: its static side).
func (l tloc) members(name string, static bool) []tloc {
	var out []tloc
	for _, c := range l.fr.children(model.DeclIx(l.row)) {
		m := tloc{fr: l.fr, row: c}
		k := m.kind()
		if (k != model.DeclField && k != model.DeclCallable && k != model.DeclVariable) || m.name() != name {
			continue
		}
		if l.kind() != model.DeclNamespace && (m.flags()&model.DeclStatic != 0) != static {
			continue
		}
		out = append(out, m)
	}
	return out
}

// isAccessor reports an accessor member (a get or set accessor, or an accessor field).
func (l tloc) isAccessor() bool {
	switch l.kind() {
	case model.DeclCallable:
		return accessorKinds[model.CallableKind(l.sub())]
	case model.DeclField:
		return model.FieldKind(l.sub()) == model.FieldAccessor
	case model.DeclBase, model.DeclImport, model.DeclNamespace, model.DeclParam, model.DeclResult, model.DeclTypeDecl, model.DeclTypeParam, model.DeclVariable, model.DeclVariant, model.DeclInvalid:
	}
	return false
}

// bases are the types type declaration l extends, in order (a class's or interface's extends clause).
func (l tloc) bases() []model.TypeIx {
	var out []model.TypeIx
	for _, c := range l.fr.children(model.DeclIx(l.row)) {
		if l.fr.f.Decls.Kind[c] == model.DeclBase && model.BaseKind(l.fr.f.Decls.Sub[c]) == model.BaseExtends {
			out = append(out, l.fr.f.Decls.Type[c])
		}
	}
	return out
}

// contracts are the interfaces class declaration l declares it implements, in order (its implements clause).
func (l tloc) contracts() []model.TypeIx {
	var out []model.TypeIx
	for _, c := range l.fr.children(model.DeclIx(l.row)) {
		if l.fr.f.Decls.Kind[c] == model.DeclBase && model.BaseKind(l.fr.f.Decls.Sub[c]) == model.BaseImplements {
			out = append(out, l.fr.f.Decls.Type[c])
		}
	}
	return out
}

// indexSignature is the value type of a string index signature the declarations of a type state.
func (f *fn) indexSignature(parts []tloc, args []model.TypeIx) (model.TypeIx, bool) {
	for _, p := range parts {
		if p.kind() != model.DeclTypeDecl || model.TypeDeclKind(p.sub()) == model.TypeDeclAlias {
			continue
		}
		sp := f.tb.specs[f.ftype(p.fr, p.typ(), p.bind(args))]
		for _, m := range sp.Members {
			if m.Kind != model.MemberIndexSignature {
				continue
			}
			if ms := f.tb.specs[m.Type]; ms.Kind == model.TypeMap {
				if ks := f.tb.specs[ms.Key]; ks.Kind == model.TypeBasic && ks.Basic == model.BasicString {
					return ms.Elem, true
				}
			}
		}
	}
	return model.NoType, false
}

// ownerMembers finds member name among the declarations owned by sym that is no type: an object literal's members
// declared under the const holding it (a method's closure).
func (f *fn) ownerMembers(sym translate.SymSpec, name string) (mlook, bool) {
	var ms []tloc
	for _, l := range f.env().decls(sym.Pkg, joinRecv(sym.Recv, sym.Name), name) {
		if l.kind() == model.DeclCallable || l.kind() == model.DeclField {
			ms = append(ms, l)
		}
	}
	if len(ms) == 0 {
		return mlook{}, false
	}
	r := mlook{ok: true, pkg: sym.Pkg, recv: joinRecv(sym.Recv, sym.Name), decl: -1, fds: ms}
	for _, m := range ms {
		r.sigs = append(r.sigs, f.ftype(m.fr, m.typ(), nil))
	}
	r.typ, r.method = r.sigs[0], ms[0].kind() == model.DeclCallable
	return r, true
}
