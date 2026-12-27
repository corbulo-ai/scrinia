package typescript

import (
	"path"
	"strings"
)

// replaced are the extensions TypeScript replaces on a specifier, with the candidates of each view in order.
var replaced = map[string]struct{ types, runtime []string }{
	".js":  {[]string{".ts", ".tsx", ".d.ts", ".js"}, []string{".ts", ".tsx", ".js"}},
	".jsx": {[]string{".tsx", ".d.ts", ".jsx"}, []string{".tsx", ".jsx"}},
	".mjs": {[]string{".mts", ".d.mts", ".mjs"}, []string{".mts", ".mjs"}},
	".cjs": {[]string{".cts", ".d.cts", ".cjs"}, []string{".cts", ".cjs"}},
}

// added are the extensions tried after an extensionless path, by view.
var added = map[view][]string{viewTypes: {".ts", ".tsx", ".d.ts", ".js", ".jsx"}, viewRuntime: {".ts", ".tsx", ".js", ".jsx"}}

// typedExts are extensions TypeScript loads as they are written.
var typedExts = []string{".d.ts", ".d.mts", ".d.cts", ".ts", ".tsx", ".mts", ".cts"}

// candidates are the files a path may name in a view: its extension replaced, or extensions added; a
// declaration file is never a run-time candidate.
func candidates(p string, v view, addExts bool) []string {
	for _, e := range typedExts {
		if strings.HasSuffix(p, e) {
			if v == viewRuntime && strings.Contains(e, ".d.") {
				return nil
			}
			return []string{p}
		}
	}
	ext := path.Ext(p)
	if r, ok := replaced[ext]; ok {
		list := r.types
		if v == viewRuntime {
			list = r.runtime
		}
		stem := strings.TrimSuffix(p, ext)
		out := make([]string, 0, len(list))
		for _, e := range list {
			out = append(out, stem+e)
		}
		return out
	}
	if !addExts {
		return nil
	}
	out := make([]string, 0, len(added[v]))
	for _, e := range added[v] {
		out = append(out, p+e)
	}
	return out
}

// loadFile finds the file a path names (TypeScript's loadModuleFromFile); extensions are added to a path without
// a known one.
func (r *resolver) loadFile(p string, v view, method string) (*hit, *miss) {
	for _, c := range candidates(p, v, true) {
		if r.m.sources[c] {
			return &hit{path: c, method: method}, nil
		}
	}
	return nil, missing("no file " + p)
}

// loadAs finds a file or, when dirs is set, a directory's package entry or index (TypeScript's
// nodeLoadModuleByRelativeName).
func (r *resolver) loadAs(p string, v view, dirs bool, method string) (*hit, *miss) {
	if p == "" {
		return nil, missing("the path leaves the checkout")
	}
	for _, c := range candidates(p, v, dirs) {
		if r.m.sources[c] {
			return &hit{path: c, method: method}, nil
		}
	}
	if !dirs {
		return nil, missing("no file " + p + " (ES module specifiers name a file with its extension)")
	}
	return r.loadDir(p, v, method)
}

// loadDir loads a directory: its package.json types (type view) or main (a file, a directory's index, or the source of
// the build output it names), then its index.
func (r *resolver) loadDir(dir string, v view, method string) (*hit, *miss) {
	if pk := r.m.pkgAt(join(dir, "package.json")); pk != nil && pk.err == "" {
		fields := []struct{ name, val string }{{"main", pk.main}}
		if v == viewTypes {
			fields = []struct{ name, val string }{{"types", pk.types}, {"main", pk.main}}
		}
		for _, fl := range fields {
			if fl.val == "" {
				continue
			}
			fp := join(dir, fl.val)
			if h, _ := r.loadFile(fp, v, method); h != nil {
				h.key = fl.name
				return h, nil
			}
			if h, _ := r.loadIndex(fp, v, method); h != nil {
				h.key = fl.name
				return h, nil
			}
			if h, ok := r.m.built(fp, v); ok {
				h.method, h.key = method, fl.name
				return h, nil
			}
		}
	}
	return r.loadIndex(dir, v, method)
}

func (r *resolver) loadIndex(dir string, v view, method string) (*hit, *miss) {
	if h, _ := r.loadFile(join(dir, "index"), v, method); h != nil {
		return h, nil
	}
	return nil, missing("no file or directory index at " + dir)
}

// viaPaths applies "paths": the pattern with the longest prefix before its "*" (an exact pattern first), each of
// its substitutions in order. matched reports a pattern matched; a miss then lets resolution go on (TypeScript
// falls back to baseUrl and packages).
func (r *resolver) viaPaths(spec string, v view) (*hit, *miss, bool) {
	best, bestLen, star := -1, -1, ""
	for i, pm := range r.paths {
		pre, suf, wild := strings.Cut(pm.pattern, "*")
		switch {
		case !wild && pm.pattern == spec:
			best, bestLen, star = i, len(spec)+1, ""
		case wild && strings.HasPrefix(spec, pre) && strings.HasSuffix(spec, suf) && len(spec) >= len(pre)+len(suf) && len(pre) > bestLen:
			best, bestLen, star = i, len(pre), spec[len(pre):len(spec)-len(suf)]
		}
	}
	if best < 0 {
		return nil, nil, false
	}
	for _, t := range r.paths[best].targets {
		p := strings.Replace(t, "*", star, 1)
		if h, _ := r.loadAs(p, v, true, "paths"); h != nil {
			return h, nil, true
		}
	}
	for _, t := range r.paths[best].targets {
		if h, ok := r.m.built(strings.Replace(t, "*", star, 1), v); ok {
			h.method = "paths"
			return h, nil, true
		}
	}
	return nil, missing("paths " + r.paths[best].pattern + " names no file"), true
}

// classic is TypeScript's classic lookup of a bare specifier: the file in the importer's directory and each one
// above (no packages).
func (r *resolver) classic(dir, spec string, v view) (*hit, *miss) {
	for d := dir; ; d = dirOf(d) {
		if h, _ := r.loadFile(join(d, spec), v, "classic"); h != nil {
			return h, nil
		}
		if d == "." {
			return nil, missing("classic resolution finds no file " + spec + " in an enclosing directory (it reads no packages)")
		}
	}
}

// typeReference resolves /// <reference types="x" />: the @types package, else the package's own types.
// A library never provides the types of Node itself: the Standard types artifact declares them.
func (r *resolver) typeReference(file, name string) (*hit, *miss) {
	if pkg, sub := splitPackage(name); sub != "" && pkg != "node" {
		// a package's subpath ("vitest/globals"): resolved as an import of it in the type view, as TypeScript resolves
		// a type reference that names no package
		h, ms := r.library(file, fact{Form: formImportType, Spec: name}, viewTypes)
		if h == nil && ms == nil {
			ms = missing("no type package " + pkg + " in the checkout")
		}
		return h, ms
	}
	dir := dirOf(file)
	types := "@types/" + name
	if scope, rest, ok := strings.Cut(strings.TrimPrefix(name, "@"), "/"); ok && strings.HasPrefix(name, "@") {
		types = "@types/" + scope + "__" + rest
	}
	for _, pkg := range []string{types, name} {
		pd, ok := r.m.linkedPackage(dir, pkg)
		if !ok || r.m.lib.isRoot(pd) {
			if pd, ok = "", false; name != "node" {
				pd, ok = r.libraryDir(file, pkg)
			}
		}
		if ok {
			if h, _ := r.loadDir(pd, viewTypes, "reference"); h != nil {
				return h, nil
			}
		}
	}
	return nil, missing("no type package " + name + " in the checkout")
}
