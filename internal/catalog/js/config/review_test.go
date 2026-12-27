package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vite's built-in env values (MODE, DEV, PROD, SSR, BASE_URL) are build flags Vite sets, not variables of the .env
// files: an environment read without a variable's wiring.
func TestViteBuiltins(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for _, name := range []string{"MODE", "DEV", "PROD", "SSR", "BASE_URL"} {
		r := cat.Member(c.Member{Pkg: s.Global, Type: "ImportMetaEnv", Name: name})
		require.NotNil(t, r)
		require.Equal(t, []model.LabelKind{model.LabelEnvRead}, r.Labels, name)
		require.Empty(t, r.Wiring, name)
	}
	require.NotEmpty(t, cat.Member(c.Member{Pkg: s.Global, Type: "ImportMetaEnv", Name: "VITE_API_URL"}).Wiring)
}
