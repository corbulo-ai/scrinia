package indexer

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/registry"
)

// LibraryManifests are the checkout files each language's library plan (PlanLibraries) reads beside the repository's
// source: the manifests, lockfiles and configurations whose bytes choose which version, or which package, an import of
// a repository file is looked up as. A checkout whose files of an ecosystem are byte for byte another's imports that
// ecosystem's versions as the other does, but for the imports its source files add or drop. Each language answers for
// its own files with the rule it reads them by: a language that claims its manifests classifies them as such
// (lang.RoleManifest); Python reads its manifests by name above its files (its Manifests). Nothing here names a file.
type LibraryManifests struct {
	rules []manifestRule
}

// manifestRule is one planning language's ecosystems, the ones whose versions a file selects (none: no manifest) and
// what its plan reads of a manifest's bytes (nil: all of them).
type manifestRule struct {
	ecosystems []string
	manifest   func(p string) []string
	view       func(p string, raw []byte) []byte
}

// noTree is a checkout with no other file: a manifest is classified by its own path.
type noTree struct{}

func (noTree) Exists(string) bool { return false }

var libraryManifests = sync.OnceValues(func() (*LibraryManifests, error) {
	langs, err := registry.Languages()
	if err != nil {
		return nil, err
	}
	m := &LibraryManifests{}
	for _, l := range langs {
		p, ok := l.Steps().(lang.LibraryPlanner)
		if !ok {
			continue
		}
		ecos := p.LibraryEcosystems()
		rule := manifestRule{ecosystems: ecos, manifest: func(path string) []string {
			if !l.Claims(path) {
				return nil
			}
			if c, err := l.Classify(path, nil, noTree{}); err != nil || c.Role != lang.RoleManifest {
				return nil
			}
			return ecos
		}}
		if named, ok := p.(lang.LibraryManifests); ok {
			rule.manifest = named.LibraryManifest
		}
		m.rules = append(m.rules, rule)
	}
	eco, manifest, view := registry.PythonLibraryManifests()
	m.rules = append(m.rules, manifestRule{ecosystems: []string{eco}, manifest: func(p string) []string {
		if !manifest(p) {
			return nil
		}
		return []string{eco}
	}, view: view})
	return m, nil
})

// PlanManifests are the library manifests of this binary's languages.
func PlanManifests() (*LibraryManifests, error) { return libraryManifests() }

// Ecosystems are the ecosystems a library plan names versions of, sorted, each once.
func (m *LibraryManifests) Ecosystems() []string {
	var out []string
	for _, r := range m.rules {
		out = append(out, r.ecosystems...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Of are the ecosystems whose library plan reads the checkout file at the slash-separated path p beside the source,
// sorted, each once; none for any other file. A submodule is none of them by its path: the commit git records
// there is a version of GitEcosystem (Submodules).
func (m *LibraryManifests) Of(p string) []string {
	var out []string
	for _, r := range m.rules {
		out = append(out, r.manifest(p)...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// GitEcosystem is the ecosystem whose versions the commits of a checkout's submodules are.
const GitEcosystem = lang.GitEcosystem

// PlanDigest is the hex SHA-256 of what the library plans read of the checkout file at the slash-separated path p with
// bytes raw: its language's view of the manifest (Python's pyproject.toml: the tables it decodes), else its bytes. Two
// manifests of one digest plan the same versions, so a pull request head whose manifests differ from the main
// line's only where no plan reads reuses the main line's plan. A file several languages read is one of no view.
func (m *LibraryManifests) PlanDigest(p string, raw []byte) string {
	var by []manifestRule
	for _, r := range m.rules {
		if len(r.manifest(p)) > 0 {
			by = append(by, r)
		}
	}
	if len(by) == 1 && by[0].view != nil {
		raw = by[0].view(p, raw)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
