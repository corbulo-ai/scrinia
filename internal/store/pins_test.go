package store

import (
	"bufio"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// A pin is one write to the lease, never a sync (Pins): a lease on a file that cannot be synced (a pipe: fsync is
// EINVAL) pins every blob, and its reader sees each address as it is pinned, once. Before, every pin synced the lease
// under the writer's one lock (an fsync per blob a run put or reused: about 60,000 on a 7,000-unit repository's run,
// 10 to 17 ms each, most of a fully reused run's time), and a pin through this lease failed.
func TestPinWritesWithoutSync(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, r.Close()) })
	p := &Pins{f: w, seen: map[Addr]bool{}}
	as := []Addr{AddrOf([]byte("a")), AddrOf([]byte("b"))}
	for _, a := range append(as, as[0]) {
		require.NoError(t, p.pin(a), "pinning %s", a)
	}
	require.NoError(t, w.Close())
	var got []string
	s := bufio.NewScanner(r)
	for s.Scan() {
		got = append(got, s.Text())
	}
	require.NoError(t, s.Err())
	require.Equal(t, []string{as[0].String(), as[1].String()}, got, "each blob is pinned once, in order")
}
