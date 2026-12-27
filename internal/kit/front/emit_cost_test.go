package front

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// sized is a batched language whose process holds 100 bytes, 10 a file and 1 a file read beside them.
type sized struct{ Batched }

func (sized) BatchMemory(n, context int) int64 { return 100 + 10*int64(n) + int64(context) }

// TestBatchCostHoldsTheRestOfTheProgram: a batch has room for the declarations of the program's other files, so that its
// process does not fail and run again in halves; a budget too small for that gives it the whole budget, and never less than
// its own files take.
func TestBatchCostHoldsTheRestOfTheProgram(t *testing.T) {
	t.Parallel()
	require.Equal(t, int64(100+100+990), batchCost(sized{}, 10, 1000, 0, 1<<30))
	require.Equal(t, int64(100+100), batchCost(sized{}, 10, 10, 0, 1<<30), "the batch is the program")
	require.Equal(t, int64(100+100+5), batchCost(sized{}, 10, 12, 5, 1<<30), "context files are among the rest")
	require.Equal(t, int64(600), batchCost(sized{}, 10, 1000, 0, 600), "the budget")
	require.Equal(t, int64(200), batchCost(sized{}, 10, 1000, 0, 150), "its own files")
}
