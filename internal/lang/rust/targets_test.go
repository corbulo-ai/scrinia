package rust

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A written bench, test or example target whose root is not among the index's source files (its tree is out of the
// repository's scope: async-graphql states benches/ as no production code) is no target of the index, and the
// package's other targets stand. Before, the package failed ("bench target static_schema has no root file") and with
// it the generation's file list, so every analysis lane of the onboarding refused it. A library whose root is missing
// is still the manifest's error.
func TestTargets_aWrittenTargetOutOfScopeIsNoTarget(t *testing.T) {
	m := readManifest("Cargo.toml", []byte(`[package]
name = "async-graphql"
edition = "2021"

[[bench]]
harness = false
name = "static_schema"

[[test]]
name = "federation"

[[example]]
name = "simple"
`))
	require.Empty(t, m.err)
	src := files{"src/lib.rs": true, "tests/graphql.rs": true}
	got, err := m.targets("2021", src, func(string) bool { return false }, false)
	require.NoError(t, err)
	var names []string
	for _, tg := range got {
		names = append(names, kindNames[tg.kind]+" "+tg.name)
	}
	assert.Equal(t, []string{"lib async_graphql", "test graphql"}, names)

	withBench := files{"src/lib.rs": true, "benches/static_schema.rs": true}
	got, err = m.targets("2021", withBench, func(string) bool { return false }, false)
	require.NoError(t, err)
	assert.Contains(t, got, target{kind: kindBench, name: "static_schema", root: "benches/static_schema.rs"})

	lib := readManifest("Cargo.toml", []byte("[package]\nname = \"x\"\n\n[lib]\npath = \"src/x.rs\"\n"))
	_, err = lib.targets("2021", files{"src/lib.rs": true}, func(string) bool { return false }, false)
	require.ErrorContains(t, err, "the library's root src/x.rs does not exist")
}
