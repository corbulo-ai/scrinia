package scope

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func entry(pattern string, kind Kind) Entry {
	return Entry{Pattern: pattern, Kind: kind, Origin: OriginDetection, Component: "."}
}

func single(entries ...Entry) Scope {
	return Scope{Repositories: []Repository{{Components: []Component{{Path: ".", Language: "node"}}, Excluded: entries}}}
}

// Each row is one file and the entry that decides it. A file several entries match takes the kind that says most
// firmly it is not the repository's source to read: third-party, then build output, not code, generated, test,
// tooling.
func TestMatcher_Decide(t *testing.T) {
	sc := single(
		entry("tests/", KindTest),
		entry(".yarn/", KindThirdParty),
		entry("web/dist/", KindBuildOutput),
		entry("docs/", KindNotCode),
		entry("api/gen/", KindGenerated),
		entry("scripts/", KindTooling),
		entry("*.pb.go", KindGenerated),
		entry("static/vendor/", KindThirdParty),
	)
	m, err := Compile(sc)
	require.NoError(t, err)
	for _, tc := range []struct {
		path    string
		kind    Kind
		pattern string
	}{
		{".yarn/releases/yarn.cjs", KindThirdParty, ".yarn/"},
		{"web/dist/app.js", KindBuildOutput, "web/dist/"},
		{"dist/app.js", KindInvalid, ""}, // a path-qualified pattern names that tree only
		{"docs/conf.py", KindNotCode, "docs/"},
		{"api/gen/client.ts", KindGenerated, "api/gen/"},
		{"internal/rpc/x.pb.go", KindGenerated, "*.pb.go"},
		{"scripts/release.py", KindTooling, "scripts/"},
		{"scripts/tests/release_test.py", KindTest, "tests/"},
		{"static/vendor/jquery/tests/a.js", KindThirdParty, "static/vendor/"},
		{"docs/tests/sample_test.py", KindNotCode, "docs/"},
		{"src/app.ts", KindInvalid, ""},
	} {
		d, ok := m.Decide(tc.path)
		if tc.kind == KindInvalid {
			assert.False(t, ok, tc.path)
			continue
		}
		require.True(t, ok, tc.path)
		assert.Equal(t, tc.kind, d.Kind, tc.path)
		assert.Equal(t, tc.pattern, m.Entries()[d.Entry].Pattern, tc.path)
	}
}

// The guard of the analysis lanes holds for the index: an entry that is nothing but a first-party source directory
// name, or that would exclude a component's root, decides no file and is listed with why.
func TestCompile_GuardsFirstPartyDirectoriesAndComponentRoots(t *testing.T) {
	sc := Scope{Repositories: []Repository{{
		Components: []Component{{Path: ".", Language: "node"}, {Path: "tools/cli", Language: "go"}},
		Excluded: []Entry{
			entry("lib/", KindThirdParty), entry("src", KindNotCode), entry("packages/", KindBuildOutput),
			entry("tools/", KindNotCode), entry("vendor/lib/", KindThirdParty),
		},
	}}}
	m, err := Compile(sc)
	require.NoError(t, err)
	for _, p := range []string{"lib/a.js", "packages/x/lib/b.js", "src/c.ts", "packages/y/index.ts", "tools/cli/main.go"} {
		_, ok := m.Decide(p)
		assert.False(t, ok, p)
	}
	d, ok := m.Decide("vendor/lib/z.js")
	require.True(t, ok)
	assert.Equal(t, KindThirdParty, d.Kind)
	var refused []string
	for _, r := range m.NotHonored() {
		refused = append(refused, r.Entry.Pattern+": "+r.Why.String())
	}
	assert.ElementsMatch(t, []string{"lib/: first-party directory name", "src: first-party directory name",
		"packages/: first-party directory name", "tools/: component root"}, refused)
}

