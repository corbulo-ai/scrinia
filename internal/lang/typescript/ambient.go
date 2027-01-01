package typescript

import (
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// ambientRef is one ambient declaration of a configuration's program, or an ambient module's re-export of member
// imported of module from (kind ambientReexport; imported "*": its namespace).
type ambientRef struct {
	file, kind, recv string
	from, imported   string
}

// ambientTable is what a configuration's program declares without imports: global
// names (declare global, script files' top-level declarations, UMD globals) and ambient modules (declare module
// 'x'), with their exports and re-exports by name, the modules each one's export * names (stars) and the names
// the imports of each one's body bind (imports). Every file of the configuration sees them, so their hash is part
// of every unit key of the configuration.
type ambientTable struct {
	globals map[string][]ambientRef
	modules map[string]map[string]ambientRef
	stars   map[string][]string
	imports map[string]map[string]ambientRef
	// added are the members the program's ambient modules add to interfaces, by the interface (merge.go)
	added map[tname]map[string]addedMember
	hash  run.Key
}

// isScript reports a file TypeScript treats as a script (moduleDetection auto): no ES module syntax, no CommonJS at
// its top level and, for a file that is no declaration file, an extension that does not force a format (.mts, .cts)
// and no package.json "type": "module" above it. A package.json without "type" (Node's CommonJS default) forces
// nothing, and a declaration file is never forced to be a module by its format (TypeScript 5.9
// isFileForcedToBeModuleByFormat: "Excludes declaration files"): a vite-env.d.ts beside a "type": "module"
// package.json declares globals.
func (p *plan) isScript(f int) bool {
	h := p.headers[f]
	if h == nil || h.CJS || len(h.Exports) > 0 {
		return false
	}
	path := p.files[f].Path
	if d, forced, _ := dialectOf(path); d != DialectDeclaration {
		if forced != formatNone {
			return false
		}
		if pk := p.m.nearestPackage(path); pk != nil && pk.typ == "module" {
			return false
		}
	}
	for _, fc := range h.Facts {
		switch fc.Form {
		case formImport, formImportType, formImportRequire, formExport, formExportType:
			return false
		}
	}
	return true
}

// buildAmbients builds every configuration's ambient table from its members' headers.
func (p *plan) buildAmbients() {
	p.ambient = make([]*ambientTable, len(p.configs))
	for ci := range p.configs {
		t := &ambientTable{globals: map[string][]ambientRef{}, modules: map[string]map[string]ambientRef{}, stars: map[string][]string{},
			imports: map[string]map[string]ambientRef{}, added: map[tname]map[string]addedMember{}}
		var lines []string
		for _, f := range sortedMembers(p.members[ci]) {
			h := p.headers[f]
			if h == nil {
				continue
			}
			path := p.files[f].Path
			script := p.isScript(f)
			for _, a := range h.Ambients {
				switch {
				case a.Module == topLevelModule && script:
					t.globals[a.Name] = append(t.globals[a.Name], ambientRef{file: path, kind: a.Kind})
				case a.Module == topLevelModule:
					continue
				case a.Module == "":
					recv := "global"
					if a.Kind == "umd" {
						recv = ""
					}
					t.globals[a.Name] = append(t.globals[a.Name], ambientRef{file: path, kind: a.Kind, recv: recv})
				case a.Kind == ambientField || a.Kind == ambientMethod:
					t.add(p.mergesInto(t, ci, f, a), a, path)
				default:
					if t.modules[a.Module] == nil {
						t.modules[a.Module] = map[string]ambientRef{}
					}
					switch {
					case a.Kind == ambientReexport && a.Name == "*":
						t.stars[a.Module] = append(t.stars[a.Module], a.From)
					case a.Kind == ambientImport:
						if t.imports[a.Module] == nil {
							t.imports[a.Module] = map[string]ambientRef{}
						}
						if _, dup := t.imports[a.Module][a.Name]; !dup {
							t.imports[a.Module][a.Name] = ambientRef{file: path, kind: a.Kind, from: a.From, imported: a.Import}
						}
					default:
						// the first of a name stands, but a declaration stands over an export of the name: the export
						// names it (export { x } before or after x's declaration)
						if old, dup := t.modules[a.Module][a.Name]; dup && (a.Kind == ambientExport || a.Kind == ambientReexport ||
							(old.kind != ambientExport && old.kind != ambientReexport)) {
							break
						}
						t.modules[a.Module][a.Name] = ambientRef{file: path, kind: a.Kind, recv: strconv.Quote(a.Module), from: a.From, imported: a.Import}
					}
				}
				lines = append(lines, path+" "+a.Module+" "+a.Name+" "+a.Kind+" "+strconv.FormatBool(script)+" "+strconv.Quote(a.From)+" "+strconv.Quote(a.Import))
			}
		}
		lines = append(lines, t.addedLines()...)
		sort.Strings(lines)
		t.hash = run.KeyOf([]byte(strings.Join(lines, "\n")))
		p.ambient[ci] = t
	}
}

func sortedMembers(m map[int]how) []int {
	out := make([]int, 0, len(m))
	for f := range m {
		out = append(out, f)
	}
	sort.Ints(out)
	return out
}

// ambientSym is the symbol of an ambient declaration named name.
func ambientSym(r ambientRef, name string) translate.SymSpec {
	k := map[string]model.SymKind{"function": model.SymFunction, "class": model.SymType, "type": model.SymType,
		"enum": model.SymType, "variable": model.SymGlobal, "namespace": model.SymGlobal}[r.kind]
	if r.kind == "umd" {
		return translate.SymSpec{Kind: model.SymPackage, Pkg: r.file}
	}
	return translate.SymSpec{Kind: k, Pkg: r.file, Name: name, Recv: r.recv}
}

// ambientMember resolves a member of a module outside the checkout through the configuration's ambient modules,
// following their re-exports (ECMA-262 ResolveExport over ambient modules): a name re-exported from another
// ambient module is that module's member; a name no member states is searched in the modules export * names. A
// re-export from a module the configuration declares no ambient module of is a missing dependency of that module
// (an ambient module's import names no relative path, so nothing else can provide it).
func (p *plan) ambientMember(ci int, module, name string) (exportTarget, bool) {
	spec, ok := strings.CutPrefix(module, "npm:")
	if !ok {
		spec = module
	}
	return p.ambientResolve(ci, spec, module, name, map[[2]string]bool{})
}

// ambientResolve resolves name in ambient module spec (whose module identity is module); seen holds the requests
// being resolved, so a circular re-export resolves nothing.
func (p *plan) ambientResolve(ci int, spec, module, name string, seen map[[2]string]bool) (exportTarget, bool) {
	t := p.ambient[ci]
	members, ok := t.modules[spec]
	if !ok {
		return exportTarget{}, false
	}
	if name == "*" {
		return exportTarget{outcome: exNamespace, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: module}, typeOnly: true}, true
	}
	key := [2]string{spec, name}
	if seen[key] {
		return exportTarget{}, false
	}
	seen[key] = true
	if r, ok := members[name]; ok {
		switch r.kind {
		case ambientReexport:
			return p.ambientFrom(ci, r.from, r.imported, seen), true
		case ambientExport:
			return p.ambientLocal(ci, spec, module, r.imported, seen), true
		}
		return exportTarget{outcome: exExact, sym: ambientSym(r, name), typeOnly: true}, true
	}
	var found *exportTarget
	for _, from := range t.stars[spec] {
		if name == "default" {
			break // export * never re-exports default
		}
		got, ok := p.ambientResolve(ci, from, "npm:"+from, name, seen)
		if !ok {
			if _, declared := t.modules[from]; declared {
				continue // that module does not export name
			}
			got = p.ambientAbsent(ci, from, name) // a module no ambient block declares may export it
		}
		if got.outcome == exAmbiguous {
			return got, true
		}
		if found == nil {
			found = &got
		} else if found.sym != got.sym || found.outcome != got.outcome {
			return exportTarget{outcome: exAmbiguous, reason: model.ReasonTypeCheckError, sym: unknownMember(module, name), typeOnly: true}, true
		}
	}
	if found != nil {
		return *found, true
	}
	return exportTarget{outcome: exUnresolved, reason: model.ReasonTypeCheckError, sym: unknownMember(module, name), typeOnly: true}, true
}

