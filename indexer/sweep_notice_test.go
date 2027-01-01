package indexer

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/run"
)

// A deletion that goes on says how far it is, once in every ProgressEvery and not for each file; a short one says nothing.
func TestSweepNotice(t *testing.T) {
	now := time.Unix(0, 0)
	var said []string
	tell := sweepNotice(func() time.Time { return now }, func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) })
	for i := range 25 {
		tell(i, i/2)
		now = now.Add(run.ProgressEvery / 10)
	}
	require.Equal(t, []string{"deleting the files of graphs no longer kept: 10 files looked at, 5 deleted",
		"deleting the files of graphs no longer kept: 20 files looked at, 10 deleted"}, said)
}
