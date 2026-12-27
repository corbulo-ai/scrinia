package router

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// <Route path element/> registers the element under the path (W8), and is no entry; it is stated for both entries
// a consumer imports it from; another library's Route is not it.
func TestRoute(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for _, m := range entryModules {
		es := cat.Lookup(c.Fn(m, "Route"))
		require.Len(t, es, 1, m)
		w := es[0].Wiring[0]
		require.Equal(t, c.WireRegister, w.Kind)
		require.Equal(t, model.EntryInvalid, w.Entry, "a client route is not an entry (ruled)")
		require.Equal(t, s.A0.At("path"), *w.Path)
		require.Equal(t, s.A0.At("element"), *w.Handler)
	}
	params := cat.Lookup(c.Fn("npm:react-router", "useParams"))[0]
	require.Equal(t, model.InputPath, params.Wiring[0].Source)
	for _, miss := range []c.Callee{c.Fn("npm:wouter", "Route"), c.Fn("src/routes.tsx", "Route"), c.Fn("npm:@tanstack/react-router", "Route")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
