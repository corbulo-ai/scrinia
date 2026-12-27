package python

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Modules is the module portion pyproject.toml and the lockfiles state: the project; one dependency
// row per registry version a lockfile selects; one requirement row per requirement the project declares ([project]
// dependencies, each extra, each dependency group), exact where the lock selects one version of its distribution,
// Open Unpinned where it selects none and Open Configuration where it holds several (the environment decides); and
// a Transitive requirement row, at its lock entry, for each locked version no declared requirement selects: it is in
// the project's install by the lockfile alone. A distribution locked at several versions also has a row with no
// version: what an import of it belongs to. A file that does not read makes the project Open (Configuration), with
// no requirement rows.
func (l *Language) Modules(contents map[string][]byte) (*model.ModuleFacts, error) {
	m, ok := l.manifests.read(contents)
	if !ok {
		return nil, nil
	}
	b := &pyRows{f: &model.ModuleFacts{}, rows: map[[2]string]uint32{}}
	b.in = model.NewInterner(&b.f.Strings)
	if !m.readable {
		b.add(model.ModuleRepository, m.name, m.version, m.manifest, "")
		b.f.Modules.Compl[0], b.f.Modules.Reason[0] = model.CompletenessOpen, model.ReasonConfiguration
		return b.f, nil
	}
	repo := b.add(model.ModuleRepository, m.name, m.version, m.manifest, "")
	selected := map[[2]string]bool{} // the locked versions a declared requirement selects
	for _, d := range m.declared {
		name := requirementName(d.req)
		r := requirement{from: repo, groups: d.groups, groupName: d.groupName, relation: model.RelationDirect, siteFile: d.file, siteLine: d.line, compl: model.CompletenessOpen}
		if d.file == "" {
			r.siteFile = pyproject
		}
		r.requested, r.form = requested(d.req)
		switch versions := m.byName[NormalizedName(name)]; len(versions) {
		case 0:
			r.to, r.reason = b.dep(name, "", ""), model.ReasonUnpinned
		case 1:
			v := versions[0]
			r.to, r.lockFile, r.lockLine, r.compl = b.dep(v.name, v.version, v.integrity), v.file, v.line, model.CompletenessExact
			selected[[2]string{NormalizedName(v.name), v.version}] = true
		default:
			r.to, r.reason = b.dep(versions[0].name, "", ""), model.ReasonConfiguration
		}
		b.require(r)
	}
	for _, v := range m.locked {
		to := b.dep(v.name, v.version, v.integrity)
		if len(m.byName[NormalizedName(v.name)]) > 1 {
			b.dep(v.name, "", "")
		}
		if selected[[2]string{NormalizedName(v.name), v.version}] {
			continue
		}
		b.require(requirement{from: repo, to: to, requested: v.version, form: model.FormExact, relation: model.RelationTransitive,
			siteFile: v.file, siteLine: v.line, lockFile: v.file, lockLine: v.line, compl: model.CompletenessExact})
	}
	return b.f, nil
}

// pyRows builds a module portion.
type pyRows struct {
	f    *model.ModuleFacts
	in   *model.Interner
	rows map[[2]string]uint32 // (normalized name, version) → dependency row
}

func (b *pyRows) str(s string) model.StrIx {
	if s == "" {
		return model.NoStr
	}
	return b.in.Intern(s)
}

func (b *pyRows) add(kind model.ModuleKind, name, ver, manifest, integrity string) uint32 {
	m := &b.f.Modules
	row := uint32(len(m.Kind))
	m.Kind, m.Ecosystem, m.Name = append(m.Kind, kind), append(m.Ecosystem, b.str(ecosystem)), append(m.Name, b.str(name))
	m.Version, m.Manifest, m.Location = append(m.Version, b.str(ver)), append(m.Manifest, b.str(manifest)), append(m.Location, model.NoStr)
	m.Integrity, m.Flags = append(m.Integrity, b.str(integrity)), append(m.Flags, 0)
	m.Compl, m.Reason = append(m.Compl, model.CompletenessExact), append(m.Reason, model.ReasonInvalid)
	m.LangVersion, m.Toolchain = append(m.LangVersion, model.NoStr), append(m.Toolchain, model.NoStr) // not recorded (requires-python is not read)
	return row
}

// dep is the dependency row of distribution name at version ver ("" for none selected), added once.
func (b *pyRows) dep(name, ver, integrity string) uint32 {
	k := [2]string{NormalizedName(name), ver}
	if r, ok := b.rows[k]; ok {
		return r
	}
	r := b.add(model.ModuleDependency, name, ver, "", integrity)
	b.rows[k] = r
	return r
}

// requirement is one requirement row: requested the version as its site writes it (a declared requirement's PEP 508
// specifier, a lock entry's version), lockLine the line of the lock entry that pins the selection.
type requirement struct {
	from, to           uint32
	requested          string
	form               model.RequireForm
	groups             model.RequireGroup
	groupName          string
	relation           model.RequireRelation
	siteFile, lockFile string
	siteLine, lockLine uint32
	compl              model.Completeness
	reason             model.Reason
}

// require adds a requirement row.
func (b *pyRows) require(r requirement) {
	q := &b.f.Requirements
	q.From, q.To, q.AsName = append(q.From, r.from), append(q.To, r.to), append(q.AsName, model.NoStr)
	q.Requested, q.Form, q.Revision = append(q.Requested, b.str(r.requested)), append(q.Form, r.form), append(q.Revision, model.NoStr)
	q.Source, q.Registry, q.Groups = append(q.Source, model.ReqRegistry), append(q.Registry, model.NoStr), append(q.Groups, r.groups)
	q.GroupName, q.Relation = append(q.GroupName, b.str(r.groupName)), append(q.Relation, r.relation)
	q.SiteFile, q.SiteLine = append(q.SiteFile, b.str(r.siteFile)), append(q.SiteLine, r.siteLine)
	q.ReplaceFile, q.ReplaceLine = append(q.ReplaceFile, model.NoStr), append(q.ReplaceLine, 0)
	q.LockFile, q.LockLine = append(q.LockFile, b.str(r.lockFile)), append(q.LockLine, r.lockLine)
	q.Compl, q.Reason = append(q.Compl, r.compl), append(q.Reason, r.reason)
}

// requested is what PEP 508 requirement req asks of its distribution's version, as written, and its form.
func requested(req string) (string, model.RequireForm) {
	spec := strings.TrimSpace(strings.TrimPrefix(req, requirementName(req)))
	switch {
	case spec == "" || strings.HasPrefix(spec, ";"):
		return spec, model.FormAny
	case strings.HasPrefix(spec, "=="):
		return spec, model.FormExact
	}
	return spec, model.FormRange
}
