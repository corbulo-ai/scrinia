package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A fact is written with the conditions it holds under, and one of a field below its position as of that field: read
// without either, it would state more than the rule does.
func TestFactText(t *testing.T) {
	t.Parallel()
	facts := &model.AcrossLibraryFacts{
		End:         []model.LibraryEnd{model.EndResult, model.EndResult, model.EndResult},
		Slot:        []uint32{0, 0, 0},
		Param:       []uint32{0, 0, 0},
		Field:       []model.KeyHash{{}, {}, {1}},
		Measure:     []model.FactMeasure{model.FactValue, model.FactValue, model.FactValue},
		Op:          []model.FactOp{model.FactNe, model.FactNe, model.FactNe},
		Lit:         []int64{0, 0, 0},
		LitText:     []model.StrIx{model.NoStr, model.NoStr, model.NoStr},
		FromEnd:     []model.LibraryEnd{model.LibraryEndInvalid, model.LibraryEndInvalid, model.LibraryEndInvalid},
		FromSlot:    []uint32{model.NoIndex, model.NoIndex, model.NoIndex},
		FromField:   []model.KeyHash{{}, {}, {}},
		FromMeasure: []model.FactMeasure{0, 0, 0},
		Divide:      []int32{0, 0, 0},
		Add:         []int32{0, 0, 0},
		Before:      []uint8{0, 0, 0},
		When:        []model.Span{{}, {Off: 1, N: 2}, {}},
	}
	conds := &model.AcrossFactConds{
		End:     []model.LibraryEnd{model.EndResult, model.EndResult, model.EndMemory},
		Slot:    []uint32{9, 1, 3},
		Measure: []model.FactMeasure{model.FactLen, model.FactValue, model.FactLen},
		Op:      []model.FactOp{model.FactNe, model.FactEq, model.FactGe},
		Lit:     []int64{7, 0, 1},
		LitText: []model.StrIx{model.NoStr, model.NoStr, model.NoStr},
	}
	var got []string
	for k := range facts.When {
		got = append(got, factText(facts, conds, &model.Strings{}, k))
	}
	require.Equal(t, []string{
		"Value of result 0 Ne 0",
		"Value of result 0 Ne 0 when Value of result 1 Eq 0 and Len of argument 0 Ge 1",
		"Value of a field of result 0 Ne 0",
	}, got)
}
