package python

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// ecosystem is the module ecosystem the language declares.
const ecosystem = "pypi"

// The manifest and the lockfile the language reads (Python: PEP 621 [project] dependencies, uv.lock).
const (
	pyproject = "pyproject.toml"
	uvLock    = "uv.lock"
)

// Manifests are pyproject.toml and the lockfiles (uv.lock, poetry.lock, Pipfile.lock and requirements.txt,
// front.Dependencies) of the checkout's root and of every directory holding or above one of the unit's files: a
// project's root need not be the checkout's (a product checkout holds each repository under its own directory); and
// setup.cfg beside or above the unit's files, which with pyproject.toml says which modules outside code can import
// (distribution.go). A site-packages directory's files are an installed dependency's: no manifest of theirs is the
// repository's.
func (l *Language) Manifests(files []string) []string {
	set := map[string]bool{}
	for _, d := range manifestDirs(files, l.ToolVendored) {
		for _, name := range append([]string{pyproject, setupCfg}, lockNames...) {
			set[d+name] = true
		}
	}
	return sortedKeys(set)
}

// project is what the language reads of pyproject.toml.
type project struct {
	Project struct {
		Name                 string              `toml:"name"`
		Version              string              `toml:"version"`
		Dependencies         []string            `toml:"dependencies"`
		OptionalDependencies map[string][]string `toml:"optional-dependencies"`
	} `toml:"project"`
	DependencyGroups map[string][]any `toml:"dependency-groups"`
}

// lock is what the language reads of uv.lock: each package's name, version and source.
type lock struct {
	Package []struct {
		Name    string `toml:"name"`
		Version string `toml:"version"`
		Source  struct {
			Registry string `toml:"registry"`
			Git      string `toml:"git"`
			URL      string `toml:"url"`
			Path     string `toml:"path"`
			// Directory is a project that is installed from its directory
			Directory string `toml:"directory"`
			Editable  string `toml:"editable"`
			Virtual   string `toml:"virtual"`
		} `toml:"source"`
		Sdist *struct {
			URL  string `toml:"url"`
			Hash string `toml:"hash"`
		} `toml:"sdist"`
		Wheels []struct {
			URL  string `toml:"url"`
			Hash string `toml:"hash"`
		} `toml:"wheels"`
	} `toml:"package"`
}

// NormalizedName is a distribution name as PEP 503 compares them (lang.PyPIName, the one implementation, which the
// held directory is named by too).
func NormalizedName(name string) string { return lang.PyPIName(name) }

// requirementName is the distribution a PEP 508 requirement names: the name before any extras, version, marker or
// URL part.
func requirementName(req string) string {
	end := strings.IndexAny(req, " ;[<>=!~@(")
	if end < 0 {
		end = len(req)
	}
	return strings.TrimSpace(req[:end])
}

// locked is one registry package a lockfile selects: its name as the lock writes it, its version, the integrity of
// the archive the acquisition takes (the pure-Python wheel when the version has one, else the sdist; every hash an
// entry lists when the lock names no archive, lang.HashListSep), the 1-based line of its entry (0 when the entry's
// line is not found) and the lockfile. A uv.lock entry also names that archive's URL; a uv.lock entry and a
// poetry.lock entry of another index name the index it comes from (its source registry).
type locked struct {
	name, version, integrity string
	url, index               string
	line                     uint32
	file                     string
}

// registry are the lock's registry packages in file order; the project itself and a path, editable or git source
// have no registry version and are not among them. raw is the lock's text, for the entries' lines.
func (l *lock) registry(raw []byte) []locked {
	lines := headerLines(raw, "[[package]]") // the line of each [[package]] header, in file order
	var out []locked
	for i, p := range l.Package {
		if p.Source.Registry == "" {
			continue
		}
		s := locked{name: p.Name, version: p.Version, file: uvLock, index: withheld.WithoutCredentials(p.Source.Registry)}
		if len(lines) == len(l.Package) {
			s.line = lines[i]
		}
		for _, w := range p.Wheels {
			if strings.HasSuffix(w.URL, pureWheelSuffix) {
				s.integrity, s.url = w.Hash, withheld.WithoutCredentials(w.URL)
				break
			}
		}
		if s.integrity == "" && p.Sdist != nil {
			s.integrity, s.url = p.Sdist.Hash, withheld.WithoutCredentials(p.Sdist.URL)
		}
		out = append(out, s)
	}
	return out
}

