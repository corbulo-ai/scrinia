package gql_test

import (
	"context"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSyncs_together: questions asked at once on one held graph, which share what runs after an operation, have the answers each has with
// nothing kept, also beside questions whose askers leave.
func TestSyncs_together(t *testing.T) {
	t.Parallel()
	const askers, rounds = 4, 2
	want := make([]string, len(syncsAsks))
	var got [rounds][askers]string
	t.Run("graphs", func(t *testing.T) {
		t.Run("alone", func(t *testing.T) {
			t.Parallel()
			rd := notKept{pinned(t, savesProgram(2)).Internal().Reader}
			for i, ask := range syncsAsks {
				var err error
				want[i], _, err = askSyncs(context.Background(), rd, ask)
				require.NoError(t, err, want[i])
			}
		})
		for round := range rounds { // each on a graph that has kept nothing yet
			t.Run(strconv.Itoa(round), func(t *testing.T) {
				t.Parallel()
				rd := pinned(t, savesProgram(2)).Internal().Reader
				var wg sync.WaitGroup
				for n := range askers {
					wg.Add(2)
					go func() {
						defer wg.Done()
						var err error
						got[round][n], _, err = askSyncs(context.Background(), rd, syncsAsks[n%len(syncsAsks)])
						assert.NoError(t, err)
					}()
					go func() { // an asker that leaves
						defer wg.Done()
						ctx, cancel := context.WithCancel(context.Background())
						go cancel()
						_, _, _ = askSyncs(ctx, rd, syncsAsks[(n+1)%len(syncsAsks)])
					}()
				}
				wg.Wait()
			})
		}
	})
	for round := range got {
		for n, answer := range got[round] {
			require.Equal(t, want[n%len(want)], answer, "round %d, asker %d", round, n)
		}
	}
}
