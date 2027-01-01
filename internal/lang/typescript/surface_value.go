package typescript

import "github.com/corbulo-ai/scrinia/internal/model"

// valueNamespace is the declaration path of the namespace a member module's export = names (a namespace, or a
// function, class or enum merged with one, declared in the module itself), "" when export = names none.
func (sc *surfaces) valueNamespace(m *mod) string {
	t, ok := sc.resolve(m.path, "export=", map[resolveKey]bool{})
	if !ok || t.outcome != exExact || t.sym.Pkg != m.path {
		return ""
	}
	path := joinRecv(t.sym.Recv, t.sym.Name)
	for i := range m.decls {
		d := &m.decls[i]
		if d.kind == model.DeclNamespace && joinRecv(d.recv, d.name) == path {
			return path
		}
	}
	return ""
}

// valueMembers are the names of the exported members of the namespace a module's export = names: TypeScript binds a
// named import of such a module to them (import { useState } from "react" of export = React).
func (sc *surfaces) valueMembers(m *mod) []string {
	ns := sc.valueNamespace(m)
	if ns == "" {
		return nil
	}
	var out []string
	for i := range m.decls {
		if d := &m.decls[i]; sc.isValueMember(m, d, ns) {
			out = append(out, d.name)
		}
	}
	for _, x := range m.nsExports {
		if x.ns == ns {
			out = append(out, x.e.name)
		}
	}
	return out
}

// valueMember resolves name as a member of the namespace module m's export = names.
func (sc *surfaces) valueMember(m *mod, name string, set map[resolveKey]bool) (exportTarget, bool) {
	ns := sc.valueNamespace(m)
	if ns == "" {
		return exportTarget{}, false
	}
	for i := range m.decls {
		if d := &m.decls[i]; d.name == name && sc.isValueMember(m, d, ns) {
			return sc.declTarget(m, i, false), true
		}
	}
	for _, x := range m.nsExports {
		if x.ns == ns && x.e.name == name {
			return sc.entry(m, x.e, set), true
		}
	}
	return exportTarget{}, false
}

func (sc *surfaces) isValueMember(m *mod, d *declIR, ns string) bool {
	return d.recv == ns && d.parent >= 0 && m.decls[d.parent].kind == model.DeclNamespace && d.flags&model.DeclExported != 0 &&
		d.name != "" && d.name != "default" && d.kind != model.DeclImport
}
