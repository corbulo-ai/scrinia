package typescript

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// surfaceTables writes types into a type surface (its unresolved records stay with the fragments).
type surfaceTables struct{ *translate.Surface }

func (s surfaceTables) OptString(x string) model.StrIx {
	if x == "" {
		return model.NoStr
	}
	return s.String(x)
}

func (surfaceTables) AddUnresolved(model.UnresolvedSpec) {}

// typeSurface is the unit's type surface for link (model.TypeSurface): the classes, the interfaces and the aliases of object
// types with methods its owned modules declare, each with the methods its instances have by declaration (a private or #private method is
// qualified by its module, as Go qualifies an unexported one). A class's method set also lists, after its own, the
// methods it inherits up its extends chain (the language's lookup order, T3), each naming the base's
// method (Decl); each own method names the inherited method it replaces (Overrides, F6). The chain is read from the
// declarations env holds (the modules the unit holds or imports, the Standard types, the stubs); it stops at a base
// that names no declaration there (computed, or not found), whose members are then not listed. A unit no published
// package entry reaches is internal.
func (p *plan) typeSurface(u *unit, owned []*mod, sc *surfaces, env *tenv) (*model.TypeSurface, error) {
	s := translate.NewSurface()
	st := surfaceTables{s}
	internal := true
	for _, m := range owned {
		if len(p.outside[m.file]) > 0 {
			internal = false
		}
	}
	if internal {
		s.SetInternal()
	}
	for _, m := range owned {
		w := &fragWriter{p: p, u: u, m: m, sc: sc, t: st}
		for i := range m.decls {
			d := &m.decls[i]
			if d.kind != model.DeclTypeDecl || (d.sub != uint8(model.TypeDeclClass) && d.sub != uint8(model.TypeDeclInterface) && !m.hasMethods(i)) {
				continue
			}
			var flags model.SurfaceFlags
			switch model.TypeDeclKind(d.sub) {
			case model.TypeDeclInterface, model.TypeDeclAlias: // an alias of an object type is an interface under another syntax
				flags |= model.SurfaceInterface
			case model.TypeDeclClass:
				flags |= model.SurfaceClass
			case model.TypeDeclInvalid, model.TypeDeclStruct, model.TypeDeclDefined, model.TypeDeclEnum, model.TypeDeclEvent, model.TypeDeclError:
			}
			var chain []tloc
			var cls tloc
			if d.sub == uint8(model.TypeDeclClass) {
				cls = env.classDecl(m.path, d)
				chain = baseChain(env, cls)
			}
			imp := typeImporter{tb: st, unknown: w.undeclared}
			var methods []model.SurfaceMethod
			var mnames []string // methods' names, in order
			own := map[string]bool{}
			parts := m.mergedParts(i)
			for _, j := range m.dx.children[i] {
				c := &m.decls[j]
				if j <= i || c.kind != model.DeclCallable || c.flags&model.DeclStatic != 0 ||
					(c.sub != uint8(model.CallableMethod) && c.sub != uint8(model.CallableInterfaceMethod)) {
					continue
				}
				own[c.name] = true
			}
			for _, j := range m.childrenOf(parts) {
				c := &m.decls[j]
				if c.kind != model.DeclCallable || c.flags&model.DeclStatic != 0 ||
					(c.sub != uint8(model.CallableMethod) && c.sub != uint8(model.CallableInterfaceMethod)) {
					continue
				}
				if c.parent != i && own[c.name] {
					continue // the declaration itself declares a method of that name: its own is the member
				}
				// the match key, as Go's: the name, or module.name for a private one (qualified by its module)
				pkg, match := model.NoStr, s.String(c.name)
				if c.flags&model.DeclExported == 0 {
					pkg, match = s.String(m.path), s.String(m.path+"."+c.name)
				}
				over := model.NoSym
				if o, ok := overridden(env, chain, c.name); ok {
					over = s.Sym(o.symSpec())
				} else if b, ok := beyondBase(env, cls, chain); ok && !strings.HasPrefix(c.name, "#") {
					// the chain reaches a base env does not describe: the method of the name it may inherit, named on
					// that base, which link reads through the base's chain (none there: it replaces nothing)
					over = s.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: b.Pkg, Recv: joinRecv(b.Recv, b.Name), Name: c.name})
				}
				own[c.name] = true
				mnames = append(mnames, c.name)
				methods = append(methods, model.SurfaceMethod{Name: s.String(c.name), Pkg: pkg, Match: match, Sig: w.funcType(c.typeNode, false),
					Decl: s.Sym(symOf(m.path, c)), Overrides: over})
			}
			for _, a := range chain {
				var level []string
				for _, c := range env.mergedMethods(a) {
					name := c.name()
					if own[name] {
						continue
					}
					level = append(level, name)
					path := c.fr.pkg()
					pkg, match := model.NoStr, s.String(name)
					if c.flags()&model.DeclExported == 0 {
						pkg, match = s.String(path), s.String(path+"."+name)
					}
					mnames = append(mnames, name)
					methods = append(methods, model.SurfaceMethod{Name: s.String(name), Pkg: pkg, Match: match, Sig: imp.convert(c.fr, c.typ(), nil, nil),
						Decl: s.Sym(c.symSpec()), Overrides: model.NoSym})
				}
				for _, n := range level {
					own[n] = true
				}
			}
			if d.sub == uint8(model.TypeDeclClass) {
				extra := declaredContracts(env, imp, s, cls, chain, methods, mnames)
				for _, e := range extra {
					mnames = append(mnames, e.name)
					methods = append(methods, e.row)
				}
			}
			sym := s.Sym(symOf(m.path, d))
			named := spec(model.TypeNamed) // the declared type's own row, as the declarations name it
			named.Sym = sym
			s.AddNamed(sym, d.key(m.path), s.Type(named), flags, methods, nil)
			if d.sub == uint8(model.TypeDeclClass) {
				if err := accessorProtocols(s, m, i, chain); err != nil {
					return nil, fmt.Errorf("%s: %w", m.path, err)
				}
				if err := iteratorProtocols(s, sym, methods, mnames); err != nil {
					return nil, fmt.Errorf("%s: %w", m.path, err)
				}
			}
		}
	}
	return s.Finish(), nil
}

