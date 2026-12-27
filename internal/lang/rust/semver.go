package rust

import (
	"fmt"
	"strconv"
	"strings"
)

// semVersion is a Cargo package version (SemVer 2.0): major.minor.patch, prerelease identifiers; build metadata is
// read and ignored, as Cargo ignores it for matching.
type semVersion struct {
	major, minor, patch uint64
	pre                 []string
}

// parseSemVersion reads a package version; anything else is an error (Cargo refuses such a [package] version).
func parseSemVersion(s string) (semVersion, error) {
	var v semVersion
	core, _, _ := strings.Cut(strings.TrimSpace(s), "+")
	core, pre, hasPre := strings.Cut(core, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("version %q is not major.minor.patch", s)
	}
	nums := [3]*uint64{&v.major, &v.minor, &v.patch}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return v, fmt.Errorf("version %q: %q is not a number", s, p)
		}
		*nums[i] = n
	}
	if hasPre {
		if pre == "" {
			return v, fmt.Errorf("version %q: empty prerelease", s)
		}
		v.pre = strings.Split(pre, ".")
	}
	return v, nil
}

// cmpVersion orders two versions by SemVer precedence: numbers, then a prerelease before its release, prerelease
// identifiers numerically when both are numbers, else lexically, a numeric one before an alphanumeric one, and a
// shorter list first when one is a prefix of the other.
func cmpVersion(a, b semVersion) int {
	for _, d := range [][2]uint64{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(a.pre) == 0 && len(b.pre) == 0:
		return 0
	case len(a.pre) == 0:
		return 1
	case len(b.pre) == 0:
		return -1
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		x, y := a.pre[i], b.pre[i]
		nx, ex := strconv.ParseUint(x, 10, 64)
		ny, ey := strconv.ParseUint(y, 10, 64)
		switch {
		case ex == nil && ey == nil && nx != ny:
			if nx < ny {
				return -1
			}
			return 1
		case ex == nil && ey != nil:
			return -1
		case ex != nil && ey == nil:
			return 1
		case x != y:
			return strings.Compare(x, y)
		}
	}
	switch {
	case len(a.pre) < len(b.pre):
		return -1
	case len(a.pre) > len(b.pre):
		return 1
	}
	return 0
}

// comparator is one bound of a requirement: op against a version (a partial version's missing parts are 0).
type comparator struct {
	op string // ">=", ">", "<", "<=", "="
	v  semVersion
}

// requirement is a Cargo version requirement: every comparator must hold. pres are the release triples whose
// prereleases it admits (a comparator with a prerelease admits that triple's prereleases, as the semver crate Cargo
// uses does).
type requirement struct {
	cs   []comparator
	pres [][3]uint64
}

// parseRequirement reads a Cargo dependency requirement (Cargo book, "Specifying Dependencies"): comma-separated
// comparators, each a caret (the default, `^1.2.3` or `1.2.3`), tilde (`~1.2`), exact (`=1.2.3`), comparison
// (`>`, `>=`, `<`, `<=`) or wildcard (`*`, `1.*`, `1.2.*`) requirement over a partial version. "" is `*`.
func parseRequirement(s string) (requirement, error) {
	var r requirement
	if strings.TrimSpace(s) == "" {
		return r, nil
	}
	for _, part := range strings.Split(s, ",") {
		cs, pre, err := parseComparator(strings.TrimSpace(part))
		if err != nil {
			return r, fmt.Errorf("requirement %q: %w", s, err)
		}
		r.cs = append(r.cs, cs...)
		if pre != nil {
			r.pres = append(r.pres, *pre)
		}
	}
	return r, nil
}

// partial is a version as a requirement writes it: major, then optionally minor and patch (or a wildcard).
type partial struct {
	n    [3]uint64
	set  int // how many of major, minor, patch are given (0 for "*")
	pre  []string
	wild bool // a wildcard stands where the parts end
}

