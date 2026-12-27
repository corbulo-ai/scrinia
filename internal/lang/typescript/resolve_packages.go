package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// bare resolves a package specifier: the importer's own package by name (self-reference, through "exports"),
// then node_modules as the checkout's package links make it, nearest first, then library source (library_resolve.go).
func (r *resolver) bare(file string, f fact, v view) (*hit, *miss) {
	name, sub := splitPackage(f.Spec)
	pk := r.m.nearestPackage(file)
	if pk != nil && pk.err != "" {
		return nil, misconfigured(pk.err)
	}
	if r.alg != algNode10 && pk != nil && pk.name == name && pk.exports != nil {
		h, m := r.exports(pk, sub, r.conditionsFor(file, f, v), v)
		if h != nil {
			h.method = "self"
			return h, nil
		}
		if m.blocked {
			return nil, m
		}
	}
	dir := dirOf(file)
	pd, ok := r.m.linkedPackage(dir, name)
	if ok && !r.m.lib.isRoot(pd) {
		return r.loadPackage(pd, sub, file, f, v)
	}
	if !ok {
		if why, unknown := r.m.unknownLinks(dir); unknown {
			return nil, misconfigured(why)
		}
	}
	if h, m := r.library(file, f, v); h != nil || m != nil {
		return h, m
	}
	return nil, missing("package " + name + " is not in the checkout")
}

// loadPackage loads a package directory's entry or subpath: through "exports" when the algorithm reads it and the
// package has it (nothing else is then tried), else the subpath as a path, or the types/main fields and index.
func (r *resolver) loadPackage(pd, sub, file string, f fact, v view) (*hit, *miss) {
	pk := r.m.pkgAt(join(pd, "package.json"))
	if pk != nil && pk.err != "" {
		return nil, misconfigured(pk.err)
	}
	if pk != nil && pk.exports != nil && r.alg != algNode10 {
		h, m := r.exports(pk, sub, r.conditionsFor(file, f, v), v)
		if h != nil {
			h.method = "package"
		}
		return h, m
	}
	if pk != nil && v == viewTypes && pk.typesVersions != nil {
		if p, ok := typesVersionsPath(pk.typesVersions, sub); ok {
			if h, _ := r.loadAs(join(pd, p), v, true, "package"); h != nil {
				h.key = "typesVersions"
				return h, nil
			}
		}
	}
	if sub != "" {
		h, m := r.loadAs(join(pd, sub), v, true, "package")
		if h != nil {
			return h, nil
		}
		if h, ok := r.m.built(join(pd, sub), v); ok {
			h.method = "package"
			return h, nil
		}
		return nil, m
	}
	h, m := r.loadDir(pd, v, "package")
	if h == nil {
		return nil, missing("package at " + pd + ": " + m.detail)
	}
	return h, nil
}

// packageImports resolves a "#" specifier through the nearest package.json "imports".
func (r *resolver) packageImports(file string, f fact, v view) (*hit, *miss) {
	pk := r.m.nearestPackage(file)
	switch {
	case pk == nil:
		return nil, missing("no package.json declares imports")
	case pk.err != "":
		return nil, misconfigured(pk.err)
	case pk.imports == nil || pk.imports.Kind != npm.KindObject:
		return nil, missing(pk.path + " declares no imports")
	}
	h, m := r.matchMap(pk, pk.imports, f.Spec, r.conditionsFor(file, f, v), v)
	if h != nil {
		h.method = "imports"
	}
	return h, m
}

// exports resolves a package subpath through its "exports".
func (r *resolver) exports(pk *pkgJSON, sub string, conds []string, v view) (*hit, *miss) {
	key := "."
	if sub != "" {
		key = "./" + sub
	}
	e := pk.exports
	if e.Kind != npm.KindObject || !hasDotKeys(e) {
		if key != "." {
			return nil, missing(pk.path + " exports only its root")
		}
		return r.target(pk, e, "", conds, v, "")
	}
	return r.matchMap(pk, e, key, conds, v)
}

