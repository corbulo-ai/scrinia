package rust

import (
	"fmt"
	"path"
	"sort"
	"strings"
)

// kind is a crate target's kind (Cargo book, "Cargo Targets").
type kind uint8

const (
	kindBuildScript kind = iota + 1 // build.rs: compiled and run before the package's other targets
	kindLib                         // the library
	kindLibTest                     // the library compiled for its unit tests (cfg(test))
	kindBin                         // a binary
	kindTest                        // an integration test
	kindBench                       // a benchmark
	kindExample                     // an example
)

var kindNames = map[kind]string{kindBuildScript: "build-script", kindLib: "lib", kindLibTest: "lib-test", kindBin: "bin",
	kindTest: "test", kindBench: "bench", kindExample: "example"}

// target is one crate target of a package: its kind, name and crate root.
type target struct {
	kind kind
	name string
	root string // the crate root file, relative to the checkout
	test bool   // for the library: whether its cfg(test) build exists (`test = false` turns it off)
}

// files is the set of source files of the checkout (the targets' candidates).
type files map[string]bool

// unread reports whether the checkout holds a file at a path that is no source file of the index: a symbolic link
// (links are not followed, model.SkipSymlink), which Cargo follows.
type unread func(path string) bool

// discover lists a package's targets: the tables written plus auto-discovery (Cargo book, "Target auto-discovery").
// A target whose root cannot be found is the manifest's error, as Cargo refuses it.
func (m *manifest) targets(edition string, src files, elsewhere unread, libOnly bool) ([]target, error) {
	pk, dir := m.pkg, m.dir
	rel := func(p string) string {
		j, _ := join(dir, p)
		return j
	}
	if libOnly {
		// shape generation reads a library's declarations only: its other targets (a published crate's benches and
		// tests are often not in the package) are not read
		return m.lib(edition, src, rel)
	}
	var out []target
	if b := pk.Build; !b.Off {
		switch {
		case b.Path != "":
			out = append(out, target{kind: kindBuildScript, name: "build-script", root: rel(b.Path)})
		case src[rel("build.rs")]:
			out = append(out, target{kind: kindBuildScript, name: "build-script", root: rel("build.rs")})
		case b.Set:
			return nil, fmt.Errorf("%s: build = true and there is no build.rs", m.path)
		}
	}
	lib, err := m.lib(edition, src, rel)
	if err != nil {
		return nil, err
	}
	out = append(out, lib...)
	for _, k := range []struct {
		kind   kind
		tables []targetTable
		auto   *bool
		dir    string
	}{{kindBin, m.file.Bin, pk.Autobins, "src/bin"}, {kindTest, m.file.Test, pk.Autotests, "tests"},
		{kindBench, m.file.Bench, pk.Autobenches, "benches"}, {kindExample, m.file.Example, pk.Autoexamples, "examples"}} {
		inferred := inferTargets(src, rel(k.dir))
		if k.kind == kindBin && src[rel("src/main.rs")] {
			inferred = append([]target{{name: pk.Name, root: rel("src/main.rs")}}, inferred...)
		}
		ts, err := m.merge(k.kind, k.tables, inferred, autoOn(k.auto, edition, len(k.tables)), src, elsewhere, rel, k.dir)
		if err != nil {
			return nil, err
		}
		out = append(out, ts...)
	}
	return out, nil
}

// lib is the library target: [lib] (path default src/lib.rs), or src/lib.rs by discovery.
func (m *manifest) lib(edition string, src files, rel func(string) string) ([]target, error) {
	pk := m.pkg
	t := m.file.Lib
	if t == nil {
		if !autoOn(pk.Autolib, edition, 0) || !src[rel("src/lib.rs")] {
			return nil, nil
		}
		return []target{{kind: kindLib, name: crateName(pk.Name), root: rel("src/lib.rs"), test: true}}, nil
	}
	root := rel("src/lib.rs")
	if t.Path != "" {
		root = rel(t.Path)
	}
	if !src[root] {
		return nil, fmt.Errorf("%s: the library's root %s does not exist", m.path, root)
	}
	name := crateName(pk.Name)
	if t.Name != "" {
		name = t.Name
	}
	return []target{{kind: kindLib, name: name, root: root, test: t.Test == nil || *t.Test}}, nil
}

