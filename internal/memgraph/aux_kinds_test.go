package memgraph

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestQueriesNameEdgeKindsOfAuxTests: every written test of a link edge's aux bits names the edge kinds it tests.
// A link edge's aux is a call row's flags (Defer, Spawn, Creation …) only on a call row: a capture row's aux is its
// capture position, so a closure's third capture carries the bit of Spawn and its ninth the bit of Creation (recovered read a closure capturing four locals as a goroutine start).
func TestQueriesNameEdgeKindsOfAuxTests(t *testing.T) {
	t.Parallel()
	files, err := fs.Glob(queryFiles, "queries/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	var bad []string
	for _, f := range files {
		b, err := queryFiles.ReadFile(f)
		require.NoError(t, err)
		var doc any
		require.NoError(t, json.Unmarshal(b, &doc), f)
		var walk func(x any, path string)
		walk = func(x any, path string) {
			switch v := x.(type) {
			case map[string]any:
				if e, ok := v["edge"].(map[string]any); ok && v["family"] == "link" {
					_, a := e["aux"]
					_, all := e["auxAll"]
					_, none := e["auxNone"]
					if _, kinds := e["kinds"]; (a || all || none) && !kinds {
						bad = append(bad, fmt.Sprintf("%s %s", f, path))
					}
				}
				for k, y := range v {
					walk(y, path+"."+k)
				}
			case []any:
				for i, y := range v {
					walk(y, fmt.Sprintf("%s[%d]", path, i))
				}
			}
		}
		walk(doc, "")
	}
	require.Empty(t, bad, "link edge aux tests without edge kinds")
}
