package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// heldFacts is a function whose op 0 is a library call writing what its argument 0 (operand slot 3) points at, that
// operand's set holding one object of kind written; op 1, of kind other, has an operand-0 origin row holding the same
// object.
func heldFacts(written model.ObjectKind, other model.OpKind) (*model.Body, *model.AcrossFacts) {
	b := &model.Body{}
	b.Ops.Kind = []model.OpKind{model.OpCall, other}
	x := &model.AcrossFacts{}
	x.Objects.Kind = []model.ObjectKind{written}
	x.Objects.Op = []model.OpIx{model.OpIx(model.NoIndex)}
	x.Objects.Parent = []model.SetID{model.SetID(model.NoIndex)}
	x.Sets.Key, x.Sets.Bit = []uint32{0}, []uint32{0}
	x.Sets.Left, x.Sets.Right = []uint32{model.NoIndex}, []uint32{model.NoIndex}
	x.Sets.Root, x.Sets.Reason = []uint32{0}, []model.Reason{model.ReasonInvalid}
	x.Origins.Op = []model.OpIx{0, 1}
	x.Origins.Operand = []uint32{3, 0}
	x.Origins.Set = []model.SetID{0, 0}
	x.Origins.Before = []model.ExposureState{model.ExposureNone, model.ExposureNone}
	return b, x
}

// layer is a call layer that names no callable for any operand and holds no value in place.
func layer() heldLayer {
	return heldLayer{
		named:     func(uint32) bool { return false },
		heldValue: func(uint32) bool { return false },
	}
}

