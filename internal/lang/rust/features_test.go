package rust

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// featureFiles is a workspace whose package bank uses codec under another name: optional and without its default features for its code, for
// its build script, and for its tests. tool asks for features of bank, and for one of codec on one system alone.
func featureFiles(resolver string) map[string]string {
	pkg := func(name, rest string) string {
		return "[package]\nname = \"" + name + "\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n" + rest
	}
	return map[string]string{
		"Cargo.toml": "[workspace]\nmembers = [\"bank\", \"tool\", \"codec\"]\n" + resolver,
		"bank/Cargo.toml": pkg("bank", `[features]
default = ["log"]
log = []
mainnet = []
signed = ["wire?/tls", "dep:wire"]
shown = ["wire?/tls"]

[dependencies]
wire = { package = "codec", path = "../codec", optional = true, default-features = false }

[build-dependencies]
wire = { package = "codec", path = "../codec", features = ["codegen"] }

[dev-dependencies]
wire = { package = "codec", path = "../codec", features = ["testing"] }
`),
		"bank/build.rs": "fn main() {}\n", "bank/src/lib.rs": "",
		"tool/Cargo.toml": pkg("tool", `[dependencies]
bank = { path = "../bank", features = ["mainnet", "signed"] }

[target.'cfg(windows)'.dependencies]
codec = { path = "../codec", features = ["fast"] }
`),
		"tool/src/lib.rs": "",
		"codec/Cargo.toml": pkg("codec", `[features]
default = ["std"]
std = []
fast = []
tls = ["std"]
codegen = []
testing = []
`),
		"codec/src/lib.rs": "",
	}
}

// featureSet prints the parts a command builds: the module, "host" where it runs during the build, and its features, one that may be on with
// a question mark. "refused" where it names a feature that is not there.
func featureSet(f *model.ModuleFacts, a featureset.Ask, modules ...string) string {
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x)
	}
	name := func(m uint32) string { return str(f.Modules.Name[m]) }
	for _, want := range modules {
		for m, k := range f.Modules.Kind {
			if k == model.ModuleRepository && name(uint32(m)) == want {
				a.Modules = append(a.Modules, uint32(m))
			}
		}
	}
	a.Current = model.NoIndex
	b, ok := featureset.Read(&f.Features, str).Of(a, name)
	if !ok {
		return "refused"
	}
	return partsOf(b.Parts(a.Modules, a.Examples), name)
}

// partsOf prints rows as featureSet does.
func partsOf(rows []featureset.Row, name func(uint32) string) string {
	var parts []string
	for _, r := range rows {
		open := map[featureset.State]string{featureset.Maybe: "?"}[r.State]
		if r.Feature != "" {
			parts[len(parts)-1] += " " + r.Feature + open
			continue
		}
		parts = append(parts, name(r.Module)+open+map[bool]string{true: " host"}[r.Host])
	}
	return strings.Join(parts, "; ")
}

// TestFeatures: every set is the one cargo gives (cargo build --unit-graph) on Linux; what cargo decides by the system built for, which the
// checkout does not say, is a question mark.
func TestFeatures(t *testing.T) {
	facts := func(resolver string) *model.ModuleFacts {
		st, _ := planOf(t, featureFiles(resolver))
		f, err := st.Modules()
		require.NoError(t, err)
		return f
	}
	all := []string{"bank", "tool", "codec"}
	f := facts("resolver = \"2\"\n")
	for _, c := range []struct {
		say     string
		modules []string
		ask     featureset.Ask
		want    string
	}{
		{"what tool asks of bank is on by --workspace", all, featureset.Ask{}, "bank default log mainnet signed; codec default fast? std tls; codec host codegen default std tls; tool"},
		{"and off by -p bank; what a dev-dependency asks for never counts", []string{"bank"}, featureset.Ask{}, "bank default log; codec host codegen default std"},
		{"a dependency used on demand", []string{"bank"}, featureset.Ask{Features: []string{"signed"}}, "bank default log signed; codec std tls; codec host codegen default std tls"},
		{"wire?/tls asks for no dependency", []string{"bank"}, featureset.Ask{Features: []string{"shown"}}, "bank default log shown; codec host codegen default std tls"},
		{"--no-default-features", []string{"bank"}, featureset.Ask{Features: []string{"mainnet"}, Bare: true}, "bank mainnet; codec host codegen default std"},
		{"a feature of a dependency goes by the name it has there", []string{"bank"}, featureset.Ask{Features: []string{"wire/fast"}}, "bank default log; codec fast; codec host codegen default fast std"},
		{"--all-features", []string{"codec"}, featureset.Ask{All: true}, "codec codegen default fast std testing tls"},
		{"a feature nothing has", []string{"bank"}, featureset.Ask{Features: []string{"none"}}, "refused"},
		{"what one system asks for", []string{"tool"}, featureset.Ask{}, "bank default log mainnet signed; codec default? fast? std tls; codec host codegen default std tls; tool"},
	} {
		require.Equal(t, c.want, featureSet(f, c.ask, c.modules...), c.say)
	}
	f = facts("resolver = \"1\"\n")
	for _, c := range []struct {
		modules []string
		want    string
	}{
		{[]string{"bank"}, "bank default log; codec host codegen default std testing"},
		{[]string{"tool"}, "bank default log mainnet signed; codec codegen default fast std tls; codec host codegen default fast std tls; tool"},
		{all, "bank default log mainnet signed; codec codegen default fast std testing tls; codec host codegen default fast std testing tls; tool"},
	} {
		require.Equal(t, c.want, featureSet(f, featureset.Ask{Joined: true}, c.modules...), "one set for the build script, the tests and every system")
	}
}