// hasMethods reports whether type declaration i declares a method.
func (m *mod) hasMethods(i int) bool {
	for _, j := range m.dx.children[i] {
		if c := &m.decls[j]; c.kind == model.DeclCallable && c.sub == uint8(model.CallableInterfaceMethod) {
			return true
		}
	}
	return false
}

// classDecl is the declaration env holds for class d of module path (its own module's, settled); a zero tloc when
// env holds none.
func (e *tenv) classDecl(path string, d *declIR) tloc {
	for _, l := range e.decls(path, d.recv, d.name) {
		if l.kind() == model.DeclTypeDecl && model.TypeDeclKind(l.sub()) == model.TypeDeclClass {
			return l
		}
	}
	return tloc{}
}

// baseChain is class c's extends chain, nearest first (TypeScript: one extends base per class, T3): each base's
// class (or interface) declaration as env holds it. It stops at a base that is not a named declaration env holds
// (computed at run time, or not found) and at a class met twice (a cyclic chain the type checker rejects).
func baseChain(env *tenv, c tloc) []tloc {
	var out []tloc
	seen := map[tloc]bool{}
	for cur := c; cur.fr != nil && !seen[cur]; {
		seen[cur] = true
		bs := cur.bases()
		if len(bs) == 0 {
			break
		}
		next, ok := env.namedDecl(cur.fr, bs[0])
		if !ok {
			break
		}
		out = append(out, next)
		cur = next
	}
	return out
}

