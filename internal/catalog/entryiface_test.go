package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func TestMajorless(t *testing.T) {
	tests := []struct{ in, want string }{
		{"example.com/chain/v10/modules/core/05-port/types", "example.com/chain/modules/core/05-port/types"},
		{"example.com/chain/v8/modules/core/05-port/types", "example.com/chain/modules/core/05-port/types"},
		{"example.com/sdk/x/gov/types/v1beta1", "example.com/sdk/x/gov/types/v1beta1"},
		{"k8s.io/api/core/v1", "k8s.io/api/core/v1"},
		{"example.com/m/v0/x", "example.com/m/v0/x"},
		{"example.com/m/v02/x", "example.com/m/v02/x"},
		{"v2/x", "v2/x"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) { require.Equal(t, tt.want, majorless(tt.in)) })
	}
}

func TestEntryInterfaceLookups(t *testing.T) {
	ibc := "example.com/chain/v10/modules/core/05-port/types"
	geth := Fork{Framework: "geth", Module: "example.com/node",
		Identity: []ForkIdentity{{Rel: "core", Name: "Validator"}}}
	p := &Package{ID: 900, Name: "lookups", Interfaces: []EntryInterface{
		InterfaceOf(ibc, "IBCModule", model.EntryModule),
		HandlerTypeOf("example.com/gov", "Handler", model.EntryGovProposal),
		ForkInterfaceOf(geth, "core", "Validator", EntryMethod{Name: "ValidateBody", Entry: model.EntryBlockHook},
			EntryMethod{Name: "Prepare", Entry: model.EntryProposer}),
	}}
	c, err := New(p)
	require.NoError(t, err)

	require.Nil(t, c.OtherMajor(ibc, "IBCModule"), "the rule's own version is no other major")
	other := c.OtherMajor("example.com/chain/v8/modules/core/05-port/types", "IBCModule")
	require.NotNil(t, other)
	require.Equal(t, ibc, other.Pkg)
	require.Nil(t, c.OtherMajor("example.com/chain/v8/modules/core/05-port/types", "Middleware"))
	require.Len(t, c.PackageInterfaces("example.com/chain/v8/modules/core/05-port/types"), 1)
	require.Len(t, c.PackageInterfaces("example.com/gov"), 1)

	forks := c.Forks("example.com/fork/core", "Validator")
	require.Len(t, forks, 1)
	require.Equal(t, "example.com/fork", forks[0].Root)
	require.Equal(t, "example.com/node", c.Forks("example.com/node/core", "Validator")[0].Root)
	require.Empty(t, c.Forks("example.com/fork/xcore", "Validator"))
	require.Empty(t, c.Forks("core", "Validator"), "a package at the relative path alone has no root")

	v := forks[0].Rule
	k, ok := v.MethodEntry("Prepare")
	require.True(t, ok)
	require.Equal(t, model.EntryProposer, k)
	_, ok = v.MethodEntry("Author")
	require.False(t, ok)
	require.Equal(t, []model.EntryKind{model.EntryBlockHook, model.EntryProposer}, v.Kinds())
}

func TestEntryInterfaceValidate(t *testing.T) {
	f := Fork{Framework: "f", Module: "example.com/f", Identity: []ForkIdentity{{Rel: "a", Name: "I"}}}
	tests := []struct {
		name string
		e    EntryInterface
		ok   bool
	}{
		{"fork", ForkInterfaceOf(f, "a", "I", EntryMethod{Name: "M", Entry: model.EntryBlockHook}), true},
		{"fork without methods", ForkInterfaceOf(f, "a", "I"), false},
		{"fork without identity", ForkInterfaceOf(Fork{Module: "example.com/f"}, "a", "I", EntryMethod{Name: "M", Entry: model.EntryBlockHook}), false},
		{"identity", InterfaceOf("example.com/x", "I", model.EntryModule), true},
		{"convention", ConventionInterface("MsgServer", model.EntryMessage, "example.com/sdk"), true},
		{"convention without imports", ConventionInterface("MsgServer", model.EntryMessage), false},
		{"identity with imports", EntryInterface{Pkg: "example.com/x", Name: "I", Entry: model.EntryModule, Source: "s",
			Imports: []string{"example.com/sdk"}}, false},
		{"handler type with methods", EntryInterface{Pkg: "example.com/x", Name: "H", Entry: model.EntryGovProposal, Func: true, Source: "s",
			Methods: []EntryMethod{{Name: "M", Entry: model.EntryModule}}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.e.validate()
			if tt.ok {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
		})
	}
}
