package java

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/java/maven"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Java's libraries. The program's poms and locks say which they are (package maven), and what is held of each is its class files: javac has
// them as its class path, as it has the JDK's own, and so names a library's method, its types and its annotations where it meets them. No
// unit is declared for a library and none of its code is read.

// libraries are those of one run.
type libraries struct {
	key   []byte          // which they are: part of every file's emit record
	path  []string        // the files with their classes, the class path
	of    []maven.Library // whose each is
	once  sync.Once
	owner map[string]maven.Coord // by package, the library whose classes are in it
	err   error
}

// ForRun are the hooks of one run, whose class path LibraryKey sets (front.PerRun).
func (l *Language) ForRun() front.Hooks {
	c := *l
	c.libs = &libraries{}
	return &c
}

// Manifests are the files that may say which libraries the program uses: a build's in the directories above its files (front.Dependencies).
func (*Language) Manifests(files []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range files {
		for d := path.Dir(f); !seen[d]; d = path.Dir(d) {
			seen[d] = true
			for _, n := range []string{"pom.xml", "gradle.lockfile", "dependencies.lock", "gradle/libs.versions.toml", "gradle/verification-metadata.xml"} {
				out = append(out, path.Join(d, n))
			}
		}
	}
	slices.Sort(out)
	return out
}

// MoreManifests are the poms that those read so far name (front.NamesManifests).
func (*Language) MoreManifests(contents map[string][]byte) []string {
	var out []string
	for p, b := range contents {
		if path.Base(p) == "pom.xml" {
			out = append(out, maven.Named(p, b)...)
		}
	}
	slices.Sort(out)
	return out
}

// Modules are the libraries of the class path, each a dependency at its version (front.Dependencies). The program's own modules are one
// unit and have no row, and so no library says which of them asks for it.
func (l *Language) Modules(map[string][]byte) (*model.ModuleFacts, error) {
	if l.libs == nil || len(l.libs.of) == 0 {
		return nil, nil
	}
	f := &model.ModuleFacts{}
	in, m := model.NewInterner(&f.Strings), &f.Modules
	eco := in.Intern(lang.MavenEcosystem)
	for _, b := range l.libs.of {
		hash := model.NoStr
		if b.Hash != "" {
			hash = in.Intern(b.Hash)
		}
		m.Kind, m.Ecosystem, m.Name = append(m.Kind, model.ModuleDependency), append(m.Ecosystem, eco), append(m.Name, in.Intern(b.Module()))
		m.Version, m.Manifest, m.Location = append(m.Version, in.Intern(b.Version)), append(m.Manifest, model.NoStr), append(m.Location, model.NoStr)
		m.Integrity, m.Flags = append(m.Integrity, hash), append(m.Flags, 0)
		m.Compl, m.Reason = append(m.Compl, model.CompletenessExact), append(m.Reason, model.ReasonInvalid)
		m.LangVersion, m.Toolchain = append(m.LangVersion, model.NoStr), append(m.Toolchain, model.NoStr)
	}
	return f, nil
}

// Dependency is the library whose held classes are in package pkg, as lang/java names it (front.Dependencies).
func (l *Language) Dependency(_ map[string][]byte, pkg string) (front.Dependency, bool) {
	p, ok := strings.CutPrefix(pkg, libraryPrefix)
	if !ok || l.libs == nil {
		return front.Dependency{}, false
	}
	l.libs.once.Do(l.libs.packages)
	c, ok := l.libs.owner[p]
	return front.Dependency{Ecosystem: lang.MavenEcosystem, Name: c.Module(), Version: c.Version}, ok && l.libs.err == nil
}

// packages reads which library has each package, the first on the class path where several do.
func (b *libraries) packages() {
	b.owner = map[string]maven.Coord{}
	for i, name := range b.path {
		z, err := zip.OpenReader(name)
		if err != nil {
			b.err = err
			return
		}
		for _, f := range z.File {
			p := strings.ReplaceAll(path.Dir(f.Name), "/", ".")
			if _, ok := b.owner[p]; !ok {
				b.owner[p] = b.of[i].Coord
			}
		}
		if b.err = z.Close(); b.err != nil {
			return
		}
	}
}

// AdvisoryLibrary is the Maven artifact of an advisory (lang.LibraryAware).
func (*Language) AdvisoryLibrary(eco, name, version string) (lib lang.Library, std, ok bool) {
	return lang.Library{Ecosystem: lang.MavenEcosystem, Module: name, Version: version}, false, eco == "Maven"
}

// ToolVendored is none: no tool puts a library's source into the checkout.
func (*Language) ToolVendored(string) bool { return false }

// LibraryEcosystem is that of the jars; the poms have one of their own (LibraryEcosystems).
func (*Language) LibraryEcosystem() string { return lang.MavenEcosystem }

// LibraryEcosystems are both (front.PlansByManifests).
func (*Language) LibraryEcosystems() []string {
	return []string{lang.MavenEcosystem, lang.MavenPomEcosystem}
}

