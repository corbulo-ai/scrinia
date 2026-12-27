package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// nestedWalkFixture is a function whose closures nest depth deep, each closure holding a three-clause loop and a range
// loop whose variables a deeper closure captures: every per-closure or per-(loop, variable) walk re-visits the
// nodes below it.
func nestedWalkFixture(depth int) string {
	var b strings.Builder
	b.WriteString("package p\n\nfunc f(xs []int) int {\n\ttotal := 0\n")
	for i := range depth {
		v := string(rune('a' + i))
		b.WriteString("\tfor " + v + " := 0; " + v + " < len(xs); " + v + "++ {\n")
		b.WriteString("\tfor _, x" + v + " := range xs {\n")
		b.WriteString("\tfunc() {\n\t\tdefer func() { total += " + v + " + x" + v + " }()\n")
	}
	b.WriteString("\t\tp := &total\n\t\t*p++\n")
	for range depth {
		b.WriteString("\t}()\n\t}\n\t}\n")
	}
	b.WriteString("\treturn total\n}\n")
	return b.String()
}

// A function body's analysis walks (its view, then the facts translation reads before its descent: closure
// ordinals and captures, a loop variable's escape, defers, nesting depth) visit each node of the body at most twice
// in all, however deeply its closures and loops nest: the view once, translation's facts once.
func TestBodyWalksVisitEachNodeTwice(t *testing.T) {
	src := nestedWalkFixture(6)
	f, err := parser.ParseFile(token.NewFileSet(), "p.go", src, 0)
	require.NoError(t, err)
	nodes := 0
	ast.Inspect(f.Decls[0], func(n ast.Node) bool {
		if n != nil {
			nodes++
		}
		return true
	})
	var visits atomic.Int64
	walkProbe = func(ast.Node) { visits.Add(1) }
	defer func() { walkProbe = nil }()
	// before go1.22 a range loop's variables escape the iteration (sharedRangeVars); from it a three-clause loop's
	// (perIteration)
	for _, v := range []string{"1.21", "1.22"} {
		visits.Store(0)
		tr := translateAll(t, map[string]string{"go.mod": "module p\n\ngo " + v + "\n", "p.go": src})
		require.Empty(t, tr.errs, v)
		require.NotNil(t, tr.bodies["f"], v)
		t.Logf("go %s: %d visits over a body of %d nodes", v, visits.Load(), nodes)
		require.LessOrEqual(t, visits.Load(), int64(2*nodes), "go %s: %d visits over a body of %d nodes", v, visits.Load(), nodes)
	}
}
