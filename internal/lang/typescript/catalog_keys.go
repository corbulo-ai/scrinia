package typescript

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// keyCheck is what the embedded artifacts say of a catalogue key (catalogue keys):
// whether they cover its module (a stubbed package, a Node built-in or the environment's globals) and whether a
// declaration exists under exactly that identity.
type keyCheck struct {
	covered bool   // the module is the Standard types' or a stubbed package's
	found   bool   // a declaration has exactly that identity
	hint    string // when not found: an identity close to it the artifacts hold ("" for none)
}

// CheckKey reports whether the embedded artifacts cover the module of a catalogue key (pkg, recv, name) and declare
// exactly that identity, with a hint at a near identity when they do not (the catalogue's keying test).
func (l *Language) CheckKey(pkg, recv, name string) (covered, found bool, hint string) {
	r := l.checkKey(pkg, recv, name)
	return r.covered, r.found, r.hint
}

// checkKey checks a catalogue key: a value export (recv ""), a member of the declaring type recv, a static on
// typeof X, a constructor of class recv, or (name "") the type recv itself (a member rule for any member).
func (l *Language) checkKey(pkg, recv, name string) keyCheck {
	x := l.keyIndex(pkg)
	if x == nil {
		return keyCheck{}
	}
	out := keyCheck{covered: true}
	switch {
	case recv == "":
		out.found = l.exportsValue(pkg, name, x)
	case name == "":
		out.found = hasType(x, pkg, recv)
	case name == "constructor":
		out.found = hasType(x, pkg, recv)
	case strings.HasPrefix(recv, "typeof "):
		out.found = staticMember(x, pkg, strings.TrimPrefix(recv, "typeof "), name)
	default:
		out.found = hasMember(x, pkg, recv, name)
	}
	if !out.found {
		out.hint = l.hint(x, pkg, recv, name)
	}
	return out
}

// keyIndex is the declarations module pkg's key is checked in (nil when no artifact covers it).
func (l *Language) keyIndex(pkg string) *tindex {
	switch {
	case pkg == "globalThis" || strings.HasPrefix(pkg, "node:"):
		if l.std == nil {
			return nil
		}
		return l.std.types
	case strings.HasPrefix(pkg, "npm:"):
		return l.stubs.types(pkg)
	}
	return nil
}

// exportsValue reports a value module pkg exports as name: an entry surface's name, a Node built-in's export, a
// global's value declaration.
func (l *Language) exportsValue(pkg, name string, x *tindex) bool {
	sf := l.stubs.surface(pkg)
	if sf == nil && l.std != nil {
		sf = l.std.module(pkg)
	}
	if sf != nil {
		// the declaring identity: an entry re-exporting another entry's or package's declaration does not declare it
		t, ok := sf.names[name]
		return ok && t.sym.Pkg == pkg && t.sym.Recv == "" && t.sym.Name == name
	}
	for _, d := range x.decls[tname{pkg: pkg, name: name}] {
		if v, _ := spaces(d.kind(), d.sub()); v {
			return true
		}
	}
	return false
}

// splitOwner is an owner path's namespace path and last name.
func splitOwner(recv string) (ns, name string) {
	if i := strings.LastIndexByte(recv, '.'); i >= 0 {
		return recv[:i], recv[i+1:]
	}
	return "", recv
}

// hasType reports a type declaration (interface, class, alias, namespace) of identity (pkg, recv).
func hasType(x *tindex, pkg, recv string) bool {
	ns, n := splitOwner(recv)
	for _, d := range x.decls[tname{pkg: pkg, recv: ns, name: n}] {
		if d.kind() == model.DeclTypeDecl || d.kind() == model.DeclNamespace || d.kind() == model.DeclVariable {
			return true
		}
	}
	return false
}

// hasMember reports member name declared by type recv: a member declaration under that identity, or a member of
// the type literal the alias recv names.
func hasMember(x *tindex, pkg, recv, name string) bool {
	if len(x.decls[tname{pkg: pkg, recv: recv, name: name}]) > 0 {
		return true
	}
	ns, n := splitOwner(recv)
	for _, d := range x.decls[tname{pkg: pkg, recv: ns, name: n}] {
		if d.kind() == model.DeclTypeDecl && literalHas(d.fr, d.typ(), name) {
			return true
		}
	}
	return false
}

// staticMember reports member name of typeof v: a static of class v, or a member of the type literal v's
// declaration states.
func staticMember(x *tindex, pkg, v, name string) bool {
	ns, n := splitOwner(v)
	for _, d := range x.decls[tname{pkg: pkg, recv: ns, name: n}] {
		switch d.kind() {
		case model.DeclVariable:
			if literalHas(d.fr, d.typ(), name) {
				return true
			}
		case model.DeclTypeDecl:
			if len(d.members(name, true)) > 0 {
				return true
			}
		case model.DeclInvalid, model.DeclBase, model.DeclCallable, model.DeclField, model.DeclImport, model.DeclNamespace,
			model.DeclParam, model.DeclResult, model.DeclTypeParam, model.DeclVariant:
		}
	}
	return false
}

// literalHas reports a field or method name among the members of fragment type t (a type literal, or an
// intersection's literal parts).
func literalHas(fr *tfrag, t model.TypeIx, name string) bool {
	ts := &fr.f.Types
	if t == model.NoType || int(t) >= len(ts.Kind) {
		return false
	}
	sp := ts.Members[t]
	for j := sp.Off; j < sp.Off+sp.N; j++ {
		k := fr.f.TypeMembers.Kind[j]
		switch {
		case (k == model.MemberField || k == model.MemberMethod) && fr.str(fr.f.TypeMembers.Name[j]) == name:
			return true
		case ts.Kind[t] == model.TypeIntersection && k == model.MemberTerm && literalHas(fr, fr.f.TypeMembers.Type[j], name):
			return true
		}
	}
	return false
}

// hint names identities close to a key the artifacts do not hold: the member under another owner of the module, or
// the name under another module.
func (l *Language) hint(x *tindex, pkg, recv, name string) string {
	var near []string
	for n := range x.decls {
		switch {
		case recv != "" && name != "" && n.pkg == pkg && n.name == name && n.recv != "" && n.recv != recv:
			near = append(near, n.recv+"."+n.name)
		case recv == "" && n.name == name && n.recv == "" && n.pkg != pkg:
			near = append(near, n.pkg)
		}
	}
	if recv == "" {
		sf := l.stubs.surface(pkg)
		if sf == nil && l.std != nil {
			sf = l.std.module(pkg)
		}
		if t, ok := sf.lookup(name); ok {
			near = append([]string{"declared as " + t.sym.Pkg + " " + joinRecv(t.sym.Recv, t.sym.Name)}, near...)
		}
	}
	if len(near) == 0 {
		return ""
	}
	sort.Strings(near)
	if len(near) > 4 {
		near = append(near[:4], "…")
	}
	return strings.Join(near, ", ")
}

// lookup is the target a surface lists for name (false for a nil surface or a name it does not list).
func (sf *surface) lookup(name string) (exportTarget, bool) {
	if sf == nil {
		return exportTarget{}, false
	}
	t, ok := sf.names[name]
	return t, ok
}
