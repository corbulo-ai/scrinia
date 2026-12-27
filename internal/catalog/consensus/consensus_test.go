package consensus

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestGethForkRoots: go-ethereum's own core package and a fork's are both matched, each with its module root; a
// package that only ends in the relative path's last element, or is the relative path alone, is not.
func TestGethForkRoots(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)

	require.Equal(t, "github.com/ethereum/go-ethereum", cat.Forks("github.com/ethereum/go-ethereum/core", "Validator")[0].Root)
	forks := cat.Forks("example.com/fork/core", "Validator")
	require.Len(t, forks, 1)
	require.Equal(t, "example.com/fork", forks[0].Root)
	require.Empty(t, cat.Forks("example.com/fork/xcore", "Validator"))
	require.Empty(t, cat.Forks("core", "Validator"), "a package at the relative path alone has no root")

	k, ok := forks[0].Rule.MethodEntry("ValidateBody")
	require.True(t, ok)
	require.Equal(t, model.EntryBlockHook, k)
}
