package solidity

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The held source of a library the checkout left unfetched. A mount whose version the run holds stands at
// its directory as if checked out, for the resolution of imports only: the project's remappings, the ones Foundry
// derives from library directories and the library's own submodules apply by the rules a checked-out library is read by.
// A file of it is read as a stub's source unit is (stub_resolve.go): its declarations are what the repository's code
// names, it is no unit of the repository and no body of it is translated. Each is read once a plan, after an import
// reached it: the work is linear in the files the repository's imports reach.

// WithLibraries returns the language reading the held libraries of libs, and told its submodules' commits
// (lang.LibraryAware).
func (l *Language) WithLibraries(libs *lang.Libraries) lang.Language {
	c := *l
	c.libs = libs
	return &c
}

// AdvisoryLibrary reports no library for any package (lang.LibraryAware): advisories name npm packages, which the
// JavaScript tooling's language answers for, and none names a git repository at a commit.
func (*Language) AdvisoryLibrary(string, string, string) (lang.Library, bool, bool) {
	return lang.Library{}, false, false
}

// LibraryEcosystems are git, where the version of a library kept as a submodule is its commit, and npm
// (lang.LibraryPlanner).
func (s *steps) LibraryEcosystems() []string { return []string{lang.GitEcosystem, npm.Ecosystem} }

// LibraryManifest are the ecosystems whose versions the file at p selects (lang.LibraryManifests): what declares the
// submodules and their commits, what declares and locks the npm packages, and what says where an import's path leads:
// into a library of either.
func (s *steps) LibraryManifest(p string) []string {
	switch path.Base(p) {
	case gitmodulesName, foundryLockName:
		return []string{lang.GitEcosystem}
	case foundryName, remappingsName:
		return []string{lang.GitEcosystem, npm.Ecosystem}
	case npm.ManifestName, npm.YarnrcName:
		return []string{npm.Ecosystem}
	}
	if npm.LockNames[path.Base(p)] {
		return []string{npm.Ecosystem}
	}
	return nil
}

// openMounts finds which mounts the run holds. A held library's own submodules, which it does not contain, are mounts
// below it: its .gitmodules names their repositories, and the fetch noted their commits (lang.HeldVerified).
func (p *plan) openMounts() error {
	if p.lang.libs == nil || p.lang.libs.Held == "" {
		return nil
	}
	for next := p.mounts; len(next) > 0; {
		var nested []*mount
		for _, m := range next {
			subs, err := p.open(m)
			if err != nil {
				return fmt.Errorf("the held source of %s: %w", m.name(), err)
			}
			nested = append(nested, subs...)
		}
		p.mounts = append(p.mounts, nested...)
		next = nested
	}
	sort.Slice(p.mounts, func(i, j int) bool { return p.mounts[i].dir < p.mounts[j].dir })
	return nil
}

func (p *plan) open(m *mount) ([]*mount, error) {
	if m.why != "" {
		return nil, nil
	}
	disk, err := lang.HeldDir(p.lang.libs.Held, lang.GitEcosystem, m.module, m.commit)
	if err != nil {
		return nil, err
	}
	hash, held, err := lang.HeldHash(disk)
	if err != nil || !held {
		return nil, err
	}
	if want, _ := lang.GitHash(m.commit); hash != want {
		return nil, fmt.Errorf("it was fetched under %q, not %q", hash, want)
	}
	m.disk = disk
	commits, err := heldSubmodules(disk)
	if err != nil {
		return nil, err
	}
	urls := map[string]string{}
	switch b, err := os.ReadFile(filepath.Join(disk, gitmodulesName)); {
	case err == nil:
		subs, err := readGitmodules(b)
		if err != nil {
			p.unreadManifests = append(p.unreadManifests, m.dir+"/"+gitmodulesName+": "+err.Error())
		}
		for _, s := range subs {
			urls[s.path] = s.url
		}
	case !os.IsNotExist(err):
		return nil, err
	}
	out := make([]*mount, 0, len(commits))
	for _, dir := range sortedText(commits) {
		n := &mount{dir: m.dir + "/" + dir, url: urls[dir], commit: commits[dir]}
		n.state()
		out = append(out, n)
	}
	return out, nil
}

