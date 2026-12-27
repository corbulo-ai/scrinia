package rust

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// a macro's arguments re-parsed after the run was cancelled (a worker shutting down) fail the body with the
// cancellation in the error's chain, so the run classes the unit transient (run.classify: context.Canceled), not an
// internal failure of no classified cause ("unclassified error: … reparsing macro arguments … context canceled").
func TestReparseCancelledKeepsTheCancellation(t *testing.T) {
	g, err := loadGrammar()
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	src := []byte("fn f(){ m!(a, b); }\n")
	x := &bx{fc: &fileCtx{ctx: ctx, src: src, grammar: g, fe: &fileExp{}}}
	s, e := 11, 15 // "a, b"
	_, ok := x.reparse(s, e, "(", ")")
	require.False(t, ok)
	require.Error(t, x.err)
	require.True(t, errors.Is(x.err, context.Canceled), "the cancellation stays in the chain: %v", x.err)
	require.Contains(t, x.err.Error(), "reparsing macro arguments")
}
