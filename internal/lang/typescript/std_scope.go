package typescript

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stdlib"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// stdIndex serves the Standard types artifact at index time: each lib's and
// @types/node's global value and type names, and every Node built-in module's export surface.
type stdIndex struct {
	a         *stdlib.Artifact
	values    map[string]map[string]bool // lib name, or "node" for @types/node's globals → global value names
	typeNames map[string]map[string]bool // the same for global type names
	modules   map[string]*surface        // node:x → its export surface
	types     *tindex                    // every declaration by published identity, each owned by its lib or @types/node
}

func newStdIndex(a *stdlib.Artifact) (*stdIndex, error) {
	sfs, err := decodeStubSurfaces(a.Record, []byte(a.Header.Names))
	if err != nil {
		return nil, fmt.Errorf("the Standard types record: %w", err)
	}
	ti, err := indexRecord(a.Record, []byte(a.Header.Names))
	if err != nil {
		return nil, fmt.Errorf("the Standard types record: %w", err)
	}
	x := &stdIndex{a: a, values: map[string]map[string]bool{}, typeNames: map[string]map[string]bool{}, modules: map[string]*surface{},
		types: ti}
	for path, sf := range sfs {
		owner, isTypes := strings.CutSuffix(path, stdTypesSuffix)
		switch {
		case strings.HasPrefix(owner, stdLibPrefix) || owner == stdNodeGlobals:
			lib := strings.TrimPrefix(owner, stdLibPrefix)
			if owner == stdNodeGlobals {
				lib = "node"
			}
			into := x.values
			if isTypes {
				into = x.typeNames
			}
			into[lib] = map[string]bool{}
			for n := range sf.names {
				into[lib][n] = true
			}
		default:
			x.modules[path] = sf
		}
	}
	return x, nil
}

// stdScope is what one configuration's program sees of the Standard types: the lib files in scope and whether
// @types/node is.
type stdScope struct {
	libs    []string
	node    bool
	missing []string          // lib names the configuration asks for that the artifact does not hold
	bad     string            // why "lib" or "types" cannot be read: no global is established (Configuration)
	umd     map[string]string // UMD globals of stubbed packages in the program: name → entry module
}

// defaultLib is the lib file TypeScript 5.9 loads for a target when "lib" is not set (getDefaultLibFileName).
func defaultLib(target string) string {
	switch target {
	case "", "es3", "es5":
		return "lib"
	case "es6", "es2015":
		return "es6"
	}
	return target + ".full"
}

// libAliases are the "lib" names TypeScript maps to another lib file's name.
var libAliases = map[string]string{"es6": "es2015", "es7": "es2016"}

// stdScopeOf computes a configuration's Standard scope: "lib" (else the target's default lib, none with "noLib"),
// the libs its members reference (/// <reference lib>), and @types/node when "types" names node, a member
// references it (/// <reference types="node">), or "types" is not set and @types/node is installed where the
// configuration looks (TypeScript then includes every installed @types package; installedTypes).
func (p *plan) stdScopeOf(ci int) stdScope {
	var sc stdScope
	if p.lang.std == nil {
		return sc
	}
	c := p.configs[ci]
	var names []string
	if !c.flag("nolib", false) {
		if o, ok := c.opts["lib"]; ok {
			xs, err := o.v.Strings()
			if err != nil {
				sc.bad = fmt.Sprintf(`"lib": %v`, err)
			}
			for _, x := range xs {
				x = strings.ToLower(x)
				if a, ok := libAliases[x]; ok {
					x = a
				}
				names = append(names, x)
			}
		} else {
			names = append(names, defaultLib(c.str("target")))
		}
	}
	types, typesSet := c.opts["types"]
	if typesSet {
		xs, err := types.v.Strings()
		if err != nil {
			sc.bad = fmt.Sprintf(`"types": %v`, err)
		}
		for _, x := range xs {
			sc.node = sc.node || x == "node"
		}
	} else {
		sc.node = p.installedTypes(ci)["@types/node"]
	}
	for f := range p.members[ci] {
		h := p.headers[f]
		if h == nil {
			continue
		}
		for _, d := range h.Directives {
			if d.Name == "reference-lib" {
				names = append(names, strings.ToLower(d.Value))
			}
		}
		for _, fc := range h.Facts {
			sc.node = sc.node || (fc.Form == formReferenceTypes && fc.Spec == "node")
		}
	}
	if sc.node {
		names = append(names, p.lang.std.a.Header.NodeRefs...)
	}
	sc.umd = p.umdGlobals(ci, typesSet, types)
	sort.Strings(names)
	sc.libs, sc.missing = p.lang.std.a.Closure(names)
	return sc
}

