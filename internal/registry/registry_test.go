package registry

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	solbuiltin "github.com/corbulo-ai/scrinia/internal/catalog/solidity/builtin"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The catalogue assembles; every ported fact a hand rule overrides is listed, never merged silently.
func TestCatalogueAssembles(t *testing.T) {
	c, err := Catalogue()
	require.NoError(t, err)
	for _, x := range c.Conflicts {
		t.Logf("conflict %s %s: kept %s over %s", x.Callee, x.Kind, x.Kept, x.Ported)
	}
}

// The Solidity builtin rules key the package the language names its builtins in, which the language reports as its
// runtime: a builtin read's call meets its rule, a builtin with no rule is a runtime gap.
func TestSolidityBuiltinPackage(t *testing.T) {
	require.Equal(t, solidity.BuiltinPackage, solbuiltin.Path)
	l, err := solidity.New()
	require.NoError(t, err)
	require.True(t, l.Runtime(solbuiltin.Path))
	require.False(t, l.Runtime("src/A.sol"))
}

// The Standard tier is the Go language's standard-library packages (unsafe too); a third-party module is not in it.
func TestStandardTier(t *testing.T) {
	c, err := Catalogue()
	require.NoError(t, err)
	for _, p := range []string{"strings", "net/http", "unsafe"} {
		require.True(t, c.Standard(p), p)
	}
	require.False(t, c.Standard("github.com/go-chi/chi/v5"))
}

// The tag rules state what a tag says of its field: caarlos0/env's three tags name the variable, its default and
// the prefix of the fields below; a codec's tag names the field's wire name in its format.
func TestTagRuleRoles(t *testing.T) {
	c, err := Catalogue()
	require.NoError(t, err)
	want := map[string]struct {
		role   model.TagRole
		format model.WireFormat
		config model.ConfigSource
	}{
		"env":        {model.TagName, model.FormatInvalid, model.ConfigEnv},
		"envDefault": {model.TagDefault, model.FormatInvalid, model.ConfigEnv},
		"envPrefix":  {model.TagPrefix, model.FormatInvalid, model.ConfigEnv},
		"json":       {model.TagName, model.FormatJSON, model.ConfigInvalid},
		"yaml":       {model.TagName, model.FormatYAML, model.ConfigInvalid},
		"toml":       {model.TagName, model.FormatTOML, model.ConfigInvalid},
		"form":       {model.TagName, model.FormatForm, model.ConfigInvalid},
		"query":      {model.TagName, model.FormatQuery, model.ConfigInvalid},
	}
	for key, w := range want {
		r, ok := c.Tag(key)
		require.True(t, ok, key)
		require.Equal(t, w.role, r.Role, key)
		require.Equal(t, w.format, r.Format, key)
		require.Equal(t, w.config, r.Config, key)
		require.NotEmpty(t, r.Source, key)
	}
	_, ok := c.Tag("mapstructure")
	require.False(t, ok)
}

// Every rule of the Rust catalogue is applied by derive across: none states a form no stored row holds (a deferred
// wiring kind, a part of a value), so none drops to a NotBuilt gap.
func TestRustCatalogueEveryRuleApplied(t *testing.T) {
	cat, err := catalog.New(rustPackages()...)
	require.NoError(t, err)
	lib, err := Library(cat)
	require.NoError(t, err)
	for _, na := range lib.NotApplied() {
		t.Errorf("rust rule not applied: %s: %v", na.What, na.Forms)
	}
}

// Every member and file rule of the catalogue is applied: a member read's labels, input source, member-keyed
// environment read and request value read are link's rows, and a file rule's routes are derive across's entries, so
// none is listed not applied. A rule listed not applied is an entry rule, and a
// call of it is a NotBuilt gap.
func TestCatalogueEveryMemberAndFileRuleApplied(t *testing.T) {
	cat, err := Catalogue()
	require.NoError(t, err)
	lib, err := Library(cat)
	require.NoError(t, err)
	for _, na := range lib.NotApplied() {
		if na.Callee == (catalog.Callee{}) {
			t.Errorf("member or file rule not applied: %s: %v", na.What, na.Forms)
		}
	}
}

// Every rule of the Go catalogue is applied by derive across: none states a form no stored row holds, so none drops
// to a NotBuilt gap (before rules could be not applied, any such rule failed the whole library, and the Go suite
// passed: 0 is the floor). Control: one Go-shaped rule stating a flow into a result's rejection reason is listed,
// alone.
func TestGoCatalogueEveryRuleApplied(t *testing.T) {
	gp, err := goPackages()
	require.NoError(t, err)
	cat, err := catalog.New(gp...)
	require.NoError(t, err)
	lib, err := Library(cat)
	require.NoError(t, err)
	entries, members, files := 0, 0, 0
	for _, p := range gp {
		entries, members, files = entries+len(p.Entries), members+len(p.Members), files+len(p.Files)
	}
	t.Logf("go catalogue: %d entries, %d member rules, %d file rules; not applied: %d", entries, members, files, len(lib.NotApplied()))
	require.Positive(t, entries)
	for _, na := range lib.NotApplied() {
		t.Errorf("go rule not applied: %s: %v", na.What, na.Forms)
	}

	control := &catalog.Package{ID: 900, Name: "control", Entries: []catalog.Entry{catalog.Rule(catalog.Fn("example.com/lib", "Wrap"),
		catalog.Entry{Summary: &catalog.Summary{Params: 1, NResults: 1, Complete: true,
			Flows: []catalog.Flow{{From: catalog.Arg(0), To: catalog.Res(0).Rejected(), How: catalog.HowCopy}}}})}}
	cat, err = catalog.New(append(gp, control)...)
	require.NoError(t, err)
	lib, err = Library(cat)
	require.NoError(t, err)
	require.Len(t, lib.NotApplied(), 1)
	require.Equal(t, catalog.Fn("example.com/lib", "Wrap"), lib.NotApplied()[0].Callee)
}
