package rust

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// patchRule is a workspace root's [patch] or [replace] entry that applies to one dependency.
type patchRule struct {
	root  *manifest // the workspace root manifest stating it
	table []string  // its key path in the manifest (["patch", "crates-io", "core"], ["replace", "core:0.3.1"])
	dir   string    // the directory of the package that replaces the dependency
}

// cratesIO is the default registry's [patch] key.
const cratesIO = "crates-io"

// applyPatches joins every dependency a workspace root's [patch.<source>] or [replace] replaces by a package of the
// checkout to that package, as a path dependency is (Cargo book, "Overriding Dependencies"). The roots that patch a
// package are the [workspace] manifests at or above it whose members include it, nearest first; the nearest root
// with an entry for the dependency's package and source decides. Cargo itself reads only the one root a package
// belongs to and refuses nested workspaces; a checkout that places a repository with its own workspace root under
// an outer root (several repositories side by side) gets this deterministic reading: inheritance (`workspace = true`)
// from the nearest root the package is a member of, patches from every root above it that lists it.
//
// An entry applies only as Cargo applies it: from the dependency's source (crates-io, its named registry or its
// git URL, compared canonically), naming the dependency's package (`package =` in the entry renames it), to a
// package whose own name is that and whose version satisfies the dependency's requirement. A `git =` entry replaces
// it with code outside the checkout: the dependency stays external, as before. A requirement that does not read is
// the package's error (Cargo refuses it), and so is a patching package whose version does not read.
func (p *plan) applyPatches() {
	for _, pk := range p.pkgs {
		if pk.err != "" {
			continue
		}
		roots := p.patchRoots(pk)
		for i := range pk.deps {
			d := &pk.deps[i]
			if d.spec.Path != "" {
				continue // already a package of the checkout (or a path outside it)
			}
			for _, root := range roots {
				r, decided, err := p.patchOf(root, d)
				if err != nil {
					pk.err = fmt.Sprintf("%s: dependency %s: %v", pk.m.path, d.key, err)
					break
				}
				if !decided {
					continue
				}
				if r != nil {
					d.patch, d.path, d.outside = r, r.dir, false
				}
				break
			}
		}
	}
}

// patchRoots are the workspace root manifests at or above pk whose members include it, nearest first.
func (p *plan) patchRoots(pk *pkg) []*manifest {
	var out []*manifest
	for dir := pk.m.dir; ; dir = dirOf(dir) {
		for _, m := range p.manifests {
			if m.dir == dir && m.err == "" && m.file.Workspace != nil && (m == pk.ws || p.members(m)[pk.m.dir]) &&
				(len(m.file.Patch) > 0 || len(m.file.Replace) > 0) {
				out = append(out, m)
			}
		}
		if dir == "" {
			return out
		}
	}
}

// patchOf finds root's entry for dependency d: decided is false when root has none for d's package and source.
// With one, the rule is nil when it does not apply (a git entry: code outside the checkout; a package that is not
// there, is named otherwise or whose version does not satisfy d's requirement).
func (p *plan) patchOf(root *manifest, d *dep) (r *patchRule, decided bool, err error) {
	src := depSource(d)
	for _, key := range sortedNames(root.file.Patch) {
		if sourceKey(key) != src {
			continue
		}
		entries := root.file.Patch[key]
		for _, name := range sortedNames(entries) {
			e := entries[name]
			pkgName := name
			if e.Package != "" {
				pkgName = e.Package
			}
			if pkgName != d.pkgName {
				continue
			}
			t, err := p.patchTo(root, e, d, "")
			if t != nil {
				t.table = []string{"patch", key, name}
			}
			return t, true, err
		}
	}
	for _, key := range sortedNames(root.file.Replace) {
		spec := key
		if i := strings.LastIndexByte(spec, '#'); i >= 0 {
			if sourceKey(spec[:i]) != src {
				continue
			}
			spec = spec[i+1:]
		} else if src != cratesIO {
			continue
		}
		name, version, ok := strings.Cut(spec, ":")
		if !ok || name != d.pkgName {
			continue
		}
		t, err := p.patchTo(root, root.file.Replace[key], d, version)
		if t != nil {
			t.table = []string{"replace", key}
		}
		return t, true, err
	}
	return nil, false, nil
}

// patchTo is entry e of root replacing d when it applies; exact is the version a [replace] key names ("" for a
// [patch] entry).
func (p *plan) patchTo(root *manifest, e depSpec, d *dep, exact string) (*patchRule, error) {
	if e.Path == "" {
		return nil, nil // a git or registry patch: code outside the checkout
	}
	dir, outside := join(root.dir, e.Path)
	target, ok := p.pkgByDir[dir]
	if outside || !ok || target.err != "" || target.name != d.pkgName || target.version == "" {
		return nil, nil
	}
	req, err := parseRequirement(d.spec.Version)
	if err != nil {
		return nil, err
	}
	v, err := parseSemVersion(target.version)
	if err != nil {
		return nil, fmt.Errorf("the package %s patches it with does not state a version Cargo reads: %w", target.m.path, err)
	}
	if !req.matches(v) || exact != "" && exact != target.version {
		return nil, nil
	}
	return &patchRule{root: root, dir: dir}, nil
}

// depSource is the [patch] key of the source a dependency is taken from: crates-io, its registry's name, or its
// git URL in canonical form.
func depSource(d *dep) string {
	switch {
	case d.spec.Git != "":
		return canonicalGit(d.spec.Git)
	case d.spec.Registry != "":
		return d.spec.Registry
	}
	return cratesIO
}

// sourceKey is a [patch] table's key as a source: a URL in canonical form, else the name.
func sourceKey(k string) string {
	if strings.Contains(k, "://") {
		if k == "https://github.com/rust-lang/crates.io-index" {
			return cratesIO
		}
		return canonicalGit(k)
	}
	return k
}

// canonicalGit is a git URL as Cargo compares sources: the host lower-cased, a trailing slash and ".git" dropped,
// without credentials.
func canonicalGit(s string) string {
	s = withheld.WithoutCredentials(s)
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git")
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}
