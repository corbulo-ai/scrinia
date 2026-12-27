package memgraph

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestPersistUnreadCall: a question about a store call that fails leaves that call not read, a gap of its own
// (InternalFailure, the error), and the run goes on; a cancelled run's error is the run's, never a gap.
func TestPersistUnreadCall(t *testing.T) {
	t.Parallel()
	pr := &persistRun{}
	pr.unreadCall(7, 3, errors.New("the origins of v:1:2:3: refused"))
	require.Equal(t, []persistGap{{fn: 7, op: 3, reason: model.ReasonInternalFailure, detail: "the origins of v:1:2:3: refused"}}, pr.gaps)
	require.NoError(t, pr.err, "one call's failure is no run failure")

	pr.unreadCall(8, 4, fmt.Errorf("the roots of v:9: %w", context.Canceled))
	require.ErrorIs(t, pr.err, context.Canceled, "a cancelled run's error is the run's")
	require.Len(t, pr.gaps, 1, "a cancellation is no gap")
}
