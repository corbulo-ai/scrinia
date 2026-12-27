package indexer

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A directory is a dependency directory when the scope's settled vocabulary or a language's own classification says a
// file in it is a copy of code written elsewhere: Solidity's lib/ of a Foundry project and node_modules/,
// vendor/ and third_party/ anywhere. A directory of the repository's own code (a contest repository's submodule
// holding the audited contracts, lib/ of a project that is no Foundry project) is not.
func TestDependencyDirectory(t *testing.T) {
	foundry := []string{"foundry.toml", "src/A.sol", ".gitmodules"}
	for _, tt := range []struct {
		name  string
		files []string
		dir   string
		want  bool
	}{
		{"Foundry's lib/", foundry, "lib/forge-std", true},
		{"a nested Foundry project's lib/", []string{"contracts/foundry.toml"}, "contracts/lib/solmate", true},
		{"node_modules/", nil, "node_modules/@openzeppelin/contracts", true},
		{"vendor/", nil, "vendor/github.com/x/y", true},
		{"third_party/", nil, "third_party/zlib", true},
		// the C and C++ vendoring directories (ClickHouse's 140 submodules under contrib/)
		{"contrib/", []string{"CMakeLists.txt", "src/Server.cpp"}, "contrib/llvm-project", true},
		{"deps/", nil, "deps/jemalloc", true},
		{"external/", nil, "external/googletest", true},
		{"extern/", nil, "extern/fmt", true},
		{"3rdparty/", nil, "3rdparty/zstd", true},
		{"thirdparty/", nil, "thirdparty/zlib", true},
		{"a submodule of the repository's own code", []string{"README.md", ".gitmodules"}, "autonolas-governance", false},
		{"lib/ of a project that is no Foundry project", []string{"go.mod", "main.go"}, "lib/core", false},
		{"src/ of a Foundry project", foundry, "src/core", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DependencyDirectory(tt.files, tt.dir)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
	_, err := DependencyDirectory(nil, "")
	require.Error(t, err)
}