// remote are the lock's packages installed from a git repository, an archive URL or a path outside the project, by PEP 503 name:
// where each comes from. They have no registry version; the project itself and a path inside it are the checkout's.
func (l *lock) remote() map[string]string {
	out := map[string]string{}
	for _, p := range l.Package {
		switch {
		case p.Source.Git != "":
			out[NormalizedName(p.Name)] = withheld.WithoutCredentials(p.Source.Git)
		case p.Source.URL != "":
			out[NormalizedName(p.Name)] = withheld.WithoutCredentials(p.Source.URL)
		default:
			for _, at := range []string{p.Source.Path, p.Source.Directory, p.Source.Editable} {
				if outside(at) {
					out[NormalizedName(p.Name)] = at
				}
			}
		}
	}
	return out
}

// outside reports whether a path that a lockfile names leads out of the directory the lockfile is in.
func outside(at string) bool {
	return strings.HasPrefix(at, "../") || at == ".." || strings.HasPrefix(at, "/")
}

// declared is one requirement the project states: its PEP 508 text (without credentials) and the group it is declared in; file and line
// are where it is written (file "": pyproject.toml, at the line of its own array element; 0 when not found).
type declared struct {
	req       string
	groups    model.RequireGroup
	groupName string // "optional:<extra>" or "group:<group>"; "" for [project] dependencies
	file      string
	line      uint32
}

// manifests are pyproject.toml and the lockfiles as read: the one reading Modules and Dependency both answer from,
// so an external import names a dependency only when the module portion holds its row.
type manifests struct {
	name, version string
	manifest      string // the file the project's row names: pyproject.toml, else the lock that stands alone
	// readable is false when a file does not parse or pyproject.toml states a requirement that names no
	// distribution or a dependency group that cannot be read: the project is then Open, with no dependency rows.
	readable bool
	declared []declared
	locked   []locked
	byName   map[string][]locked // the locked packages of each PEP 503 normalized name
	remote   map[string]string   // the lockfiles' packages that no registry has: where each comes from (lock.remote)
}

// manifestReading is the last reading of a unit's manifests, kept by the files' hash: the kit asks Dependency once
// per library package the unit refers to, each time with the same files (measured: 1.3 s of a 3.3 s resolve unit
// went to decoding one 79-package uv.lock again per package).
type manifestReading struct {
	mu  sync.Mutex
	key [sha256.Size]byte
	m   *manifests
	ok  bool
	set bool
}

// read is readManifests of contents, decoded once per content.
func (r *manifestReading) read(contents map[string][]byte) (*manifests, bool) {
	var text []byte
	for _, name := range sortedKeys(contents) {
		b := contents[name]
		// each file's name and length go before its bytes, so two file sets never hash alike
		text = append(fmt.Appendf(text, "%s %d\n", name, len(b)), b...)
	}
	key := sha256.Sum256(text)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.set || r.key != key {
		r.m, r.ok = readManifests(contents)
		r.key, r.set = key, true
	}
	return r.m, r.ok
}

// readManifests reads the unit's manifests: those of each project root among contents (projectRoots), merged into
// one reading. ok false when there is no project: no directory holds a pyproject.toml, or either of the files that
// state an install without one (a Pipfile.lock, a requirements.txt). One root is read as it stands. Of several, the
// project row is the first root's (path order: the checkout's root, else the shallowest), the requirements are every
// root's, and a version two roots lock is one locked version: a distribution the roots lock at different versions
// holds several, which the environment chooses between, as within one root. A root that does not read makes the
// whole reading unreadable.
func readManifests(contents map[string][]byte) (m *manifests, ok bool) {
	roots := projectRoots(contents)
	if len(roots) == 0 {
		return nil, false
	}
	m, _ = readManifestsAt(contents, roots[0])
	if len(roots) == 1 || !m.readable {
		return m, true
	}
	locks := [][]locked{m.locked}
	for _, d := range roots[1:] {
		o, _ := readManifestsAt(contents, d)
		if !o.readable {
			m.readable, m.declared, m.locked, m.byName, m.remote = false, nil, nil, map[string][]locked{}, nil
			return m, true
		}
		m.declared = append(m.declared, o.declared...)
		locks = append(locks, o.locked)
		for k, v := range o.remote {
			if _, seen := m.remote[k]; !seen {
				m.remote[k] = v
			}
		}
	}
	m.locked = mergeLocks(locks...)
	m.byName = map[string][]locked{}
	for _, p := range m.locked {
		n := NormalizedName(p.name)
		m.byName[n] = append(m.byName[n], p)
	}
	return m, true
}

