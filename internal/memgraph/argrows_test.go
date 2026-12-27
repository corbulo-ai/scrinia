package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

type binding struct {
	slot, elem uint32
	candidate  bool
}

// TestArgRowBindings holds how a stored argument or receiver row is placed: the position is the row's
// aux under model.ArgIndexMask, AuxRestElement makes the binding an element of the parameter's collection, and
// AuxFromSpread binds every argument from the position on as a candidate (a spread one by its elements). A row the
// shape cannot place is an error, never nothing.
func TestArgRowBindings(t *testing.T) {
	t.Parallel()
	plain := callShape{recv: 1, recvOp: model.NoOperand, args: []uint32{3, 4, 5}, keyword: 3, first: 3}
	spread := callShape{recv: noSlot, recvOp: model.NoOperand, args: []uint32{3, 4, 5}, keyword: 3, spread: map[uint32]bool{1: true}, first: 1}
	implicit := callShape{recv: 0, recvOp: model.NoOperand, args: []uint32{2}, keyword: 1, first: 1}
	tests := []struct {
		name    string
		sh      callShape
		kind    model.EdgeKind
		aux     uint32
		want    []binding
		wantErr string
	}{
		{name: "a plain argument binds its own slot", sh: plain, kind: model.EdgeVArgParam, aux: 1, want: []binding{{slot: 4}}},
		{name: "a rest element is masked and marked", sh: plain, kind: model.EdgeVArgParam, aux: 2 | model.AuxRestElement,
			want: []binding{{slot: 5, elem: AuxArgRestElement}}},
		{name: "from a spread every later argument is a candidate, the spread one by its elements", sh: spread,
			kind: model.EdgeVArgParam, aux: 1 | model.AuxFromSpread,
			want: []binding{{slot: 4, elem: AuxArgSpreadElement, candidate: true}, {slot: 5, candidate: true}}},
		{name: "a rest parameter from a spread: plain arguments are elements of its collection", sh: spread,
			kind: model.EdgeVArgParam, aux: 1 | model.AuxFromSpread | model.AuxRestElement,
			want: []binding{{slot: 4, elem: AuxArgSpreadElement, candidate: true}, {slot: 5, elem: AuxArgRestElement, candidate: true}}},
		{name: "the receiver", sh: plain, kind: model.EdgeVReceiverParam, want: []binding{{slot: 1}}},
		{name: "an implicit call's receiver and argument are its value operands", sh: implicit, kind: model.EdgeVArgParam,
			aux: 0, want: []binding{{slot: 2}}},
		{name: "an implicit call's receiver", sh: implicit, kind: model.EdgeVReceiverParam, want: []binding{{slot: 0}}},
		{name: "a position past the arguments fails", sh: plain, kind: model.EdgeVArgParam, aux: 3, wantErr: "position 3 of 3"},
		{name: "a receiver row with no receiver fails", sh: spread, kind: model.EdgeVReceiverParam, wantErr: "no receiver operand"},
		{name: "an op the reader cannot place fails", sh: callShape{invalid: "an op of kind X"}, kind: model.EdgeVArgParam,
			wantErr: "an op of kind X"},
		{name: "a range over a function's yield row binds nothing", sh: callShape{yield: true}, kind: model.EdgeVArgParam,
			aux: model.AuxYield},
		{name: "any other row at a range over a function fails", sh: callShape{yield: true}, kind: model.EdgeVArgParam,
			aux: 1, wantErr: "no yield row"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []binding
			argRowBindings(&tt.sh, tt.kind, tt.aux, func(slot, elem uint32, candidate bool) {
				got = append(got, binding{slot: slot, elem: elem, candidate: candidate})
			})
			err := argRowError(&tt.sh, tt.kind, tt.aux)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.Empty(t, got, "a row that cannot be placed binds nothing")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

type posBinding struct {
	pos, slot, elem uint32
	candidate       bool
}

// TestPositionalBindings holds binding by position (a dispatch candidate, a function value's
// invocation) as link binds a direct call: a rest parameter takes every argument at or after it as an element; from
// the first spread on every argument is a candidate of every parameter at or after it.
func TestPositionalBindings(t *testing.T) {
	t.Parallel()
	two := &fnInfo{params: map[uint32]uint32{0: 10, 1: 11}, positions: []uint32{0, 1}, rest: model.NoIndex}
	rest := &fnInfo{params: map[uint32]uint32{0: 10, 1: 11}, positions: []uint32{0, 1}, rest: 1}
	tests := []struct {
		name  string
		sh    callShape
		tf    *fnInfo
		shift uint32
		want  []posBinding
	}{
		{name: "by position; an argument past the parameters binds none", tf: two,
			sh:   callShape{args: []uint32{3, 4, 5}, keyword: 3, first: 3},
			want: []posBinding{{pos: 0, slot: 3}, {pos: 1, slot: 4}}},
		{name: "a rest parameter's elements", tf: rest, sh: callShape{args: []uint32{3, 4, 5}, keyword: 3, first: 3},
			want: []posBinding{{pos: 0, slot: 3}, {pos: 1, slot: 4, elem: AuxArgRestElement}, {pos: 1, slot: 5, elem: AuxArgRestElement}}},
		{name: "from a spread on: candidates", tf: two, sh: callShape{args: []uint32{3, 4}, keyword: 2, spread: map[uint32]bool{0: true}, first: 0},
			want: []posBinding{{pos: 0, slot: 3, elem: AuxArgSpreadElement, candidate: true}, {pos: 0, slot: 4, candidate: true},
				{pos: 1, slot: 3, elem: AuxArgSpreadElement, candidate: true}, {pos: 1, slot: 4, candidate: true}}},
		{name: "a keyword argument: a candidate of every parameter past the positional ones", tf: two,
			sh:   callShape{args: []uint32{3, 4}, keyword: 1, first: 2},
			want: []posBinding{{pos: 0, slot: 3}, {pos: 1, slot: 4, candidate: true}}},
		{name: "a method expression's receiver argument is skipped", tf: two, shift: 1,
			sh:   callShape{args: []uint32{3, 4, 5}, keyword: 3, first: 3},
			want: []posBinding{{pos: 0, slot: 4}, {pos: 1, slot: 5}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []posBinding
			positionalBindings(&tt.sh, tt.tf, tt.shift, func(pos, slot, elem uint32, candidate bool) {
				got = append(got, posBinding{pos: pos, slot: slot, elem: elem, candidate: candidate})
			})
			require.Equal(t, tt.want, got)
		})
	}
}
