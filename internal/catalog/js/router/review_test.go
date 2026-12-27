package router

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// <Outlet/> renders null when no child route matches (React Router: "renders nothing").
func TestOutletMaybe(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for _, m := range entryModules {
		require.Equal(t, c.NilMaybe, cat.Lookup(c.Fn(m, "Outlet"))[0].Summary.Results[0].Nil, m)
	}
}
