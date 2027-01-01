package typescript

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// analyzed is the module of source src (a TypeScript file with no imports), as the declaration walk leaves it.
func analyzed(t *testing.T, src string) *mod {
	t.Helper()
	l, err := NewWithoutArtifacts()
	require.NoError(t, err)
	m, err := l.analyze(context.Background(), "m.ts", 0, &header{Dialect: DialectTypeScript}, formatESM, []byte(src), nil)
	require.NoError(t, err)
	return m
}

// The per-identifier questions a module's translation asks of its declarations (a callable's nesting, a type by its
// printed name, a member of a type, the declarations an export marks, a class's merged parts and its members)
// read the module's declaration index, built once per module: the declarations read grow linearly with the module,
// where each question scanned every declaration (counted work, never time).
func TestModuleDeclLookupsGrowLinearly(t *testing.T) {
	t.Parallel()
	work := func(n int) int {
		var src strings.Builder
		for i := range n {
			fmt.Fprintf(&src, "export class C%d {\n  m%d(x: number): number { if (x) { return 1; } return 0; }\n  f%d = 1;\n}\n", i, i, i)
		}
		m := analyzed(t, src.String())
		f := &fn{m: m}
		for i := range m.decls {
			d := &m.decls[i]
			switch {
			case d.kind == model.DeclCallable && d.body != noNode:
				m.nesting(i)
			case d.kind == model.DeclTypeDecl:
				recv := joinRecv(d.recv, d.name)
				require.Equal(t, i, f.typeDeclOf(recv))
				k := strings.TrimPrefix(d.name, "C")
				require.GreaterOrEqual(t, f.memberDecl(recv, "m"+k, false), 0)
				require.GreaterOrEqual(t, f.memberDecl(recv, "f"+k, false), 0)
				require.Equal(t, -1, f.memberDecl(recv, "absent", false))
				require.Len(t, m.mergedParts(i), 1)
			}
		}
		return int(m.declReads.Load())
	}
	for _, n := range []int{32, 64} {
		require.LessOrEqual(t, float64(work(2*n)), 2.2*float64(work(n)), "declarations read at %d vs %d classes", 2*n, n)
	}
}

// TestReadingGrowsLinearly: a module of many comments and exported functions is read in work that grows with its size: no question of one
// function or one node goes through the others (counted work, never time).
func TestReadingGrowsLinearly(t *testing.T) {
	l, err := NewWithoutArtifacts()
	require.NoError(t, err)
	type work struct{ calls, siblings, groups int64 }
	of := func(n int) (w work) {
		var src strings.Builder
		for i := range n {
			fmt.Fprintf(&src, "// a comment\n/** says what f%d does */\nexport function f%d(a: number) { return () => a + %d; }\n", i, i, i)
		}
		before := runtime.NumCgoCall()
		tr, err := treesitter.Parse(t.Context(), l.grammars.of(DialectTypeScript), []byte(src.String()))
		require.NoError(t, err)
		wk := &walker{t: tr}
		require.Len(t, tr.Root().NamedChildren(), 3*n)
		require.Len(t, wk.named(tr.Root()), n)
		w.calls = runtime.NumCgoCall() - before
		require.NoError(t, tr.Close())

		m := analyzed(t, src.String())
		docs := 0
		for i := range m.decls {
			if d := &m.decls[i]; d.kind == model.DeclCallable && d.node != noNode && d.sub == uint8(model.CallableFunction) {
				if c := m.s.docComment(d.node); c != noNode {
					require.Equal(t, "/** says what "+d.name+" does */", m.s.text(c))
					docs++
				}
			}
		}
		require.Equal(t, n, docs)
		require.Len(t, m.esAt, n)
		x, held := m.index(), 0
		for top, g := range x.groups {
			for _, i := range g {
				require.Equal(t, top, m.top(i))
			}
			held += len(g)
		}
		require.Equal(t, len(x.order), held)
		w.siblings, w.groups = m.s.siblingReads.Load(), int64(held)
		return w
	}
	small, large := of(50), of(200)
	require.LessOrEqual(t, large.calls, small.calls+3*150+20, "calls into the parser: one for each node that is looked at, and one for all children of a node")
	require.LessOrEqual(t, large.siblings, 5*small.siblings+20)
	require.LessOrEqual(t, large.groups, 5*small.groups)
}
