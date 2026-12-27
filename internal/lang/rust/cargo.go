package rust

import (
	"bytes"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// group is the dependency table a requirement is declared in.
type group uint8

const (
	groupNormal group = iota + 1 // [dependencies]: every target
	groupDev                     // [dev-dependencies]: tests, benches, examples and the library's test build
	groupBuild                   // [build-dependencies]: the build script
)

// dep is one dependency requirement of a package, its workspace inheritance applied.
type dep struct {
	key      string // the name the manifest gives it (the extern crate name, with - read as _)
	pkgName  string // the package it names (`package = "…"`, else the key)
	group    group
	platform string // the [target.<platform>] it is declared under; "" for none
	spec     depSpec
	path     string // a path dependency's directory relative to the checkout; "" when none (or outside it)
	outside  bool   // a path dependency leaving the checkout
	inherits bool   // `workspace = true`
	// patch is the workspace root entry that replaces this dependency by the package in path; nil when none applies.
	patch *patchRule
}

// crateName is the name a package's or dependency's library is referred to in code: - becomes _.
func crateName(s string) string { return strings.ReplaceAll(s, "-", "_") }

// manifest is one Cargo.toml as read: a package (with its targets and dependencies), a workspace root, or both; or
// the error that makes Cargo refuse it.
type manifest struct {
	path, dir string
	file      manifestFile
	raw       []byte
	pkg       *packageTable // [package] or [project]; nil for a virtual manifest
	err       string        // why the manifest does not read: its units fail with ReasonConfiguration
}

// readManifest parses one Cargo.toml strictly: a TOML error or a value of the wrong shape is the manifest's error.
func readManifest(p string, raw []byte) *manifest {
	m := &manifest{path: p, dir: dirOf(p), raw: raw}
	if _, err := toml.NewDecoder(bytes.NewReader(raw)).Decode(&m.file); err != nil {
		m.err = fmt.Sprintf("%s: %v", p, err)
		return m
	}
	m.pkg = m.file.Package
	if m.pkg == nil {
		m.pkg = m.file.Project
	}
	if m.pkg != nil && m.pkg.Name == "" {
		m.err = fmt.Sprintf("%s: [package] has no name", p)
	}
	if m.pkg == nil && m.file.Workspace == nil {
		m.err = fmt.Sprintf("%s: neither [package] nor [workspace]", p)
	}
	return m
}

// deps returns the package's requirements with the workspace's inherited ones applied (ws nil: not in a
// workspace); a `workspace = true` naming no [workspace.dependencies] entry is the manifest's error.
func (m *manifest) deps(ws *manifest) ([]dep, error) {
	var out []dep
	add := func(tables depTables, platform string) error {
		for _, t := range []struct {
			deps map[string]depSpec
			g    group
		}{{tables.Dependencies, groupNormal}, {tables.DevDependencies, groupDev}, {tables.DevDependenciesLegacy, groupDev},
			{tables.BuildDependencies, groupBuild}, {tables.BuildDepsLegacy, groupBuild}} {
			for _, k := range sortedNames(t.deps) {
				d := dep{key: k, group: t.g, platform: platform, spec: t.deps[k]}
				if d.spec.Workspace {
					if ws == nil || ws.file.Workspace == nil {
						return fmt.Errorf("%s: dependency %s inherits from a workspace it is not in", m.path, k)
					}
					w, ok := ws.file.Workspace.Dependencies[k]
					if !ok {
						return fmt.Errorf("%s: dependency %s inherits, and [workspace.dependencies] has no %s", m.path, k, k)
					}
					d.inherits, d.spec = true, inherit(w, d.spec)
					if d.spec.Path != "" {
						d.path, d.outside = join(ws.dir, d.spec.Path)
					}
				} else if d.spec.Path != "" {
					d.path, d.outside = join(m.dir, d.spec.Path)
				}
				d.pkgName = k
				if d.spec.Package != "" {
					d.pkgName = d.spec.Package
				}
				out = append(out, d)
			}
		}
		return nil
	}
	if err := add(m.file.depTables, ""); err != nil {
		return nil, err
	}
	for _, pl := range sortedNames(m.file.Target) {
		if err := add(m.file.Target[pl], pl); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// inherit is a workspace dependency as a member inherits it: the member may add optional and features, and the default ones.
func inherit(w, member depSpec) depSpec {
	w.Optional = member.Optional
	w.Features = append(slices.Clip(w.Features), member.Features...)
	w.Bare = w.Bare && !member.usual // false of the member alone is not taken
	w.Workspace = false
	return w
}

// edition is the package's edition, inherited when it says so; absent, 2015 (Cargo's default). Cargo refuses a
// manifest that inherits it and is a member of no workspace ("current package believes it's in a workspace when
// it's not": a workspace root above it that does not list it gives it nothing), and one whose workspace states
// none ("`workspace.package.edition` was not defined"): each is the package's error, with that reason.
func (m *manifest) edition(ws *manifest) (string, error) {
	e := m.pkg.Edition
	switch {
	case !e.Set:
		return "2015", nil
	case !e.Workspace:
		return e.Value, nil
	case ws == nil:
		return "", fmt.Errorf("%s: edition inherits from a workspace, and the package is a member of no workspace", m.path)
	case ws.file.Workspace == nil || ws.file.Workspace.Package.Edition == "":
		return "", fmt.Errorf("%s: edition inherits, and workspace.package.edition is not defined in %s", m.path, ws.path)
	}
	return ws.file.Workspace.Package.Edition, nil
}

// version is the package's version ("" when it states none), inherited when it says so.
func (m *manifest) version(ws *manifest) (string, error) {
	v := m.pkg.Version
	switch {
	case !v.Set:
		return "", nil
	case !v.Workspace:
		return v.Value, nil
	case ws == nil:
		return "", fmt.Errorf("%s: version inherits from a workspace, and the package is a member of no workspace", m.path)
	case ws.file.Workspace == nil || ws.file.Workspace.Package.Version == "":
		return "", fmt.Errorf("%s: version inherits, and workspace.package.version is not defined in %s", m.path, ws.path)
	}
	return ws.file.Workspace.Package.Version, nil
}

// private reports a package marked not publishable.
func (m *manifest) private(ws *manifest) bool {
	p := m.pkg.Publish
	if p.Workspace && ws != nil && ws.file.Workspace != nil && ws.file.Workspace.Package.Publish != nil {
		return !*ws.file.Workspace.Package.Publish
	}
	return p.Private
}

// dirOf is a slash path's directory ("" for the checkout root).
func dirOf(p string) string {
	d := path.Dir(p)
	if d == "." {
		return ""
	}
	return d
}

// join joins a manifest-relative path to dir, reporting a path that leaves the checkout.
func join(dir, rel string) (string, bool) {
	if path.IsAbs(rel) {
		return rel, true
	}
	j := path.Clean(path.Join(dir, rel))
	if j == ".." || strings.HasPrefix(j, "../") {
		return j, true
	}
	if j == "." {
		return "", false
	}
	return j, false
}

// under reports whether p is dir or below it ("" is the checkout root).
func under(p, dir string) bool { return dir == "" || p == dir || strings.HasPrefix(p, dir+"/") }
