package fixture

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseWants_refusesMalformed: a malformed want or known-failure line is an error a program can report, never
// an exit of the test that read it.
func TestParseWants_refusesMalformed(t *testing.T) {
	for name, comment := range map[string]string{
		"no site":         "want: demonstrated m.go\n",
		"not a line":      "want: demonstrated m.go:x\n",
		"too many fields": "want: demonstrated m.go:3 a b\n",
		"no answer":       "a program with no want line\n",
		"none and a site": "want: none\nwant: demonstrated m.go:3\n",
	} {
		_, err := ParseWants(comment)
		require.Error(t, err, name)
	}
	ws, err := ParseWants("the shape\nwant: demonstrated m.go:30\nwant: refuted m.go:47 guarded\n")
	require.NoError(t, err)
	require.Equal(t, []Want{{Outcome: "demonstrated", File: "m.go", Line: 30}, {Outcome: "refuted", File: "m.go", Line: 47, Arg: "guarded"}}, ws)
	ws, err = ParseWants("want: none\n")
	require.NoError(t, err)
	require.Empty(t, ws)

	_, err = ParseKnownFailure("known-failure: #12\n")
	require.Error(t, err)
	_, err = ParseKnownFailure("known-failure: QD-1 the open answer\n")
	require.Error(t, err)
	issue, err := ParseKnownFailure("known-failure: #12 the open answer\n")
	require.NoError(t, err)
	require.Equal(t, "#12", issue)
	issue, err = ParseKnownFailure("want: none\n")
	require.NoError(t, err)
	require.Equal(t, "", issue)
}

// TestCandidateLines: a candidate record is described as a want line states it: a refuted one by its rule's name
// without the detector prefix, an undecided one by its gap kinds sorted and each once, and with no arg where the want
// at its outcome and site states none.
func TestCandidateLines(t *testing.T) {
	records := []json.RawMessage{
		json.RawMessage(`{"detector":"locks/x","site":{"file":"m.go","line":9},"outcome":"refuted","rule":"locks/x.guarded"}`),
		json.RawMessage(`{"detector":"locks/x","site":{"file":"m.go","line":3},"outcome":"undecided","gaps":[{"kind":"b"},{"kind":"a"},{"kind":"b"}]}`),
		json.RawMessage(`{"detector":"locks/x","site":{"file":"m.go","line":4},"outcome":"undecided","gaps":[{"kind":"a"}]}`),
		json.RawMessage(`{"detector":"locks/x","site":{"file":"m.go","line":1},"outcome":"demonstrated"}`),
	}
	got, err := CandidateLines(records, []Want{{Outcome: "undecided", File: "m.go", Line: 4}})
	require.NoError(t, err)
	require.Equal(t, []string{"demonstrated m.go:1 ", "refuted m.go:9 guarded", "undecided m.go:3 a,b", "undecided m.go:4 "}, got)
	_, err = CandidateLines([]json.RawMessage{json.RawMessage(`[`)}, nil)
	require.Error(t, err)
}