// resolved is what the manifests of run r say, with the poms that are held.
func resolved(r *front.LibraryRun) (*maven.Resolution, error) {
	held := ""
	if r.Libs != nil {
		held = r.Libs.Held
	}
	var failed error
	res := maven.Resolve(r.Manifests, func(c maven.Coord) (pom []byte, absent string, known bool) {
		if held == "" || failed != nil {
			return nil, "", false
		}
		dir, err := lang.HeldDir(held, lang.MavenPomEcosystem, c.Module(), c.Version)
		if err != nil {
			return nil, err.Error(), true
		}
		_, ok, err := lang.HeldHash(dir)
		if err != nil || !ok {
			failed = err
			return nil, "", false
		}
		b, err := os.ReadFile(filepath.Join(dir, lang.MavenPom))
		if errors.Is(err, os.ErrNotExist) {
			return nil, "its pom is in no Maven or Gradle folder on this machine: a build of the project fetches it", true
		}
		failed = err
		return b, "", err == nil
	})
	return res, failed
}

// hashOf is the hash that l's jar is held under.
func hashOf(l maven.Library) string {
	if l.Hash != "" {
		return l.Hash
	}
	return lang.MavenFolderHash
}

// PlannedByManifests are the poms that say which libraries there are, and, once all of them are held, the libraries
// (front.PlansByManifests). What the files leave open is named with why.
func (l *Language) PlannedByManifests(r *front.LibraryRun) ([]lang.PlannedLibrary, error) {
	res, err := resolved(r)
	if err != nil {
		return nil, fmt.Errorf("java: the held poms: %w", err)
	}
	var out []lang.PlannedLibrary
	add := func(eco, hash string, held bool, c maven.Coord) {
		out = append(out, lang.PlannedLibrary{Library: lang.Library{Ecosystem: eco, Module: c.Module(), Version: c.Version, Hash: hash}, Held: held})
	}
	for _, c := range res.Read {
		add(lang.MavenPomEcosystem, lang.MavenFolderHash, true, c)
	}
	for _, c := range res.Need {
		add(lang.MavenPomEcosystem, lang.MavenFolderHash, false, c)
	}
	if len(res.Need) == 0 {
		for _, b := range res.Libraries {
			if r.Libs == nil {
				break
			}
			_, held, err := heldClasses(r.Libs.Held, b)
			if err != nil {
				return nil, err
			}
			add(lang.MavenEcosystem, hashOf(b), held, b.Coord)
		}
	}
	for _, u := range res.Unresolved {
		out = append(out, lang.PlannedLibrary{Library: lang.Library{Ecosystem: lang.MavenEcosystem, Module: u.Name}, NotFetchable: u.Why})
	}
	slices.SortFunc(out, func(a, b lang.PlannedLibrary) int {
		return slices.Compare([]string{a.Ecosystem, a.Module, a.Version, a.NotFetchable}, []string{b.Ecosystem, b.Module, b.Version, b.NotFetchable})
	})
	return out, nil
}

// heldClasses is the file with the held classes of library b; held is false where there is none.
func heldClasses(held string, b maven.Library) (file string, ok bool, err error) {
	dir, err := lang.HeldDir(held, lang.MavenEcosystem, b.Module(), b.Version)
	if err != nil {
		return "", false, fmt.Errorf("java: %s: %w", b.Coord, err)
	}
	h, ok, err := lang.HeldHash(dir)
	if err != nil {
		return "", false, fmt.Errorf("java: the held %s: %w", b.Coord, err)
	}
	return filepath.Join(dir, lang.MavenClasses), ok && h == hashOf(b), nil
}

// LibraryKey sets the class path of the run, and says what it is: each library held, with the lines that state by what it was checked
// (front.Libraries).
func (l *Language) LibraryKey(r *front.LibraryRun) ([][]byte, error) {
	if r.Libs == nil || r.Libs.Held == "" || l.libs == nil {
		return nil, nil
	}
	res, err := resolved(r)
	if err != nil {
		return nil, fmt.Errorf("java: the held poms: %w", err)
	}
	libs := libraries{}
	var key [][]byte
	for _, b := range res.Libraries {
		file, held, err := heldClasses(r.Libs.Held, b)
		if err != nil {
			return nil, err
		}
		if !held {
			continue
		}
		verified, err := os.ReadFile(filepath.Join(filepath.Dir(file), lang.HeldVerified))
		if err != nil {
			return nil, fmt.Errorf("java: the held %s: %w", b.Coord, err)
		}
		libs.path, libs.of = append(libs.path, file), append(libs.of, b)
		line := []byte(b.String() + "\n" + string(verified))
		key, libs.key = append(key, line), append(libs.key, line...)
	}
	l.libs.key, l.libs.path, l.libs.of = libs.key, libs.path, libs.of
	return key, nil
}

// LibraryTrees are the program's trees: javac named what is in the libraries as it read them (front.Libraries).
func (l *Language) LibraryTrees(_ context.Context, outs []front.Output, _ []string, _ *front.LibraryRun) (*front.LibraryRead, error) {
	trees, err := l.Trees(outs)
	if err != nil {
		return nil, err
	}
	return &front.LibraryRead{Trees: trees}, nil
}

// PlannedLibraries is PlannedByManifests, whatever the files import (front.Libraries).
func (l *Language) PlannedLibraries(_ []front.Output, _ []string, r *front.LibraryRun) ([]lang.PlannedLibrary, error) {
	return l.PlannedByManifests(r)
}

// classPath is the run's class path; none before LibraryKey and in a run without libraries.
func (l *Language) classPath() (files []string, key []byte) {
	if l.libs == nil {
		return nil, nil
	}
	return l.libs.path, l.libs.key
}
