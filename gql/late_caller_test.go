package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOrigins_laterCaller: which implementation a call on a parameter runs is told by all the callers a question comes by, also by one it
// comes to long after it followed the call for the first: its value is among the origins, and a list without it is not complete.
func TestOrigins_laterCaller(t *testing.T) {
	t.Parallel()
	got := sinkOrigins(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

type I interface{ g() string }
type A struct{}
type B struct{}

func (A) g() string { return "from A" }
func (B) g() string { return "from B" }

func call(i I) string { return i.g() }
func sink(id string)  {}

func h1() string { return call(B{}) }
func h2() string { return h1() }
func h3() string { return h2() }
func h4() string { return h3() }
func h5() string { return h4() }
func h6() string { return h5() }

func Run(b bool) {
	x := call(A{})
	if b {
		x = h6()
	}
	sink(x)
}
`})
	require.Equal(t, cameFrom{[]string{"a.go:7", "a.go:8"}, true}, got["Run"])
}
