package scope

import "slices"

// defaultKinds are the default ignore patterns of analyzer detection whose kind is settled without looking at the
// tree: an ecosystem's tools write or read the directory under that name (node_modules/, __pycache__/, .next/), or
// the name has one meaning wherever it appears (vendor/, third_party/, the test trees and test file names, the
// generators' file names, CI configuration, message catalogs). A default that is not here — build/, dist/, out/,
// target/, external/, lib/, public/, packages/, examples/ and the like — names a directory that is often
// hand-written source (a package named build, a driver directory named external): it has no kind, and the index
// reads such a tree unless analyzer detection states what it is, or the component's language settles it
// (languageKinds).
var defaultKinds = map[string]Kind{
	// dependencies a package manager or the repository vendored
	"vendor/": KindThirdParty, "third_party/": KindThirdParty, "third-party/": KindThirdParty, "node_modules/": KindThirdParty,
	// test trees and test file names
	"*_test.*": KindTest, "*.test.*": KindTest, "*.spec.*": KindTest, "__tests__/": KindTest, "test/": KindTest,
	"tests/": KindTest, "e2e/": KindTest, "e2e-test/": KindTest, "bdd/": KindTest, "cypress/": KindTest,
	// generators' file names
	"zz_generated*": KindGenerated, "*_generated.go": KindGenerated, "*_gen.go": KindGenerated, "*.gen.*": KindGenerated,
	// framework build directories
	".next/": KindBuildOutput, ".nuxt/": KindBuildOutput, ".svelte-kit/": KindBuildOutput, ".astro/": KindBuildOutput,
	".remix/": KindBuildOutput, ".output/": KindBuildOutput,
	// tool caches and environments
	"__pycache__/": KindNotCode, ".venv/": KindNotCode, "venv/": KindNotCode, ".mypy_cache/": KindNotCode,
	".pytest_cache/": KindNotCode, ".ruff_cache/": KindNotCode, ".tox/": KindNotCode, "*.egg-info/": KindNotCode,
	".cache/": KindNotCode, ".turbo/": KindNotCode, ".parcel-cache/": KindNotCode, ".gradle/": KindNotCode,
	".mvn/": KindNotCode, ".idea/": KindNotCode, ".bundle/": KindNotCode,
	// CI configuration
	".github/": KindNotCode, ".gitlab-ci*": KindNotCode, ".gitlab/": KindNotCode, "Jenkinsfile*": KindNotCode,
	".jenkins/": KindNotCode, ".circleci/": KindNotCode, ".travis.yml": KindNotCode, ".buildkite/": KindNotCode,
	".azure-pipelines/": KindNotCode, "azure-pipelines.yml": KindNotCode,
	// message catalogs, by file name
	"*.properties": KindNotCode, "*.po": KindNotCode, "*.pot": KindNotCode, "*.mo": KindNotCode, "*.arb": KindNotCode,
	"*.strings": KindNotCode, "*.stringsdict": KindNotCode, "*.resx": KindNotCode, "*.resw": KindNotCode,
	"*.xliff": KindNotCode, "*.xlf": KindNotCode,
}

// DefaultKind is the kind of a default ignore pattern whose kind is settled without looking at the tree; ok is
// false for every other pattern.
func DefaultKind(pattern string) (Kind, bool) {
	k, ok := defaultKinds[pattern]
	return k, ok
}

// cfamilyKinds are the directories C and C++ repositories vendor their dependencies into (ClickHouse keeps its 140
// dependency submodules under contrib/, Redis under deps/, CMake projects under external/, extern/, 3rdparty/ or
// thirdparty/). The names have that meaning in a C or C++ tree only: Django's own code is django/contrib/, a
// Solidity project's interfaces/external/ declares the interfaces it calls.
var cfamilyKinds = map[string]Kind{"contrib/": KindThirdParty, "deps/": KindThirdParty, "external/": KindThirdParty,
	"extern/": KindThirdParty, "3rdparty/": KindThirdParty, "thirdparty/": KindThirdParty}

// languageKinds are the defaults whose kind a component's language settles: they are the language's defaults, and
// a component of another language never takes them.
var languageKinds = map[string]map[string]Kind{"c": cfamilyKinds, "cpp": cfamilyKinds}

