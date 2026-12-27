package rubycore

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// "abc"[9], "abc".slice(9) and "abc"["z"] are nil (Ruby 3.4 core documentation, String#[]): the rules may not say the
// result is never nil. "abc".strip always returns a string.
func TestPartOfAStringMayBeNil(t *testing.T) {
	want := map[string]c.Nil{"slice": c.NilMaybe, "[]": c.NilMaybe, "strip": c.NilNever}
	got := map[string]c.Nil{}
	for _, e := range Package.Entries {
		if _, asked := want[e.Callee.Name]; asked && e.Callee.Recv == "String" {
			require.Len(t, e.Summary.Results, 1, e.Callee.String())
			got[e.Callee.Name] = e.Summary.Results[0].Nil
		}
	}
	require.Equal(t, want, got)
}
