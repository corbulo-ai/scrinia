package codepack

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParse_ofWhatIsLeftOut: the answer of a document that leaves a field out has no such field, and is still that document's answer; an object of
// which everything is left out is an object, and an argument given by a variable is the value it was asked with.
func TestParse_ofWhatIsLeftOut(t *testing.T) {
	root, _, err := parse(`query ($n: String = "Close", $no: Boolean = false) { all: functions(named: $n) { total complete @include(if: $no) }
  none: functions { total @skip(if: true) } }`, []byte(`{"data":{"all":{"total":5},"none":{}}}`))
	require.NoError(t, err)
	require.Empty(t, root.scalars)
	require.Len(t, root.kids, 2)
	require.Equal(t, "Close", root.kids[0].args["named"])
	require.Equal(t, []string{"functions", "functions"}, root.selected)

	_, _, err = parse(`{ functions { total complete } }`, []byte(`{"data":{"functions":{"total":5}}}`))
	require.ErrorContains(t, err, "holds no complete")
}
