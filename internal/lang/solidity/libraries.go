package solidity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// The libraries of a Foundry project. forge install keeps each library as a git submodule below a
// library directory, and what the files say of it is in three places: .gitmodules (at the repository's root) names the
// submodule's directory and its repository, foundry.lock (at the project's root, since Foundry 1.3) the commit and the
// tag or branch it was installed from, and the library's own package.json the version it states. The commit git itself
// records (a gitlink) is in git's tree and in no file: the run is told it (lang.Libraries.Submodules). A checkout made without its submodules holds an empty directory
// for each, which is no directory at all in a list of files: the library is known by .gitmodules and foundry.lock alone.

const (
	gitmodulesName  = ".gitmodules"
	foundryLockName = "foundry.lock"
)

// submodule is one submodule .gitmodules declares.
type submodule struct {
	path, url string // url: without credentials
	line      uint32 // of its section
}

// lockedLibrary is one entry of foundry.lock.
type lockedLibrary struct {
	rev, tag string // the commit; the tag it was installed from, "" when none
	line     uint32 // of its key
}

// library is one library of a project.
type library struct {
	name    string // its directory below the library directory
	dir     string // its directory from the project's root (lib/forge-std)
	present bool   // the checkout holds files of it
	stated  string // the version its own package.json states, "" when none
	sub     *submodule
	lock    *lockedLibrary
	lockErr bool   // the project's foundry.lock does not read
	commit  string // the commit git records at its directory (lang.Libraries.Submodules), "" when the run was told none
}

// version is the version of the library as far as a file states it: what its own package.json says, for
// the code compiled is the checkout's; with none, the tag the lock names, when it is a version. The commit after a
// release states the release's version too, so a version is what the library says of itself and never that its code is
// the release's.
func (l *library) version() string {
	if l.stated != "" {
		return l.stated
	}
	return l.tagged()
}

// tagged is the version the lock's tag names (v1.9.3), "" when it names none.
func (l *library) tagged() string {
	if l.lock == nil || l.moved() {
		return ""
	}
	v := strings.TrimPrefix(l.lock.tag, "v")
	if _, ok := parseVersion(v); !ok {
		return ""
	}
	return v
}

// moved reports a library whose lock names another commit than git records: the code a checkout gives is git's.
func (l *library) moved() bool {
	return l.commit != "" && l.lock != nil && !strings.HasPrefix(l.commit, l.lock.rev)
}

// revision is the commit of the library's code: the one git records, else the lock's, "" when neither is known.
func (l *library) revision() string {
	if l.commit == "" && l.lock != nil {
		return l.lock.rev
	}
	return l.commit
}

// location is where the library's code comes from: its repository, at its commit when that is known; its directory when
// no file names a repository.
func (l *library) location(root string) string {
	if l.sub == nil || l.sub.url == "" {
		return joinPath(root, l.dir)
	}
	if rev := l.revision(); rev != "" {
		return l.sub.url + "#" + rev
	}
	return l.sub.url
}

// selected is how far the files fix the code the build takes: the checkout's own files, the commit git records and a
// locked commit do. A library that is only declared, of a run told no commit, is at none known; a lock and a library
// that name different versions, or a lock and git that name different commits, contradict each other.
func (l *library) selected() (model.Completeness, model.Reason) {
	switch t := l.tagged(); {
	case l.moved(), l.present && l.stated != "" && t != "" && l.stated != t, !l.present && l.revision() == "" && l.lockErr:
		return model.CompletenessOpen, model.ReasonConfiguration
	case l.present, l.revision() != "":
		return model.CompletenessExact, model.ReasonInvalid
	}
	return model.CompletenessOpen, model.ReasonUnpinned
}

// readLibraries finds the libraries of every Foundry project: the directories below its library directories that hold
// files, the submodules declared there, and the entries of its lock.
func (p *plan) readLibraries() {
	for _, pr := range p.projects {
		if pr.kind != projFoundry || pr.err != "" {
			continue
		}
		g := p.gitmodulesAt(pr.root)
		if g == nil {
			g = &gitmodulesFile{}
		}
		if g.err != "" {
			pr.librariesErr = g.path + ": " + g.err
			continue
		}
		pr.gitmodules = g.path
		p.projectLibraries(pr, g.subs)
	}
}