// heldSubmodules are the submodules the fetch of the version held at disk found in its commit, by path: the lines
// `submodule "<path>" <commit>` of lang.HeldVerified.
func heldSubmodules(disk string) (map[string]string, error) {
	b, err := os.ReadFile(filepath.Join(disk, lang.HeldVerified))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, len(b)+1)
	for sc.Scan() {
		rest, ok := strings.CutPrefix(sc.Text(), "submodule ")
		if !ok {
			continue
		}
		i := strings.LastIndexByte(rest, ' ')
		if i < 0 {
			return nil, fmt.Errorf("%s: %q is not a submodule's line", lang.HeldVerified, sc.Text())
		}
		dir, err := strconv.Unquote(rest[:i])
		if err != nil || inCheckout(dir) != dir {
			return nil, fmt.Errorf("%s: %s is no path inside the library", lang.HeldVerified, rest[:i])
		}
		out[dir] = rest[i+1:]
	}
	return out, sc.Err()
}

func sortedText(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// heldAt is the held file or directory a checkout path stands for: its mount and its path on disk; nil when the path is
// below no held library.
func (p *plan) heldAt(fp string) (m *mount, disk string) {
	m = p.mountOf(fp + "/")
	if m == nil || m.disk == "" {
		return nil, ""
	}
	return m, filepath.Join(m.disk, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(fp, m.dir), "/")))
}

// heldUnder reports a held library at or below dir, or dir a directory of one.
func (p *plan) heldUnder(dir string) bool {
	for _, m := range p.mounts {
		if m.disk != "" && under(m.dir, dir) {
			return true
		}
	}
	_, at := p.heldAt(dir)
	if at == "" {
		return false
	}
	fi, err := os.Stat(at)
	if err != nil && !os.IsNotExist(err) {
		p.fail(err)
	}
	return err == nil && fi.IsDir()
}

// heldChildDirs are the names of the directories directly under dir that a held library has, or that lead to one.
func (p *plan) heldChildDirs(dir string) map[string]bool {
	set := map[string]bool{}
	for _, m := range p.mounts {
		if m.disk != "" && m.dir != dir && under(m.dir, dir) {
			name, _, _ := strings.Cut(relTo(m.dir, dir), "/")
			set[name] = true
		}
	}
	if parent := dirOf(dir); path.Base(dir) == "node_modules" { // of the packages installed there, those declared are told
		if man := p.manifestIn(parent); man != nil {
			for pkg := range man.ranges {
				if m := p.packageIn(parent, pkg); m != nil && m.disk != "" {
					name, _, _ := strings.Cut(pkg, "/")
					set[name] = true
				}
			}
		}
	}
	if _, at := p.heldAt(dir); at != "" {
		es, err := os.ReadDir(at)
		if err != nil && !os.IsNotExist(err) {
			p.fail(err)
		}
		for _, e := range es {
			if e.IsDir() {
				set[e.Name()] = true
			}
		}
	}
	return set
}

// heldSource is the held file at the checkout path c, read as a source unit of the plan (added once); ok is false when no
// held library has a Solidity file there.
func (p *plan) heldSource(c string) (int, bool) {
	if i, ok := p.heldUnits[c]; ok {
		return i, true
	}
	if !strings.HasSuffix(c, ".sol") {
		return 0, false
	}
	m, at := p.heldAt(c)
	if m == nil {
		return 0, false
	}
	fi, err := os.Stat(at)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			p.fail(fmt.Errorf("the held source of %s: %w", m.name(), err))
		}
		return 0, false
	}
	if fi.IsDir() {
		return 0, false
	}
	rel := relTo(c, m.dir)
	i := len(p.files)
	p.files = append(p.files, file(p.heldIdentity(m, rel)))
	p.headers, p.outcomes, p.failed = append(p.headers, nil), append(p.outcomes, nil), append(p.failed, "")
	p.stubOf[i] = &stubFile{rel: rel, from: m, at: c, stand: store.StubExact}
	p.heldUnits[c] = i
	p.toRead = append(p.toRead, heldFile{unit: i, disk: at, size: fi.Size()})
	return i, true
}

