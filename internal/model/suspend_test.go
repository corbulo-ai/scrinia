package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Every op kind states whether other code may run (or another thread's writes become visible) at it:
// an await, a yield and the channel operations do; a call is other code for another reason (it runs a callee), not
// a suspension. A new kind fails here until it states its value.
func TestOpSchemaSuspends(t *testing.T) {
	want := map[OpKind]bool{
		OpParam: false, OpCaptureIn: false, OpLiteral: false, OpZero: false, OpDefine: false, OpAssign: false, OpUse: false,
		OpGlobalRead: false, OpGlobalWrite: false, OpFieldRead: false, OpFieldWrite: false, OpElemRead: false,
		OpSlice: false, OpElemWrite: false, OpAppend: false, OpCopyElems: false, OpInvalidate: false, OpCall: false,
		OpExtract: false, OpOperator: false, OpConvert: false, OpTypeAssert: false, OpConstructObject: false,
		OpConstructCollection: false, OpChanMake: false, OpClosure: false, OpFuncRef: false, OpAddrLocal: false,
		OpAddrGlobal: false, OpAddrField: false, OpAddrElem: false, OpLoad: false, OpStore: false, OpIterNext: false,
		OpIterKey: false, OpIterElem: false, OpRecover: false, OpChanSend: true, OpChanRecv: true, OpChanClose: true,
		OpMerge: false, OpOpaqueValue: false, OpOpaqueStmt: false, OpOpaqueCall: false, OpCleanup: false,
		OpAwait: true, OpYield: true, OpCatch: false, OpCopyMembers: false, OpIterDerived: false,
	}
	for k := OpInvalid + 1; int(k) < len(opSchemas); k++ {
		s, ok := OpSchemaOf(k)
		require.True(t, ok, "%v", k)
		w, stated := want[k]
		require.True(t, stated, "%v states no suspension value in this test", k)
		require.Equal(t, w, s.Suspends, "%v", k)
	}
	require.Len(t, want, len(opSchemas)-1)
}

// Suspends: the kind's property, or a step of an iteration over a channel or an asynchronous iterator; a step of
// any other iteration is none (a for…of's next is an overloadable call).
func TestSuspendsIterationSteps(t *testing.T) {
	want := map[IterSource]bool{IterSlice: false, IterArray: false, IterArrayPointer: false, IterString: false,
		IterMap: false, IterChannel: true, IterInteger: false, IterFunction: false, IterUnknown: false,
		IterProtocol: false, IterAsyncProtocol: true, IterKeys: false, IterIntegerRange: false}
	for src, w := range want {
		b := &Body{Ops: Ops{Kind: []OpKind{OpIterNext}, Sub: []uint8{uint8(src)}}}
		require.Equal(t, w, Suspends(b, 0), "%v", src)
	}
	b := &Body{Ops: Ops{Kind: []OpKind{OpAwait, OpCall}, Sub: []uint8{0, 0}}}
	require.True(t, Suspends(b, 0))
	require.False(t, Suspends(b, 1), "a call is not a suspension point")
}