func (p *plan) projectLibraries(pr *project, subs []submodule) {
	lockPath := joinPath(pr.root, foundryLockName)
	locked, lockErr := map[string]*lockedLibrary{}, false
	if b, ok := p.readManifest(lockPath); ok {
		var err error
		if locked, err = readFoundryLock(b); err != nil {
			p.unreadManifests = append(p.unreadManifests, lockPath+": "+err.Error())
			locked, lockErr = map[string]*lockedLibrary{}, true
		}
	}
	byDir := map[string]*library{}
	for _, l := range pr.libs {
		lib := path.Clean(l)
		if path.Base(lib) == "node_modules" {
			continue
		}
		at := func(dir string) *library {
			if byDir[dir] == nil {
				byDir[dir] = &library{name: relTo(dir, lib), dir: dir, lockErr: lockErr}
			}
			return byDir[dir]
		}
		for i, s := range subs {
			if dir := relTo(s.path, pr.root); under(s.path, joinPath(pr.root, lib)) && dir != lib {
				at(dir).sub = &subs[i]
			}
		}
		for dir, e := range locked {
			if under(dir, lib) && dir != lib {
				at(dir).lock = e
			}
		}
		for _, name := range p.childDirs(joinPath(pr.root, lib)) {
			dir := lib + "/" + name
			if p.holdsBeside(joinPath(pr.root, dir), pr.root, byDir) {
				at(dir)
			}
		}
	}
	for _, l := range byDir {
		if p.lang.libs != nil {
			l.commit = p.lang.libs.Submodules[joinPath(pr.root, l.dir)]
		}
		l.present = p.checkedOut(joinPath(pr.root, l.dir))
		man := joinPath(pr.root, l.dir+"/package.json")
		b, ok := p.readManifest(man)
		if !ok {
			continue
		}
		l.present = true
		var m struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(b, &m); err != nil {
			p.unreadManifests = append(p.unreadManifests, man+": "+err.Error())
			continue
		}
		l.stated = m.Version
	}
	pr.libraries = make([]*library, 0, len(byDir))
	for _, l := range byDir {
		pr.libraries = append(pr.libraries, l)
	}
	sort.Slice(pr.libraries, func(i, j int) bool { return pr.libraries[i].dir < pr.libraries[j].dir })
}

// libraryDir is the directory (from the project's root) of the project's library of that name, "" when it has none.
func (pr *project) libraryDir(name string) string {
	if pr == nil {
		return ""
	}
	for _, l := range pr.libraries {
		if l.name == name {
			return l.dir
		}
	}
	return ""
}

// holdsBeside reports a directory that holds a file of its own: one in none of the libraries declared below it. A
// directory that only groups libraries (lib/<owner>/<name>) holds none and is no library.
func (p *plan) holdsBeside(dir, root string, declared map[string]*library) bool {
	for _, f := range p.files[:p.nReal] {
		if !strings.HasPrefix(f.Path, dir+"/") {
			continue
		}
		own := true
		for d := range declared {
			d = joinPath(root, d)
			if d != dir && under(d, dir) && under(f.Path, d) {
				own = false
				break
			}
		}
		if own {
			return true
		}
	}
	return false
}

// librarySelection is the version stated of the library at dir (from the project's root); none for a directory that is
// no library of the project, as a library's own nested one (lib/a/lib/b): what another copy states says nothing of it.
func (p *plan) librarySelection(pr *project, dir string) selection {
	for _, l := range pr.libraries {
		if l.dir != dir {
			continue
		}
		v := l.version()
		ver, ok := parseVersion(v)
		if !ok {
			return selection{}
		}
		return selection{version: v, ver: ver, exact: true}
	}
	return selection{}
}