// heldFile is a held file an import reached: its source unit in the plan and where it is on disk.
type heldFile struct {
	unit int
	disk string
	size int64
}

// readHeldSources reads the held files the imports resolved so far reached, then those their own imports reach, until
// none is left. The files of one round are read and parsed concurrently: at the width the run's units have, within the
// memory the parse of the checkout's files is held to and at its estimate per byte (capacity.UnitWidth, DiscoverMemory,
// SyntaxTreeBytesPerSourceByte), since it is the same work; a file that takes long (forge-std's generated safeconsole.sol)
// does not keep those after it from starting. What depends on the plan, resolving their imports, follows in
// the order the files were found, so a plan is the same at any width.
func (p *plan) readHeldSources(ctx context.Context, lim *capacity.Limits) error {
	perByte := lim.Value(capacity.SyntaxTreeBytesPerSourceByte)
	type read struct {
		header *header
		failed string
	}
	for len(p.toRead) > 0 {
		round := p.toRead
		p.toRead = nil
		units := make([]capacity.Unit, len(round))
		for k, f := range round {
			units[k] = capacity.Unit{Name: p.files[f.unit].Path, Cost: max(f.size, 1) * (1 + perByte)}
		}
		err := capacity.OrderedHeld(ctx, lim, capacity.DiscoverMemory, "the sources of held libraries", units, nil,
			func(ctx context.Context, k int) (read, error) {
				b, err := os.ReadFile(round[k].disk)
				if err != nil {
					return read{}, fmt.Errorf("the held source of %s: %w", units[k].Name, err)
				}
				h, err := p.readHeld(ctx, b)
				r := read{header: h}
				if err != nil { // as a file of the checkout that does not parse: found, and none of its names known
					r = read{failed: err.Error()}
				}
				return r, ctx.Err() // cut off, it says nothing of the file
			},
			func(k int, r read) error {
				p.headers[round[k].unit], p.failed[round[k].unit] = r.header, r.failed
				return nil
			})
		if err != nil {
			return err
		}
		for _, f := range round {
			h := p.headers[f.unit]
			if h == nil {
				continue
			}
			outs := make([]outcome, 0, len(h.Imports))
			for _, im := range h.Imports {
				outs = append(outs, p.resolvePath(f.unit, im.Spec))
			}
			p.outcomes[f.unit] = outs
		}
	}
	return nil
}

// heldIdentity is the package identity of the file at rel of held library m: the source unit name of the package it is a
// unit of, by the layouts a vendored copy is read by (packageCandidates, under the directory it stands at or its
// repository's or package's name), so the catalogue's rules and a stub's callers name one thing; else its repository and path. The
// commit is no part of it: a version is the unit's module (externalRows), as a stub's is.
func (p *plan) heldIdentity(m *mount, rel string) string {
	for _, at := range []string{m.dir, "lib/" + path.Base(m.module), "node_modules/" + m.module} {
		if id, ok := p.unitNamed(nil, at+"/"+rel, false); ok {
			return id
		}
	}
	return m.module + "/" + rel
}

// place is the checkout path file f is read at: its own, or where the held library it is of stands.
func (p *plan) place(f int) string {
	if sf := p.stubOf[f]; sf != nil && sf.from != nil {
		return sf.at
	}
	return p.files[f].Path
}

