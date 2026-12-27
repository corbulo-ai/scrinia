package zustand

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// zustand 5: create<T>()(init) (frontend/src/shared/stores/uiStore.ts) passes no init to create, whose result is
// then a creator, not the hook: the hook cell holds only for create(init), and the contract is Open (the curried
// form and the hook's getState/setState/subscribe members). createStore returns the vanilla api object, which is
// not callable: its state is read through getState.
func TestStoreForms(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	create := cat.Lookup(c.Fn(pkg, "create"))[0]
	require.Equal(t, c.Arity(s.A0, c.FormPassed), create.Summary.SiteStates[0].If)
	require.False(t, create.Summary.Complete)
	for _, callee := range []c.Callee{c.Fn(pkg, "createStore")} {
		e := cat.Lookup(callee)[0]
		cl := e.Summary.SiteStates[0]
		require.False(t, cl.Hook, callee.String())
		require.True(t, cl.Getter)
		require.Equal(t, s.R0.At("getState"), cl.Value)
		require.False(t, e.Summary.Complete)
	}
}
