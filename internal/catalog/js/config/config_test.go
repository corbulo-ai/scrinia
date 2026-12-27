package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// dotenv.config loads the file at options.path or .env; import.meta.env.X reads the variable X; another env-like
// object's member is not a configuration read.
func TestRules(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	es := cat.Lookup(c.Fn(dotenv, "config"))
	require.Len(t, es, 1)
	require.Equal(t, c.Wiring{Kind: c.WireConfigFile, Path: s.P(s.A0.At("path")), Default: ".env"}, es[0].Wiring[0])
	r := cat.Member(c.Member{Pkg: s.Global, Type: "ImportMetaEnv", Name: "VITE_API_URL"})
	require.NotNil(t, r)
	require.True(t, r.Wiring[0].KeyIsMember)
	require.Nil(t, cat.Member(c.Member{Pkg: "src/env.ts", Type: "ImportMetaEnv", Name: "VITE_API_URL"}))
	require.Empty(t, cat.Lookup(c.Fn("src/config.ts", "config")))
}
