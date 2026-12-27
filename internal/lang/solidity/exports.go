package solidity

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// binding is what a global name of a file denotes: a top-level declaration of some file, a whole source unit (a
// unit alias), or nothing known, with why.
type binding struct {
	file   int      // the declaring file, or the unit; -1 when unknown
	name   string   // the declared name ("" for a unit)
	kind   declKind // the declaration's kind; 0 for a unit or unknown
	reason model.Reason
	pkg    string // unknown: the unit the name was imported from (its path, or the import path as written)
}

func (b binding) unit() bool  { return b.file >= 0 && b.kind == 0 }
func (b binding) known() bool { return b.file >= 0 }

// globals are one file's global names (Solidity documentation, "Importing other Source Files"): its top-level
// declarations and every name its imports bind; a whole-file import binds all the imported file's global names.
type globals map[string][]binding

// add binds name to b once.
func (g globals) add(name string, b binding) {
	for _, x := range g[name] {
		if x == b {
			return
		}
	}
	g[name] = append(g[name], b)
}

// same reports the same names bound to the same bindings in the same order.
func (g globals) same(o globals) bool {
	if len(g) != len(o) {
		return false
	}
	for n, bs := range g {
		os := o[n]
		if len(os) != len(bs) {
			return false
		}
		for i := range bs {
			if bs[i] != os[i] {
				return false
			}
		}
	}
	return true
}

// computeGlobals fills every file's global names, each component of the import graph after those it reaches; a cycle's members are recomputed until none
// changes (declared names only accumulate and a name once found stays found, so it settles).
func (p *plan) computeGlobals() {
	p.globals = make([]globals, len(p.files))
	p.incomplete = make([]model.Reason, len(p.files))
	for _, files := range p.order {
		for {
			changed := false
			for _, f := range files {
				g, why := p.fileGlobals(f)
				changed = changed || !g.same(p.globals[f]) || why != p.incomplete[f]
				p.globals[f], p.incomplete[f] = g, why
			}
			if !changed || len(files) == 1 {
				break
			}
		}
	}
}

// fileGlobals computes one file's global names from its declarations and its imports' targets (as computed so
// far), and why the set may lack names (a syntax gap, an import that does not resolve or read): ReasonInvalid when
// it is complete.
func (p *plan) fileGlobals(f int) (globals, model.Reason) {
	h := p.headers[f]
	g := globals{}
	why := model.ReasonInvalid
	note := func(r model.Reason) {
		if why == model.ReasonInvalid {
			why = r
		}
	}
	if len(h.Gaps) > 0 {
		note(model.ReasonParseRecovery)
	}
	if len(h.Unread) > 0 {
		note(model.ReasonUnsupportedConstruct)
	}
	for _, d := range h.Decls {
		g.add(d.Name, binding{file: f, name: d.Name, kind: d.Kind})
	}
	for k, im := range h.Imports {
		o := p.outcomes[f][k]
		switch im.Form {
		case formWhole:
			if o.file < 0 {
				note(o.reason)
				continue
			}
			if r := p.incomplete[o.file]; r != model.ReasonInvalid {
				note(r)
			}
			for _, n := range sortedNames(p.globals[o.file]) {
				for _, b := range p.globals[o.file][n] {
					g.add(n, b)
				}
			}
		case formAlias:
			if o.file < 0 {
				g.add(im.Alias, binding{file: -1, reason: o.reason, pkg: im.Spec})
				continue
			}
			g.add(im.Alias, binding{file: o.file})
		case formMembers:
			for _, m := range im.Members {
				for _, b := range p.member(o, im.Spec, m.Name) {
					g.add(aliasOr(m), b)
				}
			}
		}
	}
	return g, why
}

// member is what the name of a member import denotes in the imported file: its bindings, or one unknown binding
// with why: the file is missing, its names are incomplete, or it has no such name (solc refuses the import:
// TypeCheckError).
func (p *plan) member(o outcome, spec, name string) []binding {
	if o.file < 0 {
		return []binding{{file: -1, name: name, reason: o.reason, pkg: spec}}
	}
	if bs := p.globals[o.file][name]; len(bs) > 0 {
		return bs
	}
	pkg := p.pkg(o.file)
	if r := p.incomplete[o.file]; r != model.ReasonInvalid {
		return []binding{{file: -1, name: name, reason: r, pkg: pkg}}
	}
	return []binding{{file: -1, name: name, reason: model.ReasonTypeCheckError, pkg: pkg}}
}

// aliasOr is the name a member import binds.
func aliasOr(m memberFact) string {
	if m.Alias != "" {
		return m.Alias
	}
	return m.Name
}

func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
