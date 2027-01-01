package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestExits_whichResult: each return says what each of its results is, in their order: which of two is nil.
func TestExits_whichResult(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "errors"

type T struct{ n int }

func find(n int) (*T, error) {
	if n == 1 {
		return nil, errors.New("one")
	}
	t, err := find(n)
	if err != nil {
		return t, nil
	}
	return &T{n}, err
}

func named(n int) (t *T, err error) {
	if n > 5 {
		return
	}
	return find(n)
}

var value = func(n int) (string, error) { return "a", nil }
`})
	type results struct {
		gqlRows[struct{ Type string }]
		Gaps []struct{ Reason, Place string }
	}
	var got struct {
		Functions gqlRows[struct {
			Name    string
			Results results
			Exits   gqlRows[struct {
				Last     int
				Returned []struct {
					Op      string
					Literal *string
				}
			}]
		}]
	}
	askGQL(t.Context(), t, rd, newSession(t), `{ functions(in: "m.go", synthetic: false) { rows { name results { total complete gaps { reason place } rows { type } } exits(kind: [Return]) { rows { last returned { op literal } } } } } }`, &got)
	returned, types := map[int][]string{}, map[string]results{}
	for _, f := range got.Functions.Rows {
		types[f.Name] = f.Results
		for _, x := range f.Exits.Rows {
			for _, r := range x.Returned {
				is := r.Op
				if r.Literal != nil {
					is += " " + *r.Literal
				}
				returned[x.Last] = append(returned[x.Last], is)
			}
		}
	}
	for line, want := range map[int][]string{9: {"Literal nil", "Call"}, 13: {"Use", "Literal nil"}, 15: {"ConstructObject", "Use"}, 20: {"Use", "Use"}, 25: {"Literal a", "Literal nil"}} {
		require.Equal(t, want, returned[line], line)
	}
	require.True(t, types["example.com/m.find"].Complete)
	require.Len(t, types["example.com/m.find"].Rows, 2)

	// a function value's result types are not recorded: a gap of its own list, and no error of the document
	value := types["example.com/m.m.go.func1"]
	require.False(t, value.Complete)
	require.Empty(t, value.Rows)
	require.Equal(t, "m.go:25", value.Gaps[0].Place)
}
