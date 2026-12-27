package golang

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func countOps(b *model.Body, k model.OpKind) int {
	n := 0
	for _, o := range b.Ops.Kind {
		if o == k {
			n++
		}
	}
	return n
}

func countExits(b *model.Body, k model.ExitKind) int {
	n := 0
	for _, e := range b.Blocks.Exit {
		if e == k {
			n++
		}
	}
	return n
}

func translateOne(t *testing.T, src string) *model.Body {
	t.Helper()
	tr := translateAll(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "p.go": src})
	require.Empty(t, tr.errs)
	b, ok := tr.bodies["f"]
	require.True(t, ok)
	return b
}

// Pathological inputs have formula answers: translation is one pass over the syntax, with no bound that
// could change its output.
func TestPathologicalInputs(t *testing.T) {
	const statements, depth, elems, arms = 50000, 2000, 100000, 5000
	t.Run("long function", func(t *testing.T) {
		t.Parallel()
		src := "package p\n\nfunc f(x int) int {\n" + strings.Repeat("\tx = x + 1\n", statements) + "\treturn x\n}\n"
		b := translateOne(t, src)
		require.Equal(t, statements, countOps(b, model.OpAssign))
		require.Equal(t, 1+4*statements+1, len(b.Ops.Kind), "Param, then Use·Literal·Operator·Assign per statement, then Use")
	})
	t.Run("deep nesting", func(t *testing.T) {
		t.Parallel()
		src := "package p\n\nfunc f(c bool) {\n" + strings.Repeat("if c {\n", depth) + strings.Repeat("}\n", depth) + "}\n"
		b := translateOne(t, src)
		require.Equal(t, 2*depth+1, len(b.Blocks.Exit), "a then block and a join block per level, and the entry")
	})
	t.Run("large composite", func(t *testing.T) {
		t.Parallel()
		var sb strings.Builder
		sb.WriteString("package p\n\nfunc f() []int {\n\treturn []int{")
		for i := 0; i < elems; i++ {
			fmt.Fprintf(&sb, "%d, ", i)
		}
		sb.WriteString("}\n}\n")
		b := translateOne(t, sb.String())
		require.Equal(t, 1, countOps(b, model.OpConstructCollection))
		require.Equal(t, elems, countOps(b, model.OpElemWrite))
	})
	t.Run("long else-if chain", func(t *testing.T) {
		t.Parallel()
		var sb strings.Builder
		sb.WriteString("package p\n\nfunc f(x int) int {\n\tif x == 0 {\n\t\treturn 0\n\t}")
		for i := 1; i < arms; i++ {
			fmt.Fprintf(&sb, " else if x == %d {\n\t\treturn %d\n\t}", i, i)
		}
		sb.WriteString("\n\treturn -1\n}\n")
		b := translateOne(t, sb.String())
		require.Equal(t, arms, countExits(b, model.ExitBranch))
	})
	t.Run("large switch", func(t *testing.T) {
		t.Parallel()
		var sb strings.Builder
		sb.WriteString("package p\n\nfunc f(x int) int {\n\tswitch x {\n")
		for i := 0; i < arms; i++ {
			fmt.Fprintf(&sb, "\tcase %d:\n\t\treturn %d\n", i, i)
		}
		sb.WriteString("\t}\n\treturn -1\n}\n")
		b := translateOne(t, sb.String())
		require.Equal(t, arms, countExits(b, model.ExitBranch))
	})
}

// Ten times the input is at most ten times the ops (counted, not timed).
func TestTranslateCostGrowth(t *testing.T) {
	gen := func(n int) string {
		var sb strings.Builder
		sb.WriteString("package p\n\nfunc f(xs []int, m map[string]int) int {\n\ts := 0\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&sb, "\tfor _, x := range xs {\n\t\tif x > %d {\n\t\t\ts += m[\"k\"] * x\n\t\t}\n\t}\n", i)
		}
		sb.WriteString("\treturn s\n}\n")
		return sb.String()
	}
	small, large := translateOne(t, gen(100)), translateOne(t, gen(1000))
	require.LessOrEqual(t, len(large.Ops.Kind), 10*len(small.Ops.Kind))
	require.LessOrEqual(t, len(large.Blocks.Exit), 10*len(small.Blocks.Exit))
}
