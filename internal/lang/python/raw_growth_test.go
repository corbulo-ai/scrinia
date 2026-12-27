package python

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
)

// elifChain is a module whose function holds an if with n-1 elif branches: the emitter nests each elif in the
// orelse of the one before, so the tree is n levels deep, and the deepest branch holds an import.
func elifChain(n int) string {
	var b strings.Builder
	b.WriteString("import os\n\n\ndef f(x):\n    import json\n    if x == 0:\n        return 0\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "    elif x == %d:\n        return %d\n", i, i)
	}
	b.WriteString("    else:\n        import yaml\n        return yaml\n")
	return b.String()
}

// TestImportsReadGrowth: reading a module's import statements (the library plan's eachImport, over the trees the
// plan's read decodes) costs the tree's size, not its size times its depth. Before, each node was read by decoding
// its whole subtree's JSON and copying it: a node n levels deep was decoded n times, and Sentry's library plan ran
// single-threaded for minutes in encoding/json. The bytes allocated reading the trees grow with the file when the
// chain doubles; the imports read are every statement's, the function's and the deepest branch's included.
func TestImportsReadGrowth(t *testing.T) {
	l := testLanguage(t)
	alloc := map[int]uint64{}
	sizes := []int{25, 50, 100, 200} // the emitter's recursion stops near 300 levels
	for _, n := range sizes {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "m.py"), []byte(elifChain(n)), 0o600))
		out, err := l.Emit(context.Background(), dir, "m.py")
		require.NoError(t, err)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		src, err := l.read([]front.Output{{Path: "m.py", Bytes: out}}, nil, nil)
		require.NoError(t, err)
		u := &unit{l: l, mods: src.alias, failed: src.failed, order: src.mods}
		var bases []string
		u.eachImport(func(s importSpec) { bases = append(bases, s.base) })
		runtime.ReadMemStats(&after)
		require.Equal(t, []string{"os", "json", "yaml"}, bases, "n=%d: every import statement, at any depth", n)
		alloc[n] = after.TotalAlloc - before.TotalAlloc
		t.Logf("n=%d: %d bytes of emitter output, %d bytes allocated reading its imports", n, len(out), alloc[n])
	}
	for _, n := range sizes[1:] {
		require.LessOrEqual(t, alloc[n], 5*alloc[n/2]/2, "bytes allocated by chain length: %v (doubling the chain at most 2.5x's them)", alloc)
	}
}

// TestTreeStepsOverStrings: reading a node steps over its fields' values by the tree's recorded ends, so a string
// holding brackets, quotes, backslashes or escaped characters is one value: every constant reads back as written,
// and the statement after them is read whole.
func TestTreeStepsOverStrings(t *testing.T) {
	l := testLanguage(t)
	dir := t.TempDir()
	src := "a = ['{', ']', '}[', '\"', '\\\\', '\\\\\"]', 'é\\u2028\\n']\nimport after\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "m.py"), []byte(src), 0o600))
	out, err := l.Emit(context.Background(), dir, "m.py")
	require.NoError(t, err)
	d, err := decode(out, &sink{})
	require.NoError(t, err)
	var values, classes []string
	walk(d.Module, func(n *Node) {
		classes = append(classes, n.C)
		if n.C == "Constant" {
			values = append(values, n.Value())
		}
	})
	require.NoError(t, d.errs.err)
	require.Equal(t, []string{"{", "]", "}[", `"`, `\`, `\"]`, "é \n"}, values)
	require.Equal(t, []string{"Module", "Assign", "Name", "Store", "List", "Load", "Constant", "Constant", "Constant",
		"Constant", "Constant", "Constant", "Constant", "Import", "alias"}, classes) // a node's fields in key order: ctx, elts
}

// TestEachImportReadsStatementsOnly: the import search reads statements, never expressions, and finds every import
// statement wherever a statement can stand (a function's and a class's body, if/else, try/except/else/finally,
// with, for/while else, match cases), in walk's order.
func TestEachImportReadsStatementsOnly(t *testing.T) {
	l := testLanguage(t)
	dir := t.TempDir()
	src := `import a
class C:
    import b
    def m(self):
        import c
        return [x for x in (lambda: 1)()]
if True:
    import d
else:
    import e
try:
    import f
except Exception:
    import g
else:
    import h
finally:
    import i
with open("x") as fh:
    import j
for _ in []:
    import k
else:
    import l
while False:
    import m
match 1:
    case 1:
        import n
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "m.py"), []byte(src), 0o600))
	out, err := l.Emit(context.Background(), dir, "m.py")
	require.NoError(t, err)
	srcs, err := l.read([]front.Output{{Path: "m.py", Bytes: out}}, nil, nil)
	require.NoError(t, err)
	u := &unit{l: l, mods: srcs.alias, failed: srcs.failed, order: srcs.mods}
	var bases []string
	u.eachImport(func(s importSpec) { bases = append(bases, s.base) })
	var walked []string
	walk(srcs.mods[0].doc.Module, func(n *Node) {
		if n.C == "Import" {
			walked = append(walked, n.List("names")[0].Str("name"))
		}
	})
	require.Equal(t, walked, bases, "walk's imports, in walk's order")
	require.ElementsMatch(t, strings.Split("a b c d e f g h i j k l m n", " "), bases)
	var read []string
	eachStatement(srcs.mods[0].doc.Module, func(n *Node) { read = append(read, n.C) })
	require.NotContains(t, read, "ListComp", "no expression is read")
	require.NotContains(t, read, "Lambda", "no expression is read")
}

// TestNestedSubscriptsTranslateOnce: a subscript whose key is a subscript of the same object, whose class the
// repository defines without a __getitem__ (g[g[g[0]]]), translates each key once: the allocations of the translation
// grow with the nesting, where a key translated a second time by each subscript around it doubled them per level.
func TestNestedSubscriptsTranslateOnce(t *testing.T) {
	l := testLanguage(t)
	allocs := func(depth int) float64 {
		dir := t.TempDir()
		src := "class Grid:\n    def size(self):\n        return 0\n\n\ndef f(g: Grid):\n    return " + strings.Repeat("g[", depth) + "0" + strings.Repeat("]", depth) + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "m.py"), []byte(src), 0o600))
		out, err := l.Emit(context.Background(), dir, "m.py")
		require.NoError(t, err)
		read, err := l.read([]front.Output{{Path: "m.py", Bytes: out}}, nil, nil)
		require.NoError(t, err)
		_, u, err := read.resolve(nil)
		require.NoError(t, err)
		return testing.AllocsPerRun(1, func() { u.translate(u.order[0]) })
	}
	shallow, deep := allocs(8), allocs(16)
	t.Logf("%.0f allocations at depth 8, %.0f at depth 16", shallow, deep)
	require.LessOrEqual(t, deep, 5*shallow/2)
}