// projectRoots are the directories of contents ("" the checkout's root, else "<dir>/") holding a file that makes a
// project (readManifestsAt): a pyproject.toml, a Pipfile.lock or a requirements.txt; in path order.
func projectRoots(contents map[string][]byte) []string {
	set := map[string]bool{}
	for p := range contents {
		dir, name := "", p
		if i := strings.LastIndexByte(p, '/'); i >= 0 {
			dir, name = p[:i+1], p[i+1:]
		}
		if name == pyproject || name == pipfileLock || name == requirementsFile {
			set[dir] = true
		}
	}
	return sortedKeys(set)
}

// readManifestsAt reads the manifests of the project rooted at dir ("" or "<dir>/"); ok false when dir holds no
// project: no pyproject.toml, and neither of the files that state an install without one (a Pipfile.lock, a
// requirements.txt). Every file a row names is named by its checkout path.
func readManifestsAt(contents map[string][]byte, dir string) (m *manifests, ok bool) {
	m, ok = readRootManifests(func(name string) ([]byte, bool) { b, ok := contents[dir+name]; return b, ok })
	if m == nil || dir == "" {
		return m, ok
	}
	m.manifest = dir + m.manifest
	for i := range m.declared {
		if m.declared[i].file == "" {
			m.declared[i].file = pyproject
		}
		m.declared[i].file = dir + m.declared[i].file
	}
	for i := range m.locked {
		m.locked[i].file = dir + m.locked[i].file
	}
	for _, vs := range m.byName {
		for i := range vs {
			vs[i].file = dir + vs[i].file
		}
	}
	return m, ok
}

// readRootManifests reads one project's manifests, each by its name in the project's root (file); ok false when
// there is no project.
func readRootManifests(file func(name string) ([]byte, bool)) (m *manifests, ok bool) {
	raw, hasProject := file(pyproject)
	pipRaw, hasPipfile := file(pipfileLock)
	reqRaw, hasRequirements := file(requirementsFile)
	m = &manifests{byName: map[string][]locked{}, manifest: pyproject}
	switch {
	case hasProject:
	case hasPipfile:
		m.manifest = pipfileLock
	case hasRequirements:
		m.manifest = requirementsFile
	default:
		return nil, false
	}
	var pj project
	if hasProject {
		if _, err := toml.Decode(string(raw), &pj); err != nil {
			return m, true
		}
	}
	m.name, m.version = pj.Project.Name, pj.Project.Version
	var lk lock
	l, haveLock := file(uvLock)
	if haveLock {
		if _, err := toml.Decode(string(l), &lk); err != nil {
			return m, true
		}
	}
	var poetry, pipfile []locked
	if b, ok := file(poetryLock); ok {
		var err error
		if poetry, err = readPoetryLock(b); err != nil {
			return m, true
		}
	}
	if hasPipfile {
		var err error
		if pipfile, err = readPipfileLock(pipRaw); err != nil {
			return m, true
		}
	}
	if m.declared, ok = pj.requirements(raw); !ok {
		return m, true
	}
	var pinned []locked
	if hasRequirements {
		var stated []declared
		pinned, stated = readRequirements(reqRaw)
		m.declared = append(m.declared, stated...)
	}
	m.readable = true
	m.locked = mergeLocks(lk.registry(l), poetry, pipfile, pinned)
	m.remote = lk.remote()
	poetryRaw, _ := file(poetryLock)
	for _, of := range []map[string]string{poetryRemote(poetryRaw), pipfileRemote(pipRaw), requirementsRemote(m.declared)} {
		for name, from := range of {
			if _, seen := m.remote[name]; !seen {
				m.remote[name] = from
			}
		}
	}
	for _, p := range m.locked {
		n := NormalizedName(p.name)
		m.byName[n] = append(m.byName[n], p)
	}
	return m, true
}

