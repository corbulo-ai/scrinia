package rust

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Which builds of a workspace check integer overflow in the code of each package of the checkout: the profile's setting after the overrides that are of the package, and what becomes of the
// package's code in the packages that use it.

// packageUse is code of a package as a workspace builds it: for the target, or for the host (what runs while building:
// procedural macros and what they use). script: the package's build script, which is host code of its own.
type packageUse struct {
	dir          string
	host, script bool
}

// packageRow is a row of PackageBuilds before it is written: what one profile makes of one packageUse. Of the rows of
// one profile and use the first states it; those Open with ReasonNotBuilt name places that may say otherwise.
type packageRow struct {
	packageUse
	profile  string
	checks   bool
	at       stated // the place that decides it
	unstated bool
	why      model.Reason
}

// certain reports whether the row says that the check is there.
func (r *packageRow) certain() bool { return r.checks && r.why == model.ReasonInvalid }

// packageUses are the packages of the checkout one workspace builds.
type packageUses struct {
	order   []packageUse
	takes   map[packageUse][]packageUse // the uses whose functions may be compiled into the key's code
	tests   map[packageUse][]packageUse // those only the key's own tests take: not what uses the key
	patched []packageUse                // those a [patch] or [replace] of the root puts in a registry's or git's place: packages outside the checkout may take them
}

// uses are the packages the workspace of root builds, members being the directories of its packages.
func (p *plan) uses(root *manifest, members []string) packageUses {
	out := packageUses{takes: map[packageUse][]packageUse{}, tests: map[packageUse][]packageUse{}}
	member, seen := map[string]bool{}, map[packageUse]bool{}
	add := func(u packageUse) {
		if !seen[u] {
			seen[u] = true
			out.order = append(out.order, u)
		}
	}
	addPackage := func(dir string, host bool) {
		add(packageUse{dir: dir, host: host})
		if p.pkgByDir[dir].buildScript() {
			add(packageUse{dir: dir, host: true, script: true})
		}
	}
	for _, dir := range members {
		if pk := p.pkgByDir[dir]; pk != nil && pk.m.pkg != nil {
			member[dir] = true
			addPackage(dir, false) // a macro too: so its tests are built, and the macro where a command names it
		}
	}
	for _, dir := range p.patchedBy(root) {
		sides := []bool{false, true}
		if p.pkgByDir[dir].m.procMacro() {
			sides = sides[1:]
		}
		for _, host := range sides {
			addPackage(dir, host)
			out.patched = append(out.patched, packageUse{dir: dir, host: host})
		}
	}
	for i := 0; i < len(out.order); i++ {
		u := out.order[i]
		for j := range p.pkgByDir[u.dir].deps {
			d := &p.pkgByDir[u.dir].deps[j]
			to := p.pkgByDir[d.path]
			if to == nil || to.m.pkg == nil || d.outside || d.path == "" && d.spec.Path == "" && d.patch == nil ||
				u.script != (d.group == groupBuild) || d.group == groupDev && (u.host || !member[u.dir]) {
				continue
			}
			macro := to.m.procMacro()
			v := packageUse{dir: d.path, host: u.host || macro || p.pkgByDir[u.dir].m.procMacro()}
			addPackage(v.dir, v.host)
			switch {
			case macro: // it runs itself: its code is not compiled into what uses it
			case d.group == groupDev:
				out.tests[u] = append(out.tests[u], v)
			default:
				out.takes[u] = append(out.takes[u], v)
			}
		}
	}
	return out
}

// patchedBy are the directories of the packages of the checkout that root's [patch] and [replace] entries name.
func (p *plan) patchedBy(root *manifest) []string {
	var out []string
	add := func(entries map[string]depSpec) {
		for _, k := range sortedNames(entries) {
			if entries[k].Path == "" {
				continue
			}
			dir, outside := join(root.dir, entries[k].Path)
			if pk := p.pkgByDir[dir]; !outside && pk != nil && pk.m.pkg != nil && !slices.Contains(out, dir) {
				out = append(out, dir)
			}
		}
	}
	for _, source := range sortedNames(root.file.Patch) {
		add(root.file.Patch[source])
	}
	add(root.file.Replace)
	return out
}

