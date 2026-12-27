package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestAccessAbsentPerPart: in a generation that mixes layouts, a call's direction is "absent" only where its
// callable's part was written by a layout without the direction rows; a call in a part that stores them, with no row
// deciding it, has no rule. Before, one part without the rows made every direction of the generation absent.
func TestAccessAbsentPerPart(t *testing.T) {
	t.Parallel()
	gr := &Graph{
		Kinds:  []Kind{KindValue, KindValue},
		Owner:  []uint32{0, 1},
		fns:    []*fnInfo{{accessStored: true}, {accessStored: false}},
		labels: map[uint32][]model.LabelKind{0: {model.LabelFile}, 1: {model.LabelFile}},
		access: map[uint32][]labelAccess{},
	}
	stored := gr.accessOpen(0, nil)
	require.NotNil(t, stored)
	require.Equal(t, "no_rule", stored.kind, "the part stores the rows: no row decides the call")
	older := gr.accessOpen(1, nil)
	require.NotNil(t, older)
	require.Equal(t, "absent", older.kind, "the part's layout stores no direction rows")
}
