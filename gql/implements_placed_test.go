package gql_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
)

// shapeFiles are an interface Shape (Area) with two implementations, a function calling Area through the interface
// and n files each with a function F<i> calling the library's strings.HasPrefix, which no repository type implements.
func shapeFiles(n int) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"shape.go": `package m

// Shape has an area.
type Shape interface{ Area() int }

// Square is a Shape.
type Square struct{ side int }

// Area is the square's.
func (s Square) Area() int { return s.side * s.side }

// Rect is a Shape.
type Rect struct{ w, h int }

// Area is the rectangle's.
func (r *Rect) Area() int { return r.w * r.h }

// Total sums the areas through the interface.
func Total(xs []Shape) int {
	t := 0
	for _, x := range xs {
		t += x.Area()
	}
	return t
}
`}
	for i := range n {
		files[fmt.Sprintf("f%03d.go", i)] = fmt.Sprintf(`package m

import "strings"

// F%[1]d reports whether s starts with x.
func F%[1]d(s string) bool { return strings.HasPrefix(s, "x") }
`, i)
	}
	return files
}

// implementsDocs are the forms of implements: — an interface method its types implement, by its last parts and by
// its full name, narrowed by named and in, and a library function no repository type implements.
var implementsDocs = []string{
	`{ a: functions(implements: "Area", tests: true) { total complete gaps { kind place } rows(first: 50) { name place } } }`,
	`{ a: functions(implements: "Shape.Area") { total complete gaps { kind place } rows(first: 50) { name place } } }`,
	`{ a: functions(implements: "example.com/m.Shape.Area", named: "Square.Area", in: "shape.go") { total complete rows(first: 50) { name } } }`,
	`{ a: functions(implements: "Area", in: "f001.go") { total complete rows(first: 50) { name } } }`,
	`{ a: functions(implements: "strings.HasPrefix", tests: true) { total complete gaps { kind place } rows(first: 50) { name place } } }`,
	`{ a: functions(implements: "HasPrefix", calls: ["HasPrefix"]) { total complete rows(first: 50) { name } } }`,
	`{ a: functions(implements: "NoSuchMethod") { total complete rows(first: 50) { name } } }`,
}

// TestImplements_placedAnswersTheIntersection: implements: asked of the implementers' answer answers, for every form,
// what the intersection with the find over the whole generation answers.
func TestImplements_placedAnswersTheIntersection(t *testing.T) {
	pin := pinned(t, shapeFiles(4))
	for _, doc := range implementsDocs {
		placed := implementsAnswer(t, pin, doc)
		restore := gql.PlaceImplementers(false)
		whole := implementsAnswer(t, pin, doc)
		restore()
		require.JSONEq(t, whole, placed, doc)
	}
	require.Contains(t, implementsAnswer(t, pin, implementsDocs[0]), `example.com/m.Square.Area`)
	require.Contains(t, implementsAnswer(t, pin, implementsDocs[4]), `"total":0`)
}

func implementsAnswer(t *testing.T, pin *held.Pin, doc string) string {
	t.Helper()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: pin.Internal().Reader, Session: sess}, doc, gql.JSON)
	require.NoError(t, err, out)
	require.NotContains(t, out, `"errors"`, out)
	return out
}

// TestImplements_libraryCalleeFlatInCallables: a library function no repository type implements is answered from the
// implementers' own few nodes: doubling the functions of the generation leaves the nodes the document makes the
// same. Before, its find over the whole generation made every function a node of an answer.
func TestImplements_libraryCalleeFlatInCallables(t *testing.T) {
	t.Parallel()
	doc := `{ a: functions(implements: "strings.HasPrefix", tests: true) { total complete rows(first: 50) { name } } }`
	nodes := func(n int) int {
		pin := pinned(t, shapeFiles(n))
		rd := &nodeCounter{Reader: pin.Internal().Reader}
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		require.JSONEq(t, `{"data":{"a":{"total":0,"complete":true,"rows":[]}}}`, out)
		return rd.nodes
	}
	small, large := nodes(8), nodes(16)
	require.Equal(t, small, large, "nodes the document makes: %d on 8 functions, %d on 16", small, large)
}
