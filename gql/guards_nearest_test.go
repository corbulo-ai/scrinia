package gql_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestGuards_nearestFirst: the conditions of the function itself stand before those of its callers, and a caller's before its
// callers': a list of thousands is read from its first page. The functions are written so that neither the order of the lines nor of the
// names gives it.
func TestGuards_nearestFirst(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("package m\n\ntype T struct{ on bool }\n\n")
	for _, i := range []int{3, 5, 1, 4, 2} {
		fmt.Fprintf(&b, "func f%d(t *T, n int) {\n\tif n == %d {\n\t\tf%d(t, n)\n\t}\n}\n\n", i, i, i-1)
	}
	b.WriteString("func f0(t *T, n int) {\n\tif n == 0 {\n\t\tt.on = true\n\t}\n}\n")
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": b.String()})
	var got struct {
		Ops struct {
			Rows []struct {
				Guards struct{ Rows []struct{ Distance int } }
			}
		}
	}
	askHeld(t, h, `{ ops(field: ["T.on"], op: [FieldWrite]) { rows { guards { rows(first: 100) { distance } } } } }`, &got)
	require.Len(t, got.Ops.Rows, 1)
	var far []int
	for _, r := range got.Ops.Rows[0].Guards.Rows {
		far = append(far, r.Distance)
	}
	require.Equal(t, []int{0, 1, 2, 3, 4, 5}, far)
}

// TestGuards_distanceByTheWay: a condition of the function itself that decides only a call leading back to it is as far as that way is
// long, and stands behind the one that decides the line asked about.
func TestGuards_distanceByTheWay(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

type T struct{ on bool }

func set(t *T, n int) {
	if n == 1 {
		again(t, n)
	}
	if n == 2 {
		t.on = true
	}
}

func again(t *T, n int) {
	if n == 3 {
		set(t, n)
	}
}
`})
	var got struct {
		Ops struct {
			Rows []struct {
				Guards struct {
					Rows []struct {
						Place    string
						Distance int
					}
				}
			}
		}
	}
	askHeld(t, h, `{ ops(field: ["T.on"], op: [FieldWrite]) { rows { guards { rows { place distance } } } } }`, &got)
	require.Len(t, got.Ops.Rows, 1)
	far := map[string]int{}
	rows := got.Ops.Rows[0].Guards.Rows
	for _, r := range rows {
		far[r.Place] = r.Distance
	}
	require.Equal(t, map[string]int{"a.go:9": 0, "a.go:15": 1, "a.go:6": 2}, far)
	require.Equal(t, "a.go:9", rows[0].Place)
}