// requirements are the requirements the project declares, in the order [project] dependencies, each extra of
// [project.optional-dependencies] by name, each group of [dependency-groups] by name (PEP 735: a group's
// {include-group = "g"} entry stands for g's requirements). ok false when a requirement names no distribution or a
// group has an entry that is neither, includes a group the table does not have, or includes itself.
//
// Each requirement's line is the one its own array element is written on in raw (lang.ReadTOMLLines): a requirement whose
// text two groups both hold is at each group's own line, and one a group includes at the included group's.
func (pj *project) requirements(raw []byte) (out []declared, ok bool) {
	lines := lang.ReadTOMLLines(raw)
	add := func(req string, line uint32, groups model.RequireGroup, groupName string) bool {
		req = withheld.WithoutCredentials(req)
		if requirementName(req) == "" {
			return false
		}
		out = append(out, declared{req: req, groups: groups, groupName: groupName, line: line})
		return true
	}
	for i, req := range pj.Project.Dependencies {
		if !add(req, lines.Entry("project.dependencies", i, req), model.GroupProduction, "") {
			return nil, false
		}
	}
	for _, extra := range sortedKeys(pj.Project.OptionalDependencies) {
		for i, req := range pj.Project.OptionalDependencies[extra] {
			// an extra's requirements are in the published metadata, installed on request
			line := lines.Entry("project.optional-dependencies."+extra, i, req)
			if !add(req, line, model.GroupProduction|model.GroupOptional, "optional:"+extra) {
				return nil, false
			}
		}
	}
	for _, group := range sortedKeys(pj.DependencyGroups) {
		reqs, ok := pj.groupRequirements(group, map[string]bool{}, lines)
		if !ok {
			return nil, false
		}
		for _, r := range reqs {
			// a dependency group is never in the published metadata: it is what developing the project needs
			if !add(r.req, r.line, model.GroupDev, "group:"+group) {
				return nil, false
			}
		}
	}
	return out, true
}

// groupEntry is one requirement of a dependency group and the line of pyproject.toml writing it (0: not found).
type groupEntry struct {
	req  string
	line uint32
}

// groupRequirements are the requirements of dependency group g with its included groups' in place; open are the
// groups being expanded (an include cycle is not readable).
func (pj *project) groupRequirements(g string, open map[string]bool, lines *lang.TOMLLines) (out []groupEntry, ok bool) {
	entries, ok := pj.DependencyGroups[g]
	if !ok || open[g] {
		return nil, false
	}
	open[g] = true
	defer delete(open, g)
	for i, e := range entries {
		switch v := e.(type) {
		case string:
			out = append(out, groupEntry{req: v, line: lines.Entry("dependency-groups."+g, i, v)})
		case map[string]any:
			inc, isName := v["include-group"].(string)
			if !isName || len(v) != 1 {
				return nil, false
			}
			reqs, ok := pj.groupRequirements(inc, open, lines)
			if !ok {
				return nil, false
			}
			out = append(out, reqs...)
		default:
			return nil, false
		}
	}
	return out, true
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Dependency is the dependency library package pkg ("py:<module>") belongs to: the locked registry distribution its
// top-level module names (PEP 503 normalized), at the version the lockfiles select; with no version when they hold
// several versions of it (which one is installed depends on the environment). An import whose name is not its
// distribution's (import yaml for PyYAML) has none here: the manifests do not state a distribution's import names
// (a unit reading its libraries finds them in the held distributions, library_held.go).
func (l *Language) Dependency(contents map[string][]byte, pkg string) (front.Dependency, bool) {
	mod, ok := strings.CutPrefix(pkg, "py:")
	if !ok {
		return front.Dependency{}, false
	}
	top, _, _ := strings.Cut(mod, ".")
	m, ok := l.manifests.read(contents)
	if !ok || !m.readable {
		return front.Dependency{}, false
	}
	return m.dependency(top)
}

// dependency is the locked distribution top-level module top names (PEP 503 normalized).
func (m *manifests) dependency(top string) (front.Dependency, bool) {
	versions := m.byName[NormalizedName(top)]
	switch len(versions) {
	case 0:
		return front.Dependency{}, false
	case 1:
		return front.Dependency{Ecosystem: ecosystem, Name: versions[0].name, Version: versions[0].version}, true
	}
	return front.Dependency{Ecosystem: ecosystem, Name: versions[0].name}, true
}
