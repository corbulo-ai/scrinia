package codepack

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDocuments: a package document asks of the place or the name given, whatever characters it holds, and of nothing else.
func TestDocuments(t *testing.T) {
	site, err := SiteDocument(`a "b"/c.go:7`)
	require.NoError(t, err)
	require.Contains(t, site, `at(place: "a \"b\"/c.go:7")`)
	require.Contains(t, site, `fields(in: "a \"b\"/c.go"`)
	require.NotContains(t, site, "__")
	fn := FunctionDocument("store.Remove")
	require.Contains(t, fn, `function(name: "store.Remove")`)
	require.NotContains(t, fn, "__NAME__")
	for _, bad := range []string{"", "a.go", "a.go:", "a.go:x", ":3", "a.go:0"} {
		_, err := SiteDocument(bad)
		require.Error(t, err, bad)
	}
}
