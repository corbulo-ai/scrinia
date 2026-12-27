package viper

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestRules: every read states the three places find looks outside the program (viper.go find: the bound flag, the
// environment, the configuration files), at its result, or in what the decoded argument points at; none is complete;
// and the catalogue assembles.
func TestRules(t *testing.T) {
	_, err := c.New(Package)
	require.NoError(t, err)
	decoded := map[string]uint8{"Unmarshal": 0, "UnmarshalExact": 0, "UnmarshalKey": 1}
	for _, e := range Package.Entries {
		to := c.Res(0)
		if at, ok := decoded[e.Callee.Name]; ok {
			to = c.Arg(at)
		}
		var got []model.InputSource
		for _, x := range e.Summary.Externals {
			require.Equal(t, to, x.To, e.Callee.String())
			got = append(got, x.Source)
		}
		require.Equal(t, []model.InputSource{model.InputArgs, model.InputEnv, model.InputFile}, got, e.Callee.String())
		require.False(t, e.Summary.Complete, e.Callee.String())
	}
	require.Len(t, Package.Entries, 2*(20+3), "the package's functions and Viper's methods")
}