// A repository's entries decide only its own files: in a project of several repositories each is read under its
// name, and a pattern matches inside it.
func TestMatcher_EntriesStayInsideTheirRepository(t *testing.T) {
	sc := Scope{Repositories: []Repository{
		{Name: "web", Components: []Component{{Path: ".", Language: "node"}}, Excluded: []Entry{entry("build/", KindBuildOutput)}},
		{Name: "server", Components: []Component{{Path: ".", Language: "go"}}, Excluded: []Entry{entry("third_party/", KindThirdParty)}},
	}}
	m, err := Compile(sc)
	require.NoError(t, err)
	d, ok := m.Decide("web/build/app.js")
	require.True(t, ok)
	assert.Equal(t, KindBuildOutput, d.Kind)
	assert.Equal(t, "web", m.Entries()[d.Entry].Repository)
	_, ok = m.Decide("server/api/build/build.go")
	assert.False(t, ok, "the server's package named build is not the web repository's build output")
	_, ok = m.Decide("web/third_party/x.js")
	assert.False(t, ok)
	_, ok = m.Decide("go.work")
	assert.False(t, ok, "a file of no repository")
}

func TestScope_DigestIsOfTheCanonicalForm(t *testing.T) {
	a := single(entry("tests/", KindTest), entry(".yarn/", KindThirdParty))
	b := single(entry(".yarn/", KindThirdParty), entry("tests/", KindTest), entry("tests/", KindTest))
	assert.Equal(t, a.Digest(), b.Digest(), "order and repetition are not part of a scope")
	c := single(entry("tests/", KindTest), entry(".yarn/", KindNotCode))
	assert.NotEqual(t, a.Digest(), c.Digest(), "another kind is another scope")
	d := single(entry("tests/", KindTest))
	assert.NotEqual(t, a.Digest(), d.Digest())
	assert.NotEqual(t, Scope{}.Digest(), a.Digest())
}

func TestScope_Validate(t *testing.T) {
	for name, tc := range map[string]struct {
		sc   Scope
		want string
	}{
		"malformed glob":       {single(entry("[bad", KindTest)), `"[bad"`},
		"no kind":              {single(Entry{Pattern: "x/", Origin: OriginDetection}), "kind"},
		"no origin":            {single(Entry{Pattern: "x/", Kind: KindTest}), "origin"},
		"empty pattern":        {single(entry("", KindTest)), "pattern"},
		"two unnamed":          {Scope{Repositories: []Repository{{}, {}}}, "name"},
		"named beside unnamed": {Scope{Repositories: []Repository{{}, {Name: "a"}}}, "name"},
		"name with separator":  {Scope{Repositories: []Repository{{Name: "a/b"}}}, "a/b"},
	} {
		err := tc.sc.Validate()
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), tc.want, name)
		_, err = Compile(tc.sc)
		require.Error(t, err, name)
	}
	require.NoError(t, single(entry("tests/", KindTest)).Validate())
}

func TestScope_FileRoundTrip(t *testing.T) {
	sc := single(entry(".yarn/", KindThirdParty), Entry{Pattern: "vendor/", Kind: KindThirdParty, Origin: OriginDefault})
	var buf bytes.Buffer
	require.NoError(t, sc.Write(&buf))
	assert.Contains(t, buf.String(), `"kind": "third_party"`)
	assert.Contains(t, buf.String(), `"origin": "default"`)
	got, err := Read(&buf)
	require.NoError(t, err)
	assert.Equal(t, sc.Digest(), got.Digest())

	_, err = Read(strings.NewReader(`{"version":2,"repositories":[]}`))
	require.ErrorContains(t, err, "version")
	_, err = Read(strings.NewReader(`{"version":1,"repositories":[{"name":"","excluded":[{"pattern":"x/","kind":"vendored","origin":"detection"}]}]}`))
	require.ErrorContains(t, err, "vendored")
	_, err = Read(strings.NewReader(`{"version":1,"repositories":[],"extra":1}`))
	require.Error(t, err, "an unknown field is refused, never dropped")
}
