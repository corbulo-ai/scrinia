// Package libfetch is the verified fetch of library sources: it fetches the source archive of each
// demanded dependency version from the ecosystem's registry or proxy, checks it against the lockfile's hash, and
// unpacks it as data into the held directory, where an index run reads the dependencies it imports. It never runs
// dependency code: no install or build script, no setup.py or build backend, no build.rs or proc macro, no go
// command and no toolchain download. An index run never calls it (principle 9: indexing never fetches):
// its caller fetches, then indexes.
//
// Plan lists the dependency versions a checkout's code imports that are not yet held, each with the content hash
// its lock entry states. What the code imports is what the resolve plan of its index run looked for in the held
// directory (indexer.PlanLibraries: after Parse, before any resolve unit runs), so a fetch needs no generation: a
// project's first run is planned as any other. A version with no lock hash, or one its lock takes from a source
// that is no registry, cannot be fetched by hash: it is listed as not fetchable with why, never left out.
//
// A list line is "<ecosystem> <module> <version> <hash> [<url>] [registry=<url>]", the hash as the lock writes it: go
// "h1:…" (go.sum, over the module zip), npm an integrity value ("sha512-…") or, for a version a Yarn Berry lock
// installs from a registry, the lock's Yarn checksum ("yarn-checksum:…", lang.YarnChecksumPrefix: no hash of the
// archive, so the archive is checked against the integrity its registry signs, signature.go), crates.io the Cargo.lock checksum (hex
// SHA-256 of the .crate), pypi "sha256:<hex>" of the wheel or sdist with its URL (uv.lock: the wheel when the
// version has a pure-Python one, else the sdist), or the several such hashes a lock entry lists, joined by
// lang.HashListSep (an archive matching any one is the version's). A pypi line without a URL (poetry.lock,
// Pipfile.lock, a hashed requirements.txt) is fetched from the package index's file whose sha256 the lock lists. Each
// registry's URL is configuration with no default: a line of an ecosystem whose URL is not given is refused; a pypi
// URL must start with the pypi files URL. A git version (a library kept as a submodule) is a commit, its hash
// "git-commit:<commit>" and its URL the repository's, which must start with a configured prefix (git.go); a link or a
// submodule of its tree is named in VERIFIED, not followed.
//
// Fetch refuses every listed version the OSV report (the pinned osv-scanner's JSON report over the checkout's
// lockfiles, the one the dependency advisory lane reads) names with a malicious-package advisory (MAL-), then
// downloads each listed archive not yet held into a temporary file, refuses it unless its hash matches, unpacks it
// (regular files and directories only; a path leaving the archive's root, a link or a device is refused) into
// <held>/<ecosystem>/<module>/@v/<version>, and writes VERIFIED there last: a version directory without it is an
// unfinished fetch, removed and fetched again. A version that is not fetched is its own result, with why; the
// others are fetched all the same.
package libfetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// ErrUsage marks a configuration error: a registry URL that is not given, a request missing a required field.
var ErrUsage = errors.New("usage")

// Dependency names one dependency version, as the lock that selects it does.
type Dependency struct {
	Ecosystem, Module, Version string
}

func (d Dependency) String() string {
	if d.Version == "" {
		return d.Ecosystem + " " + d.Module
	}
	return d.Ecosystem + " " + d.Module + " " + d.Version
}

// NotFetchable is a demanded dependency that cannot be fetched by hash, and why. Its Version is "" when the lock
// selects none.
type NotFetchable struct {
	Dependency
	Why string
}

func (n NotFetchable) line() string {
	return "# not fetchable: " + n.String() + ": " + n.Why
}

// List is a fetch list: the dependency versions to fetch, and the demanded ones that cannot be fetched by hash.
type List struct {
	items        []item
	NotFetchable []NotFetchable
	// Selected, on a planned list, are the versions the checkout's code imports, held or not, sorted: a held version
	// that is none of them is one the checkout no longer uses (Prune).
	Selected []Dependency
}

// Fetches is how many dependency versions the list fetches: 0 when nothing more is wanted.
func (l *List) Fetches() int { return len(l.items) }

// Held are the versions a planned list found held in the held directory when it was planned (Plan): selected, with a
// hash the held source matches, and not fetched by the list.
func (l *List) Held() map[Dependency]bool {
	out := make(map[Dependency]bool, len(l.Selected))
	for _, d := range l.Selected {
		out[d] = true
	}
	for _, n := range l.NotFetchable {
		delete(out, n.Dependency)
	}
	for _, it := range l.items {
		delete(out, Dependency{Ecosystem: it.eco, Module: it.module, Version: it.version})
	}
	return out
}

// Lines are the list's lines: one per dependency version to fetch, then one "# not fetchable" line per dependency
// that cannot be.
func (l *List) Lines() []string {
	out := make([]string, 0, len(l.items)+len(l.NotFetchable))
	for _, it := range l.items {
		out = append(out, it.String())
	}
	for _, n := range l.NotFetchable {
		out = append(out, n.line())
	}
	return out
}

