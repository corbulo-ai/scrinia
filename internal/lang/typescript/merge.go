package typescript

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate"
)

// A file may add to an interface of another module: declare module "fastify" { interface FastifyInstance { services: … } }.
// TypeScript merges the two declarations wherever the interface is named. Every file of the program sees such a block, and
// none but those that import it depends on the file it stands in: that file often imports half the program to type what it
// adds, and a dependency on it would tie all of it to one unit. So the table every file of a configuration reads holds the
// names added. The member is then named on its declaration; its type is not established, and what it holds is told by
// what is written into it.

// addedMember is one member an ambient module adds to an interface: the file the block stands in, the interface as that
// file declares it, and whether it is a method.
type addedMember struct {
	file, recv string
	method     bool
}

// add states that ambient member a of the file at file is one of the interfaces of. The first to add a name stands: the two
// declarations must be of one type (TS2717).
func (t *ambientTable) add(of []tname, a ambient, file string) {
	for _, n := range of {
		if t.added[n] == nil {
			t.added[n] = map[string]addedMember{}
		}
		if _, dup := t.added[n][a.Name]; !dup {
			t.added[n][a.Name] = addedMember{file: file, recv: joinRecv(strconv.Quote(a.Module), a.Import), method: a.Kind == ambientMethod}
		}
	}
}

// addedLines are the members added, each a line of the table's hash.
func (t *ambientTable) addedLines() []string {
	var out []string
	for n, ms := range t.added {
		for name, m := range ms {
			out = append(out, strings.Join([]string{"adds", strconv.Quote(n.pkg), strconv.Quote(n.recv), strconv.Quote(n.name), strconv.Quote(name), m.file, m.recv,
				strconv.FormatBool(m.method)}, " "))
		}
	}
	slices.Sort(out)
	return out
}

// mergesInto are the interfaces that ambient member a, of a block in file f of configuration ci, is added to: the one that the
// module the block names exports by the name, where its source is read; and the block's own, which stands for the
// module where it is not.
func (p *plan) mergesInto(t *ambientTable, ci, f int, a ambient) []tname {
	own := tname{pkg: p.files[f].Path, recv: strconv.Quote(a.Module), name: a.Import}
	if r, ok := t.moduleType(a.Module, a.Import); ok {
		own.pkg = r.file // the first block of the module to declare the interface: what an import of it names
	}
	out := []tname{own}
	o := p.resolvers[ci].resolve(p.files[f].Path, fact{Form: formImportType, Spec: a.Module})
	for _, x := range o.alts {
		if to, ok := p.byPath[x.path]; ok && to != f {
			for _, n := range p.exportedType(ci, to, a.Import) {
				if !slices.Contains(out, n) {
					out = append(out, n)
				}
			}
		}
	}
	return out
}

// moduleType is the declaration of type name of ambient module module.
func (t *ambientTable) moduleType(module, name string) (ambientRef, bool) {
	r, ok := t.modules[module][name]
	return r, ok && r.kind == "type"
}

// exportedType are the declarations that type name exported by the file at index t leads to: its own, or through what the
// module passes on, library files included. A module that exports one value (export =) exports the types of the value's
// namespace too; where it declares none of the name, it is the one the module imports by the name.
func (p *plan) exportedType(ci, t int, name string) []tname {
	type at struct {
		file int
		name string
	}
	var out []tname
	queue, seen := []at{{t, name}}, map[at]bool{{t, name}: true}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		h := p.headers[it.file]
		if h == nil {
			continue
		}
		next := func(k int, name string) {
			outs := p.res[ci][it.file]
			if k >= len(outs) || name == "" || name == allNames {
				return
			}
			for _, x := range outs[k].alts {
				if to, ok := p.byPath[x.path]; ok && !seen[at{to, name}] {
					seen[at{to, name}] = true
					queue = append(queue, at{to, name})
				}
			}
		}
		stated, value := false, false
		for _, e := range h.Exports {
			value = value || e.Name == "export="
			if e.Name != it.name {
				continue
			}
			local, passed := strings.CutPrefix(e.Kind, "local:")
			if !passed {
				local = it.name
			}
			if !passed || !bindsImport(h, local) {
				stated = true
				out = append(out, tname{pkg: p.files[it.file].Path, name: local})
			}
		}
		reexports(h, it.name, next)
		if !stated && value {
			for k, fc := range h.Facts {
				for _, b := range fc.Bindings {
					if b.Local == it.name && fc.Form != formExport && fc.Form != formExportType {
						next(k, b.Imported)
					}
				}
			}
		}
	}
	return out
}

// bindsImport reports whether an import of h binds local.
func bindsImport(h *header, local string) bool {
	return slices.ContainsFunc(h.Facts, func(fc fact) bool {
		return fc.Form != formExport && fc.Form != formExportType && slices.ContainsFunc(fc.Bindings, func(b binding) bool { return b.Local == local })
	})
}

// addedMember looks up the member name that a file's ambient module adds to type sym.
func (f *fn) addedMember(sym translate.SymSpec, name string) (mlook, bool) {
	ci := f.g.u.config
	if ci >= len(f.g.p.ambient) || f.g.p.ambient[ci] == nil {
		return mlook{}, false
	}
	m, ok := f.g.p.ambient[ci].added[tname{pkg: sym.Pkg, recv: sym.Recv, name: sym.Name}][name]
	if !ok {
		return mlook{}, false
	}
	return mlook{ok: true, pkg: m.file, recv: m.recv, decl: -1, typ: f.unknown(), method: m.method, added: true}, true
}
