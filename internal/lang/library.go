package lang

import (
	"context"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/run"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Libraries is a run's held dependencies: the held directory a language reads dependency source
// from. A language that reads it declares an imported package of a held dependency version from its source — the
// declarations the repository's code needs (where the language narrows them: Go does), no body, no initialisation:
// no library code enters the graph — so the repository's calls into it have callee identity. Its units carry the
// library origin (UnitHead.Library).
type Libraries struct {
	Held string // absolute held directory
	// Submodules are the commits git records for the checkout's submodules, by path: the version of a library kept as
	// one, which no file of the checkout states. nil when the run's caller names none.
	Submodules map[string]string
	// Whole declares every declaration of an imported held package, needed or not: what a narrowed run's facts about
	// the repository's code are compared with.
	Whole bool
	// Advised are the library callables the run's advisories name: each is declared where its package
	// is, whatever the repository's code needs of it — an advisory is stored on the declaration it names.
	Advised []LibrarySymbol
}

// LibrarySymbol is one callable of a library package as an advisory names it: the library version, the package's
// import path and the symbol ("F", or "T.M" for a method).
type LibrarySymbol struct {
	Library Library
	Pkg     string
	Symbol  string
}

// Valid reports whether the held directory is a clean absolute path, or none (a run without held dependencies).
func (l *Libraries) Valid() bool {
	return l != nil && (l.Held == "" || filepath.IsAbs(l.Held) && filepath.Clean(l.Held) == l.Held && !strings.ContainsRune(l.Held, 0))
}

// LibraryAware is a language that declares held dependencies' packages.
type LibraryAware interface {
	// WithLibraries returns the language declaring the held dependencies of libs for one run.
	WithLibraries(libs *Libraries) Language
	// AdvisoryLibrary is the library a package an OSV report locks is in the language's units: ok when
	// osvEcosystem is the language's, with the ecosystem, module and version its library units carry
	// (UnitHead.Library) and whether it is the language's standard library (never held, never read).
	AdvisoryLibrary(osvEcosystem, name, version string) (lib Library, std, ok bool)
}

// CheckoutLibraries is a language that reads third-party code of the checkout as library code: the files the run's
// scope names third-party and withholds from the repository's source (a Go module's vendor tree) are declared and
// summarised where the repository's code uses them, exactly as a held dependency's are.
type CheckoutLibraries interface {
	// WithCheckoutLibraries returns the language reading files (the checkout's withheld third-party files it claims)
	// as library code for one run.
	WithCheckoutLibraries(files []File) Language
}

// ToolVendored is a language reading as library code the files of the checkout its own tool rule ignores and classes
// vendored (a dependency tree its tools install in the checkout): they join the files the scope withholds as
// third-party in what WithCheckoutLibraries is given.
type ToolVendored interface {
	CheckoutLibraries
	// ToolVendored reports whether the tool-ignored vendored file at path is library code the language reads.
	ToolVendored(path string) bool
}

// CheckoutLibraryFiles are the files l reads as library code from the checkout, in path order: the files the scope
// withholds as third-party, and of the files its own tool rule ignores as vendored those it reads (ToolVendored).
func CheckoutLibraryFiles(l Language, thirdParty, toolVendored []File) []File {
	tv, ok := l.(ToolVendored)
	if !ok {
		return thirdParty
	}
	out := append([]File(nil), thirdParty...)
	for _, f := range toolVendored {
		if tv.ToolVendored(f.Path) {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// ReadsAlong is a language that reads files of another reader beside its own: the schema of a database, which a format reads for its tables, and
// from which a tool writes code that the program calls.
type ReadsAlong interface {
	ReadsAlong(p string) bool
}

// WithCheckoutLibraries is l reading files, the checkout's withheld third-party files it claims, as library code; l
// itself when there are none or it reads no library code from the checkout.
func WithCheckoutLibraries(l Language, files []File) Language {
	if cl, ok := l.(CheckoutLibraries); ok && len(files) > 0 {
		return cl.WithCheckoutLibraries(files)
	}
	return l
}

// AdvisoryLibraryOf is the library of langs a package an OSV report locks is in (LibraryAware.AdvisoryLibrary): the
// first library-aware language that names its ecosystem; ok false when none does.
func AdvisoryLibraryOf(langs []Language, osvEcosystem, name, version string) (lib Library, std, ok bool) {
	for _, l := range langs {
		if la, isLA := l.(LibraryAware); isLA {
			if lib, std, ok := la.AdvisoryLibrary(osvEcosystem, name, version); ok {
				return lib, std, true
			}
		}
	}
	return Library{}, false, false
}

// WithLibraries returns langs with every library-aware language declaring the held dependencies of libs.
func WithLibraries(langs []Language, libs *Libraries) []Language {
	out := make([]Language, len(langs))
	for i, l := range langs {
		out[i] = l
		if la, ok := l.(LibraryAware); ok {
			out[i] = la.WithLibraries(libs)
		}
	}
	return out
}

// PublishedName is one declaration of a run's library code and the identity its consumers import it under: the
// declaration of owner path Path in module Pkg (the identity its unit declares it under) is the export Name of the
// published module Module, and its members are published under Base ("" when they are the module's own members).
type PublishedName struct {
	Pkg, Path          string
	Module, Base, Name string
}

// Publisher is a language whose library units declare under another identity than the one consumers import a
// library under (a file's path, not the package's name), contributed by the steps of a run whose resolve step has
// run: it states which published identity each library declaration stands for, so the catalogue's rules, which
// name published identities, bind on library code read from its source.
type Publisher interface {
	// PublishedNames are the published identities of the library declarations of the run's resolve units, in the
	// order of precedence (of two names of one declaration the first holds); the same on every run of the same input.
	PublishedNames(resolved []run.Result) ([]PublishedName, error)
}

// LibraryCallable is one library callable the repository uses (the demand list): the held library version
// it is in, its package's identity, the configuration the repository's code that uses it is built under, its
// receiver type's name ("" for a function) and its name.
type LibraryCallable struct {
	Library    Library
	Pkg        string // the package's import path
	Config     string // the build configuration (a language's own spelling)
	Recv, Name string
}

// Identity is the callable's package, receiver and name.
func (c LibraryCallable) Identity() CalleeName {
	return CalleeName{Pkg: c.Pkg, Recv: c.Recv, Name: c.Name}
}

// LibrarySite is one call op of a callable of the repository, named by its file and its name there.
type LibrarySite struct {
	File, Callable string
	Op             model.OpIx
}

// LibrarySites is a LibrarySummarizer of a language where the object a method runs on chooses the bodies it calls: one callee
// has a summary for every choice (LibraryCallable.Config), each of the calls that make it.
type LibrarySites interface {
	SitesOf(c LibraryCallable) []LibrarySite
}

// LibraryEntry is a type of the repository, named by its file and its name there, that code outside can call library
// functions on.
type LibraryEntry struct {
	File, Type string
	Reason     model.Reason // of a type that may have functions that are not known (EntryGaps): why; ReasonInvalid otherwise
}

// LibraryEntries is a LibrarySummarizer of a language where a deployed type has library functions as its own.
type LibraryEntries interface {
	// EntriesOf are the types that give code outside function c, whether a line of theirs calls it or not.
	EntriesOf(c LibraryCallable) []LibraryEntry
	// EntryGaps are the types whose functions are not all known, one per reason, asked after LibraryDemand.
	EntryGaps() []LibraryEntry
}

// LibrarySummarizer is a language's library summary pass, contributed by the steps of a run whose
// resolve step has run: the demand list its resolve units recorded, and one callable's summary read from the held
// source under §2's line. Summarize is safe for concurrent use: the language memoises what every summary of the run
// shares (parsed and type-checked packages, the summaries of followed callees).
type LibrarySummarizer interface {
	// LibraryDemand is every library callable the repository's resolve units use, sorted and distinct.
	LibraryDemand(resolved []run.Result) ([]LibraryCallable, error)
	// Summarize reads callable c's held source and returns its summary; rules are the catalogue's rules the line stops
	// at (§2 stops 1–3).
	Summarize(ctx context.Context, c LibraryCallable, rules LibraryRules) (*LibrarySummary, error)
	// SummariesDone releases what the run's summaries shared (the loaded packages); no summary is asked after it.
	SummariesDone()
}
