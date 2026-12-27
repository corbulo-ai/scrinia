package treesitter

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseStaysInC: a parse and the deletion of its tree are one call into C each, whatever the text's length. The
// runtime allocates at least once per node; an allocation that goes through Go costs several times what the parse of its
// token does, and an expansion that doubles its list at each step (one of 28674 elements in reth) is millions of tokens.
//
// Not parallel: the count is the process's (the package's parallel tests start when this one has ended).
func TestParseStaysInC(t *testing.T) {
	g := grammar(t, "rs")
	calls := func(n int) int64 {
		src := []byte("static A: [u32; 1] = [" + strings.Repeat("(0 + (1 * 2)), ", n) + "];\n")
		before := runtime.NumCgoCall()
		tree, err := Parse(t.Context(), g, src)
		require.NoError(t, err)
		require.NoError(t, tree.Close())
		return runtime.NumCgoCall() - before
	}
	calls(1) // what the first parse of a grammar does once
	small, large := calls(200), calls(1600)
	require.LessOrEqual(t, large, small+8, "the calls of a parse grow with its text")
}
