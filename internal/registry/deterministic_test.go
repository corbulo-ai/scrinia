package registry

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// The assembled catalogue keeps the Deterministic mark of the callees value numbering needs first:
// the string case and trim functions, strconv's formatting, pure math, and their ECMAScript equivalents. The rule
// kept for each (by precedence) carries it; time.Now, which writes nothing but reads the clock, does not.
func TestDeterministicMarks(t *testing.T) {
	cat, err := Catalogue()
	require.NoError(t, err)
	marked := func(c catalog.Callee) bool {
		for _, e := range cat.Lookup(c) {
			if e.Summary != nil {
				return e.Summary.Deterministic != ""
			}
		}
		return false
	}
	for _, c := range []catalog.Callee{
		catalog.Fn("strings", "ToLower"), catalog.Fn("strings", "ToUpper"), catalog.Fn("strings", "TrimSpace"),
		catalog.Fn("strings", "Trim"), catalog.Fn("strings", "TrimPrefix"), catalog.Fn("strings", "TrimSuffix"),
		catalog.Fn("strconv", "Itoa"), catalog.Fn("strconv", "FormatInt"), catalog.Fn("strconv", "FormatFloat"),
		catalog.Fn("math", "Abs"), catalog.Fn("math", "Round"),
		catalog.M("globalThis", "String", "toLowerCase"), catalog.M("globalThis", "String", "trim"),
		catalog.M("globalThis", "Math", "abs"), catalog.M("globalThis", "Math", "floor"),
	} {
		require.True(t, marked(c), "%s is deterministic", c)
	}
	require.False(t, marked(catalog.Fn("time", "Now")), "time.Now reads the clock")
	require.False(t, marked(catalog.M("globalThis", "Math", "random")), "Math.random reads randomness")
}