// TestWriteHeld: spec 8 §5.1's fact on fed rows; an object kind or op kind it does not know leaves the write not
// held (lane rule 1).
func TestWriteHeld(t *testing.T) {
	t.Parallel()
	const unknownObj = model.ObjectKind(250)
	const unknownOp = model.OpKind(250)
	tests := []struct {
		name    string
		written model.ObjectKind
		other   model.OpKind
		want    heldWhy
	}{
		{name: "a local's storage read by a field read is held", written: model.ObjStorage, other: model.OpFieldRead, want: heldYes},
		{name: "an allocation read by a load is held", written: model.ObjAlloc, other: model.OpLoad, want: heldYes},
		{name: "a parameter's object is not created here", written: model.ObjParam, other: model.OpFieldRead, want: heldWrittenNotHere},
		{name: "an unknown object kind is not created here", written: unknownObj, other: model.OpFieldRead, want: heldWrittenNotHere},
		{name: "a call's operand 0 hands the object on", written: model.ObjStorage, other: model.OpCall, want: heldLeavesByOrigin},
		{name: "an unknown op kind hands the object on", written: model.ObjStorage, other: unknownOp, want: heldLeavesByOrigin},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, x := heldFacts(tt.written, tt.other)
			require.Equal(t, tt.want, writeHeld(b, x, 0, 3, layer()))
		})
	}
	t.Run("a returned object leaves", func(t *testing.T) {
		b, x := heldFacts(model.ObjStorage, model.OpFieldRead)
		x.Returns.Set = []model.SetID{0}
		require.Equal(t, heldLeavesByReturn, writeHeld(b, x, 0, 3, layer()))
	})
	t.Run("an object exposed before the call", func(t *testing.T) {
		b, x := heldFacts(model.ObjAlloc, model.OpFieldRead)
		x.Origins.Before[0] = model.ExposureHere
		require.Equal(t, heldWrittenExposed, writeHeld(b, x, 0, 3, layer()))
	})
	// a local's storage is exposed through its address: each hand-over is decided by its row (condition (b))
	t.Run("a local's storage a library member runs on, keeping nothing", func(t *testing.T) {
		b, x := heldFacts(model.ObjStorage, model.OpCall)
		x.Origins.Before[0] = model.ExposureHere
		x.Origins.Operand[1] = 1 // op 1's receiver
		l := layer()
		l.library = func(c uint32) bool { return c == 1 }
		require.Equal(t, heldYes, writeHeld(b, x, 0, 3, l))
	})
	t.Run("a local's storage handed to code the follow does not enter", func(t *testing.T) {
		b, x := heldFacts(model.ObjStorage, model.OpCall)
		x.Origins.Before[0] = model.ExposureHere
		x.Origins.Operand[1] = 1
		require.Equal(t, heldLeavesByOrigin, writeHeld(b, x, 0, 3, layer()))
	})
	t.Run("an object below a written one leaves", func(t *testing.T) {
		b, x := heldFacts(model.ObjStorage, model.OpFieldRead)
		// object 1, read from object 0's cell, is handed to op 2 (a call's argument)
		x.Objects.Kind = append(x.Objects.Kind, model.ObjRead)
		x.Objects.Op = append(x.Objects.Op, 1)
		x.Objects.Parent = append(x.Objects.Parent, 0)
		x.Sets.Key, x.Sets.Bit = append(x.Sets.Key, 1), append(x.Sets.Bit, 0)
		x.Sets.Left, x.Sets.Right = append(x.Sets.Left, model.NoIndex), append(x.Sets.Right, model.NoIndex)
		x.Sets.Root, x.Sets.Reason = append(x.Sets.Root, 1), append(x.Sets.Reason, model.ReasonInvalid)
		b.Ops.Kind = append(b.Ops.Kind, model.OpCall)
		x.Origins.Op = append(x.Origins.Op, 2)
		x.Origins.Operand = append(x.Origins.Operand, 3)
		x.Origins.Set = append(x.Origins.Set, 1)
		x.Origins.Before = append(x.Origins.Before, model.ExposureNone)
		require.Equal(t, heldLeavesByOrigin, writeHeld(b, x, 0, 3, layer()))
	})
	t.Run("the value of a written allocation held in place stays followed", func(t *testing.T) {
		// op 1 creates object 0 (the written one); op 2 is a call passing op 1's value as its argument 0
		b, x := heldFacts(model.ObjAlloc, model.OpConstructObject)
		b.Ops.Kind = append(b.Ops.Kind, model.OpCall)
		b.Ops.A = []model.Operand{model.NoOperand, model.NoOperand, model.NoOperand}
		b.Ops.B, b.Ops.C = b.Ops.A, b.Ops.A
		b.Ops.Extra = []model.Span{{}, {}, {Off: 0, N: 1}}
		b.Operands = []model.Operand{1}
		x.Objects.Op[0] = 1
		x.Origins.Operand[1] = model.OperandSelf // the creation's own row
		x.Origins.Op = append(x.Origins.Op, 2)
		x.Origins.Operand = append(x.Origins.Operand, 3)
		x.Origins.Set = append(x.Origins.Set, 0)
		x.Origins.Before = append(x.Origins.Before, model.ExposureNone)
		cl := layer()
		require.Equal(t, heldLeavesByOrigin, writeHeld(b, x, 0, 3, cl), "a value held in no place carries no write")
		cl.heldValue = func(op uint32) bool { return op == 1 }
		require.Equal(t, heldYes, writeHeld(b, x, 0, 3, cl))
	})
	// (c) as decided: a PassValue row from the written operand into a result always fails; a method or callback row
	// on it fails only where the call layer names a callable for the invoked operand
	libRow := func(end model.LibraryEnd, from, to uint32) (*model.Body, *model.AcrossFacts) {
		b, x := heldFacts(model.ObjStorage, model.OpFieldRead)
		x.Library.Call = []model.OpIx{0}
		x.Library.End = []model.LibraryEnd{end}
		x.Library.From, x.Library.To = []uint32{from}, []uint32{to}
		x.Library.Pass = []model.PassKind{model.PassValue}
		return b, x
	}
	noneNamed := func(uint32) bool { return false }
	named := func(s uint32) bool { return s == 3 }
	cTests := []struct {
		name     string
		end      model.LibraryEnd
		from, to uint32
		named    func(uint32) bool
		want     heldWhy
	}{
		{name: "a result row from the pointer fails", end: model.EndResult, from: 3, to: 0, named: noneNamed, want: heldCallHandsOn},
		{name: "a method row with no callable named holds", end: model.EndMethod, from: 3, to: 3, named: noneNamed, want: heldYes},
		{name: "a method row with a callable named fails", end: model.EndMethod, from: 3, to: 3, named: named, want: heldCallHandsOn},
		{name: "a callback result row with no callable named holds", end: model.EndCallbackResult, from: 3, to: 0, named: noneNamed, want: heldYes},
		{name: "a callback result row with a callable named fails", end: model.EndCallbackResult, from: 3, to: 0, named: named, want: heldCallHandsOn},
		{name: "an unknown row end fails", end: model.LibraryEnd(250), from: 3, to: 3, named: noneNamed, want: heldCallHandsOn},
	}
	for _, tt := range cTests {
		t.Run(tt.name, func(t *testing.T) {
			b, x := libRow(tt.end, tt.from, tt.to)
			cl := layer()
			cl.named = tt.named
			require.Equal(t, tt.want, writeHeld(b, x, 0, 3, cl))
		})
	}
	t.Run("an op not modelled", func(t *testing.T) {
		b, x := heldFacts(model.ObjStorage, model.OpFieldRead)
		b.Ops.Kind = append(b.Ops.Kind, model.OpOpaqueStmt)
		require.Equal(t, heldUnmodelled, writeHeld(b, x, 0, 3, layer()))
	})
	// a hand-over of the written object itself, by pointer, as an argument of a call the memory follow enters: the
	// follow carries the written cell into the callee (calleeKept holds it there); a call it does not enter leaves
	t.Run("an argument handed to a call the follow enters", func(t *testing.T) {
		b, x := heldFacts(model.ObjStorage, model.OpCall)
		x.Origins.Operand[1] = 3 // op 1 is a call passing the written object as its argument 0
		cl := layer()
		require.Equal(t, heldLeavesByOrigin, writeHeld(b, x, 0, 3, cl), "no call is entered")
		cl.enters = func(op uint32) bool { return op == 1 }
		require.Equal(t, heldYes, writeHeld(b, x, 0, 3, cl))
		x.Origins.Operand[1] = 0 // the callee operand: no parameter the follow binds
		require.Equal(t, heldLeavesByOrigin, writeHeld(b, x, 0, 3, cl))
	})
	t.Run("an object held in place exposed before the call", func(t *testing.T) {
		b, x := heldFacts(model.ObjAlloc, model.OpFieldRead)
		x.Objects.Op[0] = 1
		x.Origins.Before[0] = model.ExposureHere
		cl := layer()
		require.Equal(t, heldWrittenExposed, writeHeld(b, x, 0, 3, cl), "an allocation not held in place")
		cl.heldValue = func(op uint32) bool { return op == 1 }
		require.Equal(t, heldYes, writeHeld(b, x, 0, 3, cl))
	})
	t.Run("a read of the written object off the other-code chain", func(t *testing.T) {
		b, x := heldFacts(model.ObjStorage, model.OpFieldRead)
		b.Ops.A = []model.Operand{model.NoOperand, model.NoOperand}
		b.Ops.B, b.Ops.C = b.Ops.A, b.Ops.A
		b.Ops.Extra = []model.Span{{}, {}}
		x.Partitions.Kind = []model.PartitionKind{model.PartitionField, model.PartitionOtherCode}
		x.Reads.Op, x.Reads.Compl = []model.OpIx{1}, []model.Completeness{model.CompletenessExact}
		x.Reads.Hops = []model.Span{{Off: 0, N: 1}}
		x.Hops.Partition = []uint32{0}
		require.Equal(t, heldReadAside, writeHeld(b, x, 0, 3, layer()), "the field read hops onto the field's own chain")
		x.Hops.Partition = []uint32{1}
		require.Equal(t, heldYes, writeHeld(b, x, 0, 3, layer()))
	})
}

