package shellline

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestExpand: the POSIX shell's rules of parameter expansion (XCU 2.6.2), for the forms that are read.
func TestExpand(t *testing.T) {
	t.Parallel()
	value := func(name string) (string, bool, bool) {
		switch name {
		case "A":
			return "x y", true, true
		case "EMPTY":
			return "", true, true
		case "HIDDEN":
			return "", true, false
		}
		return "", false, true
	}
	for text, want := range map[string]string{
		"a/$A/b": "a/x y/b", "${A}b": "x yb", "$A.$A": "x y.x y", "$EMPTY": "", "${EMPTY:-d}": "d", "${NONE:-d}": "d", "${A:-d}": "x y", "${A:-$B}": "x y", "": "",
	} {
		got, ok := Expand(text, value)
		require.True(t, ok, text)
		require.Equal(t, want, got, text)
	}
	for _, text := range []string{"$Ab", "$NONE", "$HIDDEN", "${HIDDEN:-d}", "$(cc)", "`cc`", "${A", "${A%x}", "${NONE:-$B}", "*.rs", "$", "$1", "~/a"} {
		_, ok := Expand(text, value)
		require.False(t, ok, text)
	}
}
