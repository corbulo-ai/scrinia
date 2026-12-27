package python

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
)

// TestClassStartsGrowth: what a class's body gives the attributes of a new object is stored once for the class. The
// operations of a program making n objects of classes of f attributes grow with f and with n, never with f times n: with
// both doubled they at most double. A subclass that gives one attribute more stores that one, and one that gives none
// stores nothing of its own.
func TestClassStartsGrowth(t *testing.T) {
	p, err := exec.LookPath("python3")
	require.NoError(t, err)
	py, err := pyemit.New(context.Background(), p)
	require.NoError(t, err)
	l, err := New(py, nil)
	require.NoError(t, err)
	ops := func(src string) (all int, by map[string]int) {
		tr := langtest.Translate(t, l, map[string]string{"m.py": src}, decodeNothing)
		require.Empty(t, tr.Errs)
		by = map[string]int{}
		for name, b := range tr.Bodies {
			all += len(b.Ops.Kind)
			by[name] = len(b.Ops.Kind)
		}
		return all, by
	}
	for _, head := range []string{"class C:\n", "from dataclasses import dataclass\n\n\n@dataclass\nclass C:\n"} {
		program := func(n int) string {
			var b strings.Builder
			b.WriteString(head)
			for i := range n {
				fmt.Fprintf(&b, "    a%d: int = %d\n", i, i)
			}
			b.WriteString("\n\ndef f():\n")
			for range n {
				b.WriteString("    C()\n")
			}
			return b.String()
		}
		small, _ := ops(program(40))
		large, _ := ops(program(80))
		require.LessOrEqual(t, large, 2*small, "operations: 40 attributes and objects %d, 80 of each %d", small, large)
	}

	_, by := ops("class A:\n    a = 1\n    b = 2\n    c = 3\n\n\nclass Same(A):\n    pass\n\n\nclass More(A):\n    d = 4\n\n\ndef f():\n    Same(), More()\n")
	of := map[string]int{}
	for name, n := range by {
		if class, ok := strings.CutSuffix(name, "."+valuesName); ok {
			of[class[strings.LastIndex(class, ".")+1:]] = n
		}
	}
	require.Contains(t, of, "A")
	require.Contains(t, of, "More")
	require.NotContains(t, of, "Same")
	require.Less(t, of["More"], of["A"], "More runs A's callable and stores its own attribute")
}
