package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// C11-F15, ported from the deleted graphaccess local-memory reader to the held graph's row builder (localRows): a
// library rule row of call op 0 whose source slot (7) names no operand of the call (the call has a callee only). The
// library family must not answer as if the row were not stored (a row in, no edge out and no error). Derive across
// stores such a row as what it is (FIX-LAST item 2): an argument the call does not pass, PassAbsent, which the reader
// reads as the call's absent-argument mark (columns.go, FlagLibAbsent: the absent_argument end); a row of any other
// pass naming no operand is an index defect, and the load fails on it. Control: a row whose source is the callee
// slot 0 gives one edge.
func TestAuditC11F15_LibraryRowNamingNoOperandIsNotDropped(t *testing.T) {
	t.Parallel()
	b := &model.Body{Ops: model.Ops{
		Kind:  []model.OpKind{model.OpCall, model.OpFuncRef},
		Sub:   []uint8{0, 0},
		A:     []model.Operand{1, model.NoOperand},
		B:     []model.Operand{model.NoOperand, model.NoOperand},
		C:     []model.Operand{model.NoOperand, model.NoOperand},
		Extra: []model.Span{{}, {}},
	}}
	libraryRows := func(from uint32, pass model.PassKind) (int, error) {
		x := &model.AcrossFacts{Library: model.AcrossLibrary{Call: []model.OpIx{0}, End: []model.LibraryEnd{model.EndResult},
			From: []uint32{from}, To: []uint32{0}, Pass: []model.PassKind{pass}, Flags: []model.LibraryFlags{0}, Read: []uint32{model.NoIndex}}}
		x.Head.Status = model.DeriveComplete
		f := &fnInfo{b: b, d: &model.Derived{}, x: x}
		ur := &unitRows{}
		err := (&Graph{}).localRows(ur, f)
		n := 0
		for _, r := range ur.rows {
			if r.fam == graphaccess.FamLibrary {
				n++
			}
		}
		return n, err
	}
	n, err := libraryRows(0, model.PassValue)
	require.NoError(t, err)
	require.Equal(t, 1, n, "control: the callee slot is an operand")
	n, err = libraryRows(7, model.PassAbsent)
	require.NoError(t, err, "an argument the call does not pass is a stored fact, read as the call's mark")
	require.Zero(t, n, "no operand to point at")
	_, err = libraryRows(7, model.PassValue)
	require.ErrorIs(t, err, store.ErrCorrupt, "a stored row naming no operand vanished without an error")
}

// RL-3 (review of the reader): a callback delivery row (EndCallbackParam) that names no source the call has — a
// source slot the call's operands do not hold, or no source operand with a pass that needs one — is an index defect
// the invoke rows fail the load on, never a delivery dropped without a word (the library rows' own check above names
// only rows with a source operand). Control: a delivery the library makes (PassMade, no source) is no error.
func TestReviewRL3_CallbackRowWithoutSourceFailsLoudly(t *testing.T) {
	t.Parallel()
	b := &model.Body{Ops: model.Ops{
		Kind:  []model.OpKind{model.OpCall, model.OpFuncRef},
		Sub:   []uint8{0, 0},
		A:     []model.Operand{1, model.NoOperand},
		B:     []model.Operand{model.NoOperand, model.NoOperand},
		C:     []model.Operand{model.NoOperand, model.NoOperand},
		Extra: []model.Span{{}, {}},
	}}
	invoke := func(from uint32, pass model.PassKind) error {
		x := &model.AcrossFacts{Library: model.AcrossLibrary{Call: []model.OpIx{0}, End: []model.LibraryEnd{model.EndCallbackParam},
			From: []uint32{from}, To: []uint32{0}, Slot: []uint32{0}, Pass: []model.PassKind{pass}, Flags: []model.LibraryFlags{0},
			Read: []uint32{model.NoIndex}}}
		gr := &Graph{Kinds: make([]Kind, 2), Fwd: Adj{Off: make([]uint32, 3)}, Rev: Adj{Off: make([]uint32, 3)}}
		_, err := gr.invokeRows(&fnInfo{b: b, d: &model.Derived{}, x: x}, nil)
		return err
	}
	require.NoError(t, invoke(model.NoIndex, model.PassMade), "control: the library makes the value")
	require.ErrorIs(t, invoke(7, model.PassValue), store.ErrCorrupt, "a source slot the call does not have")
	require.ErrorIs(t, invoke(model.NoIndex, model.PassValue), store.ErrCorrupt, "a pass from an operand with none named")
}

// TestPassesOperand: a callback parameter row passes its source as it is, so a member of the parameter is that member
// of the source, only when it copies the operand whole (a workflow's input to its activity) or the part the row's own
// node holds (an element). What the library computes from the operand (react-query's context holding the key it is
// given), and a member of the operand, have members of their own.
func TestPassesOperand(t *testing.T) {
	t.Parallel()
	passes := func(how model.FlowHow, pass model.PassKind, flags model.LibraryFlags) bool {
		return passesOperand(&model.AcrossLibrary{How: []model.FlowHow{how}, Pass: []model.PassKind{pass}, Flags: []model.LibraryFlags{flags}}, 0)
	}
	require.True(t, passes(model.HowCopy, model.PassValue, 0))
	require.True(t, passes(model.HowCopy, model.PassElement, 0))
	require.False(t, passes(model.HowDerived, model.PassValue, 0))
	require.False(t, passes(model.HowDerived, model.PassElement, 0))
	require.False(t, passes(model.HowCopy, model.PassValue, model.LibFieldPath))
}
