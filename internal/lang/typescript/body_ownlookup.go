package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// ownLookup resolves member name of the module's type recv (static: of its class value): its own declaration,
// else (a class) the one its extends clause names when that class is declared in the module; a type whose bases
// are declared elsewhere is looked up there; an alias by its expansion. A member found nowhere is named on recv
// itself (link follows the inheritance edges of the declared bases), its type not established.
func (f *fn) ownLookup(recv, name string, static bool, ex expansion) mlook {
	owner := recv
	if static {
		owner = "typeof " + recv
	}
	res := mlook{ok: true, pkg: f.m.path, recv: owner, decl: -1, typ: f.unknown()}
	cur := recv
	for step := 0; step < len(f.m.decls); step++ {
		if d := f.memberDecl(cur, name, static); d >= 0 {
			res.recv = cur
			if static {
				res.recv = "typeof " + cur
			}
			return f.foundMember(res, d)
		}
		base := f.baseOf(cur)
		if base == "" {
			break
		}
		cur = base
	}
	if static {
		if td := f.typeDeclOf(cur); td >= 0 { // a class of another module that the last one extends
			for _, b := range f.ownBases(td) {
				if sp, ok := f.tb.specs[b]; ok && (sp.Kind == model.TypeNamed || sp.Kind == model.TypeInstance) {
					if r := f.lookupNamed(f.tb.syms[sp.Sym], nil, name, true, ex); r.decl >= 0 || len(r.fds) > 0 {
						return r
					}
				}
			}
		}
		return res
	}
	res.recv = cur
	td := f.typeDeclOf(cur)
	if td < 0 {
		if v := f.objectInit(cur); v != noNode {
			// a member of a module const's object literal no declaration holds: its value's type
			r := f.literalLookup(f.tb.specs[f.staticType(v, &sctx{})], name, objectOwner(f.m.path, cur), ex)
			res.typ, res.method = r.typ, r.method
		}
		return res
	}
	in, ok := f.enter(ex, tname{pkg: f.m.path, name: cur}, nil)
	if !ok {
		return res // the declaration inside its own expansion: a circular alias
	}
	if f.m.decls[td].sub == uint8(model.TypeDeclAlias) {
		r := f.lookupIn(f.w.declType(td), name, symOf(f.m.path, &f.m.decls[td]), in)
		if r.ok {
			return r
		}
		return res
	}
	if r, ok := f.addedMember(symOf(f.m.path, &f.m.decls[td]), name); ok {
		return r
	}
	for _, b := range f.ownBases(td) {
		if r := f.lookupIn(b, name, symOf(f.m.path, &f.m.decls[td]), in); r.ok && (r.decl >= 0 || len(r.fds) > 0 || r.added) {
			return r
		}
	}
	return res
}

// foundMember is res naming member declaration d: its type, and whether it is a method or an accessor.
func (f *fn) foundMember(res mlook, d int) mlook {
	res.decl = d
	dd := &f.m.decls[d]
	switch {
	case dd.kind == model.DeclCallable:
		res.typ, res.method = f.w.declType(d), !accessorKinds[model.CallableKind(dd.sub)]
		if res.accessor = !res.method; res.accessor {
			res.typ = f.resultType(res.typ)
		}
	case dd.sub == uint8(model.FieldAccessor):
		res.accessor = true
	case dd.typ == tyNode:
		res.typ = f.w.declType(d)
	}
	return res
}

