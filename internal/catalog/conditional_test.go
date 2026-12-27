package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A conditional write is a write of the summary (Summary.Conditional's doc: "the graph has it", facts
// under a condition are stored at the call). A Complete rule whose one write below its argument holds only under a
// condition says the call may write that memory, so the rule is either stored with a row writing it (a memory hop)
// or refused as a form no row holds (Unstored, which makes each call a gap) — never applied as a call that writes
// nothing (audit C07-F9). Control: the same write stated unconditionally yields a memory hop.
func TestConditionalWriteIsStoredOrRefused(t *testing.T) {
	t.Parallel()
	below := Endpoint{Kind: model.PositionArg, Index: 0, Below: true}
	memoryHops := func(s *Summary) int {
		n := 0
		for _, h := range Hops(s, SignaturePositions{Params: 1}) {
			if h.End == model.EndMemory {
				n++
			}
		}
		return n
	}
	plain := Entry{Callee: Fn("example.com/lib", "Fill"), Source: "lib", Summary: &Summary{Params: 1, Complete: true, Writes: []Endpoint{below}}}
	require.Positive(t, memoryHops(plain.Summary), "control: an unconditional write is a memory hop")

	cond := Entry{Callee: Fn("example.com/lib", "MaybeFill"), Source: "lib", Summary: &Summary{Params: 1, Complete: true,
		Conditional: []Conditional{{Write: &below, Cond: Condition{Subject: Arg(0), Measure: "len", Operator: ">", LiteralKind: "int", Literal: "0"}}}}}
	_, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{cond}})
	require.NoError(t, err, "the rule is valid catalogue vocabulary")
	require.True(t, memoryHops(cond.Summary) > 0 || len(cond.Unstored()) > 0,
		"a Complete rule's conditional write is neither a memory hop nor refused: its calls write nothing")
}