// readGitmodules reads .gitmodules, a file of git's configuration syntax (git-config, "Syntax"): the sections
// [submodule "name"], each with its path and url.
func readGitmodules(raw []byte) ([]submodule, error) {
	var out []submodule
	in := false
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || line[0] == '#' || line[0] == ';':
			continue
		case line[0] == '[':
			end := strings.LastIndexByte(line, ']')
			if end < 0 {
				return nil, fmt.Errorf("line %d: a section with no ]", i+1)
			}
			if rest := strings.TrimSpace(line[end+1:]); rest != "" && rest[0] != '#' && rest[0] != ';' {
				return nil, fmt.Errorf("line %d: text after a section's ]", i+1)
			}
			kind, _, _ := strings.Cut(line[1:end], " ")
			if in = strings.EqualFold(strings.TrimSpace(kind), "submodule"); in {
				out = append(out, submodule{line: uint32(i + 1)}) //nolint:gosec // a line of a file read whole
			}
			continue
		case !in:
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		if value = strings.TrimSpace(value); !strings.HasPrefix(value, `"`) {
			if c := strings.IndexAny(value, "#;"); c >= 0 { // a comment, outside quotes
				value = strings.TrimSpace(value[:c])
			}
		}
		value = strings.Trim(value, `"`)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "path":
			out[len(out)-1].path = path.Clean(value)
		case "url":
			out[len(out)-1].url = withheld.WithoutCredentials(value)
		}
	}
	kept := out[:0]
	for _, s := range out {
		if s.path != "" { // git ignores a submodule with no path
			kept = append(kept, s)
		}
	}
	return kept, nil
}

// readFoundryLock reads foundry.lock as forge writes it (crates/cli/src/lockfile.rs, DepIdentifier): per library
// directory, from the project's root, {"rev"}, or {"tag": {"name", "rev"}}, or {"branch": {"name", "rev"}}.
func readFoundryLock(raw []byte) (map[string]*lockedLibrary, error) {
	type named struct {
		Name string `json:"name"`
		Rev  string `json:"rev"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("not an object (%w)", err)
	}
	out := map[string]*lockedLibrary{}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return nil, err
		}
		key, line := t.(string), 1+bytes.Count(raw[:d.InputOffset()], []byte("\n"))
		var e struct {
			Rev         string
			Tag, Branch *named
		}
		if err := d.Decode(&e); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		l := &lockedLibrary{rev: e.Rev, line: uint32(line)} //nolint:gosec // a line of a file read whole
		switch {
		case e.Tag != nil:
			l.rev, l.tag = e.Tag.Rev, e.Tag.Name
		case e.Branch != nil:
			l.rev = e.Branch.Rev
		}
		if l.rev == "" {
			return nil, fmt.Errorf("%s: no commit", key)
		}
		out[path.Clean(key)] = l
	}
	_, err := d.Token()
	return out, err
}

// libraryRequirement writes the module row of library l of the project whose row is from, and its requirement.
func (p *plan) libraryRequirement(f *model.ModuleFacts, str func(string) model.StrIx, dep func(name, version, location string) uint32, from uint32, pr *project, l *library) {
	lockPath := joinPath(pr.root, foundryLockName)
	version := l.version()
	compl, reason := l.selected()
	q := &f.Requirements
	source, rev, siteFile, siteLine, lockFile, lockLine := model.ReqPath, l.revision(), "", uint32(0), "", uint32(0)
	if l.sub != nil {
		source, siteFile, siteLine = model.ReqGit, pr.gitmodules, l.sub.line
	}
	if l.lock != nil {
		source, lockFile, lockLine = model.ReqGit, lockPath, l.lock.line
	}
	q.From, q.To, q.AsName = append(q.From, from), append(q.To, dep(l.name, version, l.location(pr.root))), append(q.AsName, model.NoStr)
	q.Requested, q.Form, q.Revision = append(q.Requested, str(l.dir)), append(q.Form, model.FormPath), append(q.Revision, str(rev))
	q.Source, q.Registry, q.Groups = append(q.Source, source), append(q.Registry, model.NoStr), append(q.Groups, model.GroupProduction)
	q.GroupName, q.Relation = append(q.GroupName, model.NoStr), append(q.Relation, model.RelationDirect)
	q.SiteFile, q.SiteLine = append(q.SiteFile, str(siteFile)), append(q.SiteLine, siteLine)
	q.ReplaceFile, q.ReplaceLine = append(q.ReplaceFile, model.NoStr), append(q.ReplaceLine, 0)
	q.LockFile, q.LockLine = append(q.LockFile, str(lockFile)), append(q.LockLine, lockLine)
	q.Compl, q.Reason = append(q.Compl, compl), append(q.Reason, reason)
}
