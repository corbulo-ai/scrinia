package solidity

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity/stubs"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Stub version selection: the version of a package a project selects, read from its
// npm lockfile (npm.go) or package.json, or from what is stated of the library directory (libraries.go), and the stub
// version its imports read.

// selection is the version of a package a project selects: from its lockfile (installed, exact) or its
// package.json (as written: an exact version, or a ^ or ~ range's base, which selects no one version); of a library
// of a library directory, the version it states or its lock's tag names.
type selection struct {
	version string
	ver     semver // version, parsed
	exact   bool
}

// selectStub is the stub version of package name a project's imports read, and how it stands to its selection;
// dir is the library directory the import path names it in, "" for a path that names the package (an npm package); in is
// the library the import is of, nil when none is known: an npm package's own version is the selection.
func (p *plan) selectStub(pr *project, name, dir string, in *mount) (*stubs.Package, uint8, selection) {
	vs := p.stubs.Versions(name)
	if len(vs) == 0 {
		return nil, 0, selection{}
	}
	sel, known := selection{}, false
	if in != nil && in.pin != nil && in.pin.Name == name {
		sel, known = pinned(*in.pin)
		known = known || in.pin.Version == "" // which version it is, nothing states: the project's own says nothing of it
	}
	if !known {
		sel = p.selection(pr, name, dir)
	}
	newest := vs[0]
	for _, v := range vs[1:] {
		if p.stubVer[v].compare(p.stubVer[newest]) > 0 {
			newest = v
		}
	}
	if sel.version == "" {
		return newest, store.StubOther, sel
	}
	var near *stubs.Package
	for _, v := range vs {
		if v.Version == sel.version {
			if sel.exact {
				return v, store.StubExact, sel
			}
			return v, store.StubSameMajor, sel
		}
		ver := p.stubVer[v]
		if ver.line() != sel.ver.line() {
			continue
		}
		// the nearest: the newest at or below the selection, else the oldest above it
		switch {
		case near == nil:
			near = v
		case ver.compare(sel.ver) <= 0 && (p.stubVer[near].compare(sel.ver) > 0 || ver.compare(p.stubVer[near]) > 0):
			near = v
		case ver.compare(sel.ver) > 0 && p.stubVer[near].compare(sel.ver) > 0 && ver.compare(p.stubVer[near]) < 0:
			near = v
		}
	}
	if near != nil {
		return near, store.StubSameMajor, sel
	}
	return newest, store.StubOther, sel
}

// selection reads the version of package name a project selects, once per project and package: a library's own for a
// path into a library directory of the project, whatever version the project's npm manifests give the package.
func (p *plan) selection(pr *project, name, dir string) selection {
	if dir != "" && pr.kind == projFoundry {
		return p.librarySelection(pr, dir)
	}
	k := pr.root + "\x00" + name
	if s, ok := p.selections[k]; ok {
		return s
	}
	s := p.readSelection(pr, name)
	p.selections[k] = s
	return s
}

func (p *plan) readSelection(pr *project, name string) selection {
	if pin, ok := p.lockedVersion(pr, name); ok {
		if s, ok := pinned(pin); ok {
			return s
		}
	}
	man := p.manifestIn(pr.root)
	if man == nil {
		return selection{}
	}
	w := man.ranges[name]
	if v, ok := parseVersion(w); ok {
		return selection{version: w, ver: v, exact: true}
	}
	if strings.HasPrefix(w, "^") || strings.HasPrefix(w, "~") {
		if v, ok := parseVersion(w[1:]); ok {
			return selection{version: w[1:], ver: v}
		}
	}
	return selection{}
}

// pinned is the version a lockfile installs, as a selection; ok is false for one that is no number.
func pinned(pin npm.Pin) (selection, bool) {
	ver, ok := parseVersion(pin.Version)
	if !ok {
		return selection{}, false
	}
	return selection{version: pin.Version, ver: ver, exact: true}, true
}

// readManifest reads a file of the checkout the language does not claim. Its content is in no unit's key: what a unit
// reads by it, the stub or library its imports lead to and how that stands to the version selected, is (outsideText).
// An absent file reads as absent; any other read error fails the plan.
func (p *plan) readManifest(fp string) ([]byte, bool) {
	if b, ok := p.manifests[fp]; ok {
		return b, b != nil
	}
	b, err := p.src.Read(fp)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		p.manifests[fp] = nil
		return nil, false
	case err != nil:
		p.fail(fmt.Errorf("reading %s: %w", fp, err))
		return nil, false
	}
	p.manifests[fp] = b
	return b, true
}

// semver is a version written as numbers (1.2.3, with an optional pre-release).
type semver struct {
	n   [3]int
	pre string
}

// parseVersion reads a version written as numbers; any other form (a range, a tag, a URL) is not one.
func parseVersion(v string) (semver, bool) {
	core, pre, _ := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	out := semver{pre: pre}
	for i, x := range parts {
		n, err := strconv.Atoi(x)
		if err != nil || n < 0 {
			return semver{}, false
		}
		out.n[i] = n
	}
	return out, true
}

// line is a version's major line as npm's caret reads it: its major number, or 0.<minor> below 1.
func (a semver) line() [2]int {
	if a.n[0] == 0 {
		return [2]int{0, a.n[1]}
	}
	return [2]int{a.n[0], -1}
}

// compare orders two versions numerically, a pre-release before its release.
func (a semver) compare(b semver) int {
	for i := range a.n {
		if a.n[i] != b.n[i] {
			if a.n[i] < b.n[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.pre == b.pre:
		return 0
	case a.pre == "":
		return 1
	case b.pre == "":
		return -1
	}
	return strings.Compare(a.pre, b.pre)
}