// ParseList reads a fetch list (Lines, or one written by hand): "#" lines and blank lines are ignored, and a
// malformed line is an error naming it.
func ParseList(r io.Reader) (*List, error) {
	items, err := parseList(r)
	if err != nil {
		return nil, err
	}
	return &List{items: items}, nil
}

// Registries are the registry and proxy URLs, one per ecosystem. None has a default: a dependency of an ecosystem
// whose URL is not given is not fetched (its result says so).
type Registries struct {
	GoProxy  string // the Go module proxy (GOPROXY protocol)
	NPM      string // the npm registry
	CratesDL string // the crates.io download URL (<url>/<name>/<name>-<version>.crate)
	// Maven are the folders on this machine that Java libraries are read from, each as Maven or as Gradle keeps them (MavenFolders). No
	// request is made for one.
	Maven     []string
	PyPIFiles string // the URL prefix every pypi archive URL of a list must start with
	// PyPIIndex is the package index (PEP 503, its JSON form PEP 691) a pypi version whose lock names no archive URL
	// is looked up on: the file whose sha256 the lock lists.
	PyPIIndex string
	// GitURLs are the URL prefixes a git repository is fetched under ("https://github.com/"): a git version of any
	// other is not fetched. The repository's own files name the URL, so an operator states where it may lead.
	GitURLs []string
	// Git is the git program, which reads a fetched pack offline; required for a git version.
	Git string
	// Credentials are the project's credentials: lines "<url-prefix> <Authorization header value>", sent only on a
	// request whose URL starts with the prefix (a private registry).
	Credentials string
}

// FetchRequest is one fetch into a held directory.
type FetchRequest struct {
	Client     *http.Client
	Registries Registries
	// OSVReport is the osv-scanner JSON report over the checkout's lockfiles: a listed version it names with a
	// malicious-package advisory (MAL-) is never fetched. "": no version is refused for an advisory (what is fetched is
	// checked against its lock hash and read, never run).
	OSVReport string
	Held      string // the held directory (absolute)
	// Bound is the bytes the held directory may hold, what it already holds included: a version whose archive or
	// source does not fit what is left is not fetched (OverBound). 0: the directory is the operator's own, unbounded
	// (the command).
	Bound int64
	// Beside is how many versions are fetched side by side. 0: one at a time, the polite default towards a registry.
	Beside int
	// Now is the caller's clock, which times each requested version (Result.Timing): required by Fetch. FetchReport
	// prints no timing and reads none. With Beside it is asked by several fetches at once.
	Now func() time.Time
}

func (req FetchRequest) prepare() (registries, malicious, error) {
	if req.Client == nil || !filepath.IsAbs(req.Held) || req.Bound < 0 {
		return registries{}, nil, fmt.Errorf("%w: a fetch needs an HTTP client, and an absolute held directory", ErrUsage)
	}
	reg := registries{goProxy: req.Registries.GoProxy, npm: req.Registries.NPM, crates: req.Registries.CratesDL, pypiFiles: req.Registries.PyPIFiles,
		pypiIndex: req.Registries.PyPIIndex, gitURLs: req.Registries.GitURLs, git: req.Registries.Git, maven: req.Registries.Maven}
	for _, p := range reg.gitURLs {
		if u, err := neturl.Parse(p); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
			return registries{}, nil, fmt.Errorf("%w: a git URL prefix is not an http(s) URL with a host", ErrUsage)
		}
	}
	if req.Registries.Credentials != "" {
		auth, err := parseCredentials(req.Registries.Credentials)
		if err != nil {
			return registries{}, nil, fmt.Errorf("credentials: %w", err)
		}
		reg.auth = auth
	}
	if req.OSVReport == "" {
		return reg, nil, nil
	}
	mal, err := readMaliciousFile(req.OSVReport)
	if err != nil {
		return registries{}, nil, err
	}
	return reg, mal, nil
}

// Fetch fetches every dependency version of the list that is not held, req.Beside side by side, and returns one result per
// version in list order: a version that is not fetched is its own result, and the others are fetched all the same.
// The error is the request's (ErrUsage, an unreadable OSV report) or the context's; the results before it stand.
func Fetch(ctx context.Context, req FetchRequest, l *List) ([]Result, error) {
	reg, mal, err := req.prepare()
	if err != nil {
		return nil, err
	}
	if req.Now == nil {
		return nil, fmt.Errorf("%w: a fetch that returns its results times them: it needs the caller's clock", ErrUsage)
	}
	out := make([]Result, 0, len(l.items))
	err = fetchEach(ctx, req.Client, reg, mal, req.Held, req.Bound, l.items, req.Beside, req.Now, func(r Result) error {
		out = append(out, r)
		return nil
	})
	return out, err
}