// stdDeclares reports whether a global name is declared in space by the Standard types configuration ci sees.
func (p *plan) stdDeclares(ci int, name string, space uint8) bool {
	x := p.lang.std
	if x == nil {
		return true // a build of the artifacts themselves: globals stay as stage 2 names them
	}
	sc := p.std[ci]
	if sc.bad != "" {
		return false
	}
	in := func(sets map[string]map[string]bool) bool {
		if sc.node && sets["node"][name] {
			return true
		}
		for _, l := range sc.libs {
			if sets[l][name] {
				return true
			}
		}
		return false
	}
	return (space&spValue != 0 && (in(x.values) || name == nodeProcess && x.values["node"][name])) || (space&spType != 0 && in(x.typeNames))
}

// nodeProcess is the global Node.js gives every module it runs, whatever types are installed: a program reads its
// environment and its command line there, most of them with no @types/node.
const nodeProcess = "process"

// processModuleID is Node.js's module of the same value (processModule).
const processModuleID = "node:" + nodeProcess

// nodesOwn reports a global only Node.js has: process, and what the types of its value are declared in (the namespace
// NodeJS). With @types/node out of a configuration's scope they are still read from it (tenv.decls).
func (n tname) nodesOwn() bool {
	return n.recv == "" && n.name == nodeProcess || n.name == "NodeJS" || n.recv == "NodeJS" || strings.HasPrefix(n.recv, "NodeJS.")
}

// globalReason is why a global nothing in scope declares is unresolved: the configuration's lib or types cannot be
// read (Configuration), or nothing declares it (MissingDependency).
func (p *plan) globalReason(ci int) model.Reason {
	if ci < len(p.std) && p.std[ci].bad != "" {
		return model.ReasonConfiguration
	}
	return model.ReasonMissingDependency
}

// stdModule is a Node built-in module's Standard export surface (nil when the artifact declares none).
func (x *stdIndex) module(name string) *surface {
	if x == nil {
		return nil
	}
	return x.modules[name]
}

// stdText is what a configuration's units read of its Standard scope (an input of their keys).
func (sc stdScope) text() string {
	var umd []string
	for _, n := range sortedKeys(sc.umd) {
		umd = append(umd, n+"="+sc.umd[n])
	}
	return fmt.Sprintf("libs %s node %v missing %s umd %s bad %s", strings.Join(sc.libs, ","), sc.node, strings.Join(sc.missing, ","),
		strings.Join(umd, ","), sc.bad)
}

// umdGlobals are the UMD globals (export as namespace) of the stubbed packages a configuration's program holds:
// a DefinitelyTyped package "types" names, or, with "types" unset, one installed where the configuration looks
// (installedTypes; TypeScript includes every installed @types package); and any package a member imports. A type reference to
// such a global names the package's entry (TypeScript allows it in a module's types).
func (p *plan) umdGlobals(ci int, typesSet bool, types option) map[string]string {
	x := p.lang.stubs
	if x == nil {
		return nil
	}
	installed := map[string]bool{} // DefinitelyTyped packages in the program
	if typesSet {
		xs, err := types.v.Strings()
		if err != nil {
			return nil // stdScopeOf records the unreadable option
		}
		for _, t := range xs {
			installed["@types/"+t] = true
		}
	} else {
		installed = p.installedTypes(ci)
	}
	imported := map[string]bool{} // stubbed packages a member imports
	for f := range p.members[ci] {
		for k, o := range p.res[ci][f] {
			if o.kind == outStub {
				name, _ := splitPackage(p.headers[f].Facts[k].Spec)
				imported[name] = true
			}
		}
	}
	out := map[string]string{}
	for i := range x.a.Header.Packages {
		pk := &x.a.Header.Packages[i]
		if (pk.TypesFrom != "" && installed[pk.TypesFrom]) || imported[pk.Name] {
			for _, g := range pk.Globals {
				if name, module, ok := strings.Cut(g, " "); ok {
					out[name] = module
				}
			}
		}
	}
	return out
}