func hasDotKeys(o *npm.Value) bool {
	for _, k := range o.Keys {
		if strings.HasPrefix(k, ".") {
			return true
		}
	}
	return false
}

// matchMap matches a key of an exports or imports map: the key itself, else the pattern with the longest prefix
// before its "*" (Node's PATTERN_KEY_COMPARE), else a folder mapping ending in "/".
func (r *resolver) matchMap(pk *pkgJSON, m *npm.Value, key string, conds []string, v view) (*hit, *miss) {
	if t, ok := m.Get(key); ok && !strings.Contains(key, "*") {
		return r.target(pk, t, "", conds, v, "")
	}
	best, star := -1, ""
	for i, k := range m.Keys {
		pre, suf, wild := strings.Cut(k, "*")
		if !wild || !strings.HasPrefix(key, pre) || len(key) < len(pre)+len(suf) || !strings.HasSuffix(key, suf) {
			continue
		}
		if best < 0 || patternBefore(k, m.Keys[best]) {
			best, star = i, key[len(pre):len(key)-len(suf)]
		}
	}
	if best >= 0 {
		return r.target(pk, m.Vals[best], star, conds, v, "")
	}
	for i, k := range m.Keys {
		if strings.HasSuffix(k, "/") && strings.HasPrefix(key, k) {
			return r.target(pk, m.Vals[i], "", conds, v, strings.TrimPrefix(key, k))
		}
	}
	return nil, missing(pk.path + " does not export " + key)
}

// patternBefore orders pattern keys as Node does: the longer prefix before "*" first, then the longer key.
func patternBefore(a, b string) bool {
	pa, pb := strings.Index(a, "*"), strings.Index(b, "*")
	if pa != pb {
		return pa > pb
	}
	return len(a) > len(b)
}

// target resolves an exports or imports target: a string (with the pattern match and folder rest substituted), an
// array (its first entry that resolves), conditions in key order (one that does not resolve falls through to the
// next matching, as TypeScript does), null (blocked: resolution stops).
func (r *resolver) target(pk *pkgJSON, t *npm.Value, star string, conds []string, v view, rest string) (*hit, *miss) {
	switch t.Kind {
	case npm.KindNull:
		return nil, &miss{reason: model.ReasonMissingDependency, detail: pk.path + " blocks it (null)", blocked: true}
	case npm.KindString:
		if !strings.HasPrefix(t.Str, "./") {
			return nil, missing(pk.path + ": target " + t.Str + " is not relative to the package")
		}
		p := join(pk.dir, strings.ReplaceAll(t.Str, "*", star)+rest)
		if p == "" || !under(p, pk.dir) {
			return nil, missing(pk.path + ": target leaves the package")
		}
		if under(r.out.config, pk.dir) { // TypeScript maps the importing configuration's own output before any file
			if h, ok := r.out.source(r.m, p); ok {
				return h, nil
			}
		}
		for _, c := range candidates(p, v, false) {
			if r.m.sources[c] {
				return &hit{path: c}, nil
			}
		}
		if h, ok := r.m.built(p, v); ok {
			return h, nil
		}
		return nil, missing("no file " + p)
	case npm.KindArray:
		for _, it := range t.Items {
			if h, m := r.target(pk, it, star, conds, v, rest); h != nil || m.blocked {
				return h, m
			}
		}
		return nil, missing(pk.path + ": no entry of the target array resolves")
	case npm.KindObject:
		for i, k := range t.Keys {
			if k != "default" && !contains(conds, k) {
				continue
			}
			h, m := r.target(pk, t.Vals[i], star, conds, v, rest)
			if h != nil {
				if h.key == "" {
					h.key = k
				}
				return h, nil
			}
			if m.blocked {
				return nil, m
			}
		}
		return nil, missing(pk.path + ": no condition matches")
	}
	return nil, missing(pk.path + ": an invalid target")
}

func contains(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}
