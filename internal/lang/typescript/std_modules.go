package typescript

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// nodeModules are the export surfaces of the built-in modules @types/node declares: the exported members of every
// declare module of a built-in, with its export * re-exports of other built-ins followed (to a fixed point).
func nodeModules(frags map[string]*model.FileFragment, h *stubHome) map[string]*surface {
	out := map[string]*surface{}
	stars := map[string][]string{}
	for _, path := range sortedKeys(frags) {
		f := frags[path]
		d := &f.Decls
		at := func(x model.StrIx) string {
			if x == model.NoStr {
				return ""
			}
			return f.Strings.At(x)
		}
		for i := range d.Kind {
			par := d.Parent[i]
			if par == model.NoDecl || d.Kind[par] != model.DeclNamespace || d.Parent[par] != model.NoDecl {
				continue
			}
			to, ok := h.prefixes[[2]string{path, at(d.Name[par])}]
			if !ok || !strings.HasPrefix(to.module, "node:") || at(d.Recv[i]) != at(d.Name[par]) {
				continue
			}
			sf, ok := out[to.module]
			if !ok {
				sf = &surface{path: to.module, names: map[string]exportTarget{}}
				out[to.module] = sf
			}
			name := at(d.Name[i])
			switch {
			case d.Kind[i] == model.DeclImport && d.Sub[i] == uint8(model.ImportReExportAll) && d.Target[i] != model.NoSym:
				stars[to.module] = append(stars[to.module], at(f.Syms.Pkg[d.Target[i]]))
			case d.Kind[i] == model.DeclImport && d.Sub[i] == uint8(model.ImportReExport) && d.Target[i] != model.NoSym:
				t := d.Target[i]
				if name == "export=" && f.Syms.Kind[t] == model.SymPackage && at(f.Syms.Pkg[t]) == to.module {
					// declare module "path" { import path = require("node:path"); export = path; }: the bare
					// specifier's block names the built-in itself, whose own block states what its export = is
					continue
				}
				sf.names[name] = exportTarget{outcome: exExact, sym: translate.SymSpec{Kind: f.Syms.Kind[t], Pkg: at(f.Syms.Pkg[t]),
					Name: at(f.Syms.Name[t]), Recv: at(f.Syms.Recv[t]), Ord: f.Syms.Ord[t]}, typeOnly: true}
			case d.Kind[i] != model.DeclImport && d.Flags[i]&model.DeclExported != 0 && name != "":
				if _, dup := sf.names[name]; !dup {
					sf.names[name] = exportTarget{outcome: exExact, typeOnly: true,
						sym: translate.SymSpec{Kind: symKind(d.Kind[i], d.Sub[i]), Pkg: path, Name: name, Recv: at(d.Name[par]), Ord: d.Ord[i]}}
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, m := range sortedKeys(stars) {
			sort.Strings(stars[m])
			for _, from := range stars[m] {
				src, ok := out[strings.TrimPrefix(from, "npm:")]
				if !ok {
					src = out[from]
				}
				if src == nil {
					continue
				}
				for n, t := range src.names {
					if _, dup := out[m].names[n]; !dup && n != "default" {
						out[m].names[n] = t
						changed = true
					}
				}
			}
		}
	}
	for _, m := range sortedKeys(out) {
		valueExport(out[m], frags, h)
		out[m].hash = surfaceHash(out[m])
	}
	return out
}

// valueExport completes a built-in module whose declare module assigns export =: the value is also its default; the
// members of a namespace of that name are its exports (published as the module's members: node:path's namespace
// path, node:assert's function and namespace assert); a value of another kind (a constant whose type states its
// members: node:constants) exports its type's members, which are not enumerated, so the surface is open. The
// export = target is the declaration the assigned name states (declWalker's re-export under export=).
func valueExport(sf *surface, frags map[string]*model.FileFragment, h *stubHome) {
	t, ok := sf.names["export="]
	if !ok {
		return
	}
	if _, ok := sf.names["default"]; !ok {
		sf.names["default"] = t
	}
	f := frags[t.sym.Pkg]
	path := joinRecv(t.sym.Recv, t.sym.Name)
	members := 0
	// A class value (events' EventEmitter, stream's Stream, module's Module) keeps its own identity and its
	// namespace's members theirs (node:events.EventEmitter.once, as the catalogue keys them): its members are not
	// published as the module's, so its surface stays open.
	if f != nil && t.sym.Kind != model.SymType {
		d := &f.Decls
		at := func(x model.StrIx) string {
			if x == model.NoStr {
				return ""
			}
			return f.Strings.At(x)
		}
		for i := range d.Kind {
			name := at(d.Name[i])
			if at(d.Recv[i]) != path || d.Parent[i] == model.NoDecl || d.Kind[d.Parent[i]] != model.DeclNamespace ||
				d.Flags[i]&model.DeclExported == 0 || name == "" || d.Kind[i] == model.DeclImport {
				continue
			}
			members++
			if _, dup := sf.names[name]; !dup {
				sf.names[name] = exportTarget{outcome: exExact, typeOnly: true,
					sym: translate.SymSpec{Kind: symKind(d.Kind[i], d.Sub[i]), Pkg: t.sym.Pkg, Name: name, Recv: path, Ord: d.Ord[i]}}
			}
		}
	}
	if members == 0 {
		sf.open, sf.reason = true, model.ReasonDynamicCode
		return
	}
	h.prefixes[[2]string{t.sym.Pkg, path}] = homeTarget{module: sf.path, base: "", name: "default"}
}