// localClassMember resolves member name of an instance of the module's class s when s is a class a callable
// declares and another class of the module prints its name (two class A in two blocks or functions): s's symbol
// tells them apart by the callable in scope here, and the member is that class's own declaration, named by its
// ordinal (mlook.own) — the printed owner alone names every such class's member. A member s does not declare itself
// (an inherited one) is not resolved here (false: ownLookup's).
func (f *fn) localClassMember(s translate.SymSpec, name string) (mlook, bool) {
	td, printed := -1, 0
	for i := range f.m.decls {
		d := &f.m.decls[i]
		if d.kind != model.DeclTypeDecl || d.recv != s.Recv || d.name != s.Name {
			continue
		}
		printed++
		if d.rowOrd() != s.Ord {
			continue
		}
		e := enclosingCallable(f.m.decls, i)
		if e < 0 || !f.inCallable(e) {
			continue
		}
		if td >= 0 {
			return mlook{}, false // two such classes in scope: not told apart
		}
		td = i
	}
	if td < 0 || printed < 2 {
		return mlook{}, false
	}
	member := -1
	for i := range f.m.decls {
		d := &f.m.decls[i]
		if d.name != name || d.flags&model.DeclStatic != 0 || (d.kind != model.DeclCallable && d.kind != model.DeclField) {
			continue
		}
		if c := d.parent; c != td && (c < 0 || f.m.decls[c].parent != td || f.m.decls[c].kind != model.DeclField) {
			continue // not td's own member, nor the half of td's accessor field
		}
		if member < 0 || d.body != noNode && f.m.decls[member].body == noNode {
			member = i // an overloaded method's implementation
		}
	}
	if member < 0 {
		return mlook{}, false
	}
	r := f.foundMember(mlook{ok: true, pkg: f.m.path, recv: joinRecv(s.Recv, s.Name), typ: f.unknown()}, member)
	r.own = f.m.decls[member].kind == model.DeclCallable
	return r, true
}

// inCallable reports the code of callable e is where this body runs: e is the body's callable or one it is nested in.
func (f *fn) inCallable(e int) bool {
	for d := f.decl; d >= 0; d = f.m.decls[d].parent {
		if d == e {
			return true
		}
	}
	return false
}

// typeDeclOf is the module's type declaration whose printed name is recv (-1 for none).
func (f *fn) typeDeclOf(recv string) int {
	f.m.declReads.Add(1)
	if i, ok := f.m.dx.typeDecl[recv]; ok {
		return i
	}
	return -1
}

// ownBases are the types the module's type declaration td extends whose declaration is not in the module (a
// base declared in the module is followed by ownLookup's chain).
func (f *fn) ownBases(td int) []model.TypeIx {
	var out []model.TypeIx
	for i := range f.m.decls {
		d := &f.m.decls[i]
		if d.kind != model.DeclBase || d.parent != td || d.sub != uint8(model.BaseExtends) {
			continue
		}
		t := f.w.declType(i)
		if sp, ok := f.tb.specs[t]; ok && (sp.Kind == model.TypeNamed || sp.Kind == model.TypeInstance) && f.tb.syms[sp.Sym].Pkg == f.m.path {
			continue
		}
		out = append(out, t)
	}
	return out
}

// ownMember finds member of the module's type recv as ownLookup does, for a constructor lookup.
func (f *fn) ownMember(recv, member string) (pkg, owner string, decl int, ok bool) {
	r := f.ownLookup(recv, member, false, nil)
	return r.pkg, r.recv, r.decl, r.ok
}

// memberDecl is the declaration of the member named name of the file's type recv (static members when static).
func (f *fn) memberDecl(recv, name string, static bool) int {
	f.m.declReads.Add(1)
	if i, ok := f.m.dx.member[memberAsk{recv: recv, name: name, static: static}]; ok {
		return i
	}
	return -1
}

// baseOf is the class the file's class recv extends when its extends clause names a class declared in the file.
func (f *fn) baseOf(recv string) string {
	m, s := f.m, f.s
	m.declReads.Add(1)
	if i, ok := m.dx.extends[recv]; ok {
		d := &m.decls[i]
		v := s.child(d.typeNode, "value")
		if s.k(d.typeNode) == "class_heritage" {
			v = lastChild(s, d.typeNode)
		}
		if v = s.unwrap(v); s.k(v) != "identifier" {
			return ""
		}
		if rf, ok := f.refOf(v); ok && rf.kind == refBinding {
			if bd, ok := m.of[rf.binding]; ok && m.decls[bd].kind == model.DeclTypeDecl {
				return joinRecv(m.decls[bd].recv, m.decls[bd].name)
			}
		}
		return ""
	}
	return ""
}

// objectInit is the object literal the module const name is initialised with (noNode for none).
func (f *fn) objectInit(name string) nid {
	s := f.s
	b, ok := f.m.b.moduleBinding(name, spValue)
	if !ok || f.m.b.binds[b].kind != bConst {
		return noNode
	}
	p := s.parent[f.m.b.binds[b].node]
	if s.k(p) != "variable_declarator" {
		return noNode
	}
	if v := s.unwrapParens(s.child(p, "value")); s.k(v) == "object" {
		return v
	}
	return noNode
}
