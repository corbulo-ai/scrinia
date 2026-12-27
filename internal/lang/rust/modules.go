package rust

import (
	"errors"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ecosystem is the module ecosystem the language declares.
const ecosystem = "crates.io"

// Modules is the language's module portion: every package of the checkout, the dependency
// versions its Cargo.lock selects, one requirement row per dependency entry of each manifest, and how each workspace
// is built (builds).
func (s *steps) Modules() (*model.ModuleFacts, error) {
	if s.plan == nil {
		return nil, errors.New("rust: modules asked for before the resolve step was planned")
	}
	p := s.plan
	b := &moduleRows{f: &model.ModuleFacts{}, deps: map[[3]string]uint32{}, repo: map[string]uint32{}}
	b.in = model.NewInterner(&b.f.Strings)
	for _, pk := range p.pkgs {
		var flags model.ModuleFlag
		compl, reason := model.CompletenessExact, model.ReasonInvalid
		if pk.err != "" {
			compl, reason = model.CompletenessOpen, model.ReasonConfiguration
		} else if pk.m.private(pk.ws) {
			flags = model.ModulePrivate
		}
		if names := pk.publishes(); len(names) > 0 {
			t := &b.f.Settings
			t.File, t.Name = append(t.File, b.str(pk.m.path)), append(t.Name, b.str(publishField))
			t.Value, t.Line = append(t.Value, b.str(strings.Join(names, ","))), append(t.Line, keyLine(pk.m.raw, []string{"package", publishField}))
		}
		b.repo[pk.m.dir] = b.add(model.ModuleRepository, pk.name, pk.version, pk.m.path, "", "", flags, compl, reason)
	}
	for _, pk := range p.pkgs {
		if pk.err != "" {
			continue
		}
		for _, d := range pk.deps {
			b.require(p, pk, d)
		}
	}
	b.builds(p)
	b.packages(p)
	b.programs(p)
	b.features(p)
	b.settings(p)
	if err := b.addresses(p); err != nil {
		return nil, err
	}
	return b.f, nil
}

// publishField is the manifest's list of the registries the package may be sent to.
const publishField = "publish"

// publishes are the registries the manifest of pk names.
func (pk *pkg) publishes() []string {
	if pk.err != "" || pk.m.pkg == nil {
		return nil
	}
	return pk.m.pkg.Publish.Names
}

// moduleRows builds a module portion.
type moduleRows struct {
	f    *model.ModuleFacts
	in   *model.Interner
	deps map[[3]string]uint32 // (name, version, location) → dependency row
	repo map[string]uint32    // package directory → repository row
}

func (b *moduleRows) str(s string) model.StrIx {
	if s == "" {
		return model.NoStr
	}
	return b.in.Intern(s)
}

func (b *moduleRows) add(kind model.ModuleKind, name, ver, manifest, location, integrity string, flags model.ModuleFlag,
	compl model.Completeness, reason model.Reason) uint32 {
	m := &b.f.Modules
	row := uint32(len(m.Kind))
	m.Kind, m.Ecosystem, m.Name = append(m.Kind, kind), append(m.Ecosystem, b.str(ecosystem)), append(m.Name, b.str(name))
	m.Version, m.Manifest, m.Location = append(m.Version, b.str(ver)), append(m.Manifest, b.str(manifest)), append(m.Location, b.str(location))
	m.Integrity, m.Flags = append(m.Integrity, b.str(integrity)), append(m.Flags, flags)
	m.Compl, m.Reason = append(m.Compl, compl), append(m.Reason, reason)
	m.LangVersion, m.Toolchain = append(m.LangVersion, model.NoStr), append(m.Toolchain, model.NoStr) // not recorded (rust-version is not read)
	return row
}

// dep is the dependency row of (name, version, location), added once.
func (b *moduleRows) dep(name, ver, location, integrity string) uint32 {
	k := [3]string{name, ver, location}
	if r, ok := b.deps[k]; ok {
		return r
	}
	r := b.add(model.ModuleDependency, name, ver, "", location, integrity, 0, model.CompletenessExact, model.ReasonInvalid)
	b.deps[k] = r
	return r
}

// require adds the requirement row of one dependency entry of package pk: to a package of the checkout for a path
// into it or a workspace root's patch to one (Source Replaced, with the patch's line), else to the dependency row of the version the lockfile selects (none: Open Unpinned, or Configuration
// when the lockfile does not read).
func (b *moduleRows) require(p *plan, pk *pkg, d dep) {
	from := b.repo[pk.m.dir]
	q := &b.f.Requirements
	groups := map[group]model.RequireGroup{groupNormal: model.GroupProduction, groupDev: model.GroupDev, groupBuild: model.GroupBuild}[d.group]
	if d.spec.Optional {
		groups |= model.GroupOptional
	}
	source, form, requested, revision, registry := model.ReqRegistry, versionForm(d.spec.Version), d.spec.Version, "", ""
	location := ""
	switch {
	case d.spec.Path != "":
		source, form, requested, location = model.ReqPath, model.FormPath, d.spec.Path, d.path
	case d.spec.Git != "":
		source, form, location = model.ReqGit, model.FormRef, d.spec.Git
		revision = firstOf(d.spec.Rev, d.spec.Tag, d.spec.Branch)
	case d.spec.Registry != "":
		source, registry = model.ReqOtherRegistry, d.spec.Registry
	}
	replaceFile, replaceLine := "", uint32(0)
	if d.patch != nil { // a workspace root's [patch] or [replace] takes the package of the checkout instead
		source, location = model.ReqReplaced, d.path
		replaceFile, replaceLine = d.patch.root.path, keyLine(d.patch.root.raw, d.patch.table)
	}
	relation := model.RelationDirect
	if d.inherits {
		relation = model.RelationInherited
	}
	compl, reason := model.CompletenessExact, model.ReasonInvalid
	lockFile, lockLine := "", uint32(0)
	to, ok := b.repo[d.path]
	if _, isPkg := p.pkgByDir[d.path]; d.path == "" || d.outside || !isPkg || !ok {
		version, integrity := "", ""
		switch sel, why := pk.selected(d); {
		case sel != nil:
			version, integrity, lockFile, lockLine = sel.Version, sel.Checksum, pk.lock.path, sel.line
		default:
			compl, reason = model.CompletenessOpen, why
		}
		to = b.dep(d.pkgName, version, location, integrity)
	}
	asName := ""
	if d.spec.Package != "" {
		asName = d.key
	}
	table := []string{map[group]string{groupNormal: "dependencies", groupDev: "dev-dependencies", groupBuild: "build-dependencies"}[d.group]}
	if d.platform != "" {
		table = []string{"target", d.platform, table[0]}
	}
	line := keyLine(pk.m.raw, append(table, d.key))
	if line == 0 {
		line = keyLine(pk.m.raw, append(table[:len(table)-1], strings.ReplaceAll(table[len(table)-1], "-", "_"), d.key))
	}
	q.From, q.To, q.AsName = append(q.From, from), append(q.To, to), append(q.AsName, b.str(asName))
	q.Requested, q.Form, q.Revision = append(q.Requested, b.str(requested)), append(q.Form, form), append(q.Revision, b.str(revision))
	q.Source, q.Registry, q.Groups = append(q.Source, source), append(q.Registry, b.str(registry)), append(q.Groups, groups)
	q.GroupName, q.Relation = append(q.GroupName, b.str(platformGroup(d.platform))), append(q.Relation, relation)
	q.SiteFile, q.SiteLine = append(q.SiteFile, b.str(pk.m.path)), append(q.SiteLine, line)
	q.ReplaceFile, q.ReplaceLine = append(q.ReplaceFile, b.str(replaceFile)), append(q.ReplaceLine, replaceLine)
	q.LockFile, q.LockLine = append(q.LockFile, b.str(lockFile)), append(q.LockLine, lockLine)
	q.Compl, q.Reason = append(q.Compl, compl), append(q.Reason, reason)
}

// selected is the lock entry a dependency of the package resolves to, or why there is none.
func (pk *pkg) selected(d dep) (*lockPackage, model.Reason) {
	switch {
	case pk.lock == nil:
		return nil, model.ReasonUnpinned
	case pk.lock.err != "":
		return nil, model.ReasonConfiguration
	}
	importer, ok := pk.lock.entry(pk.name, pk.version)
	if !ok {
		return nil, model.ReasonUnpinned
	}
	sel, ok := pk.lock.selected(importer, d.pkgName)
	if !ok {
		return nil, model.ReasonUnpinned
	}
	return sel, model.ReasonInvalid
}

// versionForm is how a version requirement is written (Cargo book, "Specifying Dependencies"): none or * is any
// version; a single =x.y.z is exact; anything else (a bare version is a caret range) is a range.
func versionForm(v string) model.RequireForm {
	v = strings.TrimSpace(v)
	switch {
	case v == "" || v == "*":
		return model.FormAny
	case strings.HasPrefix(v, "=") && !strings.Contains(v, ","):
		return model.FormExact
	}
	return model.FormRange
}

// platformGroup names a [target.<platform>] requirement's group ("" for none).
func platformGroup(platform string) string {
	if platform == "" {
		return ""
	}
	return "target:" + platform
}

func firstOf(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
