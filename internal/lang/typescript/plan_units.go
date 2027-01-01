package typescript

import (
	"sort"
	"strings"
)

// node is one file in one configuration: a vertex of the import graph.
type node struct{ config, file int }

// unit is one resolve unit: a strongly connected component of one configuration's import graph.
type unit struct {
	name       string // "<first member> [<configuration>]"
	config     int
	files      []int // members in path order
	importPath string
	deps       []int // units its members' dependencies reach, in order
	cost       int64 // bytes of its members' source
}

// edges returns a node's successors: every file its dependencies reach, in its own configuration, or in the
// referenced project that compiles it.
func (p *plan) edges(n node) []node {
	out, seen := p.importEdges(n)
	add := func(w node) {
		if !seen[w] && w != n {
			seen[w] = true
			out = append(out, w)
		}
	}
	for _, w := range p.declarers(n) {
		add(w)
	}
	// A library file's declarations name the declarations of the library files it imports (a class's base, a
	// parameter's type, a re-exported interface), and typing a body against them reads those too: every library file
	// reached through library files is a dependency, as the stub artifact's one index of every package it holds is.
	for i := 0; i < len(out); i++ {
		if !p.isLibrary(out[i].file) {
			continue
		}
		more, _ := p.importEdges(out[i])
		for _, w := range more {
			if p.isLibrary(w.file) {
				add(w)
			}
		}
	}
	// every file of a configuration sees its global types: a script declaring one is a
	// dependency of every module, whose body typing merges its declarations; a script depends on no other script
	for _, t := range p.globalTypeFiles(n.config, p.isScript(n.file)) {
		add(node{n.config, t})
	}
	sort.Slice(out, func(i, j int) bool { return nodeLess(out[i], out[j]) })
	return out
}

// exportOf is one export name of a module of a program (allNames: every one).
type exportOf struct {
	at   node
	name string
}

// declarers are the modules that declare what n's bodies are typed by though n does not name them: the repository modules
// declaring the names n imports, where the module it names only passes them on (reexports: a package's index.ts), and
// those declaring the types their signatures are written with, and those of these in turn. A handler typed by
// endpoint(path, (ctx: { context: Context }) => …) reads ctx.context.store by Context's module and Store's.
func (p *plan) declarers(n node) []node {
	h := p.headers[n.file]
	if h == nil || p.isLibrary(n.file) {
		return nil
	}
	var out []node
	found, seen := map[node]bool{}, map[exportOf]bool{}
	var queue []exportOf // declarations by their name in their module
	take := func(k int, name string) {
		for _, to := range p.imported(n, k, name) {
			for _, d := range p.declarersOf(to) {
				if !found[d.at] {
					found[d.at] = true
					out = append(out, d.at)
				}
				if name != allNames && d.name != "" && !seen[d] {
					seen[d] = true
					queue = append(queue, d)
				}
			}
		}
	}
	for k, fc := range h.Facts {
		if fc.Form == formExport || fc.Form == formExportType {
			continue // passed on: no body of n names it
		}
		for _, bd := range fc.Bindings {
			take(k, bd.Imported)
		}
	}
	for _, u := range h.Types {
		for _, name := range u.Names { // a name a declare global block declares is imported nowhere
			for _, d := range p.globalNamed(n, name) {
				if !found[d.at] {
					found[d.at] = true
					out = append(out, d.at)
				}
				if !seen[d] {
					seen[d] = true
					queue = append(queue, d)
				}
			}
		}
	}
	for len(queue) > 0 {
		e := queue[0]
		queue = queue[1:]
		for _, d := range p.namedTypes(e) {
			if !found[d.at] {
				found[d.at] = true
				out = append(out, d.at)
			}
			if d.name != "" && !seen[d] {
				seen[d] = true
				queue = append(queue, d)
			}
		}
	}
	return out
}

