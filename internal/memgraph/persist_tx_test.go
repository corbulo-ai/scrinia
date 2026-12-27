package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestPersistTxLibraryConnection: a store call on a connection a library made (object 7), on which statements begin
// two transactions by their text (BEGIN at store calls 100 and 101), runs in one of them or outside both, which the
// index does not read: its transaction is not known, with no candidate (no store-tx row to every begin on the
// connection). A library connection no statement begins a transaction on (object 8, a pool) runs outside every
// transaction.
func TestPersistTxLibraryConnection(t *testing.T) {
	t.Parallel()
	pr := &persistRun{stmtTx: map[uint32][]uint32{7: {100, 101}}}
	sc := storeCall{txOperand: model.NoIndex}

	txs, outside, err := pr.txOfObjects(sc, nil, []uint32{7}, false)
	require.ErrorIs(t, err, errTxNotKnown)
	require.Empty(t, txs, "no begin on the connection is a candidate")
	require.False(t, outside)

	txs, outside, err = pr.txOfObjects(sc, nil, []uint32{7, 8}, false)
	require.ErrorIs(t, err, errTxNotKnown, "one of the connections may be in a transaction not read")
	require.Empty(t, txs)
	require.False(t, outside)

	txs, outside, err = pr.txOfObjects(sc, nil, []uint32{8}, false)
	require.NoError(t, err)
	require.Empty(t, txs)
	require.True(t, outside, "a pool's own statement runs outside every transaction")
}
