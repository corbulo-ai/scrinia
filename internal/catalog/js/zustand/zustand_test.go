package zustand

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// create(init) calls init once with (set, get, api): its result is the state cell set merges into, read through
// the returned hook's selector; a create of another module is not it.
func TestCreate(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	es := cat.Lookup(c.Fn(pkg, "create"))
	require.Len(t, es, 1)
	cl := es[0].Summary.SiteStates[0]
	require.Equal(t, s.A0, *cl.Init)
	require.True(t, cl.Lazy && cl.InitSetter && cl.Hook)
	require.Len(t, cl.InitArgs, 3)
	require.Len(t, cat.Lookup(c.Fn(pkg, "createStore")), 1)
	for _, miss := range []c.Callee{c.Fn("npm:redux", "create"), c.Fn("src/store.ts", "create"), c.Fn("npm:jotai", "create")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
