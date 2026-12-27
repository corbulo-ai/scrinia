package gql

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestCompareDeployments: which contracts are compared with which, by hand.
func TestCompareDeployments(t *testing.T) {
	t.Parallel()
	first, second := &query.Node{Handle: "first"}, &query.Node{Handle: "second"}
	on := func(chain, address string, decl *query.Node, values ...string) query.Deployment {
		d := query.Deployment{Chain: chain, Contract: "Vault", Address: address, Declaration: decl}
		for _, v := range values {
			d.Arguments = append(d.Arguments, query.DeployedArgument{Value: v})
		}
		return d
	}
	comparisons := func(d deploymentDifference) (out []string) {
		for _, a := range d.arguments {
			out = append(out, a.comparison)
		}
		return out
	}

	t.Run("two declarations of one name are two contracts", func(t *testing.T) {
		out, alone := compareDeployments([]query.Deployment{on("1", "0xa1", first, "5"), on("10", "0xb1", first, "5"), on("1", "0xa2", second, "7"),
			on("10", "0xb2", second, "8"), on("137", "0xc1", nil, "9"), on("8453", "0xd1", nil, "9")})
		require.Zero(t, alone)
		require.Len(t, out, 3)
		require.Equal(t, []string{argumentSame}, comparisons(out[0]))
		require.Equal(t, []string{argumentDiffers}, comparisons(out[1]))
		require.Equal(t, []string{argumentSame}, comparisons(out[2]))
		require.Empty(t, out[0].gaps)
		require.Len(t, out[2].gaps, 1) // which of the two these are
		require.Equal(t, "InstanceNotDecided", out[2].gaps[0].Reason)
	})
	t.Run("an address used twice with other arguments is two contracts", func(t *testing.T) {
		out, _ := compareDeployments([]query.Deployment{on("1", "0xA1", nil, "5"), on("1", "0xa1", nil, "6"), on("1", "0xa1", nil, "6"), on("10", "0xb1", nil, "7")})
		require.Len(t, out[0].chains[0].contracts, 2)
		require.Equal(t, []string{argumentSeveral}, comparisons(out[0]))
	})
	t.Run("the case of a text is part of it, of an account it is not", func(t *testing.T) {
		a, b := on("1", "0xa1", first, "0xAB", "0xAB"), on("10", "0xb1", first, "0xab", "0xab")
		for _, d := range []query.Deployment{a, b} {
			d.Arguments[0].Type, d.Arguments[1].Type = "string", "bytes"
		}
		out, _ := compareDeployments([]query.Deployment{a, b})
		require.Equal(t, []string{argumentDiffers, argumentSame}, comparisons(out[0]))
	})
	t.Run("several with one value and one that is not recorded", func(t *testing.T) {
		out, _ := compareDeployments([]query.Deployment{on("1", "0xa1", nil, "5"), on("1", "0xa2", nil), on("10", "0xb1", nil, "5")})
		require.Equal(t, []string{argumentNotKnown}, comparisons(out[0]))
		require.Equal(t, chainValues{values: []string{"5"}, notKnown: 1}, out[0].arguments[0].values[0])
	})
	t.Run("no arguments recorded: not known, or none where the declaration takes none", func(t *testing.T) {
		out, _ := compareDeployments([]query.Deployment{on("1", "0xa1", nil), on("10", "0xb1", nil)})
		require.Empty(t, out[0].arguments)
		require.Len(t, out[0].gaps, 1)
		out, _ = compareDeployments([]query.Deployment{on("1", "0xa1", first), on("10", "0xb1", first)})
		require.Empty(t, out[0].gaps)
	})
	t.Run("the lowest chain is first", func(t *testing.T) {
		out, _ := compareDeployments([]query.Deployment{on("137", "0xc1", nil, "5"), on("10", "0xb1", nil, "5"), on("2", "0xa1", nil, "5")})
		require.Equal(t, []string{"2", "10", "137"}, []string{out[0].chains[0].chain, out[0].chains[1].chain, out[0].chains[2].chain})
	})
}