// TestFeaturesOpen: a package that stands in a registry's place is asked for features by packages that are not in the checkout.
func TestFeaturesOpen(t *testing.T) {
	files := featureFiles("resolver = \"2\"\n\n[patch.crates-io]\ncodec = { path = \"codec\" }\n")
	st, _ := planOf(t, files)
	f, err := st.Modules()
	require.NoError(t, err)
	require.Equal(t, "codec codegen? default fast? std testing? tls?", featureSet(f, featureset.Ask{}, "codec"))
}

// TestFeaturesOfItself: a package may use itself for its tests, to have a feature there; the older resolver turns that one on for every build.
func TestFeaturesOfItself(t *testing.T) {
	for resolver, want := range map[string]string{"1": "vault mainnet", "2": "vault"} {
		st, _ := planOf(t, map[string]string{"Cargo.toml": "[workspace]\nmembers = [\"vault\"]\nresolver = \"" + resolver + "\"\n", "vault/src/lib.rs": "",
			"vault/Cargo.toml": "[package]\nname = \"vault\"\nversion = \"0.1.0\"\n[features]\nmainnet = []\nother = []\n[dev-dependencies]\nvault = { path = \".\", features = [\"mainnet\"] }\n"})
		f, err := st.Modules()
		require.NoError(t, err)
		require.Equal(t, want, featureSet(f, featureset.Ask{Joined: resolver == firstResolver}, "vault"), resolver)
		word := featureset.Ask{Joined: resolver == firstResolver, Features: []string{"vault/mainnet"}}
		require.Equal(t, want, featureSet(f, word, "vault"), "the word names what its tests use first, "+resolver)
	}
}

// TestResolver: the versions cargo takes for these manifests.
func TestResolver(t *testing.T) {
	pkg := func(rest string) string { return "[package]\nname = \"a\"\nversion = \"0.1.0\"\n" + rest }
	for manifest, want := range map[string]string{
		"[workspace]\nmembers = [\"m\"]\n":                   "1 0",
		"[workspace]\nmembers = [\"m\"]\nresolver = \"2\"\n": "2 3",
		pkg(""):                                       "1 0",
		pkg("edition = \"2018\"\n"):                   "1 0",
		pkg("edition = \"2021\"\n"):                   "2 0",
		pkg("edition = \"2024\"\n"):                   "3 0",
		pkg("edition = \"2021\"\nresolver = \"1\"\n"): "1 5",
		pkg("edition.workspace = true\n[workspace]\n[workspace.package]\nedition = \"2021\"\n"): "2 0",
	} {
		st, _ := planOf(t, map[string]string{"Cargo.toml": manifest, "src/lib.rs": "", "m/Cargo.toml": strings.Replace(pkg("edition = \"2024\"\n"), "\"a\"", "\"m\"", 1), "m/src/lib.rs": ""})
		f, err := st.Modules()
		require.NoError(t, err)
		got := ""
		for i, name := range f.Settings.Name {
			if f.Strings.At(f.Settings.File[i]) == "Cargo.toml" && name != model.NoStr && f.Strings.At(name) == "resolver" {
				got = f.Strings.At(f.Settings.Value[i]) + " " + string(rune('0'+f.Settings.Line[i]))
			}
		}
		require.Equal(t, want, got, manifest)
	}
}