func parsePartial(s string) (partial, error) {
	var p partial
	core, _, _ := strings.Cut(s, "+")
	core, pre, hasPre := strings.Cut(core, "-")
	if hasPre {
		p.pre = strings.Split(pre, ".")
	}
	for i, x := range strings.Split(core, ".") {
		if i > 2 {
			return p, fmt.Errorf("%q has more than three parts", s)
		}
		if x == "*" || x == "x" || x == "X" {
			p.wild = true
			continue
		}
		if p.wild {
			return p, fmt.Errorf("%q has a number after a wildcard", s)
		}
		n, err := strconv.ParseUint(x, 10, 64)
		if err != nil {
			return p, fmt.Errorf("%q: %q is not a number", s, x)
		}
		p.n[i], p.set = n, i+1
	}
	if p.pre != nil && p.set != 3 {
		return p, fmt.Errorf("%q: a prerelease needs major.minor.patch", s)
	}
	return p, nil
}

func (p partial) version(pre []string) semVersion {
	return semVersion{major: p.n[0], minor: p.n[1], patch: p.n[2], pre: pre}
}

// bump is the least version above every version the first k parts of p admit (k = 1: next major; 2: next minor;
// 3: next patch).
func (p partial) bump(k int) semVersion {
	v := p.version(nil)
	switch k {
	case 1:
		return semVersion{major: v.major + 1}
	case 2:
		return semVersion{major: v.major, minor: v.minor + 1}
	}
	return semVersion{major: v.major, minor: v.minor, patch: v.patch + 1}
}

// parseComparator reads one comparator into bounds, and the release triple whose prereleases it admits.
func parseComparator(s string) ([]comparator, *[3]uint64, error) {
	op := ""
	for _, o := range []string{">=", "<=", ">", "<", "=", "^", "~"} {
		if rest, ok := strings.CutPrefix(s, o); ok {
			op, s = o, strings.TrimSpace(rest)
			break
		}
	}
	p, err := parsePartial(s)
	if err != nil {
		return nil, nil, err
	}
	var pre *[3]uint64
	if p.pre != nil {
		pre = &[3]uint64{p.n[0], p.n[1], p.n[2]}
	}
	lo := comparator{">=", p.version(p.pre)}
	if p.set == 0 { // "*" (any op on a bare wildcard admits every release)
		return nil, pre, nil
	}
	if p.wild && op != "" && op != "=" && op != "^" && op != "~" {
		return nil, nil, fmt.Errorf("%q: a wildcard after %s", s, op)
	}
	switch op {
	case "", "^":
		if p.wild {
			return []comparator{lo, {"<", p.bump(p.set)}}, pre, nil
		}
		// the first non-zero part given is the one that may not change; all zeros: the last part given
		k := p.set
		for i := 0; i < p.set; i++ {
			if p.n[i] != 0 {
				k = i + 1
				break
			}
		}
		return []comparator{lo, {"<", p.bump(k)}}, pre, nil
	case "~":
		k := 2
		if p.set == 1 {
			k = 1
		}
		return []comparator{lo, {"<", p.bump(k)}}, pre, nil
	case "=":
		if p.set == 3 && !p.wild {
			return []comparator{{"=", p.version(p.pre)}}, pre, nil
		}
		return []comparator{lo, {"<", p.bump(p.set)}}, pre, nil
	case ">":
		if p.set == 3 {
			return []comparator{{">", p.version(p.pre)}}, pre, nil
		}
		return []comparator{{">=", p.bump(p.set)}}, pre, nil
	case ">=":
		return []comparator{lo}, pre, nil
	case "<":
		return []comparator{{"<", p.version(p.pre)}}, pre, nil
	case "<=":
		if p.set == 3 {
			return []comparator{{"<=", p.version(p.pre)}}, pre, nil
		}
		return []comparator{{"<", p.bump(p.set)}}, pre, nil
	}
	return nil, nil, fmt.Errorf("%q: unknown operator", s)
}

// matches reports whether v satisfies the requirement.
func (r requirement) matches(v semVersion) bool {
	if len(v.pre) > 0 {
		admitted := false
		for _, t := range r.pres {
			admitted = admitted || t == [3]uint64{v.major, v.minor, v.patch}
		}
		if !admitted {
			return false
		}
	}
	for _, c := range r.cs {
		d := cmpVersion(v, c.v)
		ok := false
		switch c.op {
		case "=":
			ok = d == 0
		case ">":
			ok = d > 0
		case ">=":
			ok = d >= 0
		case "<":
			ok = d < 0
		case "<=":
			ok = d <= 0
		}
		if !ok {
			return false
		}
	}
	return true
}
