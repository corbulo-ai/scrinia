package solidity

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// The libraries of a checkout that stand at one of its directories and whose files it does not hold: the git
// submodules it left unfetched. What names the code of one is the commit git records at its directory
// (lang.Libraries.Submodules) and the repository .gitmodules gives it: together a version of the ecosystem "git", which
// the run may hold (lang.HeldDir). A held one stands at its directory as if checked out.

// mount is one such library, or an npm package a lockfile installs in a node_modules directory (npm.go).
type mount struct {
	dir    string   // its directory from the checkout's root
	url    string   // its repository, "" when .gitmodules states none
	module string   // the repository's identity (lang.GitModule), "" when its URL is none a fetch may take
	commit string   // "" when nothing states it in full; an npm package's version
	pin    *npm.Pin // an npm package's lock entry, nil for a submodule
	why    string   // why the version cannot be fetched, "" when it can
	disk   string   // the directory the run holds its files in, "" when it does not
}

// name is the library and its commit, as far as they are known: what a gap says of code that is not held.
func (m *mount) name() string {
	at := m.module
	if at == "" {
		at = m.url
	}
	if at == "" {
		at = m.dir
	}
	if m.commit == "" {
		if m.pin != nil {
			return at + ", its version not known"
		}
		return at + ", its commit not known"
	}
	return at + "@" + m.commit
}

// planned is m as a version the run looked for.
func (m *mount) planned() lang.PlannedLibrary {
	if m.pin != nil {
		out := m.pin.Planned()
		out.Held, out.NotFetchable = m.disk != "", m.why
		return out
	}
	out := lang.PlannedLibrary{Library: lang.Library{Ecosystem: lang.GitEcosystem, Module: m.module, Version: m.commit}, URL: m.url, Held: m.disk != "", NotFetchable: m.why}
	if out.Module == "" {
		out.Module = m.dir // what the reader knows it by: a version is never left out for having no repository
	}
	if h, ok := lang.GitHash(m.commit); ok {
		out.Hash = h
	}
	return out
}

// gitmodulesFile is the .gitmodules that states the submodules of a directory: the nearest at or above it. A checkout of
// one repository has it at its root; one composed of several has each repository's at that repository's directory.
type gitmodulesFile struct {
	path string
	subs []submodule // their paths from the checkout's root
	err  string      // why it does not read
}

// gitmodulesAt is the .gitmodules of directory dir, nil when no file at or above it is one.
func (p *plan) gitmodulesAt(dir string) *gitmodulesFile {
	for {
		if g := p.readGitmodulesOf(dir); g != nil {
			return g
		}
		if dir == "" {
			return nil
		}
		dir = dirOf(dir)
	}
}

func (p *plan) readGitmodulesOf(dir string) *gitmodulesFile {
	if g, ok := p.gitmodules[dir]; ok {
		return g
	}
	var g *gitmodulesFile
	fp := joinPath(dir, gitmodulesName)
	if b, ok := p.readManifest(fp); ok {
		g = &gitmodulesFile{path: fp}
		subs, err := readGitmodules(b)
		if err != nil {
			g.err = err.Error()
			p.unreadManifests = append(p.unreadManifests, fp+": "+g.err)
		}
		for _, s := range subs {
			s.path = joinPath(dir, s.path)
			g.subs = append(g.subs, s)
		}
	}
	p.gitmodules[dir] = g
	return g
}

