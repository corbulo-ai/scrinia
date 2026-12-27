package dompurify

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// sanitize's result is its argument transformed (the markup the configuration allows); it runs registered hooks
// (Open) and throws on a value with no toString; a sanitize of another module is not DOMPurify's.
func TestSanitize(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	es := cat.Lookup(c.M(pkg, "DOMPurify", "sanitize"))
	require.Len(t, es, 1)
	sum := es[0].Summary
	require.Equal(t, []c.Flow{{From: s.A0, To: s.R0, How: c.HowTransformed}}, sum.Flows)
	require.False(t, sum.Complete)
	require.True(t, sum.Panics)
	for _, miss := range []c.Callee{c.M("npm:sanitize-html", "DOMPurify", "sanitize"), c.Fn("src/html.ts", "sanitize")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
