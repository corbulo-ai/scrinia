package golang

import (
	"errors"
	"go/version"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ecosystem is the ecosystem Go declares for its modules (model.Modules.Ecosystem).
const ecosystem = "go"

// goFixesVersions is the first Go version whose go.mod lists every module a build needs at the version the build
// selects (module graph pruning): below it a dependency's own go.mod may raise a listed version.
const goFixesVersions = "go1.17"

// Modules is Go's module portion of the generation, from the go.mod, go.sum, go.work and
// vendor/modules.txt files the resolve plan read.
func (s *steps) Modules() (*model.ModuleFacts, error) {
	if s.plan == nil {
		return nil, errors.New("go: modules asked for before the resolve step was planned")
	}
	return moduleFacts(s.plan.mods), nil
}

// moduleRows builds a module portion.
type moduleRows struct {
	f    *model.ModuleFacts
	in   *model.Interner
	deps map[[3]string]uint32 // (name, version, location) → dependency row
	repo map[string]uint32    // module directory → repository row
}

func (b *moduleRows) str(s string) model.StrIx {
	if s == "" {
		return model.NoStr
	}
	return b.in.Intern(s)
}

func (b *moduleRows) add(kind model.ModuleKind, name, ver, manifest, location string, compl model.Completeness, reason model.Reason) uint32 {
	m := &b.f.Modules
	row := uint32(len(m.Kind))
	m.Kind, m.Ecosystem, m.Name = append(m.Kind, kind), append(m.Ecosystem, b.str(ecosystem)), append(m.Name, b.str(name))
	m.Version, m.Manifest, m.Location = append(m.Version, b.str(ver)), append(m.Manifest, b.str(manifest)), append(m.Location, b.str(location))
	m.Integrity, m.Flags = append(m.Integrity, model.NoStr), append(m.Flags, 0)
	m.Compl, m.Reason = append(m.Compl, compl), append(m.Reason, reason)
	m.LangVersion, m.Toolchain = append(m.LangVersion, model.NoStr), append(m.Toolchain, model.NoStr)
	return row
}

// language records on repository row r the go and toolchain directives of mod, a go.mod that parsed (an unparsed
// one states nothing: the row stays not recorded).
func (b *moduleRows) language(r uint32, mod *module) {
	m := &b.f.Modules
	m.LangVersion[r], m.Toolchain[r] = b.str(mod.GoLine), b.str(mod.Toolchain)
	m.Flags[r] |= model.ModuleLangRecorded
}

// dep is the dependency row of (name, version, location), added once.
func (b *moduleRows) dep(name, ver, location string) uint32 {
	k := [3]string{name, ver, location}
	if r, ok := b.deps[k]; ok {
		return r
	}
	r := b.add(model.ModuleDependency, name, ver, "", location, model.CompletenessExact, model.ReasonInvalid)
	b.deps[k] = r
	return r
}

// requirement is one requirement row before it is appended.
type requirement struct {
	from, to               uint32
	asName, requested      string
	source                 model.RequireSource
	relation               model.RequireRelation
	site, replace, lock    string
	siteLn, replLn, lockLn int
	compl                  model.Completeness
	reason                 model.Reason
}

func (b *moduleRows) require(r requirement) {
	q := &b.f.Requirements
	q.From, q.To, q.AsName = append(q.From, r.from), append(q.To, r.to), append(q.AsName, b.str(r.asName))
	q.Requested, q.Form, q.Revision = append(q.Requested, b.str(r.requested)), append(q.Form, model.FormExact), append(q.Revision, model.NoStr)
	q.Source, q.Registry, q.Groups, q.GroupName = append(q.Source, r.source), append(q.Registry, model.NoStr), append(q.Groups, 0), append(q.GroupName, model.NoStr)
	q.Relation = append(q.Relation, r.relation)
	q.SiteFile, q.SiteLine = append(q.SiteFile, b.str(r.site)), append(q.SiteLine, uint32(r.siteLn))
	q.ReplaceFile, q.ReplaceLine = append(q.ReplaceFile, b.str(r.replace)), append(q.ReplaceLine, uint32(r.replLn))
	q.LockFile, q.LockLine = append(q.LockFile, b.str(r.lock)), append(q.LockLine, uint32(r.lockLn))
	q.Compl, q.Reason = append(q.Compl, r.compl), append(q.Reason, r.reason)
}

// moduleFacts reads the module rows of every go.mod: the repository module, and per require line the module the
// build takes its code from — a replacement's target (go.work's replace before go.mod's), a module of the
// checkout (by a replace to its directory, or a workspace member), else the required version from the registry —
// with the go.sum (or vendor/modules.txt) line that locks it.
func moduleFacts(mods *modules) *model.ModuleFacts {
	b := &moduleRows{f: &model.ModuleFacts{}, deps: map[[3]string]uint32{}, repo: map[string]uint32{}}
	b.in = model.NewInterner(&b.f.Strings)
	dirs := make([]string, 0, len(mods.byDir))
	for d := range mods.byDir {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		mod := mods.byDir[d]
		compl, reason := model.CompletenessExact, model.ReasonInvalid
		if mod.Err != "" {
			compl, reason = model.CompletenessOpen, model.ReasonConfiguration
		}
		b.repo[d] = b.add(model.ModuleRepository, mod.Path, "", mod.File, "", compl, reason)
		if mod.Err == "" {
			b.language(b.repo[d], mod)
		}
	}
	for _, d := range dirs {
		mod := mods.byDir[d]
		if mod.Err != "" {
			continue // its requirements are not known: the module row is Open
		}
		for _, rq := range mod.Reqs {
			b.requireLine(mods, mod, rq)
		}
	}
	return b.f
}

// replacement finds the replace line that applies to path at ver: the workspace's first, then the module's.
func replacement(mod *module, p, ver string) (modReplace, string, bool) {
	if w := mod.Workspace; w != nil && w.Err == "" {
		for _, r := range w.Repls {
			if r.Old == p && (r.OldVersion == "" || r.OldVersion == ver) {
				return r, w.File, true
			}
		}
	}
	for _, r := range mod.Repls {
		if r.Old == p && (r.OldVersion == "" || r.OldVersion == ver) {
			return r, mod.File, true
		}
	}
	return modReplace{}, "", false
}

// target is where a require line of a module takes its code from: a repository module (Repo, by its
// directory) or a dependency (Name, Version — "" when not selected —, Location for a directory outside the
// checkout), with how it is reached and whether the version is fixed.
type target struct {
	Repo                    bool
	Dir                     string // Repo: the repository module's directory
	Name, Version, Location string // a dependency
	Source                  model.RequireSource
	AsName                  string // the declared path when the build takes another module's code
	Replace                 string // the file of the replace line that applies; "" when none
	ReplaceLine             int
	Compl                   model.Completeness
	Reason                  model.Reason
}

// target resolves require line rq of mod: go.work's replace before go.mod's (to a version: that module, Replaced;
// to a checkout directory with a go.mod: that repository module, Path; to a checkout directory without one: Open
// Configuration — the go command refuses it; outside the checkout: a dependency at that location, Open
// MissingDependency), else a used workspace member (Workspace), else the required version from the registry —
// selected exactly from go 1.17, Open Configuration below (a dependency's go.mod may raise it).
func (mods *modules) target(mod *module, rq modRequire) target {
	t := target{Name: rq.Path, Version: rq.Version, Compl: model.CompletenessExact, Reason: model.ReasonInvalid}
	repl, replFile, replaced := replacement(mod, rq.Path, rq.Version)
	if replaced {
		t.Replace, t.ReplaceLine = replFile, repl.Line
	}
	switch {
	case replaced && repl.NewVersion != "":
		t.Name, t.Version, t.Source, t.AsName = repl.New, repl.NewVersion, model.ReqReplaced, rq.Path
	case replaced:
		t.Source = model.ReqPath
		dir, inside := local(path.Dir(replFile), repl.New)
		m, isModule := mods.byDir[dir]
		switch {
		case inside && isModule:
			t.Repo, t.Dir = true, dir
			if m.Path != rq.Path {
				t.AsName = rq.Path
			}
		case inside:
			t.Version, t.Location, t.Compl, t.Reason = "", dir, model.CompletenessOpen, model.ReasonConfiguration
		default:
			t.Version, t.Location, t.Compl, t.Reason = "", repl.New, model.CompletenessOpen, model.ReasonMissingDependency
		}
		return t
	default:
		if w := mod.Workspace; w != nil && w.Err == "" {
			for _, use := range w.Uses {
				if m, ok := mods.byDir[use]; ok && m.Err == "" && m.Path == rq.Path {
					t.Repo, t.Dir, t.Source = true, use, model.ReqWorkspace
					return t
				}
			}
		}
		t.Source = model.ReqRegistry
	}
	if mod.GoVersion == "" || version.Compare(mod.GoVersion, goFixesVersions) < 0 {
		t.Compl, t.Reason = model.CompletenessOpen, model.ReasonConfiguration
	}
	if mod.Sum != nil && mod.Sum.Err != "" {
		t.Compl, t.Reason = model.CompletenessOpen, model.ReasonConfiguration // the go command refuses the module
	}
	return t
}

// covering is the require line of mod whose module path is the longest prefix of import path ip.
func covering(mod *module, ip string) (modRequire, bool) {
	var best modRequire
	found := false
	for _, rq := range mod.Reqs {
		if (ip == rq.Path || strings.HasPrefix(ip, rq.Path+"/")) && len(rq.Path) > len(best.Path) {
			best, found = rq, true
		}
	}
	return best, found
}

func (b *moduleRows) requireLine(mods *modules, mod *module, rq modRequire) {
	t := mods.target(mod, rq)
	r := requirement{from: b.repo[mod.Dir], requested: rq.Version, relation: model.RelationDirect, site: mod.File, siteLn: rq.Line,
		source: t.Source, asName: t.AsName, replace: t.Replace, replLn: t.ReplaceLine, compl: t.Compl, reason: t.Reason}
	if rq.Indirect {
		r.relation = model.RelationIndirect
	}
	if t.Repo {
		r.to = b.repo[t.Dir]
		b.require(r)
		return
	}
	r.to = b.dep(t.Name, t.Version, t.Location)
	if t.Location != "" {
		b.require(r)
		return
	}
	if s := mod.Sum; s != nil {
		if e, ok := s.Lines[[2]string{t.Name, t.Version}]; ok {
			m := &b.f.Modules
			switch {
			case e.CodeLine > 0:
				r.lock, r.lockLn = s.File, e.CodeLine
				m.Integrity[r.to] = b.str(e.Hash)
				m.Flags[r.to] &^= model.ModuleGraphOnly
			case e.ModLine > 0:
				r.lock, r.lockLn = s.File, e.ModLine
				if m.Integrity[r.to] == model.NoStr {
					m.Flags[r.to] |= model.ModuleGraphOnly
				}
			}
		}
	}
	if v, ok := mod.VendorMods[t.Name]; ok && r.lock == "" && v.Version == t.Version {
		r.lock, r.lockLn = path.Join(mod.Dir, "vendor/modules.txt"), v.Line
	}
	b.require(r)
}
