package typescript

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// mod is one module (file) of a resolve unit as phases B-D see it: its syntax, bindings, export entries and
// declarations. It lives for one run of its unit; body translation (stage 3) reads the same syntax and bindings.
type mod struct {
	path          string
	file          int // the plan's file index
	h             *header
	format        moduleFormat
	s             *syntax
	b             *bindings
	library       bool // a library's file, whose declarations alone are read
	script        bool // no module syntax: a script, whose top-level declarations are global
	cjs           bool // CommonJS exports are read (a CommonJS module, or no ES module syntax)
	es            []esEntry
	nsExports     []nsExport     // what the export clauses of its namespaces export
	esAt          map[string]int // the first entry of each name in es
	stars         []int          // export * facts
	cjsOut        map[string]*cjsExport
	cjsAt         map[nid]*cjsExport  // the first assignment of each CommonJS export
	cjsFactory    map[nid]*cjsExport  // the value of an export a UMD factory returns (factoryValue), by its node
	cjsOpen       bool                // module.exports escapes to code that may add members
	cjsWhole      int                 // module.exports = require('./m'): the header fact of m (-1: none)
	cjsAlias      map[int]bool        // the bindings that are the exports object under another name (exports_cjs_alias.go)
	cjsAliasAt    map[nid]bool        // the references that only make such a binding
	proto         map[nid]protoMember // the functions of a class stated without class syntax, by node
	cjsClass      map[*cjsExport]nid  // an export that is such a class: its constructor function
	protoCtor     map[nid]string      // the constructor function of such a class → the class's name
	loadFacts     map[uint32]int      // the header's import() facts by the start of their call (loadFact)
	loadedAt      map[int]loaded      // the bindings that hold a module loaded in place, or an export of one (loadedBindings)
	writesAt      map[int][]nid       // per binding, the names that write it (heldValue), made on first use
	reqFacts      map[uint32]int      // the header's require facts by the start of their call (requireFact)
	imports       map[string][2]int   // import binding name → (header fact, fact binding)
	ambientImport map[int][2]int      // an ambient module body's import binding → (header fact, fact binding)
	require       map[uint32]bool     // module-level require facts that are imports, by start offset
	ownRequire    bool                // the module binds require to its own: const require = createRequire(import.meta.url)
	decls         []declIR
	dx            *declIndex   // the declarations by the identifiers translation asks about (indexDecls)
	declReads     atomic.Int64 // the declarations the per-identifier lookups read (the work the declaration index saves; bodies translate concurrently)
	of            map[int]int  // binding → its declaration
	decor         []decorator
	bix           *bodyIndex   // body translation's index of the module (index), built on first use
	none          map[int]bool // facts naming no module under the unit's configuration (the classic JSX runtime's)
	declCount     []int        // per binding, the name nodes declaring it (declarations), counted on first use
}

// analyze parses a member file and runs phases B and D's declaration walk (the declarations need only syntax and
// bindings; their types are resolved when the fragment is written).
func (l *Language) analyze(ctx context.Context, path string, fi int, h *header, format moduleFormat, content []byte, res []outcome) (*mod, error) {
	return l.analyzeAs(ctx, path, fi, h, format, content, res, false)
}

// analyzeAs is analyze of a module that is, or is not, a library's.
func (l *Language) analyzeAs(ctx context.Context, path string, fi int, h *header, format moduleFormat, content []byte, res []outcome, library bool) (*mod, error) {
	s, err := l.parseSyntax(ctx, h.Dialect, content)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return boundModule(path, fi, h, format, s, bindFile(s), res, library), nil
}

