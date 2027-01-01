package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// callableRole is what the language states of one declaration (specs/callable-roles.md): a callable's
// one role for the runtime, and whether code outside the repository can call or name it (the declaration flag
// DeclOutside, for every declaration kind).
type callableRole struct {
	role    model.CallableRole // RoleNone, RoleInit or RoleMain
	outside bool
	// unimported: exported, itself or through another, by a file that no file of the repository names (DeclUnimportedExport)
	unimported bool
}

// roleOf is callable i's role; RoleNone when the language states none.
func roleOf(roles map[int]callableRole, i int) model.CallableRole {
	if r, ok := roles[i]; ok && r.role != model.RoleInvalid {
		return r.role
	}
	return model.RoleNone
}

// callableRoles are the roles the language states for a module's callables (design note §7): every module init
// runs when its module loads (RoleInit; an entry module's is the program's entry, RoleMain, its kind saying it is
// an initialiser); a callable exported through a published package entry (its exports, the public methods of an
// exported class, the value of an exported variable) is callable from outside the repository (DeclOutside), and so is one that a request calls
// (remoteDirective).
func (p *plan) callableRoles(f int, m *mod) map[int]callableRole {
	roles := map[int]callableRole{}
	for i := range m.decls {
		if m.decls[i].kind == model.DeclCallable && m.decls[i].sub == uint8(model.CallablePackageInit) {
			r := callableRole{role: model.RoleInit}
			if p.mainFile[f] {
				r.role = model.RoleMain
			}
			roles[i] = r
		}
	}
	for i := range m.decls {
		if m.decls[i].kind == model.DeclCallable && m.requested(m.decls[i].node) {
			markOutside(roles, i)
		}
	}
	m.exposed(p.outside[f], roles)
	m.exposed(p.requested[f], roles)
	loaded := map[int]callableRole{}
	m.exposed(p.unimported[f], loaded)
	for i := range loaded {
		r := roles[i]
		r.unimported = true
		roles[i] = r
	}
	return roles
}

// exposed marks the declarations that module m exports under the names of set (allNames: every one) as callable from outside.
func (m *mod) exposed(set map[string]bool, roles map[int]callableRole) {
	if len(set) == 0 {
		return
	}
	exposed := func(name string) bool { return set[allNames] || set[name] }
	for _, e := range m.es {
		if !exposed(e.name) || e.fact >= 0 {
			continue
		}
		d := -1
		if e.local >= 0 {
			if i, ok := m.of[e.local]; ok {
				d = i
			}
		} else if e.declNode != noNode {
			d = m.declAt(e.declNode)
		}
		m.outside(d, roles)
	}
	for name, e := range m.cjsOut {
		if !exposed(name) || !e.exported() {
			continue
		}
		d := m.cjsDeclOf(e)
		if e.local >= 0 {
			d = -1
			if i, ok := m.of[e.local]; ok {
				d = i
			}
		}
		m.outside(d, roles)
	}
}

// requested reports whether function n has remoteDirective in the prologue of its body.
func (m *mod) requested(n nid) bool {
	s := m.s
	if n == noNode || s.k(s.child(n, "body")) != "statement_block" {
		return false
	}
	for _, st := range s.statements(s.child(n, "body")) {
		ch := s.children(st)
		if s.k(st) != "expression_statement" || len(ch) != 1 || s.k(ch[0]) != "string" {
			return false
		}
		if strings.Trim(s.text(ch[0]), "\"'") == remoteDirective {
			return true
		}
	}
	return false
}

// outside marks declaration d callable or nameable from outside the repository (DeclOutside): d itself
// (an import is not a declaration of its own: what it names is marked in its module), every exported declaration
// inside it (a class's public members, an enum's members, a namespace's exports), and a variable's closure value.
func (m *mod) outside(d int, roles map[int]callableRole) {
	if d < 0 {
		return
	}
	di := &m.decls[d]
	switch di.kind {
	case model.DeclImport, model.DeclInvalid:
		return
	case model.DeclVariable:
		for i := d + 1; i < len(m.decls); i++ {
			c := &m.decls[i]
			if c.kind == model.DeclCallable && c.sub == uint8(model.CallableClosure) && c.name == di.name && c.owner == di.owner {
				markOutside(roles, i)
				break
			}
		}
	case model.DeclCallable, model.DeclTypeDecl, model.DeclNamespace, model.DeclTypeParam, model.DeclField, model.DeclParam,
		model.DeclResult, model.DeclVariant, model.DeclBase:
	}
	markOutside(roles, d)
	for i := d + 1; i < len(m.decls); i++ {
		if c := &m.decls[i]; c.flags&model.DeclExported != 0 && c.kind != model.DeclImport && m.within(i, d) {
			markOutside(roles, i)
		}
	}
}

// within reports whether declaration i sits inside declaration d (through its parents).
func (m *mod) within(i, d int) bool {
	for p := m.decls[i].parent; p >= 0; p = m.decls[p].parent {
		if p == d {
			return true
		}
	}
	return false
}

// decoratorRef is the declaration a decorator's callee resolves to (a call's function, or the decorator itself),
// printed as package.owner.name; "" when it names no declaration (a computed callee).
func (w *fragWriter) decoratorRef(expr nid) string {
	sym, ok := w.decoratorSym(expr)
	if !ok {
		return ""
	}
	return printSym(sym)
}

// decoratorSym is the declaration a decorator's callee resolves to (ok is false for a computed callee).
func (w *fragWriter) decoratorSym(expr nid) (translate.SymSpec, bool) {
	s := w.m.s
	callee := expr
	if s.k(callee) == "call_expression" {
		callee = s.child(callee, "function")
	}
	var sym translate.SymSpec
	switch s.k(callee) {
	case "identifier":
		sym, _, _ = w.refSym(callee, spValue)
	case "member_expression":
		var ok bool
		if sym, ok = w.qualified((&binder{s: s}).nestedParts(callee), spValue); !ok {
			return sym, false
		}
	default:
		return sym, false
	}
	return sym, true
}

// printSym prints a symbol as package.owner.name (with #ordinal when it has one).
func printSym(sym translate.SymSpec) string {
	out := sym.Pkg
	if sym.Recv != "" {
		out += "." + sym.Recv
	}
	if sym.Name != "" {
		out += "." + sym.Name
	}
	if sym.Ord > 0 {
		out += "#" + itoa(sym.Ord)
	}
	return out
}

// markOutside marks declaration i callable or nameable from outside the repository.
func markOutside(roles map[int]callableRole, i int) {
	r := roles[i]
	r.outside = true
	roles[i] = r
}
