package libfetch

import (
	"bufio"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// The ecosystems the acquisition fetches, as the languages name them (model.Modules.Ecosystem).
const (
	ecoGo     = "go"
	ecoNPM    = "npm"
	ecoCrates = "crates.io"
	ecoPyPI   = "pypi"
	ecoGit    = lang.GitEcosystem
)

// item is one archive to fetch: a list line.
type item struct {
	eco, module, version, hash, url string
	// registry, when set, is the private registry the lock takes the version from: the archive comes from there
	// with the project's credentials, and its summaries belong to the project's home.
	registry string
}

func (it item) dependency() Dependency {
	return Dependency{Ecosystem: it.eco, Module: it.module, Version: it.version}
}

func (it item) String() string {
	s := it.eco + " " + it.module + " " + it.version + " " + it.hash
	if it.url != "" {
		s += " " + it.url
	}
	if it.registry != "" {
		s += " registry=" + it.registry
	}
	return s
}

// ecosystems are the ones above.
var ecosystems = []string{ecoGo, ecoNPM, ecoCrates, ecoPyPI, ecoGit, ecoMaven, ecoMavenPom}

// namesURL reports whether a version of the ecosystem is given with a URL: a pypi archive's (uv.lock), a git version's
// repository.
func namesURL(eco string) bool { return eco == ecoPyPI || eco == ecoGit }

// parseList reads a fetch list: one item per line, "#" lines and blank lines ignored; a malformed line is an error
// naming it.
func parseList(r io.Reader) ([]item, error) {
	var out []item
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		reg := ""
		if len(f) > 0 {
			if r, ok := strings.CutPrefix(f[len(f)-1], "registry="); ok {
				reg, f = r, f[:len(f)-1]
				if reg == "" {
					return nil, fmt.Errorf("line %d: registry= names no registry", n)
				}
			}
		}
		if len(f) != 4 && len(f) != 5 {
			return nil, fmt.Errorf("line %d: %d fields, not <ecosystem> <module> <version> <hash> [<url>] [registry=<url>]", n, len(f))
		}
		it := item{eco: f[0], module: f[1], version: f[2], hash: f[3], registry: reg}
		if len(f) == 5 {
			it.url = f[4]
		}
		switch {
		case !slices.Contains(ecosystems, it.eco):
			return nil, fmt.Errorf("line %d: ecosystem %q is none of %s", n, it.eco, strings.Join(ecosystems, ", "))
		case !namesURL(it.eco) && it.url != "":
			return nil, fmt.Errorf("line %d: only a pypi line names its archive's URL (uv.lock) and a git line its repository's", n)
		case it.eco == ecoGit:
			if err := checkGitItem(it); err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
		}
		out = append(out, it)
	}
	return out, sc.Err()
}

// heldDir is the directory an item's source is unpacked into (lang.HeldDir).
func heldDir(held string, it item) (string, error) {
	return lang.HeldDir(held, it.eco, it.module, it.version)
}

// isHeld reports whether the item's source is held: its directory has VERIFIED stating the item's hash. VERIFIED
// stating another hash is an error (the lock and the held source disagree).
func isHeld(held string, it item) (bool, error) {
	dir, err := heldDir(held, it)
	if err != nil {
		return false, err
	}
	got, ok, err := lang.HeldHash(dir)
	if err != nil || !ok {
		return false, err
	}
	if got != it.hash {
		return false, fmt.Errorf("%s %s@%s is held with hash %s, the lock states %s", it.eco, it.module, it.version, got, it.hash)
	}
	return true, nil
}

// Planned is one dependency version a checkout's code imports, as the resolve plan of its index run looked for it
// in the held directory (indexer.PlanLibraries): the version its lock selects, with the content hash the lock
// states for it.
type Planned struct {
	Dependency
	// Hash is the lock's hash as the lock writes it: go.sum "h1:…", an npm integrity value or a Yarn Berry checksum
	// (lang.YarnChecksumPrefix), a Cargo.lock checksum, "sha256:<hex>" of a uv.lock archive, a git version's commit
	// (lang.GitHash); "" when the lock states none.
	Hash string
	// Held reports whether the plan read the version from the held directory.
	Held bool
	// URL is the archive's URL where the lock states it and the name and version do not give it (pypi, uv.lock); a
	// pypi version without one is fetched from the index's file whose sha256 its lock hash lists (pypiArchive). For a
	// git version, its repository's URL.
	URL string
	// Registry is the registry the lock takes the version from when it is not the ecosystem's default one.
	Registry string
	// NotFetchable says why the version cannot be fetched by hash from a registry (a git or path source); "" when
	// nothing but a missing hash stands in the way.
	NotFetchable string
}

// Plan is the fetch list of a checkout's planned libraries: every version that is not held in the held directory,
// with its lock hash, in list order (sorted); the ones that cannot be fetched by hash as NotFetchable, each with why,
// never left out. Selected are all of them, held or not. A version the held directory holds with another hash than
// the lock states is not fetchable either, and says both: the held source is not the one the lock names.
func Plan(planned []Planned, held string) (*List, error) {
	l := &List{}
	seen := map[Dependency]bool{}
	for _, p := range planned {
		if seen[p.Dependency] {
			continue
		}
		seen[p.Dependency] = true
		refuse := func(why string) {
			l.NotFetchable = append(l.NotFetchable, NotFetchable{Dependency: p.Dependency, Why: why})
		}
		if p.Version != "" {
			l.Selected = append(l.Selected, p.Dependency)
		}
		it := item{eco: p.Ecosystem, module: p.Module, version: p.Version, hash: p.Hash, url: p.URL, registry: p.Registry}
		switch {
		case p.NotFetchable != "":
			refuse(p.NotFetchable)
			continue
		case p.Version == "":
			refuse("no version selected (Unpinned)")
			continue
		case !slices.Contains(ecosystems, it.eco):
			refuse("no acquisition of ecosystem " + p.Ecosystem)
			continue
		case p.Hash == "":
			refuse("its lock entry states no hash")
			continue
		case !namesURL(it.eco) && it.url != "":
			return nil, fmt.Errorf("%w: %s names an archive URL, which only a pypi version has", ErrUsage, p.Dependency)
		}
		if it.eco == ecoGit {
			if err := checkGitItem(it); err != nil {
				refuse(err.Error())
				continue
			}
		}
		ok, err := isHeld(held, it)
		if err != nil {
			refuse(err.Error())
			continue
		}
		if !ok {
			l.items = append(l.items, it)
		}
	}
	sort.Slice(l.items, func(i, j int) bool { return l.items[i].String() < l.items[j].String() })
	sort.Slice(l.NotFetchable, func(i, j int) bool { return l.NotFetchable[i].line() < l.NotFetchable[j].line() })
	sort.Slice(l.Selected, func(i, j int) bool { return l.Selected[i].String() < l.Selected[j].String() })
	return l, nil
}