// boundModule is the module of a file parsed and bound (analyze). It changes neither its syntax nor its bindings, so the
// modules of one file under several configurations share them.
func boundModule(path string, fi int, h *header, format moduleFormat, s *syntax, b *bindings, res []outcome, library bool) *mod {
	m := &mod{path: path, file: fi, h: h, format: format, s: s, b: b, cjsOut: map[string]*cjsExport{},
		cjsAt: map[nid]*cjsExport{}, cjsFactory: map[nid]*cjsExport{}, imports: map[string][2]int{}, ambientImport: map[int][2]int{}, require: map[uint32]bool{},
		none: map[int]bool{}, cjsWhole: -1, library: library}
	for k, o := range res {
		if o.kind == outNone {
			m.none[k] = true
		}
	}
	m.importBindings()
	m.loadedBindings()
	m.exportEntries()
	w := &declWalker{m: m, s: s, ords: map[[2]string]uint32{}, of: map[int]int{}}
	w.walkFile()
	w.merge()
	groupOrdinals(w.decls)
	memberOrdinals(w.decls)
	m.decls, m.of, m.decor = w.decls, w.of, w.decor
	m.indexDecls()
	m.markExported()
	return m
}

// importBindings maps every import binding to its header fact, and finds the module-level require facts that are
// imports: in a module whose require is the module function (not bound in it), a require binding at module level
// or a require call that is a statement of its own.
func (m *mod) importBindings() {
	s := m.s
	sideEffect := map[uint32]bool{}
	for _, st := range s.children(s.root()) {
		if s.k(st) != "expression_statement" {
			continue
		}
		if ch := s.children(st); len(ch) == 1 && s.k(ch[0]) == "call_expression" {
			sideEffect[s.start[ch[0]]] = true
		}
	}
	b, bound := m.b.moduleBinding("require", spValue)
	shadowed := bound && !m.ownRequireBinding(b)
	m.ownRequire = bound && !shadowed
	for k, fc := range m.h.Facts {
		if fc.Form == formRequire {
			if !m.requireIsModuleFunction(fc, shadowed) || fc.Dynamic || (fc.Row == rRequireLiteral && !sideEffect[fc.Start]) {
				continue
			}
			m.require[fc.Start] = true
		}
		for j, bd := range fc.Bindings {
			if bd.Local == "" || fc.Form == formExport || fc.Form == formExportType {
				continue
			}
			if !fc.Ambient {
				m.imports[bd.Local] = [2]int{k, j}
				continue
			}
			for _, b := range m.b.byName[scopeName{m.ambientScope(fc), bd.Local}] {
				if m.b.binds[b].kind == bImport {
					m.ambientImport[b] = [2]int{k, j}
				}
			}
		}
	}
}

// requireIsModuleFunction reports whether require fact fc calls the module's require function: require('m') where
// the module does not bind require, or binds it to its own (ownRequireBinding); createRequire(import.meta.url)('m')
// where createRequire is node:module's; req('m') where the module-level const req holds the module's own require
// function (ownRequireBinding).
func (m *mod) requireIsModuleFunction(fc fact, shadowed bool) bool {
	if fc.Created {
		return m.nodeCreateRequire("createRequire")
	}
	if fc.Maker != "" {
		b, ok := m.b.moduleBinding(fc.Maker, spValue)
		return ok && m.ownRequireBinding(b)
	}
	return !shadowed
}

// ownRequireBinding reports whether module binding b is `const <name> = createRequire(import.meta.url)` (or of
// __filename), nothing writing it after, with createRequire node:module's: the module's own require function (Node's
// module.createRequire of the module's URL or path resolves as the CommonJS require of that file does).
func (m *mod) ownRequireBinding(b int) bool {
	s, bd := m.s, &m.b.binds[b]
	if bd.kind != bConst || bd.written || bd.node == noNode {
		return false
	}
	dc := s.parent[bd.node]
	if s.k(dc) != "variable_declarator" || s.child(dc, "name") != bd.node {
		return false
	}
	v := s.unwrapParens(s.child(dc, "value"))
	if v == noNode || s.k(v) != "call_expression" {
		return false
	}
	fn, args := s.child(v, "function"), s.child(v, "arguments")
	if fn == noNode || args == noNode || s.k(fn) != "identifier" {
		return false
	}
	a := s.children(args)
	return len(a) == 1 && ownLocation(s.k(a[0]), s.text(a[0])) && m.nodeCreateRequire(s.text(fn))
}

