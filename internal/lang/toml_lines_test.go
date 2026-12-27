package lang

import "testing"

// TestReadTOMLLines_ends: a place where a value should stand and none does ends the reading (an array's loop read
// "[}" for ever), and what was read before it is kept.
func TestReadTOMLLines_ends(t *testing.T) {
	for _, s := range []string{"k = 1\na = [}", "k = 1\na = [1, }]", "k = 1\na = [#", "k = 1\na = {b = ,}"} {
		if got := ReadTOMLLines([]byte(s)).Keys["k"]; got != 1 {
			t.Errorf("%q: k is on line %d", s, got)
		}
	}
}