// beyondBase is the base class c's extends chain (baseChain's) stops at because env does not describe it: a
// repository class declared in a module c's unit neither holds nor imports (a base of a base). false when the chain
// ends at a class with no base, a cycle, or a base that is no repository type.
func beyondBase(env *tenv, c tloc, chain []tloc) (translate.SymSpec, bool) {
	last := c
	if len(chain) > 0 {
		last = chain[len(chain)-1]
	}
	if last.fr == nil {
		return translate.SymSpec{}, false
	}
	bs := last.bases()
	if len(bs) == 0 {
		return translate.SymSpec{}, false
	}
	if _, ok := env.namedDecl(last.fr, bs[0]); ok {
		return translate.SymSpec{}, false // described: the chain stopped at a cycle
	}
	ts := &last.fr.f.Types
	t := bs[0]
	if t == model.NoType || int(t) >= len(ts.Kind) || ts.Kind[t] != model.TypeNamed && ts.Kind[t] != model.TypeInstance || ts.Sym[t] == model.NoSym {
		return translate.SymSpec{}, false
	}
	s := last.fr.sym(ts.Sym[t])
	if !repositoryPkg(s.Pkg) {
		return translate.SymSpec{}, false
	}
	return s, true
}

// namedDecl is the class or interface declaration fragment fr's type t names, as env holds it.
func (e *tenv) namedDecl(fr *tfrag, t model.TypeIx) (tloc, bool) {
	ts := &fr.f.Types
	if t == model.NoType || int(t) >= len(ts.Kind) || ts.Kind[t] != model.TypeNamed && ts.Kind[t] != model.TypeInstance || ts.Sym[t] == model.NoSym {
		return tloc{}, false
	}
	s := fr.sym(ts.Sym[t])
	parts := e.typeParts(s.Pkg, s.Recv, s.Name)
	for _, l := range parts {
		if model.TypeDeclKind(l.sub()) == model.TypeDeclClass {
			return l, true // the class of a merged declaration states its extends base
		}
	}
	if len(parts) > 0 {
		return parts[0], true
	}
	return tloc{}, false
}

// typeParts are the class and interface declarations env holds of one identity: one, or every declaration an
// interface merges with (TypeScript declaration merging: an interface and a class of one name in one scope are one
// type whose members are both declarations' members).
func (e *tenv) typeParts(pkg, recv, name string) []tloc {
	var out []tloc
	for _, l := range e.decls(pkg, recv, name) {
		if l.kind() != model.DeclTypeDecl {
			continue
		}
		switch model.TypeDeclKind(l.sub()) {
		case model.TypeDeclClass, model.TypeDeclInterface:
			out = append(out, l)
		case model.TypeDeclInvalid, model.TypeDeclStruct, model.TypeDeclDefined, model.TypeDeclAlias, model.TypeDeclEnum, model.TypeDeclEvent, model.TypeDeclError:
		}
	}
	return out
}

// mergedMethods are the instance methods of the type a declares: a's own (instanceMethods), then those of every
// declaration merged with it that a does not declare itself, in env's declaration order.
func (e *tenv) mergedMethods(a tloc) []tloc {
	out := instanceMethods(a)
	if a.flags()&model.DeclMerged == 0 {
		return out
	}
	own := map[string]bool{}
	for _, m := range out {
		own[m.name()] = true
	}
	s := a.symSpec()
	for _, p := range e.typeParts(s.Pkg, s.Recv, s.Name) {
		if p == a {
			continue
		}
		for _, m := range instanceMethods(p) {
			if !own[m.name()] {
				out = append(out, m)
			}
		}
	}
	return out
}

// mergedParts are the rows of decls declaring the type row i declares: i, and every class or interface of its name
// in its scope it merges with (DeclMerged).
func (m *mod) mergedParts(i int) map[int]bool {
	parts := map[int]bool{i: true}
	if m.decls[i].flags&model.DeclMerged == 0 {
		return parts
	}
	for _, k := range m.dx.merged[mergedKey(m.decls, i)] {
		m.declReads.Add(1)
		parts[k] = true
	}
	return parts
}

