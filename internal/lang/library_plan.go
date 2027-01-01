package lang

import (
	"context"
	"sort"
)

// YarnChecksumPrefix starts the Hash of an npm version a Yarn Berry lock (yarn.lock with __metadata) installs from an
// npm registry: "yarn-checksum:<cacheKey>/<hex>", the lock's checksum under its cache key. It names the version as
// the lock records it, and is never checked against the archive: Yarn hashes the zip of its own cache (the archive
// converted, compressed at the cache's level), not the archive, so no fetched archive can match it. A fetch takes
// such a version's archive hash from the registry instead, verified by the registry's signature (libfetch).
const YarnChecksumPrefix = "yarn-checksum:"

// PlannedLibrary is one dependency version the repository's own code imports, as a language's resolve plan looked
// for it in the run's held directory: the version the importing code's lock selects for a package the
// plan resolves an import of a repository file to. The fetch list of a run is its planned libraries that are not
// held, so what a run fetches is what its code imports directly, known when the resolve step is planned: after
// Parse, before any resolve unit runs. A version only a held library's code imports is none of them: it is read
// when it is held and never fetched for that import, and the library's calls into it stay open (NotHeldCalls).
type PlannedLibrary struct {
	// Library is the version as the held directory names it (HeldDir): Ecosystem, Module and Version; Hash is the
	// content hash the lock states for it, as the lock writes it (go.sum "h1:…", an npm integrity value or a Yarn
	// Berry checksum (YarnChecksumPrefix), a Cargo.lock checksum, "sha256:<hex>" of a uv.lock archive), and "" when
	// the lock states none.
	Library
	// Held reports whether the plan found the version in the held directory and read it from there.
	Held bool
	// URL is the archive's URL where the lock states it and the fetch cannot derive it from the name and version
	// (pypi: the wheel or sdist uv.lock names); "" otherwise.
	URL string
	// Registry is the registry the lock takes the version from when it is not the ecosystem's default one
	// ("scheme://host"); "" for the default.
	Registry string
	// NotFetchable says why the version cannot be fetched by hash (a git or path source, no version selected);
	// "" when it can. A version with no Hash needs no reason here: the fetch says the lock states none.
	NotFetchable string
}

// LibraryPlanner is implemented by the Steps of a language that reads held libraries. A language that reads none
// does not implement it.
type LibraryPlanner interface {
	// PlannedLibraries are, after Resolve planned the resolve step, the dependency versions the plan looked for in
	// the held directory for an import of a repository file, held or not, sorted by ecosystem, module and version,
	// each once. A version read from the checkout itself (a vendor tree, a node_modules tree) is none of them:
	// nothing is fetched for it. Nor is one looked up only for an import of a held library's file. A language whose
	// imports are known only once its files are read (a language on the kit, whose parse step reads nothing) reads
	// them here, under ctx: its error is the plan's.
	PlannedLibraries(ctx context.Context) ([]PlannedLibrary, error)
	// LibraryEcosystems are the ecosystems of the versions PlannedLibraries names, one or more. The plan reads the held
	// versions of those alone, so it changes only when a version of one is added: a fetch round re-plans only the
	// languages with an ecosystem the round before added to (pipeline.PlanLibraries). Two languages may plan one
	// ecosystem: its versions are those both name.
	LibraryEcosystems() []string
}

// LibraryManifests is implemented by a LibraryPlanner whose plan reads files Classify does not call manifests of the
// language (another language's lockfile, a file no language claims), or whose ecosystems are selected by different ones.
type LibraryManifests interface {
	// LibraryManifest are the ecosystems of LibraryEcosystems whose versions the checkout file at the slash-separated
	// path p selects, none for a file no plan reads beside the source.
	LibraryManifest(p string) []string
}

