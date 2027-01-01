package query_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestOrder_formsAsStated: the edges of one operand that a rule states several forms of keep the order they were found in, among as many
// others as it takes for a sort that is not stable to lose it.
func TestOrder_formsAsStated(t *testing.T) {
	t.Parallel()
	forms := []string{"CommandLine", "Command", "CommandArg"}
	s := &query.Section{}
	for i := range 40 {
		for _, f := range forms {
			s.Edges = append(s.Edges, query.Edge{From: string(rune('a' + (i*7)%40)), To: "x", Form: f})
		}
	}
	query.Order(s)
	for i, e := range s.Edges {
		require.Equal(t, forms[i%3], e.Form, "edge %d", i)
	}
}

// TestOrder_breaksByWhatTheyAre: two breaks of one place stand in the order of what they are, however often the follow met each.
func TestOrder_breaksByWhatTheyAre(t *testing.T) {
	t.Parallel()
	for _, often := range [][2]int{{1, 2}, {2, 1}} {
		s := &query.Section{Breaks: []query.Break{{At: "n", Kind: "k", FarKey: "b", Paths: often[0]}, {At: "n", Kind: "k", FarKey: "a", Paths: often[1]}}}
		query.Order(s)
		require.Equal(t, "a", s.Breaks[0].FarKey)
	}
}

// TestCompareEdge_everyField: two edges that differ in any one field but the form have an order, so an answer's edges stand in one order whatever
// order they were found in.
func TestCompareEdge_everyField(t *testing.T) {
	t.Parallel()
	for i := range reflect.TypeFor[query.Edge]().NumField() {
		var b query.Edge
		f := reflect.ValueOf(&b).Elem().Field(i)
		switch f.Kind() {
		case reflect.String:
			f.SetString("x")
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Uint32:
			f.SetUint(1)
		default:
			require.Fail(t, "a field of a kind this test does not set", reflect.TypeFor[query.Edge]().Field(i).Name)
		}
		name := reflect.TypeFor[query.Edge]().Field(i).Name
		if name == "Form" {
			require.Zero(t, query.CompareEdge(query.Edge{}, b), "the forms of one operand stand as their rule states them (TestOrder_formsAsStated)")
			continue
		}
		require.Negative(t, query.CompareEdge(query.Edge{}, b), name)
		require.Positive(t, query.CompareEdge(b, query.Edge{}), name)
	}
}
