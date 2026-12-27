package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestCopiedArgumentsPassOverTheRowsOnce: the arguments that calls' results are copies of are found in one pass over the
// function's library rows, however many calls are asked about; each call has its own, in the order of the rows.
func TestCopiedArgumentsPassOverTheRowsOnce(t *testing.T) {
	const calls = 500
	l := model.AcrossLibrary{}
	add := func(c, from uint32, how model.FlowHow) {
		l.Call = append(l.Call, model.OpIx(c))
		l.End = append(l.End, model.EndResult)
		l.To = append(l.To, 0)
		l.How = append(l.How, how)
		l.Pass = append(l.Pass, model.PassValue)
		l.From = append(l.From, from)
		l.Field = append(l.Field, model.KeyHash{})
	}
	for c := range uint32(calls) {
		add(c, 2, model.HowCopy)
		add(c, 1, model.HowCopy)
	}
	add(calls, 0, model.HowCopy+1)
	f := &fnInfo{x: &model.AcrossFacts{Library: l}}
	require.Equal(t, []uint32{2, 1}, f.copied(0))
	require.Empty(t, f.copied(calls), "not a copy")
	f.x.Library.From = nil // a second pass over the rows would panic
	for c := range uint32(calls) {
		require.Equal(t, []uint32{2, 1}, f.copied(c))
	}
}
