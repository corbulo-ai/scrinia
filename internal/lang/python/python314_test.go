package python

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// pythonOf is Python read by the interpreter of version v; nil where none is on the PATH.
func pythonOf(t *testing.T, v string) *Language {
	t.Helper()
	p, err := exec.LookPath("python" + v)
	if err != nil {
		return nil
	}
	py, err := pyemit.New(context.Background(), p)
	require.NoError(t, err)
	l, err := newLanguage(py)
	require.NoError(t, err)
	return l
}

// annotated is code with annotations wherever one may stand: with a lambda or a comprehension, of a function's variables (which are never
// evaluated), and with names of the scopes around.
const annotated = `m: list[(lambda q: q)(int)] = 1
class C:
    a: [x for x in y] = 1
    b: (lambda z: z) = 2; c: (lambda z2: z2) = (lambda z3: z3)
    __p: "x" = 1
    def g(self, p: (lambda r: r) = (lambda d: d), *k: {u for u in v}) -> [w for w in k2]:
        loc: (lambda never: never) = 3
        o: __p = 1
        return [i for i in p]
def outer():
    class T: pass
    W = 1
    class In:
        t: T
        def m(self):
            v: dict[T, W] = {}
            z: (lambda a=T: W) = 1
            def deep():
                e: T = 2
                (e2): [T for _ in W] = 3
                return v
            return deep
    def f2():
        try:
            k: T = 1
        except ValueError as ex:
            l: W = 2
        match k:
            case 1:
                n: Z = 1
    return In
async def h(p: (lambda r2: r2)): return 1
def nl():
    q = 1
    def i():
        nonlocal q
        global gg
        s: q = 1
        d: gg = 1
    return i
if m:
    cond: Final = 1
`

// generic is the same with type parameters, which 3.12 has first.
const generic = `def gen[T: int](a: T) -> T:
    x: T = a
    return x
class G[T](Base):
    a: T
    def h(self, b: T) -> T:
        c: T = b
        return c
type Al = list[int]
`

// Python 3.14 evaluates annotations later, and keeps what is written in them in scopes of their own. The emitter gives the tree and the scopes as
// the Pythons before it do: a name in an annotation is the same variable, whatever Python reads the file.
func TestAnnotationsAlike(t *testing.T) {
	dir := t.TempDir()
	future := "from __future__ import annotations\n"
	for name, c := range map[string]struct{ src, since string }{
		"plain.py": {annotated, "3.10"}, "future.py": {future + annotated, "3.10"},
		"generic.py": {generic, "3.12"}, "generic_future.py": {future + generic, "3.12"},
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(c.src), 0o600))
		var first map[string]any
		asked := map[string]bool{}
		for _, v := range pyemit.Versions {
			l := pythonOf(t, v)
			if l == nil || versionAfter(c.since, v) {
				continue
			}
			out, err := l.Emit(context.Background(), dir, name)
			require.NoError(t, err, "%s with %s", name, v)
			var got map[string]any
			require.NoError(t, json.Unmarshal(out, &got))
			require.Equal(t, v, got["python"])
			asked[v] = true
			delete(got, "python")
			withoutLaterFields(got)
			if first == nil {
				first = got
			}
			require.Equal(t, first, got, "%s with %s", name, v)
		}
		require.True(t, asked["3.14"], "%s: python3.14 is not on PATH", name)
		require.Greater(t, len(asked), 1, "%s: no Python on PATH to compare python3.14 with", name)
	}
}

// withoutLaterFields takes out what an older tree has no place for, where it is empty: a list of type parameters (3.12), a default of one (3.13).
func withoutLaterFields(v any) {
	switch v := v.(type) {
	case map[string]any:
		if ps, ok := v["type_params"].([]any); ok && len(ps) == 0 {
			delete(v, "type_params")
		}
		if d, ok := v["default_value"]; ok && d == nil {
			delete(v, "default_value")
		}
		for _, x := range v {
			withoutLaterFields(x)
		}
	case []any:
		for _, x := range v {
			withoutLaterFields(x)
		}
	}
}

// What only Python 3.14 has: exception types without parentheses, and a template string, which holds its parts apart.
func TestPython314(t *testing.T) {
	l := pythonOf(t, "3.14")
	require.NotNil(t, l, "python3.14 is not on PATH")
	full, err := New(l.py, nil)
	require.NoError(t, err)
	tr := langtest.Translate(t, full, map[string]string{"m.py": `def f():
    try:
        g()
    except ValueError, KeyError:
        return 1
    finally:
        h()

def same():
    try:
        g()
    except (ValueError, KeyError):
        return 1
    finally:
        h()

def q(cur, name, w):
    return cur.execute(t"select {name:>{w}} from x")

def s(cur, name):
    return cur.execute(f"select {name} from x")

def last():
    try:
        g()
    finally:
        return 2
`}, decodeNothing)
	require.Empty(t, tr.Errs)
	body := func(name string) *model.Body {
		for n, b := range tr.Bodies {
			if n == name || strings.HasSuffix(n, "."+name) {
				return b
			}
		}
		t.Fatalf("no body of %s", name)
		return nil
	}
	require.NotEmpty(t, body("f").Ops.Kind)
	require.Equal(t, body("same").Ops.Kind, body("f").Ops.Kind)
	require.NotEmpty(t, body("last").Ops.Kind)
	require.NotContains(t, body("q").Ops.Kind, model.OpOperator, "a template is no text that its parts are joined into")
	require.Contains(t, body("q").Ops.Kind, model.OpConstructCollection)
	require.Contains(t, body("s").Ops.Kind, model.OpOperator)
}
