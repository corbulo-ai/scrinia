package typescript

import (
	"errors"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ecosystem is the module ecosystem the language declares: npm packages, whichever client installs them.
const ecosystem = "npm"

// Modules is the language's module portion: a repository module per package.json of the checkout, the
// dependency versions their covering lockfiles select, and one requirement row per entry of each package.json's
// dependencies, devDependencies, peerDependencies and optionalDependencies. A package.json that does not read is an
// Open module (Configuration) with no requirement rows.
func (s *steps) Modules() (*model.ModuleFacts, error) {
	if s.plan == nil {
		return nil, errors.New("typescript: modules asked for before the resolve step was planned")
	}
	m := s.plan.m
	if len(m.pkgs) == 0 && len(m.outputs) == 0 && len(m.settings) == 0 {
		return nil, nil
	}
	b := &moduleRows{f: &model.ModuleFacts{}, deps: map[[3]string]uint32{}, repo: map[string]uint32{}}
	b.in = model.NewInterner(&b.f.Strings)
	paths := sortedKeys(m.pkgs)
	for _, p := range paths {
		pk := m.pkgs[p]
		var flags model.ModuleFlag
		compl, reason := model.CompletenessExact, model.ReasonInvalid
		switch {
		case pk.err != "" || pk.depsErr != "":
			compl, reason = model.CompletenessOpen, model.ReasonConfiguration
		case pk.private:
			flags = model.ModulePrivate
		}
		b.repo[pk.dir] = b.add(model.ModuleRepository, pk.name, pk.version, pk.path, "", "", flags, compl, reason)
	}
	for _, p := range paths {
		pk := m.pkgs[p]
		if pk.err != "" || pk.depsErr != "" {
			continue
		}
		for _, r := range pk.requires {
			b.require(m, pk, r)
		}
	}
	for _, p := range paths {
		pk, t := m.pkgs[p], &b.f.Scripts
		for _, s := range pk.scripts {
			t.Module, t.Name = append(t.Module, b.repo[pk.dir]), append(t.Name, b.str(s.name))
			t.Text, t.Line = append(t.Text, b.str(s.text)), append(t.Line, s.line)
		}
	}
	b.outputs(s.plan)
	for _, p := range paths {
		if pk := m.pkgs[p]; pk.manager != "" {
			b.setting(managerSetting{file: p, name: managerField, value: pk.manager, line: pk.managerLine})
		}
		for _, s := range m.pkgs[p].publishes {
			s.file = p
			b.setting(s)
		}
	}
	for _, s := range m.settings {
		b.setting(s)
	}
	return b.f, nil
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
	m.LangVersion, m.Toolchain = append(m.LangVersion, model.NoStr), append(m.Toolchain, model.NoStr) // not recorded
	return row
}

func (b *moduleRows) setting(s managerSetting) {
	t := &b.f.Settings
	t.File, t.Name = append(t.File, b.str(s.file)), append(t.Name, b.str(s.name))
	t.Value, t.Line = append(t.Value, b.str(s.value)), append(t.Line, s.line)
}

// outputs adds where each configuration writes the JavaScript of its files. One that writes none (declarations alone), one
// file for all, into no directory of its own, or from a directory that is not known states nothing here.
func (b *moduleRows) outputs(p *plan) {
	for _, o := range p.m.outputs {
		c := p.m.configs[o.config]
		if o.outDirs[0] == "" || o.root == "" || c.flag("emitdeclarationonly", false) || c.str("outfile") != "" {
			continue
		}
		pairs, in, exts := map[[2]string]bool{}, map[string]bool{}, map[string]bool{}
		for _, f := range o.files {
			fp := p.files[f].Path
			in[fp] = true
			if src := path.Ext(fp); !isDeclarationFile(fp) && under(fp, o.root) {
				pairs[[2]string{emittedExt(src, c.str("jsx") == "preserve"), src}], exts[src] = true, true
			}
		}
		t := &b.f.Outputs
		for _, e := range slices.SortedFunc(maps.Keys(pairs), func(x, y [2]string) int { return slices.Compare(x[:], y[:]) }) {
			t.Config, t.Dir, t.Source = append(t.Config, b.str(o.config)), append(t.Dir, b.str(o.outDirs[0])), append(t.Source, b.str(o.root))
			t.Ext, t.SourceExt = append(t.Ext, b.str(e[0])), append(t.SourceExt, b.str(e[1]))
		}
		for _, f := range p.files[:p.census] {
			if in[f.Path] || !exts[path.Ext(f.Path)] || isDeclarationFile(f.Path) || !under(f.Path, o.root) || under(f.Path, o.outDirs[0]) && !under(o.root, o.outDirs[0]) {
				continue
			}
			t.Config, t.Dir, t.Source = append(t.Config, b.str(o.config)), append(t.Dir, b.str(o.outDirs[0])), append(t.Source, b.str(f.Path))
			t.Ext, t.SourceExt = append(t.Ext, model.NoStr), append(t.SourceExt, model.NoStr)
		}
	}
}

// emittedExt is the extension TypeScript gives the JavaScript of a file with extension src; keep says that JSX is kept.
func emittedExt(src string, keep bool) string {
	switch src {
	case ".mts", ".mjs":
		return ".mjs"
	case ".cts", ".cjs":
		return ".cjs"
	case ".tsx", ".jsx":
		if keep {
			return ".jsx"
		}
	}
	return ".js"
}

// dep is the dependency row of (name, version, location), added once with the integrity first stated for it.
func (b *moduleRows) dep(name, ver, location, integrity string) uint32 {
	k := [3]string{name, ver, location}
	if r, ok := b.deps[k]; ok {
		if b.f.Modules.Integrity[r] == model.NoStr && integrity != "" {
			b.f.Modules.Integrity[r] = b.str(integrity)
		}
		return r
	}
	r := b.add(model.ModuleDependency, name, ver, "", location, integrity, 0, model.CompletenessExact, model.ReasonInvalid)
	b.deps[k] = r
	return r
}

// fieldGroups are the dependency groups of each package.json dependency field (npm installs optional dependencies
// with the production ones).
var fieldGroups = map[string]model.RequireGroup{"dependencies": model.GroupProduction, "devDependencies": model.GroupDev,
	"peerDependencies": model.GroupPeer, "optionalDependencies": model.GroupProduction | model.GroupOptional}

// npmSpec is a dependency entry's specifier read by npm's rules (npm-package-arg): which package it names, what it
// requests and where its code comes from.
type npmSpec struct {
	name      string // the package installed (an alias's target)
	asName    string // the name the manifest uses when it is not name's (an "npm:" alias)
	requested string // the version, range or reference as written
	form      model.RequireForm
	source    model.RequireSource
	revision  string // a git specifier's ref after '#'
	location  string // a git, URL or path source as written
}

// commitRef is a full git commit hash: a git reference that fixes the code.
var commitRef = regexp.MustCompile(`^[0-9a-f]{40}$`)

// exactVersion is one exact semver version, as npm accepts it ("1.2.3", "=1.2.3", "v1.2.3", "=v1.2.3", with prerelease and build).
var exactVersion = regexp.MustCompile(`^=?v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

// distTag is a registry dist-tag ("latest", "next", "beta"): a name, not a version or range.
var distTag = regexp.MustCompile(`^[a-z][A-Za-z0-9._-]*$`)

// gitShorthand is npm's "owner/repo[#ref]" GitHub shorthand.
var gitShorthand = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(#.*)?$`)

// readSpec classifies the specifier of entry name.
func readSpec(name, spec string) npmSpec {
	s := npmSpec{name: name, requested: spec, source: model.ReqRegistry}
	t := strings.TrimSpace(spec)
	switch {
	case strings.HasPrefix(t, "npm:"):
		rest := strings.TrimPrefix(t, "npm:")
		target, rng := rest, ""
		if at := strings.LastIndexByte(rest, '@'); at > 0 {
			target, rng = rest[:at], rest[at+1:]
		}
		s.name, s.asName, s.requested, s.form = target, name, rng, rangeForm(rng)
	case strings.HasPrefix(t, "workspace:"):
		s.form, s.source = model.FormWorkspace, model.ReqWorkspace
	case strings.HasPrefix(t, "catalog:"):
		s.form = model.FormCatalog
	case strings.HasPrefix(t, "file:") || strings.HasPrefix(t, "link:"):
		s.form, s.source, s.location = model.FormPath, model.ReqPath, t[strings.IndexByte(t, ':')+1:]
	case strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://"):
		s.form, s.source, s.location = model.FormURL, model.ReqURL, t
	case strings.HasPrefix(t, "git+") || strings.HasPrefix(t, "git:") || strings.HasPrefix(t, "git@") ||
		strings.HasPrefix(t, "github:") || strings.HasPrefix(t, "gitlab:") || strings.HasPrefix(t, "bitbucket:") ||
		strings.HasPrefix(t, "gist:") || gitShorthand.MatchString(t):
		s.form, s.source, s.location = model.FormRef, model.ReqGit, t
		if _, ref, ok := strings.Cut(t, "#"); ok {
			s.revision = ref
		}
	case strings.HasPrefix(t, ".") || strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~"):
		s.form, s.source, s.location = model.FormPath, model.ReqPath, t
	default:
		s.form = rangeForm(t)
	}
	return s
}

// rangeForm is how a registry version specifier is written: none, "*", "x" or a dist-tag (a name the registry
// maps to a version when installed: "latest", "next") is any version; one exact version is exact; anything else is
// a range.
func rangeForm(v string) model.RequireForm {
	v = strings.TrimSpace(v)
	switch {
	case v == "" || v == "*" || v == "x" || v == "X":
		return model.FormAny
	case exactVersion.MatchString(v):
		return model.FormExact
	case distTag.MatchString(v):
		return model.FormAny
	}
	return model.FormRange
}

// require adds the requirement row of entry r of package pk: to the repository module of a workspace member or a
// path into the checkout, else to the dependency row of the version the covering lockfile's entry selects (none:
// exact for an exact version or a commit, Open Unpinned otherwise; Open Configuration when the lockfile does not
// read; Open MissingDependency for a path outside the checkout).
func (b *moduleRows) require(m *manifests, pk *pkgJSON, r pkgRequire) {
	s := readSpec(r.name, r.spec)
	compl, reason := model.CompletenessExact, model.ReasonInvalid
	version, integrity, location, registry := "", "", s.location, ""
	lockFile, lockLine := "", uint32(0)
	to, inside := uint32(0), false
	switch s.form {
	case model.FormPath:
		if dir := join(pk.dir, s.location); dir != "" {
			to, inside = b.repo[dir]
		}
		if !inside {
			compl, reason = model.CompletenessOpen, model.ReasonMissingDependency
		}
	case model.FormRef, model.FormURL: // a git or URL source: its code is never a package of the checkout
	case model.FormAny, model.FormCatalog, model.FormExact, model.FormRange, model.FormWorkspace:
		if dir, ok := m.linkedPackage(pk.dir, r.name); ok {
			if row, isPkg := b.repo[dir]; isPkg {
				to, inside, s.source = row, true, model.ReqWorkspace
			}
		}
		if !inside && s.form == model.FormWorkspace {
			compl, reason = model.CompletenessOpen, model.ReasonConfiguration // no member of its workspace has the name
		}
	}
	if !inside && reason == model.ReasonInvalid {
		switch l := m.locks.Covering(pk.dir); {
		case l != nil && l.Err != "":
			compl, reason = model.CompletenessOpen, model.ReasonConfiguration
		default:
			e, ok := npm.LockEntry{}, false
			if l != nil {
				e, ok = l.Entry(pk.dir, r.name, r.spec)
			}
			switch {
			case ok:
				version, integrity, lockFile, lockLine = e.Version, e.Integrity, l.Path, e.Line
				switch s.source {
				case model.ReqGit, model.ReqURL:
					if e.Resolved != "" {
						location = e.Resolved
					}
				case model.ReqRegistry:
					if u, err := url.Parse(e.Resolved); err == nil && (u.Scheme == "http" || u.Scheme == "https") && !npm.DefaultRegistries[u.Host] {
						s.source, registry = model.ReqOtherRegistry, u.Scheme+"://"+u.Host
					}
				case model.ReqOtherRegistry, model.ReqPath, model.ReqReplaced, model.ReqWorkspace:
					// a path or workspace member went to its repository module; npm states no other registry or
					// replacement in the specifier
				}
			case s.form == model.FormExact:
				version = strings.TrimLeft(s.requested, "=v")
			case s.form == model.FormRef && commitRef.MatchString(s.revision):
			default:
				compl, reason = model.CompletenessOpen, model.ReasonUnpinned
			}
		}
	}
	if !inside {
		to = b.dep(s.name, version, location, integrity)
	}
	q := &b.f.Requirements
	q.From, q.To, q.AsName = append(q.From, b.repo[pk.dir]), append(q.To, to), append(q.AsName, b.str(s.asName))
	q.Requested, q.Form, q.Revision = append(q.Requested, b.str(s.requested)), append(q.Form, s.form), append(q.Revision, b.str(s.revision))
	q.Source, q.Registry, q.Groups = append(q.Source, s.source), append(q.Registry, b.str(registry)), append(q.Groups, fieldGroups[r.field])
	q.GroupName, q.Relation = append(q.GroupName, model.NoStr), append(q.Relation, model.RelationDirect)
	q.SiteFile, q.SiteLine = append(q.SiteFile, b.str(pk.path)), append(q.SiteLine, r.line)
	q.ReplaceFile, q.ReplaceLine = append(q.ReplaceFile, model.NoStr), append(q.ReplaceLine, 0)
	q.LockFile, q.LockLine = append(q.LockFile, b.str(lockFile)), append(q.LockLine, lockLine)
	q.Compl, q.Reason = append(q.Compl, compl), append(q.Reason, reason)
}
