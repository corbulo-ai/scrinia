package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// storedIf is a record's Stored that stores Payload.Written exactly when has.
func storedIf(has bool) store.Stored {
	return func(field string) bool { return has || field != "Payload.Written" }
}

// A generation written before NetworkPayloads.Written reads the column as zeros: dropped, no payload row names write
// row 0. A generation that stores it keeps it as written.
func TestDropUnstoredWritten(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		stored bool
		want   []uint32
	}{
		{name: "older generation: the zero-filled column is dropped", stored: false, want: nil},
		{name: "generation storing it: kept", stored: true, want: []uint32{0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &model.NetworkRecord{}
			rec.Payload.Fn = []uint32{3}
			rec.Payload.Written = []uint32{0}
			dropUnstoredWritten(storedIf(tt.stored), rec)
			require.Equal(t, tt.want, rec.Payload.Written)
		})
	}
	dropUnstoredWritten(storedIf(false), nil)
}