// autoOn is whether discovery of a kind is on: the auto key when written; else on, except in edition 2015 when a
// target of the kind is written in the manifest.
func autoOn(auto *bool, edition string, written int) bool {
	if auto != nil {
		return *auto
	}
	return edition != "2015" || written == 0
}

// inferTargets finds dir/*.rs and dir/<name>/main.rs, by name.
func inferTargets(src files, dir string) []target {
	var out []target
	for p := range src {
		if !strings.HasPrefix(p, dir+"/") {
			continue
		}
		rest := strings.TrimPrefix(p, dir+"/")
		switch parts := strings.Split(rest, "/"); {
		case len(parts) == 1 && strings.HasSuffix(rest, ".rs"):
			out = append(out, target{name: strings.TrimSuffix(rest, ".rs"), root: p})
		case len(parts) == 2 && parts[1] == "main.rs":
			out = append(out, target{name: parts[0], root: p})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].root < out[j].root })
	return out
}

// merge joins the written tables of a kind with the discovered targets: a written target without a path takes the
// discovered one of its name (or the default dir/<name>.rs, dir/<name>/main.rs); with discovery on, every
// discovered target whose name and root no written target has is added.
func (m *manifest) merge(k kind, tables []targetTable, inferred []target, auto bool, src files, elsewhere unread,
	rel func(string) string, dir string) ([]target, error) {
	var out []target
	names, roots := map[string]bool{}, map[string]bool{}
	for _, t := range tables {
		if t.Name == "" {
			return nil, fmt.Errorf("%s: a [[%s]] table has no name", m.path, kindNames[k])
		}
		root := ""
		switch {
		case t.Path != "":
			root = rel(t.Path)
		default:
			for _, in := range inferred {
				if in.name == t.Name {
					root = in.root
				}
			}
			for _, c := range []string{dir + "/" + t.Name + ".rs", dir + "/" + t.Name + "/main.rs"} {
				if root == "" && src[rel(c)] {
					root = rel(c)
				}
			}
		}
		if root == "" || !src[root] {
			if root != "" && elsewhere(root) {
				// the checkout holds the root, but as no source file of the index (a symbolic link: links are not
				// followed, and the census records the link Symlink): the target has nothing of its own to index
				continue
			}
			if outOfScopeKinds[k] {
				// src holds the index's source files only: a bench, test or example whose root is not among them is
				// in a tree the repository's scope leaves out (benches/, tests/, examples/), and has nothing to index
				continue
			}
			return nil, fmt.Errorf("%s: %s target %s has no root file", m.path, kindNames[k], t.Name)
		}
		names[t.Name], roots[root] = true, true
		out = append(out, target{kind: k, name: t.Name, root: root})
	}
	if !auto {
		return out, nil
	}
	for _, in := range inferred {
		if names[in.name] || roots[in.root] {
			continue
		}
		names[in.name], roots[in.root] = true, true
		out = append(out, target{kind: k, name: in.name, root: in.root})
	}
	return out, nil
}

// outOfScopeKinds are the target kinds a repository's scope may leave out whole (their trees: benches/, tests/,
// examples/): a written one with no root among the index's source files is no target of the index, not the
// manifest's error (async-graphql's [[bench]] static_schema, benches/ stated as no production code).
var outOfScopeKinds = map[kind]bool{kindBench: true, kindTest: true, kindExample: true}

// stem is a path's file name without its extension.
func stem(p string) string { return strings.TrimSuffix(path.Base(p), path.Ext(p)) }
