package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpSchemaCoversEveryKind(t *testing.T) {
	prims := map[string]StorageShape{}
	for _, p := range Primitives() {
		prims[p.ID] = p.Shape
	}
	for _, k := range OpKindValues() {
		s, ok := OpSchemaOf(k)
		require.True(t, ok, "%v has no schema", k)
		shape, known := prims[s.Prim]
		require.True(t, known, "%v cites unknown primitive %q", k, s.Prim)
		require.NotEqual(t, ShapeDeferred, shape, "%v implements deferred primitive %s", k, s.Prim)
	}
	_, ok := OpSchemaOf(OpInvalid)
	require.False(t, ok)
	_, ok = OpSchemaOf(OpKind(len(OpKindValues()) + 1))
	require.False(t, ok)
}

// The amendment that short-circuit operators are control: no operator kind may stand for them.
func TestOperatorHasNoShortCircuitKinds(t *testing.T) {
	for _, k := range OperatorKindValues() {
		require.NotContains(t, []string{"LAnd", "LOr", "AndAnd", "OrOr"}, k.String())
	}
}

// Implicit panics are marks the schema allows per kind; the expected sets are the language rules, written by hand.
func TestOpSchemaPanicMarks(t *testing.T) {
	tests := []struct {
		kind OpKind
		want MayPanic
	}{
		{OpLoad, PanicNilDeref},
		{OpElemRead, PanicNilDeref | PanicIndexRange | PanicCorruptEncoding},
		{OpSlice, PanicNilDeref | PanicSliceRange},
		{OpCall, PanicNilDeref | PanicOverflowChecked},
		{OpOperator, PanicNilDeref | PanicDivideByZero | PanicNegativeShift | PanicOverflow | PanicCorruptEncoding | PanicOverflowChecked},
		{OpConvert, PanicNilDeref | PanicSliceRange | PanicEnumRange},
		{OpTypeAssert, PanicFailedAssertion},
		{OpChanSend, PanicSendOnClosed},
		{OpElemWrite, PanicNilDeref | PanicIndexRange | PanicNilMapWrite | PanicPopEmpty | PanicCorruptEncoding},
		{OpChanClose, PanicCloseInvalid},
		{OpUse, PanicUninitialized},
	}
	for _, tt := range tests {
		t.Run(tt.kind.String(), func(t *testing.T) {
			s, _ := OpSchemaOf(tt.kind)
			require.Equal(t, tt.want, s.Panics)
		})
	}
}

func TestEnumStrings(t *testing.T) {
	require.Equal(t, "Call", OpCall.String())
	require.Equal(t, "OpKind(250)", OpKind(250).String())
	require.Equal(t, "NilDeref|IndexRange", (PanicNilDeref | PanicIndexRange).String())
	require.Equal(t, "0", MayPanic(0).String())
	require.Equal(t, "OverflowChecked", PanicOverflowChecked.String()) // MayPanic's 16 bits are all defined
	require.Equal(t, FamilyControl, EdgeCTrue.Family())
	require.Equal(t, FamilyInvalid, EdgeInvalid.Family())
	require.True(t, EdgeDContains.Implicit())
	require.False(t, EdgeVArgParam.Implicit())
	for _, k := range []EdgeKind{EdgeCTrue, EdgeCFalse, EdgeCSelectArm, EdgeCDefault} {
		require.True(t, k.Implicit(), "%v is the Succs.Kind column, never a row", k)
	}
	require.False(t, EdgeCControlDep.Implicit())
}

func TestEdgeKindsAllHaveAFamily(t *testing.T) {
	for _, k := range EdgeKindValues() {
		require.NotEqual(t, FamilyInvalid, k.Family(), "%v", k)
	}
}

// Every op kind states how the reader steps it: a value-yielding kind is an origin or has a source (an
// answer ends only at an origin); a value slot has a role and any other slot none.
func TestOpSchemaSteps(t *testing.T) {
	for _, k := range OpKindValues() {
		s, _ := OpSchemaOf(k)
		require.True(t, s.Origin.Valid(), "%v states no origin kind", k)
		require.True(t, s.Source.Valid(), "%v states no source kind", k)
		if s.Result {
			require.False(t, s.Origin == OriginNone && s.Source == SourceNone, "%v yields a value but is no origin and has no source", k)
		}
		for _, sl := range []OperandSlot{s.A, s.B, s.C, s.Extra} {
			value := sl.Kind == OperandVal || sl.Kind == OperandOptVal || sl.Kind == OperandIncoming
			require.True(t, sl.Role.Valid(), "%v slot %q has no role", k, sl.Name)
			require.Equal(t, value, sl.Role != RoleNoValue, "%v slot %q: a value slot has a role, any other none", k, sl.Name)
		}
	}
}