// readMounts finds the checkout's mounts: every submodule git records a commit of, and every one a .gitmodules at or above
// a project declares, that the checkout holds no file of.
func (p *plan) readMounts() {
	commits := map[string]string{}
	if p.lang.libs != nil {
		commits = p.lang.libs.Submodules
	}
	at := map[string]*mount{}
	declare := func(g *gitmodulesFile) {
		if g == nil {
			return
		}
		for _, s := range g.subs {
			if at[s.path] == nil {
				at[s.path] = &mount{dir: s.path, url: s.url}
			}
		}
	}
	for _, f := range p.files[:p.nReal] {
		if f.Role == lang.RoleManifest {
			declare(p.gitmodulesAt(dirOf(f.Path)))
		}
	}
	for dir := range commits {
		declare(p.gitmodulesAt(dirOf(dir))) // the submodules of one that is checked out too
		if at[dir] == nil {
			at[dir] = &mount{dir: dir}
		}
	}
	for dir, m := range at {
		if p.hasFilesUnder(dir) {
			continue // checked out: the code is the checkout's
		}
		m.commit = commits[dir]
		if m.commit == "" {
			m.commit = p.lockedCommit(dir)
		}
		m.state()
		p.mounts = append(p.mounts, m)
	}
	sort.Slice(p.mounts, func(i, j int) bool { return p.mounts[i].dir < p.mounts[j].dir })
}

// state sets what m's repository and commit are to a fetch.
func (m *mount) state() {
	_, whole := lang.GitHash(m.commit)
	switch mod, err := lang.GitModule(m.url); {
	case m.url == "":
		m.why = "no " + gitmodulesName + " names its repository"
	case strings.HasPrefix(m.url, "."):
		m.why = fmt.Sprintf("its repository %q is relative to the one it was cloned from, which the index is not told", m.url)
	case err != nil:
		m.why = err.Error()
	case !whole:
		m.module, m.why = mod, "nothing states its commit in full: git records it, and the run was not told"
	default:
		m.module = mod
	}
}

// lockedCommit is the commit the nearest foundry.lock at or above dir that names dir states, "" for none.
func (p *plan) lockedCommit(dir string) string {
	for d := dirOf(dir); ; d = dirOf(d) {
		if b, ok := p.readManifest(joinPath(d, foundryLockName)); ok {
			if locked, err := readFoundryLock(b); err == nil { // one that does not read is counted by its project
				if l := locked[relTo(dir, d)]; l != nil {
					return l.rev
				}
			}
		}
		if d == "" {
			return ""
		}
	}
}

// mountOf is the mount a checkout path is below, nil when none is: the innermost. No submodule is inside an npm package.
func (p *plan) mountOf(fp string) *mount {
	if m := p.packageOf(fp); m != nil {
		return m
	}
	var in *mount
	for _, m := range p.mounts {
		if strings.HasPrefix(fp, m.dir+"/") && (in == nil || len(m.dir) > len(in.dir)) {
			in = m
		}
	}
	return in
}

// lookedIn is the mount an import of name, from project pr's root, that found no file would have been read from: the one its
// path is below; for a direct path of a Foundry project also the one a library directory of the project holds, by the
// path (<lib>/<name>) or by the library's own name, which Foundry derives a remapping of (<library>/… for
// <lib>/<library>/src/…) once its files are there.
func (p *plan) lookedIn(pr *project, name string, direct bool) *mount {
	if fp := inCheckout(joinPath(pr.root, name)); fp != "" {
		if m := p.mountOf(fp); m != nil {
			return m
		}
	}
	if !direct || pr.kind != projFoundry {
		return nil
	}
	first, _, _ := strings.Cut(name, "/")
	for _, l := range pr.libs {
		lib := joinPath(pr.root, path.Clean(l))
		if m := p.mountOf(inCheckout(lib + "/" + name)); m != nil {
			return m
		}
		for _, m := range p.mounts {
			if path.Dir(m.dir) == lib && path.Base(m.dir) == first {
				return m
			}
		}
	}
	return nil
}

// look records that an import of file f led to mount m: the version is one the plan looked for, and a repository file's
// import makes it one the run needs (lang.LibraryPlan.Direct).
func (p *plan) look(f int, m *mount) {
	l := m.planned()
	p.planned.Record(l)
	if !p.isStub(f) && !p.libraryCode(f) { // what a library imports for itself is not fetched
		p.planned.Direct(l.Ecosystem, l.Module, l.Version)
	}
}
