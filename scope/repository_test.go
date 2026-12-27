package scope

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A default ignore pattern has a kind only where an ecosystem's tools or the name's one meaning settle it. A
// directory name that is often hand-written source (build/, dist/, external/, lib/, public/, packages/, examples/)
// has none: the index reads such a tree unless analyzer detection states it.
func TestDefaultKind(t *testing.T) {
	for pattern, want := range map[string]Kind{
		"vendor/": KindThirdParty, "third_party/": KindThirdParty, "third-party/": KindThirdParty, "node_modules/": KindThirdParty,
		"*_test.*": KindTest, "*.test.*": KindTest, "*.spec.*": KindTest, "__tests__/": KindTest, "test/": KindTest,
		"tests/": KindTest, "e2e/": KindTest, "e2e-test/": KindTest, "bdd/": KindTest, "cypress/": KindTest,
		"zz_generated*": KindGenerated, "*_generated.go": KindGenerated, "*_gen.go": KindGenerated, "*.gen.*": KindGenerated,
		"__pycache__/": KindNotCode, ".venv/": KindNotCode, "venv/": KindNotCode, ".mypy_cache/": KindNotCode,
		".github/": KindNotCode, ".circleci/": KindNotCode, "Jenkinsfile*": KindNotCode, "*.po": KindNotCode,
		".next/": KindBuildOutput, ".nuxt/": KindBuildOutput, ".output/": KindBuildOutput,
	} {
		got, ok := DefaultKind(pattern)
		require.True(t, ok, pattern)
		assert.Equal(t, want, got, pattern)
	}
	for _, pattern := range []string{"build/", "dist/", "out/", "target/", "bin/", "obj/", "external/", "lib/", "public/",
		"packages/", "examples/", "bundles/", "vendored/", "cache/", "storage/", "tmp/", "log/", "env/", "coverage/",
		"fixtures/", "testdata/", "mocks/", "__mocks__/", "artifacts/", "typechain/", "locale/", "i18n/", "*.d.ts", "scripts/"} {
		_, ok := DefaultKind(pattern)
		assert.False(t, ok, pattern)
	}
}

// The C and C++ vendoring directories (ClickHouse's contrib/) are settled third-party for a c or cpp component
// only: a component of another language reads them as its own code (Django's contrib/, a Solidity
// interfaces/external/), also when its stored patterns carry external/. The clone, which reads no component's
// language, takes every such name as a dependency tree.
func TestLanguageKinds(t *testing.T) {
	cf := []string{"3rdparty/", "contrib/", "deps/", "extern/", "external/", "thirdparty/"}
	assert.Equal(t, cf, LanguageDefaults("cpp"))
	assert.Equal(t, cf, LanguageDefaults("c"))
	assert.Empty(t, LanguageDefaults("go"))
	for _, p := range cf {
		k, ok := DefaultKindOf(p, "cpp")
		require.True(t, ok, p)
		assert.Equal(t, KindThirdParty, k, p)
		_, ok = DefaultKindOf(p, "python")
		assert.False(t, ok, "%s is no settled default of python", p)
		assert.True(t, DependencyName(strings.TrimSuffix(p, "/")), p)
	}
	assert.True(t, DependencyName("vendor"))
	assert.False(t, DependencyName("lib"))
	assert.False(t, DependencyName("src"))

	cpp := OfRepository("clickhouse", []Analyzed{{Path: ".", Language: "cpp", KindsStated: true, Defaults: cf}}, nil)
	m, err := Compile(Scope{Repositories: []Repository{cpp}})
	require.NoError(t, err)
	d, decided := m.Decide("clickhouse/contrib/llvm-project/llvm/lib/IR/Value.cpp")
	require.True(t, decided, "a C++ repository's contrib/ is third-party in the index too")
	assert.Equal(t, KindThirdParty, d.Kind)
	_, decided = m.Decide("clickhouse/src/Server/Server.cpp")
	assert.False(t, decided)

	sol := OfRepository("periphery", []Analyzed{{Path: ".", Language: "solidity", IgnorePatterns: []string{"external/", "lib/"}}}, nil)
	m, err = Compile(Scope{Repositories: []Repository{sol}})
	require.NoError(t, err)
	_, decided = m.Decide("periphery/contracts/interfaces/external/IWETH9.sol")
	assert.False(t, decided, "a Solidity interfaces/external/ stays the repository's own code")
}

// A repository's scope is built from the trees detection stated of the repository, and from its components only
// their roots and the settled defaults of their languages. The patterns a component's own analyzer does not analyze
// are never entries: stating one changes nothing the index reads. A component recorded before detection stated trees
// carries merged patterns only: a settled default among them is its entry, an authored-test pattern is derived test
// code, and any other pattern is no entry.
func TestOfRepository(t *testing.T) {
	typed := Analyzed{Path: "web", Language: "node", KindsStated: true,
		Defaults:       []string{"node_modules/", "dist/", "build/", "tests/"},
		IgnorePatterns: []string{"node_modules/", "dist/", "build/", "tests/", "assets/", "scripts/", ".venv/"}}
	legacy := Analyzed{Path: ".", Language: "go",
		IgnorePatterns: []string{"vendor/", "build/", "external/", "spec/", "*_test.*", "docs/", "ee/tables/tooling/"}}
	trees := []Stated{{Pattern: "web/assets/vendor/", Kind: KindThirdParty}, {Pattern: "web/build/", Kind: KindBuildOutput},
		{Pattern: "tools/", Kind: KindTooling}}
	r := OfRepository("app", []Analyzed{typed, legacy}, trees)
	assert.Equal(t, "app", r.Name)
	assert.Equal(t, []Component{{Path: "web", Language: "node"}, {Path: ".", Language: "go"}}, r.Components)
	want := []Entry{
		{Pattern: "web/assets/vendor/", Kind: KindThirdParty, Origin: OriginDetection},
		{Pattern: "web/build/", Kind: KindBuildOutput, Origin: OriginDetection},
		{Pattern: "tools/", Kind: KindTooling, Origin: OriginDetection},
		{Pattern: "node_modules/", Kind: KindThirdParty, Origin: OriginDefault, Component: "web"},
		{Pattern: "tests/", Kind: KindTest, Origin: OriginDefault, Component: "web"},
		{Pattern: "vendor/", Kind: KindThirdParty, Origin: OriginDefault, Component: "."},
		{Pattern: "*_test.*", Kind: KindTest, Origin: OriginDefault, Component: "."},
		{Pattern: "spec/", Kind: KindTest, Origin: OriginDerived, Component: "."},
	}
	assert.ElementsMatch(t, want, r.Excluded)
	require.NoError(t, Scope{Repositories: []Repository{r}}.Validate())

	// what the component's analyzer does not analyze is not what the repository's trees are: with other patterns of
	// its own (assets/, a settled name among them) the scope is the same
	typed.IgnorePatterns = []string{"src/", "lib/", "vendor/", "__pycache__/"}
	assert.ElementsMatch(t, want, OfRepository("app", []Analyzed{typed, legacy}, trees).Excluded)
}