// namedTypes are the declarations the types of declaration e's signature name, found once per declaration: the
// module's own by their name, an imported one where it is declared, a library's by its file alone (no name: what a
// library file reaches is its own, edges).
func (p *plan) namedTypes(e exportOf) []exportOf {
	if out, known := p.typeNames[e]; known {
		return out
	}
	var out []exportOf
	h := p.headers[e.at.file]
	own := map[string]bool{}
	for _, u := range h.Types {
		own[u.Of] = true
	}
	for _, u := range h.Types {
		if u.Of != e.name {
			continue
		}
		for _, name := range u.Names {
			first, rest, dotted := strings.Cut(name, ".")
			if own[first] {
				out = append(out, exportOf{e.at, first})
				continue
			}
			if own[globalUse+first] {
				out = append(out, exportOf{e.at, globalUse + first})
				continue
			}
			out = append(out, p.globalNamed(e.at, name)...)
			for k, fc := range h.Facts {
				if fc.Form == formExport || fc.Form == formExportType || fc.Ambient {
					continue
				}
				for _, bd := range fc.Bindings {
					if bd.Local != first {
						continue
					}
					imported := bd.Imported
					if imported == "*" || imported == "module" {
						if !dotted {
							continue
						}
						imported, _, _ = strings.Cut(rest, ".")
					}
					for _, to := range p.imported(e.at, k, imported) {
						out = append(out, p.declarersOf(to)...)
					}
					for _, a := range p.res[e.at.config][e.at.file][k].alts {
						if to, ok := p.nodeOf(e.at.config, a.path); ok && p.isLibrary(to.file) {
							out = append(out, exportOf{at: to})
						}
					}
				}
			}
		}
	}
	p.typeNames[e] = out
	return out
}

// globalNamed are the declarations in the declare global blocks of n's program of the type that name, written in n, names: none for
// a name n declares or imports.
func (p *plan) globalNamed(n node, name string) []exportOf {
	first, _, _ := strings.Cut(name, ".")
	if n.config >= len(p.ambient) || p.ambient[n.config] == nil || len(p.ambient[n.config].globals[first]) == 0 {
		return nil
	}
	h := p.headers[n.file]
	for _, u := range h.Types {
		if u.Of == first {
			return nil
		}
	}
	for _, fc := range h.Facts {
		for _, bd := range fc.Bindings {
			if bd.Local == first {
				return nil
			}
		}
	}
	var out []exportOf
	for _, r := range p.ambient[n.config].globals[first] {
		if t, ok := p.byPath[r.file]; ok && r.recv == "global" && t != n.file && p.headers[t] != nil {
			out = append(out, exportOf{node{n.config, t}, globalUse + first})
		}
	}
	return out
}

// imported are the repository modules import fact k of n names, each with the name taken from it.
func (p *plan) imported(n node, k int, name string) []exportOf {
	var out []exportOf
	for _, a := range p.res[n.config][n.file][k].alts {
		if to, ok := p.nodeOf(n.config, a.path); ok && !p.isLibrary(to.file) && p.headers[to.file] != nil {
			out = append(out, exportOf{to, name})
		}
	}
	return out
}

// declarersOf are the declarations e's re-exports lead to, each by its module, e's own included, and its name there, found
// once per export: a repository's index module is imported by many files.
func (p *plan) declarersOf(e exportOf) []exportOf {
	if out, known := p.declared[e]; known {
		return out
	}
	queue, seen, found := []exportOf{e}, map[exportOf]bool{e: true}, map[exportOf]bool{}
	var out []exportOf
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		h := p.headers[it.at.file]
		for _, x := range h.Exports {
			if it.name != allNames && x.Name != it.name {
				continue
			}
			d := exportOf{it.at, x.Name}
			if local, ok := strings.CutPrefix(x.Kind, "local:"); ok {
				d.name = local
			}
			if !found[d] {
				found[d] = true
				out = append(out, d)
			}
		}
		reexports(h, it.name, func(k int, name string) {
			for _, a := range p.res[it.at.config][it.at.file][k].alts { // a library's, by its file alone, as in namedTypes
				if to, ok := p.nodeOf(it.at.config, a.path); ok && p.isLibrary(to.file) && !found[exportOf{at: to}] {
					found[exportOf{at: to}] = true
					out = append(out, exportOf{at: to})
				}
			}
			for _, to := range p.imported(it.at, k, name) {
				if !seen[to] {
					seen[to] = true
					queue = append(queue, to)
				}
			}
		})
	}
	p.declared[e] = out
	return out
}

// nodeOf is the node an import under configuration ci of the file at path names: in ci's program, or in the referenced
// project that compiles it.
func (p *plan) nodeOf(ci int, path string) (node, bool) {
	t, ok := p.byPath[path]
	if !ok {
		return node{}, false
	}
	if _, member := p.members[ci][t]; member {
		return node{ci, t}, true
	}
	cj, found := p.referencedOwner(ci, t)
	return node{cj, t}, found
}

