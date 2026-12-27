package shellline

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// An & decides how a command runs beside the others, not whether it runs: Starts says so of those that nothing else decides.
func TestCommands_beside(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{ // of each command: & where what follows does not wait for it, ! where it is started for certain
		"a & b":                "a&! b!",
		"a & b && c":           "a&! b! c!",
		"a & b || c":           "a&! b! c",
		"cd d && a & b":        "a&! b!",
		"a & if b; then c; fi": "a&! b c",
		"a | b & c":            "a& b& c",
		"if a; then b & fi; c": "a b& c",
		"a & exit 1; b":        "a&! exit! b",
		"a & b & c":            "a&! b& c",
	} {
		_, perhaps, _ := Commands(line, "/w")
		var got []string
		for _, c := range perhaps {
			s := c.Words[0].Text
			if c.Beside {
				s += "&"
			}
			if c.Starts {
				s += "!"
			}
			got = append(got, s)
		}
		require.Equal(t, want, strings.Join(got, " "), line)
	}
}

// What a list run beside the others changes directory to is its own: what follows runs where the list was started.
func TestCommands_besideMovesNothing(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"cd d && a & b":                   "a /w/d, b /w",
		"cd d && a; b":                    "a /w/d, b /w/d",
		"if x; then cd d && a & b; fi; c": "x /w, a /w/d, b /w, c /w",
		"cd e; cd d && a & cd f && b":     "a /w/e/d, b /w/e/f",
	} {
		out, perhaps, _ := Commands(line, "/w")
		var got []string
		for _, c := range append(out, perhaps...) {
			got = append(got, c.Words[0].Text+" "+c.Dir)
		}
		require.Equal(t, want, strings.Join(got, ", "), line)
	}
}