// libraryCode reports a checkout file that is a library's copy.
func (p *plan) libraryCode(f int) bool { return p.files[f].Class == model.CodeClassVendored }

// binds is the name of the imported file's scope that name, a type's path as written in the importing file, is taken
// from by import im; ok is false when im binds another name.
func (im *importFact) binds(name string) (of string, ok bool) {
	first, rest, _ := strings.Cut(name, ".")
	switch im.Form {
	case formWhole:
		return name, true
	case formAlias:
		return rest, first == im.Alias && rest != ""
	case formMembers:
		for _, m := range im.Members {
			if aliasOr(m) == first {
				return strings.TrimSuffix(m.Name+"."+rest, "."), true
			}
		}
	}
	return "", false
}

// outsideText is what the imports of files reach outside the checkout, each source unit with its library and where its
// imports lead: part of their unit's key, since what a library declares, and what it does not find, no file of the
// checkout states.
func (p *plan) outsideText(files []int) string {
	var b strings.Builder
	for _, f := range p.outside(files) {
		sf := p.stubOf[f]
		fmt.Fprintf(&b, "%s %s %d %s\n", p.files[f].Path, sf.module(), sf.stand, sf.required)
		for _, o := range p.outcomes[f] {
			to := ""
			if o.file >= 0 {
				to = p.files[o.file].Path
			}
			fmt.Fprintf(&b, "\t%s %s %s\n", to, o.reason, o.lookedIn())
		}
	}
	return b.String()
}

// PlannedLibraries are the libraries left unfetched that the repository's code needs (lang.LibraryPlanner): each an import of a
// repository file leads to, and each that holds a contract a repository contract inherits, at any depth: the two are
// compiled into one contract, whichever library imports it.
func (s *steps) PlannedLibraries(context.Context) ([]lang.PlannedLibrary, error) {
	if s.plan == nil {
		return nil, nil
	}
	return s.plan.planned.Sorted(), nil
}

// inheritedLibraries marks the libraries of the bases that are not found of the contracts of the repository's own files as
// needed.
func (p *plan) inheritedLibraries() {
	for _, f := range p.sources() {
		if p.libraryCode(f) {
			continue
		}
		for _, c := range p.headers[f].Contracts {
			k := ckey{f, c.Name}
			for _, m := range p.linearize(k).declaring(k) {
				if sf := p.stubOf[m.file]; sf != nil {
					p.need(sf.mounts...) // read from a stub in the place of the library's file
				}
				if cf := p.contractOf(m); cf != nil {
					for _, b := range cf.Bases {
						p.need(p.sourceOfMissing(m.file, b)...)
					}
				}
			}
		}
	}
}

// need marks libraries the run looked for as needed by the repository's code.
func (p *plan) need(ms ...*mount) {
	for _, m := range ms {
		l := m.planned()
		p.planned.Record(l)
		p.planned.Direct(l.Ecosystem, l.Module, l.Version)
	}
}

// sourceOfMissing are the libraries that may declare name, written in file f, where no file read declares it: those of
// f's imports that lead to no file and may bind the name, followed through the files whose names f's imports bind.
func (p *plan) sourceOfMissing(f int, name string) []*mount {
	if _, why := p.globalType(f, strings.Split(name, ".")); why == model.ReasonInvalid {
		return nil
	}
	var out []*mount
	type at struct {
		file int
		name string
	}
	seen := map[at]bool{}
	for next := []at{{f, name}}; len(next) > 0; next = next[1:] {
		a := next[0]
		if seen[a] || p.headers[a.file] == nil {
			continue
		}
		seen[a] = true
		for k, im := range p.headers[a.file].Imports {
			of, binds := im.binds(a.name)
			o := p.outcomes[a.file][k]
			switch {
			case !binds:
			case o.file >= 0:
				next = append(next, at{o.file, of})
			case o.mount != nil:
				out = append(out, o.mount)
			}
		}
	}
	return out
}
