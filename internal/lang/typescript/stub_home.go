package typescript

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"

	"github.com/corbulo-ai/scrinia/internal/translate"
)

// stubHome maps the declaring identities of a stub build's checkout (a declaration's file, owner path and name) to
// the identities consumers name them by: a declaration an entry of its package
// exports is published as that entry's member, under the name the entry exports it by (the first entry that
// exports it: "." first, then the exports keys in order); an export = value is the entry's default and its
// members the entry's members; declare global members are globals (globalThis); a declaration no entry exports
// keeps its file, as the module npm:<package>//<path in the package> (an identity no consumer imports). A script
// file's top-level declarations are globals too.
type stubHome struct {
	files    map[string]string        // file of the checkout → its unpublished module identity
	modules  map[string]string        // entry file → its entry module (the first entry resolving to it)
	prefixes map[[2]string]homeTarget // (file, owner path) → where it is published
	scripts  map[string]bool          // script files: their top-level declarations are globals
	ambient  map[string]bool          // files that declare ambient modules
	shared   []string                 // declarations several entries of one package export (homed at the first)
	classes  map[[2]string]bool       // (file, owner path) of each class a file declares (classDecls)
	bases    map[[2]string][2]string  // (file, owner path) of a class → that of the class it extends (baseDecls)
}

// homeTarget is where one declaration is published.
type homeTarget struct {
	module string // the entry module, or globalThis
	base   string // the owner path its members are published under ("" for an export = value's members)
	name   string // the name the declaration itself is published as
}

func newStubHome() *stubHome {
	return &stubHome{files: map[string]string{}, modules: map[string]string{}, prefixes: map[[2]string]homeTarget{},
		scripts: map[string]bool{}, ambient: map[string]bool{}, classes: map[[2]string]bool{}, bases: map[[2]string][2]string{}}
}

// classDecls records the classes fragment f of file declares, by owner path: an export = value naming one publishes
// its members under its name (publish).
func (h *stubHome) classDecls(file string, f *model.FileFragment) {
	d := &f.Decls
	for i := range d.Kind {
		if d.Kind[i] != model.DeclTypeDecl || model.TypeDeclKind(d.Sub[i]) != model.TypeDeclClass || d.Name[i] == model.NoStr {
			continue
		}
		recv := ""
		if d.Recv[i] != model.NoStr {
			recv = f.Strings.At(d.Recv[i])
		}
		h.classes[[2]string{file, joinRecv(recv, f.Strings.At(d.Name[i]))}] = true
	}
}

// baseDecls records which class each class fragment f of file declares extends, where its declaration names one.
func (h *stubHome) baseDecls(file string, f *model.FileFragment) {
	d := &f.Decls
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x)
	}
	for i := range d.Kind {
		p, t := d.Parent[i], d.Type[i]
		if d.Kind[i] != model.DeclBase || model.BaseKind(d.Sub[i]) != model.BaseExtends || p == model.NoDecl || int(t) >= len(f.Types.Kind) ||
			d.Kind[p] != model.DeclTypeDecl || model.TypeDeclKind(d.Sub[p]) != model.TypeDeclClass {
			continue
		}
		s := f.Types.Sym[t]
		if s == model.NoSym || int(s) >= len(f.Syms.Name) {
			continue
		}
		h.bases[[2]string{file, joinRecv(at(d.Recv[p]), at(d.Name[p]))}] = [2]string{at(f.Syms.Pkg[s]), joinRecv(at(f.Syms.Recv[s]), at(f.Syms.Name[s]))}
	}
}

// inherited publishes the members a published class has from a class its package exports nowhere (class Client extends API, with
// API in a file of its own): a consumer names them as the published class's. A class that more than one published class extends is
// left where it is declared: which of them a call means is not the declaration's to say.
func (h *stubHome) inherited(own func(a, b string) bool) {
	heirs := map[[2]string][]homeTarget{}
	for k, to := range h.prefixes {
		for b, ok := h.bases[k]; ok && len(heirs[b]) < 2; b, ok = h.bases[b] {
			if _, published := h.prefixes[b]; published || !own(k[0], b[0]) {
				break
			}
			heirs[b] = append(heirs[b], to)
		}
	}
	for b, tos := range heirs {
		if len(tos) == 1 {
			h.prefixes[b] = tos[0]
		}
	}
}