// NotHeldCalls is implemented by a LibrarySummarizer that counts the calls its summaries could not follow because
// the callee's library is not held.
type NotHeldCalls interface {
	// CallsIntoNotHeld are, once the run's summaries are made and before SummariesDone, the call sites inside the
	// library bodies the summaries read whose callee is in a library the run does not hold, counted by that library
	// ("module@version"; "" for a callee no module the repository requires provides). Each such call leaves its
	// summary open (MissingDependency).
	CallsIntoNotHeld() map[string]int
}

// BodiesWalked is implemented by a LibrarySummarizer that summarises a callable by walking its held body: the pass's
// work, linear in the callables it summarises (a recursive group is walked in rounds, not once per path into it).
type BodiesWalked interface {
	// BodiesWalked is, once the run's summaries are made and before SummariesDone, how many held bodies they walked.
	BodiesWalked() int64
}

// LibrarySummaryBytes is implemented by a LibrarySummarizer that knows, before it summarises a demanded callable, the
// held source bytes of the callable's package: what the callable's summary unit is charged by (capacity.SummaryCost).
type LibrarySummaryBytes interface {
	// SummaryBytes is the held source bytes of demanded callable c's package under its configuration, read against
	// rules (the ones Summarize is given).
	SummaryBytes(c LibraryCallable, rules LibraryRules) (int64, error)
}

// LibrarySummaryHeap is implemented by a LibrarySummarizer that knows what else a callable's summary unit holds while it is
// made: the parse of the file it reads.
type LibrarySummaryHeap interface {
	// SummaryHeap is the estimated bytes the unit of demanded callable c holds, besides what SummaryBytes states.
	SummaryHeap(c LibraryCallable) int64
}

// LibraryPlan collects a resolve plan's library lookups: a front end records each as it looks it up, marks the ones
// a repository file's import asked for (Direct), and answers PlannedLibraries with Sorted.
type LibraryPlan struct {
	byID   map[[3]string]PlannedLibrary
	direct map[[3]string]bool
}

// Direct marks a version as looked up for an import of a repository file: it is one of the planned libraries.
func (p *LibraryPlan) Direct(ecosystem, module, version string) {
	if p.direct == nil {
		p.direct = map[[3]string]bool{}
	}
	p.direct[[3]string{ecosystem, module, version}] = true
}

// Record adds one lookup. A version looked up twice is one entry: held when either lookup found it, with the first
// hash, URL, registry and reason stated.
func (p *LibraryPlan) Record(l PlannedLibrary) {
	if p.byID == nil {
		p.byID = map[[3]string]PlannedLibrary{}
	}
	k := [3]string{l.Ecosystem, l.Module, l.Version}
	old, seen := p.byID[k]
	if !seen {
		p.byID[k] = l
		return
	}
	old.Held = old.Held || l.Held
	if old.Hash == "" {
		old.Hash = l.Hash
	}
	if old.URL == "" {
		old.URL = l.URL
	}
	if old.Registry == "" {
		old.Registry = l.Registry
	}
	if old.NotFetchable == "" {
		old.NotFetchable = l.NotFetchable
	}
	p.byID[k] = old
}

// FillHash states the lock hash of a version already recorded without one: a later importer's lock may state the
// hash the first importer's did not (two modules of one checkout requiring the same version, one go.sum naming it).
// A version not recorded, or recorded with a hash, is left as it is.
func (p *LibraryPlan) FillHash(ecosystem, module, version, hash string) {
	k := [3]string{ecosystem, module, version}
	if old, seen := p.byID[k]; seen && old.Hash == "" && hash != "" {
		old.Hash = hash
		p.byID[k] = old
	}
}

// Sorted are the recorded lookups marked Direct, by ecosystem, module and version.
func (p *LibraryPlan) Sorted() []PlannedLibrary {
	out := make([]PlannedLibrary, 0, len(p.direct))
	for k, l := range p.byID {
		if p.direct[k] {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Ecosystem != b.Ecosystem {
			return a.Ecosystem < b.Ecosystem
		}
		if a.Module != b.Module {
			return a.Module < b.Module
		}
		return a.Version < b.Version
	})
	return out
}
