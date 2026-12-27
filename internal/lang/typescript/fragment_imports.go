package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// importDecl fills an import declaration's target, flags and provenance: the declaring identity of the member
// it binds (through re-export chains) or the module, Exact when it resolves and Open
// with an unresolved record when it does not. reported holds the facts whose unresolved module is recorded.
func (w *fragWriter) importDecl(d *declIR, ds *model.DeclSpec, reported map[int]bool) {
	m := w.m
	t := d.target
	switch {
	case t.alias != noNode:
		sym, ok := w.qualified((&binder{s: m.s}).nestedParts(t.alias), spValue|spType)
		ds.Target = w.fb.Sym(sym)
		if !ok {
			ds.Prov = model.ProvOpen(model.BasisResolved, model.ReasonTypeCheckError)
			w.unresolvedMember(m.s.text(t.alias), model.ReasonTypeCheckError, sym, m.s.site(t.alias))
		}
		return
	case t.module:
		ds.Target = w.fb.Sym(translate.SymSpec{Kind: model.SymPackage, Pkg: m.path})
		return
	}
	fc := m.h.Facts[t.fact]
	o := w.p.res[w.u.config][m.file][t.fact]
	module := w.sc.factModule(m, t.fact)
	ds.Site = model.Site{Start: fc.Start, End: fc.End}
	basis := model.BasisResolved
	if fc.Form == formRequire && m.format != formatCJS && !m.ownRequire && !fc.Created {
		// require is the module function only where the module runs as CommonJS, or where the module makes its own
		// with node:module's createRequire(import.meta.url)
		basis = model.BasisConvention
	}
	compl := map[outcomeKind]model.Completeness{outExact: model.CompletenessExact, outStandard: model.CompletenessExact,
		outClosed: model.CompletenessClosedSet, outStub: model.CompletenessExact}[o.kind]
	why := model.ReasonInvalid
	if o.kind == outStub && o.reason == model.ReasonStubVersion {
		compl, why = model.CompletenessOpen, model.ReasonStubVersion // typed from a stub of another version than the one installed
	}
	ambientModule := false
	if o.kind == outUnresolved && isBare(fc.Spec) {
		if _, ok := w.p.ambientMember(w.u.config, module, "*"); ok {
			ambientModule, compl = true, model.CompletenessExact
		}
	}
	if compl == model.CompletenessInvalid {
		compl, why = model.CompletenessOpen, o.reason // unresolved or named at run time: the outcome's reason
	}
	if fc.Form.typeOnly() {
		ds.Flags |= model.DeclTypeOnly
	}
	if fc.Form == formExport || fc.Form == formExportType {
		ds.Flags |= model.DeclExported
	}
	if o.kind == outUnresolved && !ambientModule && !reported[t.fact] {
		reported[t.fact] = true
		w.fb.AddUnresolved(model.UnresolvedSpec{Kind: model.UnresolvedImport, Name: w.fb.String(fc.Spec), Reason: o.reason,
			Site: ds.Site, Sym: w.fb.Sym(translate.SymSpec{Kind: model.SymPackage, Pkg: module}), Op: model.NoOp})
	}
	ds.Prov = model.Prov(basis, compl)
	if compl == model.CompletenessOpen {
		ds.Prov = model.ProvOpen(basis, why)
	}
	if t.binding < 0 {
		ds.Target = w.fb.Sym(translate.SymSpec{Kind: model.SymPackage, Pkg: module})
		return
	}
	bd := fc.Bindings[t.binding]
	if bd.TypeOnly {
		ds.Flags |= model.DeclTypeOnly
	}
	if bd.Imported == "*" {
		ds.Target = w.fb.Sym(translate.SymSpec{Kind: model.SymPackage, Pkg: module})
		return
	}
	et := w.importMember(t.fact, t.binding)
	ds.Target = w.fb.Sym(et.sym)
	// The run-time module is not established but the declaration file is (outOpen with its type view): a name
	// only the type checker reads (a type-only binding) is the declaration file's, exactly; a name the declaration
	// file does not export is its error, as with an exact module; any other binding stays open (the run time).
	typesKnown := o.kind == outOpen && len(o.alts) > 0
	if typesKnown && bd.TypeOnly && (et.outcome == exExact || et.outcome == exNamespace) {
		ds.Prov = model.Prov(basis, model.CompletenessExact)
	}
	switch et.outcome {
	case exExact, exNamespace:
		if et.reason != model.ReasonInvalid && !bd.TypeOnly && compl != model.CompletenessOpen {
			ds.Prov = model.ProvOpen(basis, et.reason) // the module passes on a name whose own import is open
		}
	default:
		if compl == model.CompletenessExact || compl == model.CompletenessClosedSet || typesKnown {
			ds.Prov = model.ProvOpen(basis, et.reason)
			if et.outcome != exOpen { // an open surface may hold the name: not established, but not missing
				w.unresolvedMember(bd.Imported, et.reason, et.sym, ds.Site)
			}
		}
	}
}

// unresolvedMember records a member an import or alias names that its module does not export (or may export only
// at run time).
func (w *fragWriter) unresolvedMember(name string, r model.Reason, sym translate.SymSpec, site model.Site) {
	w.fb.AddUnresolved(model.UnresolvedSpec{Kind: model.UnresolvedMember, Name: w.fb.String(strings.TrimSpace(name)),
		Reason: r, Site: site, Sym: w.fb.Sym(sym), Op: model.NoOp})
}
