package typescript

import (
	"crypto/sha256"
	"sort"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// exportOutcome is how one exported name resolves (phase C).
type exportOutcome uint8

const (
	exExact      exportOutcome = iota + 1 // one declaring identity
	exNamespace                           // the namespace object of a module (export * as ns)
	exUnresolved                          // the chain ends at nothing: Reason says why
	exOpen                                // the module may export it at run time (CommonJS whose exports escape, a conditional or repeated export)
	exAmbiguous                           // two export * provide it with different identities: a link error (excluded from export *)
)

var exportOutcomeNames = map[exportOutcome]string{exExact: "exact", exNamespace: "namespace", exUnresolved: "unresolved",
	exOpen: "open", exAmbiguous: "ambiguous"}

// exportTarget is one exported name's resolution: the declaring identity (for exNamespace a SymPackage), the
// reason of an unresolved or open one, whether only a type is exported, and the hash of the declaration's
// signature (what importers' keys depend on). An exact or namespace target with a reason (through) names and types the
// export; which module runs for it is not established.
type exportTarget struct {
	outcome  exportOutcome
	sym      translate.SymSpec
	reason   model.Reason
	typeOnly bool
	hash     [32]byte
	// held are the closures a const binding holds for good, as link resolves them (closureRef), by member: "" the
	// closure the binding itself holds (heldClosure), else the closure a member of the object literal it holds is
	// made by (heldMembers). A call of the import, or of that member of it, calls it. nil for any other name.
	held map[string]translate.SymSpec
}

// surface is one module's export surface: every name it exports, resolved to the declaring module.
type surface struct {
	path  string
	names map[string]exportTarget
	open  bool // names not listed may exist at run time (Open, with reason)
	// reason is why an open surface is open: DynamicCode (exports that escape or are written conditionally), or a
	// failed dependency unit's reason (its module's names are not established).
	reason model.Reason
	types  [32]byte // a module of the checkout: the hash of its declarations, every body cut out (body typing reads them)
	hash   [32]byte
}

// sortedNames are a surface's names in order.
func (sf *surface) sortedNames() []string {
	out := make([]string, 0, len(sf.names))
	for n := range sf.names {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// surfaces resolves the export surfaces of one resolve unit: its members' (computed here, cycles included) and
// its dependency units' (read from their outputs).
type surfaces struct {
	p      *plan
	u      *unit
	mods   map[string]*mod
	deps   map[string]*surface     // modules of dependency units
	failed map[string]model.Reason // modules of failed dependency units: the failure's reason
	out    map[string]*surface     // the members', once computed
	// load reads a member module on first use (nil when path is none): set by the run-time reading of library code
	// (summary_runtime.go), whose members are the modules its summaries reach; nil for a resolve unit, whose
	// members are all analysed before its surfaces are asked.
	load func(path string) *mod
}

// member is member module path, read on first use where the surfaces have a loader.
func (sc *surfaces) member(path string) (*mod, bool) {
	if m, ok := sc.mods[path]; ok {
		return m, true
	}
	if sc.load == nil {
		return nil, false
	}
	m := sc.load(path)
	return m, m != nil
}

type resolveKey struct{ path, name string }

// of returns module path's surface (nil when it is no module of the checkout this unit can see).
func (sc *surfaces) of(path string) *surface {
	if sf, ok := sc.out[path]; ok {
		return sf
	}
	if sf, ok := sc.deps[path]; ok {
		return sf
	}
	if sf := sc.p.lang.stubs.surface(path); sf != nil {
		return sf
	}
	m, ok := sc.member(path)
	if !ok {
		return nil
	}
	sf := &surface{path: path, names: map[string]exportTarget{}, types: m.typesHash()}
	sf.open, sf.reason = sc.starOpen(m, map[string]bool{})
	sc.out[path] = sf
	for _, n := range sc.exportedNames(m, map[string]bool{}) {
		if t, ok := sc.resolve(path, n, map[resolveKey]bool{}); ok {
			sf.names[n] = t
		}
	}
	sf.hash = surfaceHash(sf)
	return sf
}

// starOpen reports whether member module m's names are not all listed, and why: its CommonJS exports are open
// (DynamicCode), or it exports * from a module whose names are not all listed. It follows the export * graph of
// the member modules itself (seen: the modules on the way), never a surface still being built, so a cycle of
// export * (a.ts and z.ts exporting * from each other) is open when any module it reaches is, whichever surface is
// computed first.
func (sc *surfaces) starOpen(m *mod, seen map[string]bool) (bool, model.Reason) {
	if m.cjsOpen {
		return true, model.ReasonDynamicCode
	}
	seen[m.path] = true
	stars := m.stars
	if m.cjsWhole >= 0 {
		stars = append(append([]int(nil), stars...), m.cjsWhole) // the module is that module: open when it is
	}
	for _, k := range stars {
		target := sc.factModule(m, k)
		if seen[target] {
			continue
		}
		if tm, ok := sc.member(target); ok {
			if _, done := sc.out[target]; !done {
				if open, why := sc.starOpen(tm, seen); open {
					return true, why
				}
				continue
			}
		}
		// export * of a module whose names are not all listed: the names it adds are not listed either.
		if tsf := sc.of(target); tsf != nil && tsf.open {
			return true, tsf.reason
		}
	}
	return false, model.ReasonInvalid
}

// defaultIsModule reports a library's declaration file whose default import is the module itself: it states exports, no default and no
// __esModule, so the code it describes may be CommonJS, whose default import is module.exports (TypeScript's
// allowSyntheticDefaultImports, which esModuleInterop turns on). Without that setting the import is an error of the program.
func (m *mod) defaultIsModule() bool {
	if !m.library || m.h.Dialect != DialectDeclaration || m.script || len(m.es) == 0 {
		return false
	}
	for _, name := range []string{"default", "export=", "__esModule"} {
		if _, ok := m.esAt[name]; ok {
			return false
		}
	}
	return true
}

// exportedNames is ECMA-262 GetExportedNames of a member module: its entries' names, its CommonJS exports, and
// (never default) the names of its export * modules.
func (sc *surfaces) exportedNames(m *mod, seen map[string]bool) []string {
	if seen[m.path] {
		return nil
	}
	seen[m.path] = true
	names := map[string]bool{}
	for _, e := range m.es {
		names[e.name] = true
	}
	for n, e := range m.cjsOut {
		if e.exported() {
			names[n] = true
		}
	}
	for _, n := range sc.valueMembers(m) {
		names[n] = true
	}
	if m.cjsWhole >= 0 { // module.exports = require('./m'): every name of m, its module value among them
		target := sc.factModule(m, m.cjsWhole)
		var all []string
		if tm, ok := sc.member(target); ok {
			all = sc.exportedNames(tm, seen)
		} else if sf := sc.of(target); sf != nil {
			all = sf.sortedNames()
		}
		for _, n := range all {
			names[n] = true
		}
	}
	if !names["default"] && (names["export="] || (m.cjs && !m.script) || m.defaultIsModule()) {
		names["default"] = true // a default import binds the module value
	}
	for _, k := range m.stars {
		target := sc.factModule(m, k)
		var star []string
		if tm, ok := sc.member(target); ok {
			star = sc.exportedNames(tm, seen)
		} else if sf := sc.deps[target]; sf != nil {
			star = sf.sortedNames()
		}
		for _, n := range star {
			if n != "default" && n != "export=" {
				names[n] = true
			}
		}
	}
	out := make([]string, 0, len(names))
	for n := range names {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// prov is how a target is established where its code runs.
func (t exportTarget) prov() model.Provenance {
	if t.outcome != exExact && t.outcome != exNamespace || t.reason != model.ReasonInvalid {
		return resolvedOpen(t.reason)
	}
	return resolvedExact
}

// through is target t as header fact k of m gives it: where only the type view of the fact reached a source (a package
// whose exports state its types and its run-time file apart, and nothing in the checkout is or writes the latter), the
// source types what is taken from it, and whether it is what runs is not established. A declaration file's
// declarations have no code to run, so they claim none.
func (sc *surfaces) through(m *mod, k int, t exportTarget) exportTarget {
	o := sc.p.res[sc.u.config][m.file][k]
	if o.kind == outOpen && len(o.alts) > 0 && !isDeclarationFile(o.alts[0].path) && !t.typeOnly &&
		(t.outcome == exExact || t.outcome == exNamespace) && t.reason == model.ReasonInvalid {
		t.reason = o.reason
	}
	return t
}

// factModule is the module identity a header fact of m names.
func (sc *surfaces) factModule(m *mod, k int) string {
	return moduleOf(m.path, m.h.Facts[k], sc.p.res[sc.u.config][m.file][k])
}

// resolve is ECMA-262 ResolveExport of name in module path; ok is false when the module does not export it.
func (sc *surfaces) resolve(path, name string, set map[resolveKey]bool) (exportTarget, bool) {
	key := resolveKey{path, name}
	if set[key] {
		return exportTarget{}, false // a circular import request
	}
	set[key] = true
	m, member := sc.member(path)
	if !member {
		if t, ok := sc.p.processModule(path, name); ok {
			return t, true
		}
		if sf := sc.of(path); sf != nil {
			t, ok := sf.names[name]
			if !ok && sf.open {
				return exportTarget{outcome: exOpen, reason: sf.reason, sym: unknownMember(path, name)}, true
			}
			return t, ok
		}
		return sc.external(path, name), true
	}
	if i, ok := m.esAt[name]; ok {
		return sc.entry(m, m.es[i], set), true
	}
	if m.cjsWhole >= 0 {
		t, ok := sc.resolve(sc.factModule(m, m.cjsWhole), name, set) // module.exports = require('./m'): the module is m
		return sc.through(m, m.cjsWhole, t), ok
	}
	if e, ok := m.cjsOut[name]; ok && e.exported() {
		return sc.cjsTarget(m, e, set), true
	}
	if name == "default" {
		if t, ok := sc.resolve(path, "export=", set); ok {
			return t, true // the module value is the default import of an export = or CommonJS module
		}
		if m.cjs && !m.script {
			return exportTarget{outcome: exNamespace, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: path}}, true
		}
		if m.defaultIsModule() {
			return exportTarget{outcome: exNamespace, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: path}, typeOnly: true}, true
		}
		return exportTarget{}, false
	}
	if name == "export=" {
		return exportTarget{}, false // the module value is never reached through export * or open members
	}
	if t, ok := sc.valueMember(m, name, set); ok {
		return t, true
	}
	var found *exportTarget
	for _, k := range m.stars {
		t, ok := sc.resolve(sc.factModule(m, k), name, set)
		if !ok {
			continue
		}
		if t.outcome == exAmbiguous {
			return t, true
		}
		t = sc.through(m, k, t)
		if found == nil {
			found = &t
		} else if found.sym != t.sym || found.outcome != t.outcome {
			return exportTarget{outcome: exAmbiguous, reason: model.ReasonTypeCheckError, sym: unknownMember(path, name)}, true
		}
	}
	if found != nil {
		return *found, true
	}
	if m.cjsOpen {
		return exportTarget{outcome: exOpen, reason: model.ReasonDynamicCode, sym: unknownMember(path, name)}, true
	}
	return exportTarget{}, false
}

// entry resolves one ES export entry of a member module.
func (sc *surfaces) entry(m *mod, e esEntry, set map[resolveKey]bool) exportTarget {
	if e.fact >= 0 {
		target := sc.factModule(m, e.fact)
		if e.importName == "*" {
			t := exportTarget{outcome: exNamespace, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: target}, typeOnly: e.typeOnly}
			if _, ok := sc.member(target); !ok && sc.of(target) == nil {
				t = sc.external(target, "*")
			}
			return sc.through(m, e.fact, t)
		}
		t, ok := sc.resolve(target, e.importName, set)
		if !ok {
			return exportTarget{outcome: exUnresolved, reason: model.ReasonTypeCheckError, sym: unknownMember(target, e.importName), typeOnly: e.typeOnly}
		}
		t.typeOnly = t.typeOnly || e.typeOnly
		return sc.through(m, e.fact, t)
	}
	d := -1
	if e.local >= 0 {
		if i, ok := m.of[e.local]; ok {
			d = i
		}
	} else if e.declNode != noNode {
		d = m.declAt(e.declNode)
	}
	if d < 0 {
		return exportTarget{outcome: exUnresolved, reason: model.ReasonTypeCheckError, sym: unknownMember(m.path, e.name), typeOnly: e.typeOnly}
	}
	return sc.declTarget(m, d, e.typeOnly)
}

// declTarget is the exact target naming declaration d of member module m.
func (sc *surfaces) declTarget(m *mod, d int, typeOnly bool) exportTarget {
	di := &m.decls[d]
	t := exportTarget{outcome: exExact, sym: symOf(m.path, di), typeOnly: typeOnly || di.flags&model.DeclTypeOnly != 0 ||
		(di.kind == model.DeclTypeDecl && (di.sub == uint8(model.TypeDeclInterface) || di.sub == uint8(model.TypeDeclAlias))),
		hash: m.declHash(d)}
	if c := m.heldClosure(d); c >= 0 {
		t.held = map[string]translate.SymSpec{"": m.closureRef(c)}
	}
	for name, c := range m.heldMembers(d) {
		if t.held == nil {
			t.held = map[string]translate.SymSpec{}
		}
		t.held[name] = m.closureRef(c)
	}
	if len(t.held) > 0 {
		h := sha256.New()
		h.Write(t.hash[:])
		for _, k := range sortedKeys(t.held) {
			c := t.held[k]
			h.Write([]byte("held " + strconv.Quote(k) + " " + c.Recv + " " + c.Name + " " + strconv.FormatUint(uint64(c.Ord), 10) + "\n"))
		}
		copy(t.hash[:], h.Sum(nil))
	}
	return t
}

// external resolves a name of a module outside the checkout: a Node built-in (Standard), an ambient module
// declared in the configuration, or a package nothing provides.
func (sc *surfaces) external(path, name string) exportTarget {
	if t, ok := sc.p.ambientMember(sc.u.config, path, name); ok {
		return t
	}
	t := exportTarget{outcome: exUnresolved, reason: model.ReasonMissingDependency, sym: unknownMember(path, name)}
	if len(path) > 5 && path[:5] == "node:" {
		t.outcome, t.reason = exExact, model.ReasonInvalid // a built-in whose declarations are not established
		if sf := sc.p.lang.std.module(path); sf != nil {
			if st, ok := sf.names[name]; ok {
				return st
			}
			// A built-in's default export is its module object: Node's ECMAScript facade of a built-in exports the
			// module's exports object as default and each of its properties by name (import fs from 'node:fs' is
			// the namespace import * as fs; a module of export = has its value as default, valueExport).
			if name == "*" || name == "default" {
				return exportTarget{outcome: exNamespace, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: path}}
			}
			// The promises of fs, dns, stream, timers and readline is the module of that name (Node's documentation of
			// each: require('node:fs').promises or require('node:fs/promises')), which @types/node exports as the
			// namespace it imports.
			if p := path + "/" + name; name == "promises" && sc.p.lang.std.module(p) != nil {
				return exportTarget{outcome: exNamespace, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: p}}
			}
			if !sf.open {
				return exportTarget{outcome: exUnresolved, reason: model.ReasonTypeCheckError, sym: unknownMember(path, name)}
			}
			// An open surface (export = a value whose type's members are not enumerated): the name is not
			// established, whether or not the module has it.
			return exportTarget{outcome: exOpen, reason: model.ReasonDynamicCode, sym: unknownMember(path, name)}
		}
		if sc.p.lang.std != nil && name != "*" {
			// The Standard artifact holds no surface for this built-in: its members are not established.
			return exportTarget{outcome: exOpen, reason: model.ReasonMissingDependency, sym: unknownMember(path, name)}
		}
	}
	if name == "*" {
		t.sym = translate.SymSpec{Kind: model.SymPackage, Pkg: path}
	}
	return t
}

// unknownMember is the symbol of a member of a module whose declaration is not known.
func unknownMember(path, name string) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymUnknown, Pkg: path, Name: name}
}
