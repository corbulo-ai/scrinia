package gql_test

import (
	"context"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOrigins_elementsOfAResult: a value that is either of two comes from where the two come from, each asked alone. The one is the whole
// list a function returns, the other an element of its list for another caller: asked for the whole before, the function is
// asked for the elements all the same, and the other caller's list is no origin of the string in it.
func TestOrigins_elementsOfAResult(t *testing.T) {
	t.Parallel()
	origins := func(run string) map[string]string {
		rd := languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

import "slices"

func copied(src []string) []string {
	if src == nil {
		return nil
	}
	dst := make([]string, len(src))
	copy(dst, src)
	return dst
}
func sink(v any) {}
func sorted(l []string) []string {
	s := copied(l)
	slices.SortStableFunc(s, func(a, b string) int { return len(a) - len(b) })
	return s
}
func first(l []string) string {
	s := sorted(l)
	return s[0]
}
func h1(l []string) string { return first(l) }
func h2(l []string) string { return h1(l) }

func Run(b bool) {
	var l []string
	l = append(l, "e")
` + run + "}\n"})
		var res struct {
			Ops struct {
				Rows []struct {
					Origins struct {
						Rows []struct {
							Kind string
							At   struct{ Place string }
						}
					}
				}
			}
		}
		askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call], callee: ["sink"]) { rows { origins(argument: 0) { rows { kind at { place } } } } } }`, &res)
		require.Len(t, res.Ops.Rows, 1)
		at := map[string]string{}
		for _, r := range res.Ops.Rows[0].Origins.Rows {
			at[r.At.Place] = r.Kind
		}
		return at
	}
	element := origins("\tw := []string{\"w\"}\n\tsink(h2(l))\n\t_ = w\n")
	whole := origins("\tw := []string{\"w\"}\n\tsink(copied(w))\n")
	either := origins("\tw := []string{\"w\"}\n\tvar v any = copied(w)\n\tif b {\n\t\tv = h2(l)\n\t}\n\tsink(v)\n")
	maps.Copy(element, whole)
	require.NotEmpty(t, whole)
	require.Equal(t, element, either)
}
