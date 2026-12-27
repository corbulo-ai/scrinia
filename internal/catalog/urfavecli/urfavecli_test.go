package urfavecli

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestRules: every getter states where a flag's value enters the program (the command line; the environment variables
// and the file its definition names), is not complete, and the catalogue assembles. The numbers are those of the
// Context methods read: 13 of version 1 with their Global forms, 18 of version 2.
func TestRules(t *testing.T) {
	_, err := c.New(Package)
	require.NoError(t, err)
	perPackage := map[string]int{}
	for _, e := range Package.Entries {
		perPackage[e.Callee.Pkg]++
		var got []model.InputSource
		for _, x := range e.Summary.Externals {
			require.Equal(t, c.Res(0), x.To, e.Callee.String())
			got = append(got, x.Source)
		}
		require.Equal(t, []model.InputSource{model.InputArgs, model.InputEnv, model.InputFile}, got, e.Callee.String())
		require.False(t, e.Summary.Complete, e.Callee.String())
		name, value := c.Arg(0), c.Res(0)
		require.Equal(t, []c.Wiring{{Kind: c.WireConfigFlag, Path: &name, Handler: &value}}, e.Wiring, "%s: its argument names the flag", e.Callee)
	}
	require.Equal(t, map[string]int{v1: 26, v2: 18}, perPackage)
}
