package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestHeldInPlace holds spec 8 §8's classification of creation forms, and lane rule 1: an op that creates no object,
// or a form with no rule, is an error, never a default.
func TestHeldInPlace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		k       model.OpKind
		sub     uint8
		held    bool
		wantErr bool
	}{
		{name: "struct literal value", k: model.OpConstructObject, sub: uint8(model.ObjectValue), held: true},
		{name: "address of a struct literal", k: model.OpConstructObject, sub: uint8(model.ObjectPointer)},
		{name: "new", k: model.OpConstructObject, sub: uint8(model.ObjectNew)},
		{name: "object form invalid", k: model.OpConstructObject, sub: uint8(model.ObjectInvalid), wantErr: true},
		{name: "array literal", k: model.OpConstructCollection, sub: uint8(model.CollectionArrayLiteral), held: true},
		{name: "slice literal", k: model.OpConstructCollection, sub: uint8(model.CollectionSliceLiteral)},
		{name: "map literal", k: model.OpConstructCollection, sub: uint8(model.CollectionMapLiteral)},
		{name: "make slice", k: model.OpConstructCollection, sub: uint8(model.CollectionMakeSlice)},
		{name: "make map", k: model.OpConstructCollection, sub: uint8(model.CollectionMakeMap)},
		{name: "variadic pack", k: model.OpConstructCollection, sub: uint8(model.CollectionVariadic)},
		{name: "collection form invalid", k: model.OpConstructCollection, sub: uint8(model.CollectionInvalid), wantErr: true},
		{name: "channel", k: model.OpChanMake},
		{name: "append", k: model.OpAppend},
		{name: "aggregate literal", k: model.OpLiteral, held: true},
		{name: "aggregate zero", k: model.OpZero, held: true},
		{name: "slice to array", k: model.OpConvert, sub: uint8(model.ConvertSliceToArray), held: true},
		{name: "aggregate boxed", k: model.OpConvert, sub: uint8(model.ConvertToInterface), held: true},
		{name: "string to bytes", k: model.OpConvert, sub: uint8(model.ConvertStringToBytes)},
		{name: "string to runes", k: model.OpConvert, sub: uint8(model.ConvertStringToRunes)},
		{name: "a conversion that creates nothing", k: model.OpConvert, sub: uint8(model.ConvertValue), wantErr: true},
		{name: "an op that creates nothing", k: model.OpUse, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			held, err := heldInPlace(tt.k, tt.sub)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.held, held)
		})
	}
}

// TestKnownOpKind: every op kind the model states a schema for loads; OpInvalid and a kind past the model fail the
// load, never match no rule silently.
func TestKnownOpKind(t *testing.T) {
	t.Parallel()
	for k := model.OpInvalid + 1; ; k++ {
		if _, ok := model.OpSchemaOf(k); !ok {
			require.Error(t, knownOpKind(k), "the first kind past the model, %d", k)
			break
		}
		require.NoError(t, knownOpKind(k), "%v", k)
	}
	require.Error(t, knownOpKind(model.OpInvalid))
	require.NoError(t, knownOpKind(model.OpIterDerived))
}