// DefaultKindOf is DefaultKind for a component of language: the patterns its language settles too.
func DefaultKindOf(pattern, language string) (Kind, bool) {
	if k, ok := defaultKinds[pattern]; ok {
		return k, true
	}
	k, ok := languageKinds[language][pattern]
	return k, ok
}

// LanguageDefaults are the default patterns language settles (languageKinds), sorted: analyzer detection gives a
// component of the language these defaults.
func LanguageDefaults(language string) []string {
	out := make([]string, 0, len(languageKinds[language]))
	for p := range languageKinds[language] {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// DependencyName reports whether a directory name is a dependency tree for some language: third-party in the
// settled defaults (vendor, node_modules, …) or in a language's (the C and C++ vendoring directories). A clone,
// which reads no component's language, takes a git submodule under such a name as a dependency, not the
// repository's own code (indexer.DependencyDirectory).
func DependencyName(name string) bool {
	if k, ok := defaultKinds[name+"/"]; ok {
		return k == KindThirdParty
	}
	for _, kinds := range languageKinds {
		if k, ok := kinds[name+"/"]; ok && k == KindThirdParty {
			return true
		}
	}
	return false
}

// SettledDefaults are every default ignore pattern whose kind is settled (DefaultKind), sorted: the most a
// component's defaults add to its repository's scope when detection states no tree (OfRepository).
func SettledDefaults() []string {
	out := make([]string, 0, len(defaultKinds))
	for p := range defaultKinds {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// Stated is one tree of a repository as analyzer detection stated it: what the tree is, whatever analyzer runs.
type Stated struct {
	Pattern string
	Kind    Kind
}

// Analyzed is one analyzed component of a repository as its analyzer configuration records it: its root and
// language, and the patterns its own analyzer does not analyze. Those patterns are the analyzer's and never decide
// what the index reads; what the index learns from a component is its root and the settled defaults of its language.
//
// KindsStated says detection stated the repository's trees (even if it stated none). Then Defaults are the default
// ignore patterns of the component's language (the universal and per-language ones), and IgnorePatterns is not read.
// A component recorded before detection stated trees carries only IgnorePatterns, defaults and detected patterns
// merged: its entries are derived from them.
type Analyzed struct {
	Path, Language string
	KindsStated    bool
	Defaults       []string
	IgnorePatterns []string
}

// OfRepository is the scope of the repository named name: its analyzed components, the trees detection stated of
// the repository, and the defaults whose kind is settled.
//
// A stated tree is an entry from detection. Each component adds an entry for every default pattern of its language
// whose kind is settled (DefaultKind) and that no stated tree repeats. A component recorded before detection stated
// trees adds, from its merged patterns, the settled defaults and — derived as test — the patterns that exclude
// authored test code (IsAuthoredTestIgnorePattern); any other pattern of it is no entry. The patterns a component's
// own analyzer does not analyze are never entries: the static lanes skip them, the index reads the tree.
func OfRepository(name string, components []Analyzed, trees []Stated) Repository {
	r := Repository{Name: name}
	stated := map[string]bool{}
	for _, t := range trees {
		if stated[t.Pattern] {
			continue
		}
		stated[t.Pattern] = true
		r.Excluded = append(r.Excluded, Entry{Pattern: t.Pattern, Kind: t.Kind, Origin: OriginDetection})
	}
	for _, c := range components {
		r.Components = append(r.Components, Component{Path: c.Path, Language: c.Language})
		patterns := c.Defaults
		if !c.KindsStated {
			patterns = c.IgnorePatterns
		}
		seen := map[string]bool{}
		for _, p := range patterns {
			if stated[p] || seen[p] {
				continue
			}
			seen[p] = true
			if k, ok := DefaultKindOf(p, c.Language); ok {
				r.Excluded = append(r.Excluded, Entry{Pattern: p, Kind: k, Origin: OriginDefault, Component: c.Path})
			} else if !c.KindsStated && IsAuthoredTestIgnorePattern(p) {
				r.Excluded = append(r.Excluded, Entry{Pattern: p, Kind: KindTest, Origin: OriginDerived, Component: c.Path})
			}
		}
	}
	return r
}