// FetchReport is Fetch for the command: each held or fetched version is a line on w, and the error names every
// version that was not fetched.
func FetchReport(ctx context.Context, req FetchRequest, l *List, w io.Writer) error {
	if req.Bound != 0 {
		return fmt.Errorf("%w: the reported fetch has no bound", ErrUsage)
	}
	reg, mal, err := req.prepare()
	if err != nil {
		return err
	}
	return fetchAll(ctx, req.Client, reg, mal, req.Held, l.items, w)
}

// HeldMalicious lists the held versions the OSV report names with a malicious-package advisory, sorted, and removes
// none: a caller that must not remove them while a build reads the held directory learns first whether there is
// anything to remove (RemoveMalicious removes them).
func HeldMalicious(held, osvReport string) ([]Dependency, error) {
	mal, err := readMaliciousFile(osvReport)
	if err != nil {
		return nil, err
	}
	var out []Dependency
	for k := range mal {
		dir, err := heldDir(held, item{eco: k.eco, module: k.module, version: k.version})
		if err != nil {
			continue // it names no directory: it is not held
		}
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		out = append(out, Dependency{Ecosystem: k.eco, Module: k.module, Version: k.version})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

// RemoveMalicious removes from the held directory every held version the OSV report names with a
// malicious-package advisory (HeldMalicious), and returns them sorted: a version fetched before its advisory was
// published is not read again.
func RemoveMalicious(held, osvReport string) ([]Dependency, error) {
	out, err := HeldMalicious(held, osvReport)
	if err != nil {
		return nil, err
	}
	for _, d := range out {
		dir, err := heldDir(held, item{eco: d.Ecosystem, module: d.Module, version: d.Version})
		if err != nil {
			return nil, err
		}
		if err := os.RemoveAll(dir); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Prune removes from the held directory every held version that is none of keep, and returns how many it removed
// and the bytes they held: the versions a checkout's locks no longer select make room for the ones they do. One of keep that can
// name no directory (an address in the place of a version) is held nowhere, so there is nothing of it to keep.
func Prune(held string, keep []Dependency) (removed int, freed int64, err error) {
	kept := make(map[string]bool, len(keep))
	for _, d := range keep {
		if dir, err := heldDir(held, item{eco: d.Ecosystem, module: d.Module, version: d.Version}); err == nil {
			kept[dir] = true
		}
	}
	dirs, err := versionDirs(held)
	if err != nil {
		return 0, 0, err
	}
	stale := slices.DeleteFunc(dirs, func(dir string) bool { return kept[dir] })
	for _, dir := range stale {
		n, err := HeldBytes(dir)
		if err != nil {
			return removed, freed, err
		}
		if err := os.RemoveAll(dir); err != nil {
			return removed, freed, err
		}
		removed, freed = removed+1, freed+n
	}
	return removed, freed, nil
}

// HeldVersion is one dependency version whose source is held.
type HeldVersion struct {
	Dependency
	Dir string // the directory its source is unpacked in
}

// HeldVersions lists the versions the held directory holds, each fetched whole (lang.HeldVerified), sorted by
// ecosystem, module and version; none for a directory that does not exist.
func HeldVersions(held string) ([]HeldVersion, error) {
	dirs, err := versionDirs(held)
	if err != nil {
		return nil, err
	}
	var out []HeldVersion
	for _, dir := range dirs {
		if _, ok, err := lang.HeldHash(dir); err != nil {
			return nil, err
		} else if !ok {
			continue // a fetch that did not finish: no held version
		}
		rel, err := filepath.Rel(held, filepath.Dir(filepath.Dir(dir)))
		if err != nil {
			return nil, err
		}
		eco, module, ok := strings.Cut(filepath.ToSlash(rel), "/")
		if !ok {
			return nil, fmt.Errorf("%s names no module of an ecosystem", dir)
		}
		out = append(out, HeldVersion{Dependency{Ecosystem: eco, Module: heldModule(module), Version: filepath.Base(dir)}, dir})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

// heldModule is the module a held directory's path names: lang.HeldDir's case encoding undone.
func heldModule(dir string) string {
	var b strings.Builder
	upper := false
	for _, r := range dir {
		if r == '!' {
			upper = true
			continue
		}
		if upper {
			r, upper = unicode.ToUpper(r), false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// versionDirs are the version directories under held, whatever state their fetch left them in; none when held does
// not exist.
func versionDirs(held string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(held, func(p string, d os.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case !d.IsDir():
			return nil
		case p != held && filepath.Dir(p) == held && d.Name() == tmpDir:
			return filepath.SkipDir
		case filepath.Base(filepath.Dir(p)) != versionsDir:
			return nil
		}
		out = append(out, p)
		return filepath.SkipDir // a version's source is not walked for versions
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	return out, err
}

// versionsDir is the directory of a held module that holds its versions (lang.HeldDir's layout).
const versionsDir = "@v"
