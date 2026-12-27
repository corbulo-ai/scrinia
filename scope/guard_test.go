package scope

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The first-party directory guard stops a bare directory name from withholding real source. For the index it
// applies to the kinds that withhold reading: a bare first-party name stated generated, test or tooling withholds
// nothing — its files are read with that class — and is honored.
func TestCompile_GuardAppliesToKindsThatWithholdReading(t *testing.T) {
	m, err := Compile(Scope{Repositories: []Repository{{Components: []Component{{Path: ".", Language: "go"}},
		Excluded: []Entry{
			{Pattern: "api/", Kind: KindGenerated, Origin: OriginDetection},
			{Pattern: "hooks/", Kind: KindTest, Origin: OriginDetection},
			{Pattern: "utils/", Kind: KindTooling, Origin: OriginDetection},
			{Pattern: "src/", Kind: KindThirdParty, Origin: OriginDetection},
			{Pattern: "lib/", Kind: KindBuildOutput, Origin: OriginDetection},
			{Pattern: "pkg/", Kind: KindNotCode, Origin: OriginDetection},
		}}}})
	require.NoError(t, err)
	for p, want := range map[string]Kind{"api/gobgp.pb.go": KindGenerated, "hooks/h_test.go": KindTest, "utils/gen.go": KindTooling} {
		d, ok := m.Decide(p)
		require.True(t, ok, p)
		assert.Equal(t, want, d.Kind, p)
	}
	for _, p := range []string{"src/main.go", "lib/x.go", "pkg/server/s.go"} {
		_, ok := m.Decide(p)
		assert.False(t, ok, "%s is first-party source: a bare name does not withhold it", p)
	}
	var refused []string
	for _, r := range m.NotHonored() {
		refused = append(refused, r.Entry.Pattern)
	}
	assert.ElementsMatch(t, []string{"src/", "lib/", "pkg/"}, refused)
}

// A third-party tree may hold a component of the repository's own: rspamd vendors its dependencies under
// contrib/ and keeps its own Python service at contrib/neural-embedding-service/. The third-party entry applies
// everywhere but under the component's root: the vendored siblings are withheld, the component is read, a tree the
// component itself vendors is still withheld, and the entry is honored.
func TestCompile_ThirdPartyTreeExemptsTheComponentItHolds(t *testing.T) {
	m, err := Compile(Scope{Repositories: []Repository{{
		Components: []Component{{Path: "src/", Language: "c"}, {Path: "contrib/neural-embedding-service/", Language: "python"}},
		Excluded: []Entry{
			{Pattern: "contrib/", Kind: KindThirdParty, Origin: OriginDetection},
			{Pattern: "vendor/", Kind: KindThirdParty, Origin: OriginDefault, Component: "contrib/neural-embedding-service/"},
		}}}})
	require.NoError(t, err)
	for _, p := range []string{"contrib/hiredis/hiredis.c", "contrib/libev/ev.c", "contrib/DEPENDENCY_INFO.md",
		"contrib/neural-embedding-service-old/x.py", "src/contrib/zlib/inflate.c",
		"contrib/neural-embedding-service/vendor/lib.py"} {
		d, ok := m.Decide(p)
		require.True(t, ok, "%s is vendored", p)
		assert.Equal(t, KindThirdParty, d.Kind, p)
	}
	for _, p := range []string{"contrib/neural-embedding-service/server.py", "contrib/neural-embedding-service/app/model.py",
		"src/libserver/cfg.c"} {
		_, ok := m.Decide(p)
		assert.False(t, ok, "%s is the repository's own code", p)
	}
	assert.Empty(t, m.NotHonored(), "the third-party entry is honored outside the component")
}

// A scope that says a component lives at a path and that the tree holding that path is not read contradicts itself:
// the entry is refused for the index, whatever stated it, and named with that reason. A tree beside the component,
// or one inside it, is no contradiction; nor is a tree holding the component stated test or tooling, which
// withholds nothing.
func TestCompile_RefusesAWithheldTreeThatHoldsAComponent(t *testing.T) {
	m, err := Compile(Scope{Repositories: []Repository{{
		Components: []Component{{Path: "modules/App/assets", Language: "node"}, {Path: "server", Language: "go"}},
		Excluded: []Entry{
			{Pattern: "modules/App/", Kind: KindNotCode, Origin: OriginDetection},
			{Pattern: "modules/*/assets/", Kind: KindNotCode, Origin: OriginDetection},
			{Pattern: "modules/App/assets/vendor/", Kind: KindThirdParty, Origin: OriginDetection},
			{Pattern: "modules/Docs/", Kind: KindNotCode, Origin: OriginDetection},
			{Pattern: "server/", Kind: KindTooling, Origin: OriginDetection},
		}}}})
	require.NoError(t, err)
	_, ok := m.Decide("modules/App/assets/js/admin.js")
	assert.False(t, ok, "the component's own source is read")
	d, ok := m.Decide("modules/App/assets/vendor/vue.js")
	require.True(t, ok)
	assert.Equal(t, KindThirdParty, d.Kind, "a tree inside the component")
	d, ok = m.Decide("modules/Docs/guide.js")
	require.True(t, ok)
	assert.Equal(t, KindNotCode, d.Kind, "a tree beside the component")
	d, ok = m.Decide("server/main.go")
	require.True(t, ok)
	assert.Equal(t, KindTooling, d.Kind, "a kind that withholds nothing")
	refused := map[string]string{}
	for _, r := range m.NotHonored() {
		refused[r.Entry.Pattern] = r.Why.String()
	}
	assert.Equal(t, map[string]string{"modules/App/": "component root", "modules/*/assets/": "component root"}, refused)
}
