package catalog

import (
	"testing"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/stretchr/testify/require"
)

// A name rule names a declared name, the imports that qualify a part and a defined entry kind, once per kind; an
// import qualifies by whole path segments, and the rules' digest is recorded under one key.
func TestNameRules(t *testing.T) {
	ok := NameOf("BeginBlocker", model.EntryBlockHook, "example.com/sdk")
	for _, tc := range []struct {
		name  string
		rules []NameRule
		err   string
	}{
		{"valid", []NameRule{ok}, ""},
		{"no imports", []NameRule{NameOf("EndBlocker", model.EntryBlockHook)}, "names the declared name, the imports"},
		{"undefined kind", []NameRule{NameOf("EndBlocker", model.EntryProposer+1, "x")}, "defined entry kind"},
		{"twice", []NameRule{ok, ok}, "of kind"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(&Package{ID: 900, Name: "names", Names: tc.rules})
			if tc.err != "" {
				require.ErrorContains(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			rs := c.Names("BeginBlocker")
			require.Len(t, rs, 1)
			require.NotEqual(t, model.KeyHash{}, c.Digest(NamesKey()))
			require.True(t, rs[0].Imported("example.com/sdk/types"))
			require.True(t, rs[0].Imported("example.com/sdk"))
			require.False(t, rs[0].Imported("example.com/sdk-fork/types"))
			require.Empty(t, c.Names("beginBlocker"))
		})
	}
}
