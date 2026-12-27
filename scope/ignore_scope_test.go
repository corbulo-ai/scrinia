package scope

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every row is a pattern the indexer and the static lane once classified
// differently: the indexer re-admitted spec/ and the static lane did not, and
// neither knew the Maven/Gradle src/test/ root or Cucumber step definitions.
func TestIsAuthoredTestIgnorePattern(t *testing.T) {
	cases := []struct {
		pattern string
		want    bool
		why     string
	}{
		{"test/", true, "a test tree"},
		{"tests", true, "a test tree without a trailing slash"},
		{"spec/", true, "an RSpec tree (keygen indexes it; the static lane skipped it)"},
		{"specs/", true, "a specs tree"},
		{"src/test/", true, "the Maven/Gradle test source root (openmrs lost a real finding to it)"},
		{"api/src/test/java/", true, "a test source root below a module"},
		{"**/test/**", true, "a gitignore-style test tree"},
		{"features/step_definitions/", true, "Cucumber step definitions are authored Ruby test code"},
		{"__tests__/", true, "the Jest convention"},
		{"e2e/", true, "an end-to-end suite"},
		{"e2e-test/", true, "an end-to-end suite named with a suffix"},
		{"apps-e2e/", true, "an Nx end-to-end project"},
		{"cypress/", true, "a Cypress suite"},
		{"playwright/", true, "a Playwright suite"},
		{"bdd/", true, "a BDD suite"},
		{"*_test.*", true, "Go/Python test files"},
		{"*_test.go", true, "Go test files"},
		{"*.test.*", true, "JS/TS test files"},
		{"*.spec.ts", true, "JS/TS spec files"},
		{"*_spec.rb", true, "RSpec files"},
		{"test_*.py", true, "pytest files"},
		{"*Test.java", true, "JUnit classes"},
		{"*Tests.cs", true, "xUnit classes"},
		{"conftest.py", true, "pytest fixture scaffolding is test support code"},

		{"testdata/", false, "test data is not authored test logic"},
		{"test/fixtures/", false, "fixtures stay excluded even under a test tree"},
		{"fixtures/", false, "fixtures"},
		{"__mocks__/", false, "mocks"},
		{"mocks/", false, "mocks"},
		{"__snapshots__/", false, "snapshots are recorded output"},
		{"tests/vendor/", false, "vendored code under a test tree"},
		{"node_modules/", false, "dependencies"},
		{"features/", false, "features/ alone is not a test tree: a monorepo's packages/features/ is product code"},
		{"latest/", false, "segment membership, never substring"},
		{"contest/", false, "segment membership, never substring"},
		{"vendor/", false, "vendored code"},
		{"dist/", false, "build output"},
		{"*.min.js", false, "a minified bundle"},
		{"", false, "empty"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, IsAuthoredTestIgnorePattern(c.pattern), "%q: %s", c.pattern, c.why)
	}
}

func TestScopeIgnorePatterns(t *testing.T) {
	honored, dropped := IgnorePatterns([]AnalyzerIgnoreSet{
		{ComponentPath: ".", Patterns: []string{"vendor/", "features/", "lib/", "web-app/", "spec/", "vendor/", "packages/lib"}},
		{ComponentPath: "web-app", Patterns: []string{"node_modules/", "public/"}},
	})
	assert.Equal(t, []string{"vendor/", "spec/", "packages/lib", "node_modules/"}, honored,
		"duplicates collapse, a sibling component's root and first-party source directories are not honored")
	assert.Equal(t, []string{"features/", "lib/", "public/"}, dropped, "first-party source directory patterns are named")
}

func TestAdmitAuthoredTestCode(t *testing.T) {
	assert.Equal(t,
		[]string{"vendor/", "testdata/", "fixtures/", "*.min.js"},
		AdmitAuthoredTestCode([]string{"vendor/", "spec/", "src/test/", "testdata/", "*_test.*", "fixtures/", "features/step_definitions/", "*.min.js"}))
}

