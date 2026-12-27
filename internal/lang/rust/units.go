package rust

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// unit is one resolve unit: a crate target of a package (or a package Cargo refuses).
type unit struct {
	name    string // run name and stable label: <package>/lib, <package>/lib#test, <package>/bin/<name>, …
	id      string // the crate's identity (model.PackageID): the name without the test variant's suffix
	pkg     *pkg
	target  target
	members []member
	fails   []modFail
	deps    []int // units it compiles after, in order
	cost    int64
	err     string // why it fails: the package's manifest error, or a dependency cycle
}

// variant is the unit's variant in its publication record: "test" for the library's cfg(test) build.
func (u *unit) variant() string {
	if u.target.kind == kindLibTest {
		return "test"
	}
	return ""
}

// unitName is a target's unit name.
func unitName(base string, t target) string {
	switch t.kind {
	case kindLib:
		return base + "/lib"
	case kindLibTest:
		return base + "/lib#test"
	case kindBuildScript:
		return base + "/build-script"
	}
	return base + "/" + kindNames[t.kind] + "/" + t.name
}

// buildUnits makes the units in plan order — packages by manifest path; per package the build script, the library,
// its test build, then binaries, tests, benches and examples in the order the targets were listed — each with its
// module tree. A package Cargo refuses is one failing unit. The module trees are walked once every unit is made
// (expandTrees): each walk reads only its own unit and the plan's packages, so they run concurrently.
func (p *plan) buildUnits(lim *capacity.Limits) error {
	var walks []treeWalk
	for _, pk := range p.pkgs {
		if pk.err != "" {
			name := pk.m.path
			p.addUnit(&unit{name: name, id: name, pkg: pk, err: pk.err})
			continue
		}
		var ordered []target
		for _, k := range []kind{kindBuildScript, kindLib, kindBin, kindTest, kindBench, kindExample} {
			for _, t := range pk.targets {
				if t.kind != k {
					continue
				}
				ordered = append(ordered, t)
				if k == kindLib && t.test {
					ordered = append(ordered, target{kind: kindLibTest, name: t.name, root: t.root})
				}
			}
		}
		for _, t := range ordered {
			n := unitName(pk.base, t)
			u := &unit{name: n, id: n, pkg: pk, target: t}
			if t.kind == kindLibTest {
				u.id = unitName(pk.base, target{kind: kindLib})
			}
			root, ok := p.byPath[t.root]
			switch {
			case !ok:
				u.err = fmt.Sprintf("%s target %s: its root %s is not in the checkout", kindNames[t.kind], t.name, t.root)
			case p.header(root) == nil:
				u.err = fmt.Sprintf("%s target %s: its root %s does not parse: %s", kindNames[t.kind], t.name, t.root, p.failed[root])
			default:
				walks = append(walks, treeWalk{u: u, root: root})
			}
			if t.kind == kindLib {
				pk.lib = len(p.units)
			}
			p.addUnit(u)
		}
	}
	if p.lazy == nil {
		// the shape generator (lazy headers) walks each library's tree once, with its dependencies' macros, and
		// takes its members from that walk (walkShapes)
		if err := p.expandTrees(lim, walks); err != nil {
			return err
		}
	}
	for i, u := range p.units {
		for _, m := range u.members {
			u.cost += p.files[m.file].Size
		}
		u.deps = p.unitDeps(i)
	}
	return nil
}

// treeWalk is a unit whose module tree is walked from its root file.
type treeWalk struct {
	u    *unit
	root int
}

// expandTrees walks each unit's module tree from its root with the crate's own macros (a module may be declared by
// one), through the capacity fan-out under the resolve memory budget: a walk holds the parse estimate of its
// package's sources (every member it can reach is one of them, or few beside), and walks of independent units run at
// the run's width. Each walk's members and failures are its unit's alone, whatever the width.
func (p *plan) expandTrees(lim *capacity.Limits, walks []treeWalk) error {
	perByte := lim.Value(capacity.SyntaxTreeBytesPerSourceByte)
	units := make([]capacity.Unit, len(walks))
	for i, w := range walks {
		units[i] = capacity.Unit{Name: "module tree of " + w.u.name, Cost: p.packageBytes(w.u.pkg) * (1 + perByte)}
	}
	return capacity.Ordered(p.ctx, lim, capacity.ResolveMemory, "rust module trees", units, nil,
		func(ctx context.Context, i int) (*unitExp, error) {
			return p.expandUnit(ctx, walks[i].u, walks[i].root, nil)
		},
		func(i int, ux *unitExp) error {
			walks[i].u.members, walks[i].u.fails = ux.members, ux.fails
			return nil
		})
}

// packageBytes is the size of the source files in pk's directory and below.
func (p *plan) packageBytes(pk *pkg) int64 {
	dir := dirOf(pk.m.path)
	var n int64
	for i, f := range p.files {
		if p.isSourceIx(i) && (dir == "" || strings.HasPrefix(f.Path, dir+"/")) {
			n += f.Size
		}
	}
	return n
}

func (p *plan) addUnit(u *unit) {
	u.pkg.units = append(u.pkg.units, len(p.units))
	p.units = append(p.units, u)
}

