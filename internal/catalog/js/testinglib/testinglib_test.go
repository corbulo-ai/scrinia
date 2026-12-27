package testinglib

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// render(<C/>) calls C now with the element's props; waitFor retries its callback; fireEvent publishes.
func TestRules(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	r := cat.Lookup(c.Fn(rtl, "render"))
	require.Len(t, r, 1)
	cb := r[0].Summary.Callbacks[0]
	require.Equal(t, s.A0.At("type"), cb.Function)
	require.Equal(t, c.WhenNow, cb.When)
	w := cat.Lookup(c.Fn(dom, "waitFor"))
	require.Len(t, w, 1)
	require.Equal(t, c.WhenRepeated, w[0].Summary.Callbacks[0].When)
	require.Contains(t, cat.Lookup(c.M(dom, "FireObject", "click"))[0].Labels, model.LabelPublish)
	for _, miss := range []c.Callee{c.Fn("npm:react-dom", "render"), c.Fn("src/test-utils.tsx", "render"), c.Fn(dom, "render")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
