package typescript

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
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