func TestIgnoreMatcher(t *testing.T) {
	matcher := CompileIgnorePatterns([]string{"vendor/", "src/test/", "*_test.*", "Build/"})
	cases := []struct {
		path string
		want bool
	}{
		{"vendor/a.go", true},
		{"pkg/vendor/a.go", true},
		{"api/src/test/java/org/openmrs/api/PatientServiceTest.java", true},
		{"src/test/A.java", true},
		{"src/testing/A.java", false},
		{"pkg/a_test.go", true},
		{"pkg/a.go", false},
		{"build/out.js", true},
		{"vendored/a.go", false},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, matcher.Match(c.path), c.path)
	}
	assert.True(t, matcher.MatchDirectory("api/src/test"), "a directory the walk can skip")
	assert.True(t, matcher.MatchDirectory("vendor"))
	assert.False(t, matcher.MatchDirectory("api/src"))
}

// A config's patterns apply repository-wide, so a pattern that names another
// component's root below its own directory excludes that component: candle's
// candle-pyo3 Rust config ignored `py_src/`, the root of its Python component
// candle-pyo3/py_src, and the published graph lost the Python package.
func TestScopeIgnorePatterns_NeverExcludesAComponentRoot(t *testing.T) {
	honored, dropped := IgnorePatterns([]AnalyzerIgnoreSet{
		{ComponentPath: "candle-pyo3", Patterns: []string{"target/", "py_src/", "examples/"}},
		{ComponentPath: "candle-pyo3/py_src", Patterns: []string{"__pycache__/", "_additional_typing/"}},
		{ComponentPath: "candle-wasm-examples/bert", Patterns: []string{"candle-wasm-examples/", "*_test.*"}},
	})
	assert.Equal(t, []string{"target/", "examples/", "__pycache__/", "_additional_typing/", "*_test.*"}, honored,
		"py_src/ and candle-wasm-examples/ would exclude a component root; a segment that only shares a suffix (candle-wasm-examples vs examples/) does not")
	assert.Empty(t, dropped)
}

// The index holds the authored source a lint scope skips. Every row is a
// pattern analyzer detection proposed for a corpus repository.
func TestIndexIgnorePatterns(t *testing.T) {
	honored, notHonored := IndexIgnorePatterns([]string{
		// Kept: non-authored trees and file-name patterns.
		"vendor/", "internal/gump/vendor/", "src/api/generated/", "packages/sdks/python/src/devopness/generated/",
		"lang/", "src/lib/i18n/locales/", "Localization/",
		"ee/control/mocks/", "ee/katc/test_data/", "internal/testmocks/", "__snapshots__/",
		"ee/dataflatten/examples/", "docs/", "dev/build/", "bootstrap/cache/", ".github/", ".storybook/",
		"*.d.ts", "*.min.js", "azure-pipelines.yml", "auth-schema.ts", "*.egg-info/",
		// Admitted as authored test code.
		"tests/", "spec/", "src/test/",
		// Not honored: authored source.
		"ee/tables/dev_table_tooling/", "cmd/make/", "pkg/make/", "tools/", "scripts/", "docker/",
		"types/", "proto/", "config/", "lib/tasks/", "components/ui/", "py_src/", "internal/gump/",
		// Not honored: schema migrations, the schema history the index holds.
		"db/migrate/", "database/migrations/", "migrations/", "api/migrations/",
	})
	assert.Equal(t, []string{
		"vendor/", "internal/gump/vendor/", "src/api/generated/", "packages/sdks/python/src/devopness/generated/",
		"lang/", "src/lib/i18n/locales/", "Localization/",
		"ee/control/mocks/", "ee/katc/test_data/", "internal/testmocks/", "__snapshots__/",
		"ee/dataflatten/examples/", "docs/", "dev/build/", "bootstrap/cache/", ".github/", ".storybook/",
		"*.d.ts", "*.min.js", "azure-pipelines.yml", "auth-schema.ts", "*.egg-info/",
	}, honored)
	assert.Equal(t, []string{
		"ee/tables/dev_table_tooling/", "cmd/make/", "pkg/make/", "tools/", "scripts/", "docker/",
		"types/", "proto/", "config/", "lib/tasks/", "components/ui/", "py_src/", "internal/gump/",
		"db/migrate/", "database/migrations/", "migrations/", "api/migrations/",
	}, notHonored)
}

func TestValidateIgnorePatterns(t *testing.T) {
	require.NoError(t, ValidateIgnorePatterns([]string{"vendor/", "*_test.*"}))
	require.ErrorContains(t, ValidateIgnorePatterns([]string{"vendor/", "[bad"}), `"[bad"`)
}
