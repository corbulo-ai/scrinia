package golang

import (
	"fmt"
	"go/build/constraint"
	"go/version"
	"path"
	"sort"
	"strings"
)

// unixOS are the GOOS values the "unix" build tag selects (the go command's rule).
var unixOS = map[string]bool{"aix": true, "android": true, "darwin": true, "dragonfly": true, "freebsd": true,
	"hurd": true, "illumos": true, "ios": true, "linux": true, "netbsd": true, "openbsd": true, "solaris": true}

// osImplies are the GOOS values that also satisfy another GOOS tag (the go command's rule).
var osImplies = map[string]string{"android": "linux", "illumos": "solaris", "ios": "darwin"}

// Config is one build configuration: the target platform, cgo, and the custom tags set. The Go version is the
// pinned toolchain's; release tags go1.N up to it hold.
type Config struct {
	GOOS   string   // target operating system
	GOARCH string   // target architecture
	Cgo    bool     // cgo enabled
	Tags   []string // custom tags set, sorted
}

// String is the configuration's name in unit names and keys: "linux/amd64", "linux/amd64,cgo,tag".
func (c Config) String() string {
	s := c.GOOS + "/" + c.GOARCH
	if c.Cgo {
		s += ",cgo"
	}
	for _, t := range c.Tags {
		s += "," + t
	}
	return s
}

// Platform is the configuration's GOOS/GOARCH.
func (c Config) Platform() string { return c.GOOS + "/" + c.GOARCH }

// tag reports whether a build tag holds under c for a toolchain of version goVersion.
func (c Config) tag(t, goVersion string) bool {
	switch {
	case t == c.GOOS || t == c.GOARCH:
		return true
	case t == "unix":
		return unixOS[c.GOOS]
	case osImplies[c.GOOS] == t:
		return true
	case t == "cgo":
		return c.Cgo
	case t == "gc":
		return true
	case strings.HasPrefix(t, "go1.") && version.IsValid(t):
		return version.Compare(t, goVersion) <= 0
	}
	i := sort.SearchStrings(c.Tags, t)
	return i < len(c.Tags) && c.Tags[i] == t
}

// facts are the build-relevant facts of one file, from its header and name.
type facts struct {
	Expr       string // the //go:build expression (or the +build lines), "" if none
	NameOS     string // GOOS from a _GOOS file-name suffix
	NameArch   string // GOARCH from a _GOARCH file-name suffix
	Cgo        bool   // imports "C"
	ExprBroken string // a constraint line that does not parse
}

// matches reports whether a file with these facts is built under c.
func (f facts) matches(c Config, goVersion string) bool {
	if f.NameOS != "" && !c.tag(f.NameOS, goVersion) {
		return false
	}
	if f.NameArch != "" && f.NameArch != c.GOARCH {
		return false
	}
	if f.Cgo && !c.Cgo {
		return false
	}
	if f.Expr == "" {
		return true
	}
	e, err := constraint.Parse("//go:build " + f.Expr)
	if err != nil {
		return false
	}
	return e.Eval(func(t string) bool { return c.tag(t, goVersion) })
}

// headerConstraint returns the build constraint of a file from the comment lines before its package clause: the
// //go:build line, or else the conjunction of its // +build lines (the go command's rule).
func headerConstraint(lines []string) (expr, broken string) {
	var plus []constraint.Expr
	for _, l := range lines {
		if !constraint.IsGoBuild(l) && !constraint.IsPlusBuild(l) {
			continue
		}
		e, err := constraint.Parse(l)
		if err != nil {
			return "", l
		}
		if constraint.IsGoBuild(l) {
			return e.String(), ""
		}
		plus = append(plus, e)
	}
	if len(plus) == 0 {
		return "", ""
	}
	e := plus[0]
	for _, x := range plus[1:] {
		e = &constraint.AndExpr{X: e, Y: x}
	}
	return e.String(), ""
}

// nameConstraint returns the GOOS and GOARCH a file name's _GOOS, _GOARCH or _GOOS_GOARCH suffix requires (the go
// command's rule: the suffix follows an underscore, and _test is stripped first).
func nameConstraint(file string, knownOS, knownArch map[string]bool) (goos, goarch string) {
	name := strings.TrimSuffix(path.Base(file), path.Ext(file))
	name = strings.TrimSuffix(name, "_test")
	i := strings.Index(name, "_")
	if i < 0 {
		return "", ""
	}
	parts := strings.Split(name[i:], "_")
	n := len(parts)
	if n >= 2 && knownOS[parts[n-2]] && knownArch[parts[n-1]] {
		return parts[n-2], parts[n-1]
	}
	if n >= 1 && knownOS[parts[n-1]] {
		return parts[n-1], ""
	}
	if n >= 1 && knownArch[parts[n-1]] {
		return "", parts[n-1]
	}
	return "", ""
}

// atoms returns the tags of an expression, sorted.
func atoms(expr string) ([]string, error) {
	if expr == "" {
		return nil, nil
	}
	e, err := constraint.Parse("//go:build " + expr)
	if err != nil {
		return nil, fmt.Errorf("parsing constraint %q: %w", expr, err)
	}
	set := map[string]bool{}
	var walk func(constraint.Expr)
	walk = func(e constraint.Expr) {
		switch e := e.(type) {
		case *constraint.TagExpr:
			set[e.Tag] = true
		case *constraint.NotExpr:
			walk(e.X)
		case *constraint.AndExpr:
			walk(e.X)
			walk(e.Y)
		case *constraint.OrExpr:
			walk(e.X)
			walk(e.Y)
		}
	}
	walk(e)
	out := make([]string, 0, len(set))
	for t := range set {
		out = append(out, t)
	}
	sort.Strings(out)
	return out, nil
}
