package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// visibility is what a library unit's export surface says of its declarations: the declaring paths nameable from
// outside the crate, and the modules (and enums) reachable along pub names from its root. Empty for other units.
type visibility struct {
	items map[string]bool
	mods  map[string]bool
}

// scope is the module path holding a header fact whose enclosing inline module is parent, and the inline chain's
// condition (part of the declaration's own: a declaration's condition beyond its file's).
func (fw *fragWriter) scope(parent int32) (string, *cond) {
	var chain []int32
	for x := parent; x >= 0; x = fw.h.Mods[x].Parent {
		chain = append([]int32{x}, chain...)
	}
	return modJoin(fw.m.modPath, inlineNames(fw.h, chain)...), and(fw.m.cond, inlineCond(fw.h, chain))
}

// pubFlags are a declaration's visibility flags: Exported when written pub, Outside when also nameable from outside
// the crate.
func pubFlags(v vis, outside bool) model.DeclFlags {
	if v != visPub {
		return 0
	}
	if outside {
		return model.DeclExported | model.DeclOutside
	}
	return model.DeclExported
}

// namespace writes module item i: a named scope of the crate whose members name it as their receiver.
func (fw *fragWriter) namespace(i int32) {
	m := fw.h.Mods[i]
	scope, c := fw.scope(m.Parent)
	ds := fw.spec(model.DeclNamespace, 0, m.Name, scope, scope, and(c, m.Cfg), 0, fw.spanSite(m.Start, m.End))
	ds.Flags = pubFlags(m.Vis, fw.vis.mods[modJoin(scope, m.Name)])
	fw.nsDecl[i] = fw.fb.AddDecl(ds)
}

// use writes one leaf of a use tree as an import: plain, alias (`as x`), blank (`as _`), glob (ImportDot), or the
// re-export forms for a pub use (a pub(crate), pub(super) or pub(in …) use exports nothing from the crate: it is a
// plain import whose name other modules of the crate may use).
func (fw *fragWriter) use(u useFact) {
	scope, c := fw.scope(u.Parent)
	r := fw.t.resolve(scope, u.Path, nsAll, true)
	reexport := u.Vis == visPub
	written := strings.Join(u.Path, "::")
	name := u.Alias
	if name == "" && len(u.Path) > 0 {
		name = u.Path[len(u.Path)-1]
	}
	var sub model.ImportKind
	switch {
	case u.Glob && reexport:
		sub, name = model.ImportReExportAll, "*"
	case u.Glob:
		sub, name = model.ImportDot, "*"
	case u.Alias == "_":
		sub, name = model.ImportBlank, "_"
	case reexport:
		sub = model.ImportReExport
	case u.Alias != "":
		sub = model.ImportAlias
	default:
		sub = model.ImportPlain
	}
	fw.importDecl(sub, name, scope, and(c, u.Cfg), u.Vis, r, written, fw.spanSite(u.Start, u.End))
}

// extern writes `extern crate name [as alias];`: it binds the crate (re-exported with pub).
func (fw *fragWriter) extern(e externFact) {
	scope, c := fw.scope(e.Parent)
	x := fw.t.crateEntry(fw.t.crateOf(e.Name))
	if e.Name == "self" {
		x = fw.t.crateEntry(fw.t.unitID)
	}
	r := resolved{entries: []entry{x}}
	if x.external {
		r.reason = model.ReasonMissingDependency
	}
	sub, name := model.ImportPlain, e.Name
	switch {
	case e.Alias == "_":
		sub, name = model.ImportBlank, "_"
	case e.Vis == visPub:
		sub = model.ImportReExport
		if e.Alias != "" {
			name = e.Alias
		}
	case e.Alias != "":
		sub, name = model.ImportAlias, e.Alias
	}
	fw.importDecl(sub, name, scope, and(c, e.Cfg), e.Vis, r, e.Name, fw.spanSite(e.Start, e.End))
}

// importDecl adds an import declaration: its target the declaration the path resolves to (Resolved, Exact); a crate
// outside the workspace, or a sysroot crate before the std artifact, is named by crate and path, Open
// MissingDependency; a path that resolves to nothing is Open with the reason, its target the path as written.
func (fw *fragWriter) importDecl(sub model.ImportKind, name, scope string, c *cond, v vis, r resolved, written string, at model.Site) {
	k := [2]string{scope, name}
	ord := fw.ords[k]
	fw.ords[k]++
	ds := fw.spec(model.DeclImport, uint8(sub), name, scope, scope, c, ord, at)
	ds.Flags = pubFlags(v, fw.vis.mods[scope])
	e, ok := pick(r.entries)
	switch {
	case !ok:
		ds.Target = fw.fb.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: fw.u.id, Name: written})
	default:
		ds.Target = fw.fb.Sym(symOf(e))
	}
	ds.Prov = model.Prov(model.BasisResolved, model.CompletenessExact)
	if r.reason != model.ReasonInvalid || !ok {
		reason := r.reason
		if reason == model.ReasonInvalid {
			reason = model.ReasonTypeCheckError
		}
		ds.Prov = model.ProvOpen(model.BasisResolved, reason)
		fw.unresolved(model.UnresolvedImport, written, reason, ds.Target, at)
	} else if _, assumed := fw.t.assumed[e.crate]; assumed {
		// read from a stub of another version than the Cargo.lock's (as Go's stub imports)
		ds.Prov = model.ProvOpen(model.BasisResolved, model.ReasonStubVersion)
	}
	fw.fb.AddDecl(ds)
}

// pick is the one declaration a resolution names: its type-namespace entry first, then value, then macro;
// alternatives of one path (under other conditions) are one declaration. ok is false for none, or for two
// declarations of different paths (an ambiguity rustc refuses).
func pick(es []entry) (entry, bool) {
	if len(es) == 0 {
		return entry{}, false
	}
	for _, n := range []ns{nsType, nsValue, nsMacro} {
		var found []entry
		for _, e := range es {
			if e.ns&n != 0 {
				found = append(found, e)
			}
		}
		if len(found) == 0 {
			continue
		}
		for _, e := range found[1:] {
			if e.crate != found[0].crate || e.path != found[0].path {
				return entry{}, false
			}
		}
		return found[0], true
	}
	return es[0], true
}

// symOf is the symbol of an entry: a crate root is its package; anything else is named by its path in its crate.
func symOf(e entry) translate.SymSpec {
	if e.path == "" {
		return translate.SymSpec{Kind: model.SymPackage, Pkg: e.crate}
	}
	return translate.SymSpec{Kind: e.symKind(), Pkg: e.crate, Name: e.path}
}