// unitDeps are the units a unit compiles after (Cargo's unit graph): every target after its package's build script;
// every target but the library after the library; the library's path dependencies of the groups the target builds
// with (normal; plus dev for tests, benches, examples and the library's test build; build only for the script).
func (p *plan) unitDeps(i int) []int {
	u := p.units[i]
	if u.err != "" {
		return nil
	}
	pk := u.pkg
	set := map[int]bool{}
	k := u.target.kind
	for _, j := range pk.units {
		t := p.units[j].target.kind
		if t == kindBuildScript && k != kindBuildScript || t == kindLib && k != kindLib && k != kindBuildScript {
			set[j] = true
		}
	}
	for _, d := range pk.deps {
		if !builds(k, d.group) || d.path == "" || d.outside {
			continue
		}
		if dp, ok := p.pkgByDir[d.path]; ok && dp != pk && dp.lib >= 0 {
			set[dp.lib] = true
		}
	}
	delete(set, i)
	out := make([]int, 0, len(set))
	for j := range set {
		out = append(out, j)
	}
	sort.Ints(out)
	return out
}

// builds reports whether a target of kind k builds with dependencies of group g.
func builds(k kind, g group) bool {
	switch g {
	case groupBuild:
		return k == kindBuildScript
	case groupDev:
		return k == kindTest || k == kindBench || k == kindExample || k == kindLibTest
	case groupNormal:
		return k != kindBuildScript
	}
	return false
}

// order sorts the units so each follows its dependencies (Kahn's algorithm, ties in plan order). Units on a
// dependency cycle (Cargo refuses a cyclic package graph) fail, with their edges dropped.
func (p *plan) order() {
	n := len(p.units)
	indeg := make([]int, n)
	users := make([][]int, n)
	for i, u := range p.units {
		for _, d := range u.deps {
			indeg[i]++
			users[d] = append(users[d], i)
		}
	}
	var order []int
	done := make([]bool, n)
	for len(order) < n {
		next := -1
		for i := range p.units {
			if !done[i] && indeg[i] == 0 {
				next = i
				break
			}
		}
		if next < 0 {
			for i, u := range p.units {
				if !done[i] {
					u.err, u.deps, indeg[i] = "on or after a cyclic dependency between packages (Cargo refuses the graph)", nil, 0
				}
			}
			continue
		}
		done[next] = true
		order = append(order, next)
		for _, j := range users[next] {
			indeg[j]--
		}
	}
	pos := make([]int, n)
	for k, i := range order {
		pos[i] = k
	}
	units := make([]*unit, n)
	for k, i := range order {
		u := p.units[i]
		for x, d := range u.deps {
			u.deps[x] = pos[d]
		}
		sort.Ints(u.deps)
		units[k] = u
	}
	p.units = units
	for _, pk := range p.pkgs {
		for x, j := range pk.units {
			pk.units[x] = pos[j]
		}
		sort.Ints(pk.units)
		if pk.lib >= 0 {
			pk.lib = pos[pk.lib]
		}
	}
}

// assignOwners gives every reached file one owner: the first unit (in order) that can own it. The library's test
// build owns the files only that build compiles (their condition requires test); the library owns the rest, as a
// Go package's test variant owns its _test.go files. Files no unit reaches are recorded unreached with the reason.
func (p *plan) assignOwners() {
	for i, u := range p.units {
		for k := range u.members {
			m := &u.members[k]
			if _, taken := p.owner[m.file]; taken {
				continue
			}
			if u.target.kind == kindLib && u.target.test && m.cond.requires("test") {
				continue
			}
			p.owner[m.file], m.owned = i, true
		}
	}
	for i, f := range p.files {
		if _, ok := p.owner[i]; ok || !p.isSourceIx(i) {
			continue
		}
		pk := p.packageOf(f.Path)
		r := unreached{file: i, pkg: pk, reason: "no-module"}
		switch {
		case pk == nil:
			r.reason = "no-package"
		case pk.err != "":
			r.reason = "package-refused"
		}
		p.unreached = append(p.unreached, r)
	}
}

// packageOf is the package whose directory is nearest above a path.
func (p *plan) packageOf(f string) *pkg {
	for dir := dirOf(f); ; dir = dirOf(dir) {
		if pk, ok := p.pkgByDir[dir]; ok {
			return pk
		}
		if dir == "" {
			return nil
		}
	}
}

// globMatch matches a workspace member glob against a directory, segment by segment; ** matches any number of
// segments.
func globMatch(pattern, dir string) bool {
	ps, ds := strings.Split(pattern, "/"), strings.Split(dir, "/")
	if pattern == "" {
		ps = nil
	}
	if dir == "" {
		ds = nil
	}
	var match func(i, j int) bool
	match = func(i, j int) bool {
		if i == len(ps) {
			return j == len(ds)
		}
		if ps[i] == "**" {
			return match(i+1, j) || j < len(ds) && match(i, j+1)
		}
		if j == len(ds) {
			return false
		}
		ok, err := path.Match(ps[i], ds[j])
		return err == nil && ok && match(i+1, j+1)
	}
	return match(0, 0)
}
