package catalog_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestReadCompiledName: the forms of a text naming a compiled contract, from the list in forge's own source
// (crates/cheatcodes/src/fs.rs, get_artifact_source and parse_artifact_path).
func TestReadCompiledName(t *testing.T) {
	t.Parallel()
	type want struct {
		file, contract string
		mayBeProfile   bool
	}
	for text, w := range map[string]want{
		"src/Vault.sol":                  {"src/Vault.sol", "", false},
		"Vault.sol:Vault":                {"Vault.sol", "Vault", true},
		"Vault.sol:Vault:0.8.23":         {"Vault.sol", "Vault", false},
		"Vault.sol:Vault:release":        {"Vault.sol", "Vault", false},
		"Vault.sol:0.8.23":               {"Vault.sol", "", false},
		"Vault":                          {"", "Vault", false},
		"Vault:0.8.23":                   {"", "Vault", false},
		"out/Vault.sol/Vault.json":       {"Vault.sol", "Vault", false},
		"out/Vault.sol/Vault.0.8.7.json": {"Vault.sol", "Vault", false},
	} {
		c, ok := catalog.ReadCompiledName(text)
		require.True(t, ok, text)
		require.Equal(t, w, want{c.File, c.Contract, c.MayBeProfile}, text)
	}
	for _, text := range []string{"", "test/bin/factory.json"} {
		_, ok := catalog.ReadCompiledName(text)
		require.False(t, ok, "%q names no source", text)
	}
	c, _ := catalog.ReadCompiledName("Vault.sol:Vault")
	require.True(t, c.Fits("src/Vault.sol"))
	require.False(t, c.Fits("src/MyVault.sol"), "a file's whole name")
}