// instanceMethods are type declaration a's own instance methods (no static member, no #private one: a #name is
// its class's alone, never inherited into another class's set nor replaced), in row order, overloads each.
func instanceMethods(a tloc) []tloc {
	var out []tloc
	for _, c := range a.fr.children(model.DeclIx(a.row)) {
		m := tloc{fr: a.fr, row: c}
		if m.kind() != model.DeclCallable || m.flags()&model.DeclStatic != 0 || strings.HasPrefix(m.name(), "#") {
			continue
		}
		switch model.CallableKind(m.sub()) {
		case model.CallableMethod, model.CallableInterfaceMethod:
			out = append(out, m)
		case model.CallableInvalid, model.CallableFunction, model.CallableClosure, model.CallablePackageInit, model.CallableInitFunc,
			model.CallableConstructor, model.CallableGetter, model.CallableSetter, model.CallableModifier, model.CallableImplicitGetter, model.CallableReceive, model.CallableFallback:
		}
	}
	return out
}

// overridden is the method an own method named name replaces: the nearest base in chain with an instance method of
// that name (its implementation when it has one, else its first declaration: an abstract method is replaced too).
func overridden(env *tenv, chain []tloc, name string) (tloc, bool) {
	if strings.HasPrefix(name, "#") {
		return tloc{}, false
	}
	for _, a := range chain {
		var first tloc
		found := false
		for _, m := range env.mergedMethods(a) {
			if m.name() != name {
				continue
			}
			if m.flags()&model.DeclHasBody != 0 {
				return m, true
			}
			if !found {
				first, found = m, true
			}
		}
		if found {
			return first, true
		}
	}
	return tloc{}, false
}

// contractRow is one method-set row declaredContracts adds, with its method's name.
type contractRow struct {
	name string
	row  model.SurfaceMethod
}

// declaredContracts are the method-set rows class cls has by the contracts it declares (each implements
// entry of cls and of the classes of its extends chain): per method of a declared interface (and of the interfaces it
// extends) that the class's set holds by name, one more row of the class's method under the interface method's match
// and signature. tsc checks a declared implements clause: the class's method is assignable to the interface's, though
// its type need not be the same (an async ok(): Promise<boolean> implements ok(): Promise<boolean> | boolean), so a
// call through the interface method may run it; the set's own rows state only the method's own type, which a
// signature join never pairs with the interface's. Each row names the class's method (Decl), never the interface's.
// A generic interface (implements Box<T>) is left to the type join: its signature is the instance's, which this does
// not substitute.
func declaredContracts(env *tenv, imp typeImporter, s *translate.Surface, cls tloc, chain []tloc, methods []model.SurfaceMethod,
	names []string) []contractRow {
	if cls.fr == nil {
		return nil
	}
	decl := map[string]model.SymIx{} // the class's member of each name: its first row (own first, then inherited)
	for k, me := range methods {
		if _, ok := decl[names[k]]; !ok {
			decl[names[k]] = me.Decl
		}
	}
	var out []contractRow
	seen := map[tloc]bool{}
	for _, c := range append([]tloc{cls}, chain...) {
		for _, t := range c.contracts() {
			if ts := &c.fr.f.Types; t == model.NoType || int(t) >= len(ts.Kind) || ts.Kind[t] != model.TypeNamed {
				continue
			}
			iface, ok := env.namedDecl(c.fr, t)
			if !ok || model.TypeDeclKind(iface.sub()) != model.TypeDeclInterface {
				continue
			}
			for _, a := range append([]tloc{iface}, baseChain(env, iface)...) {
				if seen[a] {
					continue
				}
				seen[a] = true
				for _, im := range env.mergedMethods(a) {
					d, ok := decl[im.name()]
					if !ok {
						continue
					}
					pkg, match := model.NoStr, s.String(im.name())
					if im.flags()&model.DeclExported == 0 {
						pkg, match = s.String(im.fr.pkg()), s.String(im.fr.pkg()+"."+im.name())
					}
					out = append(out, contractRow{name: im.name(), row: model.SurfaceMethod{Name: s.String(im.name()), Pkg: pkg, Match: match,
						Sig: imp.convert(im.fr, im.typ(), nil, nil), Decl: d, Overrides: model.NoSym}})
				}
			}
		}
	}
	return out
}