// typeRoots are the type packages TypeScript includes in configuration ci's program with no import, as /// <reference
// types> names: its compilerOptions.types, else every installed @types package (installedTypes: TypeScript's
// automatic type inclusion), sorted. Node's types are the Standard types artifact's (stdScopeOf), never a library's.
func (p *plan) typeRoots(ci int) []string {
	var out []string
	if o, ok := p.configs[ci].opts["types"]; ok {
		xs, err := o.v.Strings()
		if err != nil {
			return nil // stdScopeOf records the unreadable option
		}
		out = append(out, xs...)
	} else {
		for t := range p.installedTypes(ci) {
			out = append(out, strings.TrimPrefix(t, "@types/"))
		}
	}
	out = slices.DeleteFunc(out, func(n string) bool { return n == "node" })
	sort.Strings(out)
	return slices.Compact(out)
}

// installedTypes are the @types packages in a node_modules of the configuration's directory or one of its
// ancestors (TypeScript's default typeRoots), as the checkout's manifests install them: a dependency of a
// package.json at or above the directory, or of a member of an npm, yarn or lerna workspace whose root is at or
// above it (the client hoists it to the root's node_modules; pnpm links a dependency only into the package
// declaring it). A dependency of an unrelated package is not visible. The default configuration has no directory
// of its own: each member's directory is where it looks.
func (p *plan) installedTypes(ci int) map[string]bool {
	c := p.configs[ci]
	dirs := map[string]bool{c.dir: true}
	if c.synthetic {
		dirs = map[string]bool{}
		for f := range p.members[ci] {
			dirs[dirOf(p.files[f].Path)] = true
		}
	}
	out := map[string]bool{}
	add := func(pk *pkgJSON) {
		if pk == nil {
			return
		}
		for d := range pk.deps {
			if strings.HasPrefix(d, "@types/") {
				out[d] = true
			}
		}
	}
	for dir := range dirs {
		for _, pk := range p.m.pkgs {
			if under(dir, pk.dir) {
				add(pk)
			}
		}
		for _, w := range p.m.workspaces {
			if w.kind != wsPNPM && under(dir, w.root) {
				for _, d := range w.members {
					add(p.m.pkgs[join(d, "package.json")])
				}
			}
		}
	}
	return out
}

// processModule is export name of Node.js's module node:process, which is the global process itself (its declaration is
// export = process): the module's value is that global, and an export of it (import { env }) the member of the global's
// value. ok is false for any other module, and for a name the type of process does not declare.
func (p *plan) processModule(path, name string) (exportTarget, bool) {
	if path != processModuleID || p.lang.std == nil {
		return exportTarget{}, false
	}
	if name == "export=" || name == "default" {
		return exportTarget{outcome: exExact, sym: globalSym(nodeProcess, spValue)}, true
	}
	const typ = "NodeJS.Process"
	ds := p.lang.std.types.decls[tname{pkg: "globalThis", recv: typ, name: name}]
	if len(ds) == 0 {
		return exportTarget{}, false
	}
	kind := model.SymField
	if ds[0].kind() == model.DeclCallable {
		kind = model.SymMethod
	}
	return exportTarget{outcome: exExact, sym: memberSym(kind, "globalThis", typ, name)}, true
}