// publish records what entry module publishes: every exact name of its surface declared in a file of its own
// package (the export = value first, as default; then the names in order). A declaration another entry already
// published keeps that home.
func (h *stubHome) publish(module string, sf *surface, own func(string) bool) {
	if _, ok := h.modules[sf.path]; !ok {
		h.modules[sf.path] = module
	}
	names := sf.sortedNames()
	sort.SliceStable(names, func(a, b int) bool { return names[a] == "export=" && names[b] != "export=" })
	for _, n := range names {
		t := sf.names[n]
		if t.outcome != exExact || !own(t.sym.Pkg) {
			continue
		}
		key := [2]string{t.sym.Pkg, joinRecv(t.sym.Recv, t.sym.Name)}
		to := homeTarget{module: module, base: n, name: n}
		switch {
		case n == "export=" && h.classes[key]:
			// an export = class or interface (@koa/router's `export = Router`): its members are its instances'
			// (router.get), and a namespace merged with it is named through it as consumers write it
			// (Router.RouterContext), so they are published under its own name — never as the module's own
			// functions, which an instance method is not
			to = homeTarget{module: module, base: t.sym.Name, name: "default"}
		case n == "export=":
			to = homeTarget{module: module, base: "", name: "default"}
		}
		prev, ok := h.prefixes[key]
		if ok && n == "export=" && prev.module == "globalThis" && h.ambient[t.sym.Pkg] {
			ok = false // a global that the package's own module exports too: who imports the package names it by that
		}
		if ok {
			if prev.module != module {
				h.shared = append(h.shared, key[0]+" "+key[1]+" "+module+" (homed at "+prev.module+")")
			}
			continue
		}
		h.prefixes[key] = to
	}
}

// global records that the members of a fragment's declare global blocks are globals: at the top level of a module
// and inside a declare module (@types/node declares Buffer in declare module "node:buffer" { global { … } }).
func (h *stubHome) global(file string, f *model.FileFragment) {
	for _, path := range globalScopes(f) {
		h.prefixes[[2]string{file, path}] = homeTarget{module: "globalThis", base: "", name: "global"}
	}
}

// script records that a library script file's top-level declarations are globals (TypeScript: a declaration file
// with no import or export declares in the global scope — @types/jest's `declare var describe: jest.Describe` and
// `declare namespace jest`), published under globalThis by their own names, their members below them.
func (h *stubHome) script(file string, f *model.FileFragment) {
	d := &f.Decls
	for i := range d.Kind {
		if d.Parent[i] != model.NoDecl || d.Name[i] == model.NoStr {
			continue
		}
		name := f.Strings.At(d.Name[i])
		h.prefixes[[2]string{file, name}] = homeTarget{module: "globalThis", base: name, name: name}
	}
}

// globalScopes are the owner paths of a fragment's declare global blocks, by declaration: a namespace named global
// at the top level or directly inside a top-level ambient module; its members' owner is "global" either way.
func globalScopes(f *model.FileFragment) map[model.DeclIx]string {
	d := &f.Decls
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x)
	}
	out := map[model.DeclIx]string{}
	for i := range d.Kind {
		if d.Kind[i] != model.DeclNamespace || at(d.Name[i]) != "global" {
			continue
		}
		p := d.Parent[i]
		if p == model.NoDecl || (d.Kind[p] == model.DeclNamespace && d.Parent[p] == model.NoDecl && strings.HasPrefix(at(d.Name[p]), `"`)) {
			out[model.DeclIx(i)] = "global"
		}
	}
	return out
}

// sym maps a declaring identity of the checkout to its published one; an identity outside the checkout's files
// (globalThis, another package nothing provides, node:) is unchanged.
func (h *stubHome) sym(s translate.SymSpec) translate.SymSpec {
	unpublished, ok := h.files[s.Pkg]
	if !ok {
		return s
	}
	if s.Name == "" && s.Recv == "" {
		if m, ok := h.modules[s.Pkg]; ok {
			s.Pkg = m
		} else {
			s.Pkg = unpublished
		}
		return s
	}
	path := joinRecv(s.Recv, s.Name)
	for p := path; p != ""; p = parentPath(p) {
		to, ok := h.prefixes[[2]string{s.Pkg, p}]
		if !ok {
			continue
		}
		out := translate.SymSpec{Kind: s.Kind, Pkg: to.module, Ord: s.Ord}
		if p == path {
			out.Name = to.name
			return out
		}
		out.Name = s.Name
		rest := strings.TrimPrefix(s.Recv, p) // "" or ".a.b"
		out.Recv = strings.TrimPrefix(to.base+rest, ".")
		return out
	}
	if h.scripts[s.Pkg] {
		s.Pkg = "globalThis"
		return s
	}
	s.Pkg = unpublished
	return s
}

// parentPath is an owner path without its last segment ("" for a one-segment path). A quoted ambient module name
// may contain dots: cutting inside it finds no prefix and goes on.
func parentPath(p string) string {
	if i := strings.LastIndex(p, "."); i >= 0 {
		return p[:i]
	}
	return ""
}

// mapSurface is sf with every target mapped to its published identity, under module's name.
func (h *stubHome) mapSurface(module string, sf *surface) *surface {
	out := &surface{path: module, open: sf.open, reason: sf.reason, names: map[string]exportTarget{}}
	for n, t := range sf.names {
		t.sym = h.sym(t.sym)
		out.names[n] = t
	}
	out.hash = surfaceHash(out)
	return out
}