// TestRelatedObjects_openAncestryRelatesEvery: objects 0 and 1 are each a set of their own; object 2 is an interior
// whose stored parent set (set 2) is Open. Writing object 0 relates object 0 and object 2, which may be below it, never
// object 1; writing object 2 relates every object, since 2 may be inside any of them.
func TestRelatedObjects_openAncestryRelatesEvery(t *testing.T) {
	t.Parallel()
	x := &model.AcrossFacts{}
	x.Objects.Kind = []model.ObjectKind{model.ObjAlloc, model.ObjAlloc, model.ObjInterior}
	x.Objects.Parent = []model.SetID{model.SetID(model.NoIndex), model.SetID(model.NoIndex), 2}
	x.Objects.KeyKind = make([]model.PartitionKind, 3)
	x.Objects.Key = make([]model.KeyHash, 3)
	x.Sets.Key, x.Sets.Bit = []uint32{0, 1}, []uint32{0, 0}
	x.Sets.Left, x.Sets.Right = []uint32{model.NoIndex, model.NoIndex}, []uint32{model.NoIndex, model.NoIndex}
	x.Sets.Root = []uint32{0, 1, model.NoIndex}
	x.Sets.Reason = []model.Reason{model.ReasonInvalid, model.ReasonInvalid, model.ReasonNoPointsTo}
	require.Equal(t, map[uint32]bool{0: true, 2: true}, relatedObjects(x, []uint32{0}))
	require.Equal(t, map[uint32]bool{0: true, 1: true, 2: true}, relatedObjects(x, []uint32{2}))
}
