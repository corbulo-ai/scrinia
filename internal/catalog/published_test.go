package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A catalogue with published names answers a lookup of a library declaration by the rules of the name it is
// published under. The run publishes the class Client of file lib/client.src as the export Client of module pub:lib,
// the function declared as makeClient in lib/index.src as the export create, and the members of the namespace api of
// lib/index.src as the module's own. A rule names (pub:lib, Client, get), (pub:lib, "", create) and (pub:lib, "",
// ping); a summary of the run names the declaration (lib/index.src, "", local) itself.
func TestCatalog_publishedNames(t *testing.T) {
	t.Parallel()
	rule := func(c Callee) Entry {
		return Entry{Callee: c, Source: "test rule", Summary: &Summary{Complete: true}}
	}
	base, err := New(&Package{ID: 900, Name: "test", Entries: []Entry{
		rule(Callee{Pkg: "pub:lib", Recv: "Client", Name: "get"}),
		rule(Callee{Pkg: "pub:lib", Recv: "typeof Client", Name: "connect"}),
		rule(Callee{Pkg: "pub:lib", Name: "create"}),
		rule(Callee{Pkg: "pub:lib", Name: "ping"}),
		rule(Callee{Pkg: "lib/index.src", Name: "local"}),
	}})
	require.NoError(t, err)
	cat := base.WithPublished([]Published{
		{Pkg: "lib/client.src", Path: "Client", Module: "pub:lib", Base: "Client", Name: "Client"},
		{Pkg: "lib/index.src", Path: "makeClient", Module: "pub:lib", Base: "create", Name: "create"},
		{Pkg: "lib/index.src", Path: "api", Module: "pub:lib", Base: "", Name: "default"},
		{Pkg: "lib/index.src", Path: "local", Module: "pub:lib", Base: "local", Name: "local"},
	})
	tests := []struct {
		name   string
		callee Callee
		named  Callee
		rules  int
	}{
		{name: "a method of a published class", callee: Callee{Pkg: "lib/client.src", Recv: "Client", Name: "get"},
			named: Callee{Pkg: "pub:lib", Recv: "Client", Name: "get"}, rules: 1},
		{name: "a static member of a published class (its class's own side)", callee: Callee{Pkg: "lib/client.src", Recv: "typeof Client", Name: "connect"},
			named: Callee{Pkg: "pub:lib", Recv: "typeof Client", Name: "connect"}, rules: 1},
		{name: "a static member of a class the run publishes no name for", callee: Callee{Pkg: "lib/other.src", Recv: "typeof Other", Name: "connect"},
			named: Callee{Pkg: "lib/other.src", Recv: "typeof Other", Name: "connect"}, rules: 0},
		{name: "a function published under another name", callee: Callee{Pkg: "lib/index.src", Name: "makeClient"},
			named: Callee{Pkg: "pub:lib", Name: "create"}, rules: 1},
		{name: "a member of a namespace whose members are the module's", callee: Callee{Pkg: "lib/index.src", Recv: "api", Name: "ping"},
			named: Callee{Pkg: "pub:lib", Name: "ping"}, rules: 1},
		{name: "a method of a published class with no rule", callee: Callee{Pkg: "lib/client.src", Recv: "Client", Name: "close"},
			named: Callee{Pkg: "pub:lib", Recv: "Client", Name: "close"}, rules: 0},
		{name: "a declaration a rule names itself keeps its identity", callee: Callee{Pkg: "lib/index.src", Name: "local"},
			named: Callee{Pkg: "lib/index.src", Name: "local"}, rules: 1},
		{name: "a declaration the run publishes no name for", callee: Callee{Pkg: "lib/other.src", Name: "x"},
			named: Callee{Pkg: "lib/other.src", Name: "x"}, rules: 0},
		{name: "a published name itself", callee: Callee{Pkg: "pub:lib", Name: "create"}, named: Callee{Pkg: "pub:lib", Name: "create"}, rules: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.named, cat.Named(tt.callee))
			require.Len(t, cat.Lookup(tt.callee), tt.rules)
		})
	}
	// without published names every lookup is by the identity given
	require.Empty(t, base.Lookup(Callee{Pkg: "lib/client.src", Recv: "Client", Name: "get"}))
	require.Equal(t, cat.PublishedNames(), cat.WithPublished(nil).PublishedNames())
}

// The key of the names a package publishes has a digest of its own: none for a package that publishes nothing, the same for the
// same names in another order, another when a name changes; and a rule's own key keeps its digest.
func TestCatalog_publishedKey(t *testing.T) {
	t.Parallel()
	rule := Callee{Pkg: "pub:lib", Recv: "Client", Name: "get"}
	base, err := New(&Package{ID: 900, Name: "test", Entries: []Entry{{Callee: rule, Source: "test rule", Summary: &Summary{Complete: true}}}})
	require.NoError(t, err)
	client := Published{Pkg: "lib/a.src", Path: "Client", Module: "pub:lib", Base: "Client", Name: "Client"}
	other := Published{Pkg: "lib/a.src", Path: "Other", Module: "pub:lib", Base: "Other", Name: "Other"}
	renamed := client
	renamed.Module = "pub:second"
	digest := func(ps ...Published) model.KeyHash { return base.WithPublished(ps).Digest(PublishedKey("lib/a.src")) }
	require.Zero(t, digest())
	require.NotZero(t, digest(client))
	require.Equal(t, digest(client, other), digest(other, client))
	require.NotEqual(t, digest(client), digest(client, other))
	require.NotEqual(t, digest(client), digest(renamed))
	cat := base.WithPublished([]Published{client})
	require.Zero(t, cat.Digest(PublishedKey("lib/b.src")))
	require.NotZero(t, base.Digest(Key(rule.String())))
	require.Equal(t, base.Digest(Key(rule.String())), cat.Digest(Key(rule.String())))
}
