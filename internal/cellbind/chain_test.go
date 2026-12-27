package cellbind

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// singles is across facts whose set i holds object i alone (kinds and flags per object), and one more set, Open.
func singles(kinds []model.ObjectKind, flags []model.ObjectFlags) *model.AcrossFacts {
	x := &model.AcrossFacts{}
	n := len(kinds)
	for i := range n {
		x.Objects.Kind = append(x.Objects.Kind, kinds[i])
		x.Objects.Flags = append(x.Objects.Flags, flags[i])
		x.Objects.Parent = append(x.Objects.Parent, model.SetID(model.NoIndex))
		x.Sets.Key = append(x.Sets.Key, uint32(i))
		x.Sets.Bit = append(x.Sets.Bit, 0)
		x.Sets.Left = append(x.Sets.Left, model.NoIndex)
		x.Sets.Right = append(x.Sets.Right, model.NoIndex)
		x.Sets.Root = append(x.Sets.Root, uint32(i))
		x.Sets.Reason = append(x.Sets.Reason, model.ReasonInvalid)
	}
	x.Sets.Root = append(x.Sets.Root, model.NoIndex)
	x.Sets.Reason = append(x.Sets.Reason, model.ReasonNoPointsTo)
	return x
}

// TestMayName: spec 8 §3.1's may-name decision (the old reader's q3), per pair of single-object sets.
func TestMayName(t *testing.T) {
	const unknown = model.ObjectKind(250)
	tests := []struct {
		name string
		a, b model.ObjectKind
		fa   model.ObjectFlags
		fb   model.ObjectFlags
		want bool
	}{
		{name: "two objects created here, never exposed", a: model.ObjAlloc, b: model.ObjAlloc, want: false},
		{name: "two parameters may be one object", a: model.ObjParam, b: model.ObjParam, want: true},
		{name: "a parameter and an exposed allocation", a: model.ObjParam, b: model.ObjAlloc, fb: model.ObjExposed, want: true},
		{name: "a parameter and an unexposed allocation", a: model.ObjParam, b: model.ObjAlloc, want: false},
		{name: "a package variable and a parameter", a: model.ObjGlobal, b: model.ObjParam, want: true},
		{name: "two package variables", a: model.ObjGlobal, b: model.ObjGlobal, want: false},
		// given cells are no foreign identity: a parameter names an allocation made here only once it is exposed
		{name: "a given allocation is made here", a: model.ObjAlloc, fa: model.ObjGiven, b: model.ObjParam, want: false},
		{name: "a given storage is made here", a: model.ObjStorage, fa: model.ObjGiven, b: model.ObjParam, want: false},
		{name: "a given exposed allocation", a: model.ObjAlloc, fa: model.ObjGiven | model.ObjExposed, b: model.ObjParam, want: true},
		{name: "a copied allocation is not exposed", a: model.ObjAlloc, fa: model.ObjCopied, b: model.ObjParam, want: false},
		{name: "a given interior is foreign", a: model.ObjInterior, fa: model.ObjGiven, b: model.ObjParam, want: true},
		{name: "an unknown kind is foreign: it may be a parameter", a: unknown, b: model.ObjParam, want: true},
		{name: "an unknown kind is foreign: not an unexposed allocation", a: unknown, b: model.ObjAlloc, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := singles([]model.ObjectKind{tt.a, tt.b}, []model.ObjectFlags{tt.fa, tt.fb})
			require.Equal(t, tt.want, NewIndex(x).MayName(0, 1))
			require.Equal(t, tt.want, NewIndex(x).MayName(1, 0), "symmetric")
		})
	}
	t.Run("a set names its own object", func(t *testing.T) {
		x := singles([]model.ObjectKind{model.ObjAlloc}, []model.ObjectFlags{0})
		require.True(t, NewIndex(x).MayName(0, 0))
	})
	t.Run("an Open set may be any object", func(t *testing.T) {
		x := singles([]model.ObjectKind{model.ObjAlloc}, []model.ObjectFlags{0})
		require.True(t, NewIndex(x).MayName(0, 1))
	})
}

// TestForeign_unknownKind: an object kind this reader does not know is foreign (lane rule 1: never a default that
// drops a write).
func TestForeign_unknownKind(t *testing.T) {
	x := singles([]model.ObjectKind{model.ObjectKind(250), model.ObjAlloc}, []model.ObjectFlags{0, 0})
	require.True(t, Foreign(x, 0))
	require.False(t, Foreign(x, 1))
}