// nodeCreateRequire reports whether the module binds name to node:module's createRequire by an import of it:
// import { createRequire } from 'node:module' (or 'module'), or const { createRequire } = require('module'), under
// that or another local name.
func (m *mod) nodeCreateRequire(name string) bool {
	b, ok := m.b.moduleBinding(name, spValue)
	if !ok {
		return false
	}
	if bd := &m.b.binds[b]; bd.kind != bImport && (bd.kind != bConst || bd.written) {
		return false // an import, or a const nothing writes again (const { createRequire } = require('module'))
	}
	for _, fc := range m.h.Facts {
		plainRequire := fc.Form == formRequire && fc.Maker == "" && !fc.Created
		if fc.Form != formImport && !plainRequire || fc.Ambient {
			continue
		}
		if std, ok := builtin(fc.Spec); !ok || std != "node:module" {
			continue
		}
		for _, bd := range fc.Bindings {
			if bd.Local == name && bd.Imported == "createRequire" && !bd.TypeOnly {
				return true
			}
		}
	}
	return false
}

// ambientScope is the scope an ambient module's import fact binds its names in: the scope of the module body
// holding its statement (-1 when none does).
func (m *mod) ambientScope(fc fact) int {
	s := m.s
	best, at := -1, uint32(0)
	for i, sc := range m.b.scopes {
		if sc.node == noNode || s.start[sc.node] > fc.Start || s.end[sc.node] < fc.End || i == 0 {
			continue
		}
		if best < 0 || s.start[sc.node] >= at {
			best, at = i, s.start[sc.node]
		}
	}
	return best
}

// importFact is the header fact and binding import binding b names: an ambient module body's import, else a
// module-level import of the name.
func (m *mod) importFact(b int) ([2]int, bool) {
	if fb, ok := m.ambientImport[b]; ok {
		return fb, true
	}
	if m.b.scopes[m.b.binds[b].scope].kind != scModule {
		return [2]int{}, false
	}
	fb, ok := m.imports[m.b.binds[b].name]
	return fb, ok
}

// isImportFact reports whether header fact k declares imports in the fragment: every static import, re-export and
// reference, and the require facts importBindings kept; a dynamic import() is a call.
func (m *mod) isImportFact(k int) bool {
	fc := m.h.Facts[k]
	if m.none[k] {
		return false
	}
	switch fc.Form {
	case formDynamicImport, formRequireResolve:
		return false
	case formRequire:
		return m.require[fc.Start]
	}
	return !fc.Dynamic
}

// markExported flags the declarations a local export clause, an exported default identifier, an export = of a
// binding, or a CommonJS export of a binding exports.
func (m *mod) markExported() {
	mark := func(b int) {
		if i, ok := m.of[b]; ok {
			js := m.dx.byBinding[b]
			if !slices.Contains(js, i) {
				js = append(slices.Clone(js), i)
				slices.Sort(js)
			}
			m.declReads.Add(int64(len(js)))
			for _, j := range js {
				m.decls[j].flags |= model.DeclExported
				m.decls[j].exportVis()
				m.markValue(j)
			}
		}
	}
	for _, e := range m.es {
		if e.local >= 0 {
			mark(e.local)
		}
	}
	for _, e := range m.cjsOut {
		if e.local >= 0 && e.exported() {
			mark(e.local)
		}
	}
}

// markValue flags Exported on the function value a variable declaration is initialised with (named by it): the
// exported binding holds that callable.
func (m *mod) markValue(v int) {
	d := &m.decls[v]
	if d.kind != model.DeclVariable {
		return
	}
	for j := v + 1; j < len(m.decls); j++ {
		c := &m.decls[j]
		if c.kind == model.DeclCallable && c.sub == uint8(model.CallableClosure) && c.name == d.name && c.owner == d.owner {
			c.flags |= model.DeclExported
			c.exportVis()
			return
		}
	}
}
