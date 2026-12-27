package golang

import (
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// statedPackages is how many packages of a tree its own imports must name for them to state its import path. Read
// over the 607 modules of a module cache, whose go.mod says the path: one or two packages named a wrong path for
// 4 and 2 of them (a fork, a layout copied from a dependency), three for none.
const statedPackages = 3

// tree is a directory whose packages have the import paths Path, Path/<directory below it>, ….
type tree struct{ Dir, Path string }

// statedTrees reads the import paths of the packages outside every module from the imports of those packages (a
// repository of before Go modules: its place in GOPATH gave the path, and no file of it says so). A tree is at Dir
// with path Path when the packages at and below Dir import at least statedPackages packages Path/<rel> that are the
// directories Dir/<rel>, and none that is not. Of two that name a directory alike the one that explains more imports
// is kept, then the deeper; two that name one differently state nothing, and neither is kept.
func (p *plan) statedTrees() []tree {
	type evidence struct{ importer, ip string }
	var imports []evidence
	for d, files := range p.byDir {
		if p.mods.moduleOf(d) != nil || p.files[files[0]].Class == model.CodeClassVendored {
			continue
		}
		seen := map[string]bool{}
		for _, f := range files {
			for _, ip := range p.headers[f].Imports {
				if !seen[ip] && ip != "C" && ip != "unsafe" && !p.lang.std.IsStd(ip) && !p.declaredByModule(ip) {
					seen[ip] = true
					imports = append(imports, evidence{d, ip})
				}
			}
		}
	}
	lands := func(t tree, ip string) (string, bool) {
		rel, ok := strings.CutPrefix(ip, t.Path+"/")
		if !ok {
			return "", false
		}
		d := path.Join(t.Dir, rel)
		files := p.byDir[d]
		return rel, len(files) > 0 && p.mods.moduleOf(d) == nil && p.files[files[0]].Class != model.CodeClassVendored
	}
	named := map[tree]map[string]bool{} // the packages its imports name, relative to it
	explains := map[tree]int{}
	for _, e := range imports {
		for dir := e.importer; ; dir = path.Dir(dir) {
			for at := strings.LastIndexByte(e.ip, '/'); at > 0; at = strings.LastIndexByte(e.ip[:at], '/') {
				t := tree{dir, e.ip[:at]}
				if rel, ok := lands(t, e.ip); ok {
					if named[t] == nil {
						named[t] = map[string]bool{}
					}
					named[t][rel] = true
					explains[t]++
				}
			}
			if dir == "." || dir == "/" {
				break
			}
		}
	}
	for t, rels := range named {
		if len(rels) < statedPackages {
			delete(named, t)
		}
	}
	for _, e := range imports {
		for t := range named {
			if within(e.importer, t.Dir) && (e.ip == t.Path && len(p.byDir[t.Dir]) == 0 || strings.HasPrefix(e.ip, t.Path+"/")) {
				if _, ok := lands(t, e.ip); !ok {
					delete(named, t)
				}
			}
		}
	}
	all := make([]tree, 0, len(named))
	for t := range named {
		all = append(all, t)
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		switch {
		case explains[a] != explains[b]:
			return explains[a] > explains[b]
		case len(a.Dir) != len(b.Dir):
			return len(a.Dir) > len(b.Dir)
		}
		return a.Dir+"\x00"+a.Path < b.Dir+"\x00"+b.Path
	})
	differs := map[tree]bool{}
	for i, a := range all {
		for _, b := range all[i+1:] {
			if in, ok := a.pathOf(b.Dir); ok && in != b.Path {
				differs[a], differs[b] = true, true
			}
			if in, ok := b.pathOf(a.Dir); ok && in != a.Path {
				differs[a], differs[b] = true, true
			}
		}
	}
	var out []tree
	for _, t := range all {
		held := differs[t]
		for _, k := range out {
			held = held || within(t.Dir, k.Dir) || within(k.Dir, t.Dir)
		}
		if !held {
			out = append(out, t)
		}
	}
	return out
}

// declaredByModule reports whether a go.mod of the checkout declares the module of import path ip.
func (p *plan) declaredByModule(ip string) bool {
	for _, m := range p.mods.byDir {
		if m.Path != "" && within(ip, m.Path) {
			return true
		}
	}
	return false
}

// within reports whether slash path p is dir or below it ("." holds every path).
func within(p, dir string) bool { return dir == "." || p == dir || strings.HasPrefix(p, dir+"/") }

// pathOf is the import path of the package in dir, when the tree holds it.
func (t tree) pathOf(dir string) (string, bool) {
	switch {
	case dir == t.Dir:
		return t.Path, true
	case t.Dir == ".":
		return t.Path + "/" + dir, true
	case strings.HasPrefix(dir, t.Dir+"/"):
		return t.Path + strings.TrimPrefix(dir, t.Dir), true
	}
	return "", false
}

// statedPath is the import path of the package in dir, which no module holds: what its tree's imports state, else its
// directory.
func (p *plan) statedPath(dir string) string {
	for _, t := range p.stated {
		if ip, ok := t.pathOf(dir); ok {
			return ip
		}
	}
	return dir
}

// inStatedTree maps an import path to the directory of the tree whose imports state it.
func (p *plan) inStatedTree(ip string) (string, bool) {
	for _, t := range p.stated {
		if within(ip, t.Path) {
			return path.Join(t.Dir, strings.TrimPrefix(ip, t.Path)), true
		}
	}
	return "", false
}
