package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// libraryDir is the library package directory providing package name to file: the package of the nearest
// node_modules tree of the checkout above the file, else the held source of the version the importer's lockfile
// installs — the repository package's pin for a file of the repository or of a checkout library, the installed
// copy's own dependency for a file of a held package. ok is false when no library provides it. A package's real
// source is read whenever it is in the checkout or held: the stub artifact serves a package only when neither is
// (resolver.stubbed, on an unresolved specifier).
func (r *resolver) libraryDir(file, name string) (string, bool) {
	m := r.m
	if pd, ok := m.linkedPackage(dirOf(file), name); ok && m.lib.isRoot(pd) {
		return pd, true
	}
	var at npm.Pin
	var ok bool
	if from := m.lib.heldPackage(file); from != nil {
		rng := ""
		if pk := m.pkgAt(join(from.root, "package.json")); pk != nil {
			rng = pk.deps[name]
		}
		at, ok = from.at.Dependency(name, rng)
	} else if pk := m.nearestPackage(file); pk != nil && pk.err == "" {
		at, ok = m.locks.Pinned(pk.dir, name, pk.deps[name])
	}
	if !ok {
		return "", false
	}
	lp := m.lib.hold(m, at)
	if m.lib.heldPackage(file) == nil || isDeclarationFile(file) {
		// a repository file imports it, or a held package's declaration file does (lang.LibraryPlanner): the types a
		// declaration names from another package are part of the called part — @types/express's Router returns
		// core.Router of @types/express-serve-static-core, without which a router's methods are untyped
		// (finos/git-proxy) — while a held package's code importing another is not followed
		m.lib.planned.Direct(npm.Ecosystem, at.Name, at.Version)
	}
	if lp == nil {
		return "", false
	}
	return lp.root, true
}

// typesPackage is the name of the package holding the declarations of package name when it ships none: @types/name,
// a scoped package's scope and name joined by "__". "" for a types package itself.
func typesPackage(name string) string {
	if strings.HasPrefix(name, "@types/") {
		return ""
	}
	if scope, rest, ok := strings.Cut(strings.TrimPrefix(name, "@"), "/"); ok && strings.HasPrefix(name, "@") {
		return "@types/" + scope + "__" + rest
	}
	return "@types/" + name
}

// library resolves a package specifier into library source, as TypeScript resolves into node_modules: the package's
// own entry or subpath; in the type view, when that is no declaration file, the declarations of its types package.
// Both nil when no library provides the package.
func (r *resolver) library(file string, f fact, v view) (*hit, *miss) {
	name, sub := splitPackage(f.Spec)
	var h *hit
	var ms *miss
	if pd, ok := r.libraryDir(file, name); ok {
		h, ms = r.loadPackage(pd, sub, file, f, v)
	}
	if v != viewTypes || (h != nil && isDeclarationFile(h.path)) {
		return h, ms
	}
	if tn := typesPackage(name); tn != "" {
		if pd, ok := r.libraryDir(file, tn); ok {
			if th, _ := r.loadPackage(pd, sub, file, f, v); th != nil && isDeclarationFile(th.path) {
				return th, nil
			}
		}
	}
	return h, ms
}

// isDeclarationFile reports a declaration file's path.
func isDeclarationFile(p string) bool {
	d, _, ok := dialectOf(p)
	return ok && d == DialectDeclaration
}

// heldPackage is the held package file p belongs to (nil for a file of the checkout).
func (x *libraries) heldPackage(p string) *libPackage {
	f := x.files[p]
	if f == nil || f.disk == "" {
		return nil
	}
	for d := dirOf(p); d != "."; d = dirOf(d) {
		if lp := x.roots[d]; lp != nil && lp.held {
			return lp
		}
	}
	return nil
}
