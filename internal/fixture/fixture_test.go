package fixture

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// tiny is a body's source with three items: the define at line 2, the two uses of x at line 3, and the
// return exit spanning two lines.
const tiny = "func f() int {\n\tx := 1\n\ty := x + x\n\treturn x +\n\t\ty\n}\n"

func span(t *testing.T, text string, occurrence int) Span {
	t.Helper()
	at := -1
	for i := 0; i < occurrence; i++ {
		next := strings.Index(tiny[at+1:], text)
		require.GreaterOrEqual(t, next, 0)
		at += next + 1
	}
	return Span{Start: uint32(at), End: uint32(at + len(text))}
}

func tinyAnchors(t *testing.T) *Anchors {
	t.Helper()
	spans := []Span{span(t, "x := 1", 1), span(t, "x", 2), span(t, "x", 3), span(t, "return x +\n\t\ty", 1),
		span(t, "x", 2)}
	a, err := NewAnchors(NewSource([]byte(tiny)), spans)
	require.NoError(t, err)
	return a
}

func TestAnchorNames(t *testing.T) {
	a := tinyAnchors(t)
	require.Equal(t, "L2 `x := 1`", a.Name(0))
	require.Equal(t, "L3 `x`#1", a.Name(1))
	require.Equal(t, "L3 `x`#2", a.Name(2))
	require.Equal(t, "L4 `return x + …`", a.Name(3))
	require.Equal(t, "L3 `x`#1", a.Name(4), "one offset and span share an anchor")
	require.Equal(t, []int{1, 4}, a.Items("L3 `x`#1"))
	require.Empty(t, a.Items("L3 `x`"))
	require.Equal(t, []string{"L3 `x`", "L9 `y`"}, unknown("L3 `x` reads-def L9 `y` exact", []*Anchors{a}))
}

func TestParse(t *testing.T) {
	subj := map[string]bool{"param": true}
	a, err := Parse("defect no L3 `x`#2 reads-def L2 `x := 1`   exact", subj)
	require.NoError(t, err)
	require.Equal(t, Assertion{Text: a.Text, Defect: true, Neg: true, Subject: "L3 `x`#2", Relation: "reads-def",
		Object: "L2 `x := 1` exact"}, a)
	a, err = Parse("defect [slice 8] L3 `x`#2 reads-def L2 `x := 1` exact", subj)
	require.NoError(t, err)
	require.Equal(t, Assertion{Text: a.Text, Defect: true, Owner: "slice 8", Subject: "L3 `x`#2", Relation: "reads-def",
		Object: "L2 `x := 1` exact"}, a)
	a, err = Parse("only param k reads-by: L3 `x`#1, f(a, b)", subj)
	require.NoError(t, err)
	require.Equal(t, "param k", a.Subject)
	require.Equal(t, []string{"L3 `x`#1", "f(a, b)"}, a.Objects)
	a, err = Parse("cyclomatic 3", subj)
	require.NoError(t, err)
	require.Equal(t, Assertion{Text: "cyclomatic 3", Relation: "cyclomatic", Object: "3"}, a)
	_, err = Parse("only L3 `x`#1 reads-def L2 `x := 1`", subj)
	require.Error(t, err, "only needs a colon after the relation")
	_, err = Parse("L3 `x`#1", subj)
	require.Error(t, err)
}

func TestCheck(t *testing.T) {
	a := tinyAnchors(t)
	f := NewFacts()
	f.Add(a.Name(1), "reads-def", a.Name(0)+" exact", 1)
	f.Add(a.Name(2), "reads-def", a.Name(0)+" exact", 2)
	f.Add(a.Name(4), "reads-def", a.Name(0)+" exact", 4) // a second item with the anchor of item 1
	f.Add(a.Name(3), "dominates", a.Name(2), "b0")
	f.Add(a.Name(3), "dominates", a.Name(0), "b0")
	f.Add("", "cyclomatic", "1", "body")
	check := func(lines ...string) []string { return Check(lines, nil, f, a) }
	require.Empty(t, check("L3 `x`#2 reads-def L2 `x := 1` exact", "", "cyclomatic 1",
		"no L3 `x`#2 reads-def L2 `x := 1` open AddressEscaped",
		"only L4 `return x + …` dominates: L2 `x := 1`, L3 `x`#2",
		"defect L3 `x`#2 dominates L2 `x := 1`"))
	require.Len(t, check("L3 `x`#2 reads-def L2 `x := 1` open AddressEscaped"), 1, "a fact that does not hold")
	require.Len(t, check("no L3 `x`#2 reads-def L2 `x := 1` exact"), 1, "an absence that is wrong")
	require.Len(t, check("only L4 `return x + …` dominates: L2 `x := 1`"), 1, "the set has another member")
	require.Len(t, check("defect L3 `x`#2 reads-def L2 `x := 1` exact"), 1, "a defect answered right")
	require.Len(t, check("L3 `x` reads-def L2 `x := 1` exact"), 1, "an anchor naming nothing")
	require.Contains(t, check("L3 `x`#1 reads-def L2 `x := 1` exact")[0], "ambiguous anchor")
}

func TestBlocks(t *testing.T) {
	b := Blocks("cyclomatic 1\n== f\nL3 `x` a b\n\n== f.func1\nnesting 0\n")
	require.Equal(t, []Block{{Lines: []string{"cyclomatic 1"}}, {Name: "f", Lines: []string{"L3 `x` a b"}},
		{Name: "f.func1", Lines: []string{"nesting 0"}}}, b)
}
