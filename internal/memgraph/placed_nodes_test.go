package memgraph_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// A node that is kept shows what it shows when it is made anew, whatever a reader did to the one it was given and whichever other
// node had the slot before. What is kept is charged like the graph's other memos.
func TestPlacedNodes_showTheSame(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "os"

type disk struct{ path string }

func (d *disk) save(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	return os.WriteFile(d.path, b, 0o600)
}

func Save(path string, all ...[]byte) (err error) {
	d := &disk{path}
	for _, b := range all {
		if err = d.save(b); err != nil {
			return err
		}
	}
	return nil
}
`})
	before := h.Graph.LifeBytes()
	other, kept, err := h.Graph.PlacedNodes(context.Background())
	require.NoError(t, err)
	require.Empty(t, other)
	require.Positive(t, kept)
	require.Greater(t, h.Graph.LifeBytes(), before)
}
