package python

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
)

// mroSource's classes, with their method sets as Python's lookup on an instance finds them (Python 2.3 MRO, C3:
// "The Python 2.3 Method Resolution Order"; truths from the source and CPython's mro()):
//   - A and B: their own methods; C(A, B): C, A, B — shared is A's; D(B, A): D, B, A — shared is B's;
//   - E(A, Base), Base a library class the run does not read: E, A, then Base, whose own bases are not known; A keeps
//     its place (library code names no repository class), so e, a and shared are known, any other name is not;
//   - F(Base, A): F, then Base — past F nothing is known;
//   - G(A, metaclass=Meta): a metaclass may give G an MRO of its own (type.mro): only G's own methods are known;
//   - H(A): H, A, all known; but p is a property (its getter runs on a read): no method, the set is open;
//   - W(Y, Z), Y(X), Z(X): the diamond W, Y, Z, X — x is Z's, which comes before X.
const mroSource = `from lib import Base


class Meta(type):
    pass


class A:
    def a(self):
        pass

    def shared(self):
        pass


class B:
    def b(self):
        pass

    def shared(self):
        pass


class C(A, B):
    def c(self):
        pass


class D(B, A):
    pass


class E(A, Base):
    def e(self):
        pass


class F(Base, A):
    def f(self):
        pass


class G(A, metaclass=Meta):
    def g(self):
        pass


class H(A):
    @property
    def p(self):
        return 1

    def h(self):
        pass


class X:
    def x(self):
        pass


class Y(X):
    pass


class Z(X):
    def x(self):
        pass


class W(Y, Z):
    pass
`

// TestMethodSets: each class's method set as the front end publishes it (ctree.Type.MethodSet), "name owner" per
// method in lookup order, and whether it is open.
func TestMethodSets(t *testing.T) {
	p, err := exec.LookPath("python3")
	require.NoError(t, err)
	py, err := pyemit.New(context.Background(), p)
	require.NoError(t, err)
	l, err := newLanguage(py)
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "m.py"), []byte(mroSource), 0o600))
	out, err := l.Emit(context.Background(), dir, "m.py")
	require.NoError(t, err)
	trees, err := l.Trees([]front.Output{{Path: "m.py", Bytes: out}})
	require.NoError(t, err)
	type set struct {
		methods []string
		open    bool
	}
	got := map[string]set{}
	for _, f := range trees {
		for _, ty := range f.Types {
			var ms []string
			for _, m := range ty.MethodSet {
				ms = append(ms, m.Name+" "+m.Owner)
			}
			got[ty.Name] = set{methods: ms, open: ty.MethodSetOpen}
		}
	}
	want := map[string]set{
		"m.Meta": {open: true}, // its base type is the builtins' (not read): what an instance inherits is not known
		"m.A":    {methods: []string{"a m.A", "shared m.A"}},
		"m.B":    {methods: []string{"b m.B", "shared m.B"}},
		"m.C":    {methods: []string{"c m.C", "a m.A", "shared m.A", "b m.B"}},
		"m.D":    {methods: []string{"b m.B", "shared m.B", "a m.A"}},
		"m.E":    {methods: []string{"e m.E", "a m.A", "shared m.A"}, open: true},
		"m.F":    {methods: []string{"f m.F"}, open: true},
		"m.G":    {methods: []string{"g m.G"}, open: true},
		"m.H":    {methods: []string{"h m.H", "a m.A", "shared m.A"}, open: true},
		"m.X":    {methods: []string{"x m.X"}},
		"m.Y":    {methods: []string{"x m.X"}},
		"m.Z":    {methods: []string{"x m.Z"}},
		"m.W":    {methods: []string{"x m.Z"}},
	}
	require.Equal(t, want, got)
}
