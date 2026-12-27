package indexer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLibraryManifests: every language that plans libraries answers for the files its plan reads beside its source,
// under its own ecosystem, wherever the checkout holds them; a source file, or a file no plan reads, is none.
func TestLibraryManifests(t *testing.T) {
	m, err := PlanManifests()
	require.NoError(t, err)
	assert.Equal(t, []string{"crates.io", "git", "go", "npm", "pypi"}, m.Ecosystems())
	for p, want := range map[string]string{
		"go.mod": "go", "svc/go.sum": "go", "go.work": "go", "vendor/modules.txt": "go",
		"package.json": "npm", "web/package-lock.json": "npm", "yarn.lock": "npm", "pnpm-lock.yaml": "npm",
		"web/tsconfig.json": "npm", "tsconfig.build.json": "npm",
		"Cargo.toml": "crates.io", "crates/a/Cargo.lock": "crates.io",
		"pyproject.toml": "pypi", "svc/uv.lock": "pypi", "poetry.lock": "pypi", "Pipfile.lock": "pypi",
		"requirements.txt": "pypi", "setup.cfg": "pypi",
		"app/.gitmodules": "git", "foundry.lock": "git", ".yarnrc.yml": "npm",
	} {
		assert.Equal(t, []string{want}, m.Of(p), p)
	}
	for _, p := range []string{"app/foundry.toml", "remappings.txt"} {
		assert.Equal(t, []string{"git", "npm"}, m.Of(p), "%s leads an import into a submodule or a package", p)
	}
	for _, p := range []string{"main.go", "src/app.ts", "src/lib.rs", "src/Vault.sol", "app/models.py", "README.md", "go.mod.txt", "requirements-dev.txt"} {
		assert.Empty(t, m.Of(p), "%s is source or no file a plan reads", p)
	}
}