// importEdges are the files n's resolved imports and references name, unsorted, with the set of them.
func (p *plan) importEdges(n node) (out []node, seen map[node]bool) {
	seen = map[node]bool{}
	for _, o := range p.res[n.config][n.file] {
		for _, a := range o.alts {
			to, ok := p.nodeOf(n.config, a.path)
			if ok && !seen[to] {
				seen[to] = true
				out = append(out, to)
			}
		}
	}
	return out, seen
}

// globalTypeFiles are the member files of configuration ci that declare a global (a script's top-level declarations,
// tenv.globals: a declare global inside a module is a dependency of the files whose
// signatures name what it declares, globalNamed), in file order: the global
// dependencies of a module (none of a script), whose body typing reads the declaration a global's type names — a
// global interface, or the namespace typing a global value (@types/jest's `declare const expect: jest.Expect`, the
// script declaring both). A repository script that itself imports or references a file (a /// reference to a
// package's declarations) is not one: an edge to it could close a cycle through that file. A library script is one
// all the same: what a library file reaches is library code, which reaches no module of the repository.
func (p *plan) globalTypeFiles(ci int, script bool) []int {
	if script || ci >= len(p.ambient) || p.ambient[ci] == nil {
		return nil
	}
	set := map[int]bool{}
	for _, refs := range p.ambient[ci].globals {
		for _, r := range refs {
			if t, ok := p.byPath[r.file]; ok {
				if _, member := p.members[ci][t]; member && r.recv == "" && p.isScript(t) && (p.isLibrary(t) || p.leaf(node{ci, t})) {
					set[t] = true
				}
			}
		}
	}
	return sortedInts(set)
}

func nodeLess(a, b node) bool {
	if a.config != b.config {
		return a.config < b.config
	}
	return a.file < b.file
}

// referencedOwner is the referenced project whose include selects t.
func (p *plan) referencedOwner(ci, t int) (int, bool) {
	for cj := range p.configs {
		if h, ok := p.members[cj][t]; ok && h == howInclude && cj != ci {
			return cj, true
		}
	}
	return 0, false
}

// buildUnits finds the strongly connected components (Tarjan, from the nodes in configuration and path order) and
// makes each one a unit; Tarjan completes a component after every component it reaches, so units come in
// dependency order.
func (p *plan) buildUnits() {
	var nodes []node
	for ci := range p.configs {
		files := make([]int, 0, len(p.members[ci]))
		for f := range p.members[ci] {
			files = append(files, f)
		}
		sort.Ints(files)
		for _, f := range files {
			nodes = append(nodes, node{ci, f})
		}
	}
	index, low := map[node]int{}, map[node]int{}
	onStack := map[node]bool{}
	var stack []node
	next := 0
	var strong func(v node)
	strong = func(v node) {
		index[v], low[v] = next, next
		next++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range p.edges(v) {
			if _, seen := index[w]; !seen {
				strong(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		var comp []node
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			comp = append(comp, w)
			if w == v {
				break
			}
		}
		p.addUnit(comp)
	}
	for _, v := range nodes {
		if _, seen := index[v]; !seen {
			strong(v)
		}
	}
	for i, u := range p.units {
		deps := map[int]bool{}
		for _, f := range u.files {
			for _, w := range p.edges(node{u.config, f}) {
				if d := p.unitOf[[2]int{w.config, w.file}]; d != i {
					deps[d] = true
				}
			}
		}
		u.deps = sortedInts(deps)
	}
}

func (p *plan) addUnit(comp []node) {
	u := &unit{config: comp[0].config}
	for _, n := range comp {
		u.files = append(u.files, n.file)
	}
	sort.Slice(u.files, func(i, j int) bool { return p.files[u.files[i]].Path < p.files[u.files[j]].Path })
	u.importPath = p.files[u.files[0]].Path
	u.name = u.importPath + " [" + p.configs[u.config].label + "]"
	for _, f := range u.files {
		u.cost += p.files[f].Size
		p.unitOf[[2]int{u.config, f}] = len(p.units)
	}
	p.units = append(p.units, u)
}

// leaf reports whether file n resolves no import or reference to a file of the program.
func (p *plan) leaf(n node) bool {
	out, _ := p.importEdges(n)
	return len(out) == 0
}
