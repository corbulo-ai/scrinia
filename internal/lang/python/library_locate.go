package python

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Locating a library module: a dotted name to the one file (or foreign module, or namespace directory) of the one
// library that is that module.

// locate is library module name (dotted). A module no library holds is nil with no reason; one that is not
// located because two candidates stand for it (two libraries, two roots, two locked versions) is nil with
// Configuration.
func (x *registry) locate(name string) (*libModule, model.Reason) {
	if m, ok := x.mods[name]; ok {
		return m, x.why[name]
	}
	m, why := x.find(name)
	x.mods[name], x.why[name] = m, why
	return m, why
}

func (x *registry) find(name string) (*libModule, model.Reason) {
	parts := strings.Split(name, ".")
	for _, p := range parts {
		if p == "" {
			return nil, model.ReasonInvalid
		}
	}
	last := parts[len(parts)-1]
	if len(parts) > 1 {
		up, why := x.locate(strings.Join(parts[:len(parts)-1], "."))
		if up == nil || up.kind != modNamespace && !up.pkg {
			return nil, why
		}
		var ms []*libModule
		if up.held {
			ms = x.heldCandidates(up.lib, up.dir, last, name)
		} else {
			ms = x.checkoutCandidates(up.dir, last, name)
		}
		if len(ms) == 0 {
			return nil, model.ReasonInvalid
		}
		return ms[0], model.ReasonInvalid // below the top level a package comes before a module file of its name
	}
	// a library of the checkout comes before a held one
	var found []*libModule
	for _, root := range x.croots {
		found = append(found, x.checkoutCandidates(root, last, name)...)
	}
	if len(found) == 0 {
		held := x.heldTops[name]
		if x.twice[name] || len(held) > 1 {
			return nil, model.ReasonConfiguration
		}
		if len(held) == 1 {
			for _, root := range held[0].roots {
				found = append(found, x.heldCandidates(held[0], root, last, name)...)
			}
		}
	}
	switch len(found) {
	case 0:
		return nil, model.ReasonInvalid
	case 1:
		return found[0], model.ReasonInvalid
	}
	return nil, model.ReasonConfiguration // a module file and a package, or one under each root: never a pick
}

// moduleOfPath is the dotted name of the library module whose file's run path is p (a library unit's identity): the
// path below its library's module root, checked by locating the name back to the same file. ok false when p is no
// library module's file.
func (x *registry) moduleOfPath(p string) (name string, ok bool) {
	var roots []string // the directories p's module name may start below, in the run's paths
	for _, lb := range x.held {
		for _, r := range lb.roots {
			roots = append(roots, path.Join(lb.root, r))
		}
	}
	roots = append(roots, x.croots...)
	for _, root := range roots {
		rel := below(p, root)
		if root != "" && rel == p {
			continue
		}
		stem := strings.TrimSuffix(strings.TrimSuffix(rel, ".pyi"), ".py")
		if stem == rel {
			continue
		}
		name := strings.ReplaceAll(strings.TrimSuffix(stem, "/__init__"), "/", ".")
		if lm, _ := x.locate(name); lm != nil && lm.path == p {
			return name, true
		}
	}
	return "", false
}

// forms are the forms of module last among the names of a directory and of its subdirectory last, as Python's
// import finds one directory's: a package (a directory with __init__) and a module file (a .py, else a stub, else
// an extension module), else — where namespace — the bare directory.
func forms(names, sub map[string]bool, last string, source, namespace bool, mod func(kind modKind, file string, pkg bool) *libModule) []*libModule {
	var out []*libModule
	switch {
	case sub["__init__.py"]:
		out = append(out, mod(modSource, last+"/__init__.py", true))
	case sub["__init__.pyi"]:
		out = append(out, mod(modStub, last+"/__init__.pyi", true))
	}
	switch {
	case names[last+".py"]:
		out = append(out, mod(modSource, last+".py", false))
	case names[last+".pyi"]:
		out = append(out, mod(modStub, last+".pyi", false))
	default:
		for _, n := range sortedKeys(names) {
			if stem, ok := foreignStem(n, source); ok && stem == last {
				out = append(out, mod(modForeign, "", false))
				break
			}
		}
	}
	if len(out) == 0 && namespace && len(sub) > 0 {
		out = append(out, mod(modNamespace, "", false))
	}
	return out
}

// heldCandidates are the forms of module last (dotted name) in directory dir of held library lb.
func (x *registry) heldCandidates(lb *library, dir, last, name string) []*libModule {
	set := func(d string) map[string]bool {
		out := map[string]bool{}
		es, err := x.list(lb, d)
		if err != nil && x.err == nil {
			x.err = err
		}
		for _, e := range es {
			out[e.Name()] = true
		}
		return out
	}
	return forms(set(dir), set(path.Join(dir, last)), last, !lb.wheel, lb.wheel, func(kind modKind, file string, pkg bool) *libModule {
		m := &libModule{lib: lb, name: name, kind: kind, pkg: pkg, dir: path.Join(dir, last), held: true}
		if file != "" {
			m.rel = path.Join(dir, file)
			m.path = lb.root + "/" + m.rel
		}
		return m
	})
}

// checkoutCandidates are the forms of module last (dotted name) in checkout directory dir: a file of the checkout's
// library files, of its own library; a directory holding library files and no __init__ is a namespace package.
func (x *registry) checkoutCandidates(dir, last, name string) []*libModule {
	return forms(x.dirs[dir], x.dirs[path.Join(dir, last)], last, false, true, func(kind modKind, file string, pkg bool) *libModule {
		m := &libModule{name: name, kind: kind, pkg: pkg, dir: path.Join(dir, last)}
		if file != "" {
			m.path = path.Join(dir, file)
			m.lib = x.fileLib[m.path]
		}
		return m
	})
}
