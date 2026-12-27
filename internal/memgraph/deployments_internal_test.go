package memgraph

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// TestDeployments_ofAnOlderIndex: an index made before records were read says so; it does not say that nothing is deployed.
// So does a file of one that a newer index keeps, where the file may be a record.
func TestDeployments_ofAnOlderIndex(t *testing.T) {
	t.Parallel()
	for version, older := range map[uint32]bool{deploymentsSince - 1: true, deploymentsSince: false} {
		gr := &Graph{g: &store.Generation{Pointer: store.Pointer{Model: int(version)}}}
		gr.envIdx.held = &envRows{}
		ds, err := (&reader{gr: gr}).Deployments(context.Background())
		require.NoError(t, err)
		require.Equal(t, older, ds.NotRecorded, "model %d", version)

		for path, record := range map[string]bool{"deployments/op/Token.json": true, "abi/Token.json": false} {
			var e deployedRows
			e.add(&model.FileFragment{Stamp: model.Stamp{Model: version}}, path)
			require.Equal(t, older && record, len(e.unread) == 1, "model %d, %s", version, path)
			require.Empty(t, e.rows)
		}
	}
}