// takenBy are the uses whose functions may be compiled into the code of one of from, itself or through others.
func (us *packageUses) takenBy(from ...packageUse) []packageUse {
	seen := map[packageUse]bool{}
	var out []packageUse
	add := func(taken []packageUse) {
		for _, v := range taken {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	for _, u := range from {
		add(us.takes[u])
		add(us.tests[u])
	}
	for i := 0; i < len(out); i++ {
		add(us.takes[out[i]])
	}
	return out
}

// buildScript reports whether the package has a build script.
func (pk *pkg) buildScript() bool {
	return slices.ContainsFunc(pk.targets, func(t target) bool { return t.kind == kindBuildScript })
}

// overrideRank is how late cargo applies the override further to package pk, 0 for one that is not of it; the main set
// is 1. sure false: the override names a package in a form that is not read.
func overrideRank(further string, pk *pkg, host, member bool) (rank int, sure bool) {
	switch {
	case further == "":
		return 1, true
	case further == hostSet && host:
		return 2, true
	case further == everyDep && !member:
		return 3, true
	case further == hostSet, further == everyDep:
		return 0, true
	case strings.ContainsAny(further, "#:/"): // a package by its address
		return 0, false
	}
	name, version, has := strings.Cut(further, "@")
	if name != pk.name || has && version != pk.version && !strings.HasPrefix(pk.version, version+".") {
		return 0, true
	}
	return 4, true
}

// outsideCheck reports whether every package outside the checkout is certain to be built with the check, settings being
// the profile's rows: the set they take (that of every dependency, else the main one) and every override say so.
func outsideCheck(settings []buildRow) bool {
	every := slices.ContainsFunc(settings, func(r buildRow) bool { return r.further == everyDep && r.why != model.ReasonNotBuilt })
	for _, r := range settings {
		if r.further == "" && every {
			continue
		}
		if r.why != model.ReasonInvalid || r.at.text() != "true" {
			return false
		}
	}
	return true
}

// packageRows are the rows of the packages workspace w builds, whose settings are w.build.
func (p *plan) packageRows(w *workspaceBuild, members []string) []packageRow {
	us := p.uses(w.root, members)
	var profiles []string
	settings := map[string][]buildRow{}
	for _, r := range w.build {
		if r.setting != model.BuildSettingOverflowChecks {
			continue
		}
		if settings[r.profile] == nil {
			profiles = append(profiles, r.profile)
		}
		settings[r.profile] = append(settings[r.profile], r)
	}
	var out []packageRow
	for _, name := range profiles {
		out = append(out, p.profileOfPackages(name, settings[name], &us, members)...)
	}
	return out
}

// profileOfPackages are the rows of one profile, whose settings are given, in the order of us.
func (p *plan) profileOfPackages(name string, settings []buildRow, us *packageUses, members []string) []packageRow {
	var mine, others []packageRow
	at := map[packageUse]int{}
	other := func(u packageUse, place stated) {
		r := packageRow{packageUse: u, profile: name, at: place, why: model.ReasonNotBuilt}
		if !slices.Contains(others, r) {
			others = append(others, r)
		}
	}
	for _, u := range us.order {
		pk := p.pkgByDir[u.dir]
		row, rank := packageRow{packageUse: u, profile: name}, 0
		for _, r := range settings {
			k, sure := overrideRank(r.further, pk, u.host, slices.Contains(members, u.dir))
			switch {
			case !sure, r.why == model.ReasonNotBuilt && k > 0:
				other(u, r.at)
				for _, v := range us.takenBy(u) {
					other(v, r.at)
				}
			case r.why != model.ReasonNotBuilt && k > rank:
				rank = k
				row.checks, row.at, row.unstated, row.why = r.at.text() == "true", r.at, r.unstated, r.why
			}
		}
		if rank > 0 { // else only a command run in another directory has the profile
			at[u] = len(mine)
			mine = append(mine, row)
		}
	}
	// The compiler leaves the check out of a function it compiles into a package that has none, as it does a generic or
	// a small one: code taken by such a package may go either way.
	var without []packageUse
	for i := range mine {
		if !mine[i].certain() {
			without = append(without, mine[i].packageUse)
		}
	}
	either := us.takenBy(without...)
	if !outsideCheck(settings) {
		either = append(append(either, us.patched...), us.takenBy(us.patched...)...)
	}
	for _, v := range either {
		if i, ok := at[v]; ok && mine[i].certain() {
			mine[i].why = model.ReasonBuildModeDependent
		}
	}
	return append(mine, others...)
}

// packages writes the rows of the packages the workspaces build.
func (b *moduleRows) packages(p *plan) {
	t := &b.f.Packages
	bit := map[bool]uint8{true: 1}
	for _, w := range p.workspaces {
		root, ok := b.repo[w.root.dir]
		if !ok {
			continue // its manifest does not read: its module row says so
		}
		for _, r := range w.packages {
			module, ok := b.repo[r.dir]
			if !ok {
				continue
			}
			compl, unit := model.CompletenessExact, ""
			if r.why != model.ReasonInvalid {
				compl = model.CompletenessOpen
			}
			if r.script {
				unit = unitName(p.pkgByDir[r.dir].base, target{kind: kindBuildScript})
			}
			t.Module, t.Root, t.Profile = append(t.Module, module), append(t.Root, root), append(t.Profile, b.str(r.profile))
			t.Unit, t.Host = append(t.Unit, b.str(unit)), append(t.Host, bit[r.host])
			t.Overflow, t.Default = append(t.Overflow, bit[r.checks]), append(t.Default, bit[r.unstated])
			t.File, t.Line = append(t.File, b.str(r.at.file)), append(t.Line, r.at.line)
			t.Compl, t.Reason = append(t.Compl, compl), append(t.Reason, r.why)
		}
	}
}