// ambientFrom is member imported of module from, as an ambient module's re-export or import names it ("*" or
// "module": its namespace).
func (p *plan) ambientFrom(ci int, from, imported string, seen map[[2]string]bool) exportTarget {
	if imported == "*" || imported == "module" {
		return p.ambientNamespace(ci, from)
	}
	got, ok := p.ambientResolve(ci, from, "npm:"+from, imported, seen)
	if !ok {
		return p.ambientAbsent(ci, from, imported)
	}
	return got
}

// ambientLocal is what local name local of ambient module spec is, where an export of the module names it: the
// member an import of its body binds to it, else its own declaration of that name.
func (p *plan) ambientLocal(ci int, spec, module, local string, seen map[[2]string]bool) exportTarget {
	t := p.ambient[ci]
	if r, ok := t.imports[spec][local]; ok {
		return p.ambientFrom(ci, r.from, r.imported, seen)
	}
	if r, ok := t.modules[spec][local]; ok && r.kind != ambientReexport && r.kind != ambientExport {
		return exportTarget{outcome: exExact, sym: ambientSym(r, local), typeOnly: true}
	}
	return exportTarget{outcome: exUnresolved, reason: model.ReasonTypeCheckError, sym: unknownMember(module, local), typeOnly: true}
}

// ambientNamespace is the namespace of module from re-exported by an ambient module (export * as ns from 'from').
func (p *plan) ambientNamespace(ci int, from string) exportTarget {
	if _, ok := p.ambient[ci].modules[from]; ok {
		return exportTarget{outcome: exNamespace, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: "npm:" + from}, typeOnly: true}
	}
	return exportTarget{outcome: exUnresolved, reason: model.ReasonMissingDependency, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: "npm:" + from}}
}

// ambientAbsent is name of module from where an ambient re-export names it: a module no ambient block of the
// configuration declares is a missing dependency; one that is declared does not export name.
func (p *plan) ambientAbsent(ci int, from, name string) exportTarget {
	if _, ok := p.ambient[ci].modules[from]; ok {
		return exportTarget{outcome: exUnresolved, reason: model.ReasonTypeCheckError, sym: unknownMember("npm:"+from, name), typeOnly: true}
	}
	return exportTarget{outcome: exUnresolved, reason: model.ReasonMissingDependency, sym: unknownMember("npm:"+from, name)}
}

// ambientGlobal resolves an unbound name in space through the configuration's ambient globals (a type name: any
// kind but a plain variable or function; a value: any kind but a type).
func (p *plan) ambientGlobal(ci int, name string, space uint8) (translate.SymSpec, bool) {
	for _, r := range p.ambient[ci].globals[name] {
		if space == spType && (r.kind == "variable" || r.kind == "function") {
			continue
		}
		if space == spValue && r.kind == "type" {
			continue
		}
		return ambientSym(r, name), true
	}
	return translate.SymSpec{}, false
}
