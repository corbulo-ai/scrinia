package treesitter

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestColumns: the columns of a tree say of each node what a cursor over it does, in its order, with errors and missing
// nodes among them, in a number of calls into C that does not grow with the text.
func TestColumns(t *testing.T) {
	for _, src := range []string{"", "a;", "// only a comment\n", "function f(a, {b, c = 1}) { /* x */ return a ?? b }\nclass A extends B { #x = 1; get y() {} }\n",
		"const x = ;\nfoo(((;\nlet y = [1,,2\n", "x = `a${b}c`;\n" + strings.Repeat("g({a: [1, 2], 'b': /r/});\n", 300)} {
		tr, err := Parse(t.Context(), grammar(t, "ts"), []byte(src))
		require.NoError(t, err)
		got, err := CopyColumns[int32](tr)
		require.NoError(t, err)
		want := &Columns[int32]{}
		var up []int32
		last := map[int32]int32{}
		c := tr.Walk(tr.Root())
	walk:
		for {
			n, id, par := c.Node(), int32(len(want.Kind)), int32(-1)
			if len(up) > 0 {
				par = up[len(up)-1]
			}
			var fl uint8
			for f, on := range map[uint8]bool{ColumnNamed: n.IsNamed(), ColumnExtra: n.IsExtra(), ColumnError: n.IsError(),
				ColumnMissing: n.IsMissing(), ColumnHasError: n.HasError()} {
				if on {
					fl |= f
				}
			}
			want.Kind, want.Field = append(want.Kind, n.Kind()), append(want.Field, c.Field())
			want.Start, want.End, want.Flags = append(want.Start, n.Start()), append(want.End, n.End()), append(want.Flags, fl)
			want.Parent, want.First, want.Next = append(want.Parent, par), append(want.First, -1), append(want.Next, -1)
			if prev, ok := last[par]; ok && par >= 0 {
				want.Next[prev] = id
			} else if par >= 0 {
				want.First[par] = id
			}
			last[par] = id
			if c.FirstChild() {
				up = append(up, id)
				continue
			}
			for !c.NextSibling() {
				if !c.Parent() {
					break walk
				}
				up = up[:len(up)-1]
			}
		}
		c.Close()
		require.Equal(t, want, got, "%.40q", src)
		before := runtime.NumCgoCall()
		_, err = CopyColumns[int32](tr)
		require.NoError(t, err)
		require.LessOrEqual(t, runtime.NumCgoCall()-before, int64(8))
		require.NoError(t, tr.Close())
	}
}

// TestSelect: the nodes Select gives and the scope of each are those of a walk over every node, broken text among it.
func TestSelect(t *testing.T) {
	statement := func(k string) bool { return strings.HasSuffix(k, "_statement") || strings.HasSuffix(k, "_declaration") }
	pick := func(k string) bool { return k == "comment" || k == "call_expression" }
	for _, src := range []string{"", "f();", "// c\nif (a) { g(h()) /* d */ } else k();\nfunction x() { return y(z) }\n", "const x = ;\nfoo(((;\nlet y = [1,,2\nif (",
		"if (a\n{ b( }\nclass { }\nfor (;;) c(;\nvar", strings.Repeat("{ if (a) { ", 90) + "f()" + strings.Repeat("} }", 90) + "\ng()"} {
		tr, err := Parse(t.Context(), grammar(t, "ts"), []byte(src))
		require.NoError(t, err)
		type found struct {
			at    [2]uint32
			kind  Kind
			scope string
		}
		var want, got []found
		var kinds []string
		var ends []uint32
		c := tr.Walk(tr.Root())
	walk:
		for {
			n := c.Node()
			for len(ends) > 0 && n.Start() >= ends[len(ends)-1] && n.End() > ends[len(ends)-1] {
				kinds, ends = kinds[:len(kinds)-1], ends[:len(ends)-1]
			}
			k, broken := tr.g.KindName(n.Kind()), n.IsError() || n.IsMissing()
			if broken || pick(k) {
				f := found{at: [2]uint32{n.Start(), n.End()}, kind: n.Kind()}
				if len(kinds) > 0 {
					f.scope = kinds[len(kinds)-1]
				}
				want = append(want, f)
			}
			if statement(k) {
				kinds, ends = append(kinds, k), append(ends, n.End())
			}
			if !broken && c.FirstChild() {
				continue
			}
			for !c.NextSibling() {
				if !c.Parent() {
					break walk
				}
			}
		}
		c.Close()
		for _, n := range tr.Select(pick, statement) {
			f := found{at: [2]uint32{n.Start(), n.End()}, kind: n.Kind()}
			if n.InScope {
				f.scope = tr.g.KindName(n.Scope)
			}
			got = append(got, f)
		}
		require.Equal(t, want, got, "%.40q", src)
		require.NoError(t, tr.Close())
	}
}

// TestChildren: the children of a node are those Child and NamedChild give by number, in one call into C however many they are.
func TestChildren(t *testing.T) {
	src := "// a\n// b\nfunction f(a, {b}) { /* x */ return a }\nconst x = ;\nfoo(((;\n" + strings.Repeat("// c\ng();\n", 200)
	tr, err := Parse(t.Context(), grammar(t, "ts"), []byte(src))
	require.NoError(t, err)
	var visit func(n Node)
	visit = func(n Node) {
		all, named := n.Children(), n.NamedChildren()
		require.Len(t, all, n.ChildCount())
		require.Len(t, named, n.NamedChildCount())
		for i, c := range all {
			want, ok := n.Child(i)
			require.True(t, ok)
			require.Equal(t, want, c)
			visit(c)
		}
		for i, c := range named {
			want, ok := n.NamedChild(i)
			require.True(t, ok)
			require.Equal(t, want, c)
		}
	}
	visit(tr.Root())
	before := runtime.NumCgoCall()
	require.Greater(t, len(tr.Root().Children()), 400)
	require.LessOrEqual(t, runtime.NumCgoCall()-before, int64(2), "one to count, one to give them")
	require.NoError(t, tr.Close())
}
