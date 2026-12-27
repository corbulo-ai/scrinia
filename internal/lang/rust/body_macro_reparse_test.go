package rust

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// macroReader reads the macro arguments of src.
func macroReader(t *testing.T, src string) *bx {
	t.Helper()
	g := sharedLanguage(t).grammar
	body, err := g.Field("body")
	require.NoError(t, err)
	x := &bx{typer: &typer{fld: map[string]treesitter.Field{"body": body}},
		fc: &fileCtx{ctx: context.Background(), src: []byte(src), grammar: g, fe: &fileExp{}}}
	t.Cleanup(func() {
		for _, tr := range x.fc.trees {
			require.NoError(t, tr.Close())
		}
	})
	return x
}

// nodesOf are the nodes of n's tree with their places, a line each.
func nodesOf(g *treesitter.Grammar, n treesitter.Node) []string {
	out := []string{fmt.Sprintf("%s %d-%d %t", g.KindName(n.Kind()), n.Start(), n.End(), n.IsNamed())}
	for i := range n.ChildCount() {
		if c, ok := n.Child(i); ok {
			out = append(out, nodesOf(g, c)...)
		}
	}
	return out
}

// TestReparseReadsInPlace: what a macro's arguments are read as, and where, is what the grammar reads in the whole file, all of it blank but for
// the arguments and their wrapper.
func TestReparseReadsInPlace(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ src, args, prefix, suffix string }{
		"a repeated element":       {"pub fn b() { vec![a; n] }\n", "a; n", "[", "];}"},
		"a pattern":                {"pub fn b() { matches!(v, Some(x) | Ok(x) if x > 3) }\n", " Some(x) | Ok(x)", "let ", ";}"},
		"a guard":                  {"pub fn b() { matches!(v, Some(x) | Ok(x) if x > 3) }\n", "x > 3", "g(", ");}"},
		"nested":                   {"pub fn b() { assert!(matches!(vec![f!(1), 2], [_, 2]), \"{}\", n) }\n", "matches!(vec![f!(1), 2], [_, 2]), \"{}\", n", "g(", ");}"},
		"lines and comments":       {"pub fn b() { vec![\n  1, // one\n  2, /* two */\n] }\n// after\n", "\n  1, // one\n  2, /* two */\n", "[", "];}"},
		"no room but the stub's":   {"fn f(){[a, b]}", "a, b", "[", "];}"},
		"the last bytes":           {"fn f() { g!(a, b", "a, b", "g(", ");}"},
		"letters of several bytes": {"/* 日本 */ fn é() { /* ü */ m!(größe, \"ß日\", 'é') } // 語\n", "größe, \"ß日\", 'é'", "g(", ");}"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := macroReader(t, c.src)
			s := strings.Index(c.src, c.args)
			require.GreaterOrEqual(t, s, 0)
			e := s + len(c.args)
			const stub = "fn f(){"
			whole := bytes.Repeat([]byte(" "), max(len(c.src), e+len(c.suffix)))
			copy(whole, stub)
			copy(whole[s-len(c.prefix):], c.prefix+c.args+c.suffix)
			tr, err := treesitter.Parse(context.Background(), x.fc.grammar, whole)
			require.NoError(t, err)
			defer func() { require.NoError(t, tr.Close()) }()
			fn, ok := tr.Root().NamedChild(0)
			require.True(t, ok)
			body, ok := fn.Field(x.fld["body"])
			require.True(t, ok)
			want, ok := body.NamedChild(0)
			require.True(t, ok)

			got, ok := x.reparse(s, e, c.prefix, c.suffix)
			require.True(t, ok, "%v", x.err)
			require.Equal(t, nodesOf(x.fc.grammar, want), nodesOf(x.fc.grammar, got))
			// what one parse writes into the buffer is gone before the next
			again, ok := x.reparse(s, e, c.prefix, c.suffix)
			require.True(t, ok, "%v", x.err)
			require.Equal(t, nodesOf(x.fc.grammar, want), nodesOf(x.fc.grammar, again))
		})
	}
}

// TestReparseWithoutRoom: arguments with no room for the wrapper before them are the body's failure, not an answer. No function's body has any:
// `fn f(){m!(` is longer than the stub and the longest prefix a macro's first argument gets.
func TestReparseWithoutRoom(t *testing.T) {
	t.Parallel()
	x := macroReader(t, "f!(a, b)")
	_, ok := x.reparse(3, 7, "g(", ");}")
	require.False(t, ok)
	require.ErrorContains(t, x.err, "no room")
}

// TestReparseGrowsWithTheParts: what is parsed again of a file with n invocations grows with their text, not with the file's text for each: twice
// the functions give the parser at most 2.5 times the bytes. The same for the arms of cfg_select!.
func TestReparseGrowsWithTheParts(t *testing.T) {
	t.Parallel()
	macros := func(n int) int {
		const one = "pub fn f(a: u8) -> bool { matches!(a, 1 | 2 if a > 1) }\n"
		x := macroReader(t, strings.Repeat(one, n))
		for i := range n {
			at := func(part string) int { return i*len(one) + strings.Index(one, part) }
			for _, part := range []struct{ text, prefix, suffix string }{{"a, 1", "g(", ");}"}, {" 1 | 2", "let ", ";}"}, {"a > 1", "g(", ");}"}} {
				_, ok := x.reparse(at(part.text), at(part.text)+len(part.text), part.prefix, part.suffix)
				require.True(t, ok, "%v", x.err)
			}
		}
		return x.fc.fe.scratch().read
	}
	arms := func(n int) int {
		const one = "unix => { pub fn f() {} }\n"
		src, bt := []byte(strings.Repeat(one, n)), &blankText{}
		for i := range n {
			s := i*len(one) + strings.Index(one, "pub")
			tr, err := reparseItems(context.Background(), sharedLanguage(t).grammar, bt, src, s, s+len("pub fn f() {}"))
			require.NoError(t, err)
			require.NoError(t, tr.Close())
		}
		return bt.read
	}
	for name, read := range map[string]func(n int) int{"macros": macros, "arms": arms} {
		for _, n := range []int{50, 100} {
			once, twice := read(n), read(2*n)
			require.Positive(t, once)
			require.LessOrEqual(t, float64(twice), 2.5*float64(once), "%s: %d bytes parsed for %d, %d for %d", name, once, n, twice, 2*n)
		}
	}
}
