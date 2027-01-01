package gql_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// sizesOf are the places where a size that nothing checks may fail, and whether the list is complete.
func sizesOf(t *testing.T, language string, files map[string]string) (places []string, complete bool, gaps []string) {
	t.Helper()
	var got struct {
		Ops struct {
			Complete bool
			Gaps     []struct{ Place, Read string }
			Rows     []struct{ Place string }
		}
	}
	askGQL(t.Context(), t, languageReader(t, language, files), newSession(t), `{ ops(mayPanic: [MakeSize], unguardedBy: Bounds) { complete gaps { place read } rows(first: 100) { place } } }`, &got)
	for _, r := range got.Ops.Rows {
		places = append(places, r.Place)
	}
	for _, g := range got.Ops.Gaps {
		gaps = append(gaps, g.Place)
	}
	slices.Sort(places)
	return places, got.Ops.Complete, gaps
}

// TestSizes_go: a list, a map and a channel made in a size that nobody checks are rows.
func TestSizes_go(t *testing.T) {
	t.Parallel()
	places, _, _ := sizesOf(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "main.go": `package main

import "os"

func room(n int) []byte        { return make([]byte, n) }
func table(n int) map[int]bool { return make(map[int]bool, n) }
func line(n int) chan int      { return make(chan int, n) }
func checked(n int) []byte {
	if n > 10 {
		return nil
	}
	return make([]byte, n)
}
func spare(n int) []byte { return make([]byte, 0, n) }
func checkedSpare(n int) []byte {
	if n > 10 {
		return nil
	}
	return make([]byte, 0, n)
}

func main() {
	n := len(os.Args)
	room(n)
	table(n)
	line(n)
	checked(n)
	spare(n)
	checkedSpare(n)
}
`})
	require.Equal(t, []string{"main.go:14", "main.go:5", "main.go:6", "main.go:7"}, places)
}

// TestSizes_java: an array is made in the sizes its dimensions give, each of which may be negative; also where its constructor is a value.
func TestSizes_java(t *testing.T) {
	t.Parallel()
	places, _, gaps := sizesOf(t, "java", map[string]string{"A.java": `import java.util.function.IntFunction;

class A {
    static long[] one(int n) { return new long[n]; }
    static int[][] two(int a, int b) { return new int[a][b]; }
    static int[][] open(int a) { return new int[a][]; }
    static int[] checked(int n) {
        if (n < 0) { return null; }
        return new int[n];
    }
    static int[][] half(int a, int b) {
        if (a < 0) { return null; }
        return new int[a][b];
    }
    static String[] by(int n) { IntFunction<String[]> f = String[]::new; return f.apply(n); }
    static final int EIGHT = 8;
    static int[] fixed(int n) { return n > 2 ? new int[EIGHT] : new int[2 * EIGHT]; }
    static int[] listed() { return new int[] {1, 2}; }
    public static void main(String[] args) { int n = args.length; one(n); two(n, n); open(n); checked(n); half(n, n); by(n); listed(); fixed(n); }
}
`})
	require.Equal(t, []string{"A.java:15"}, gaps, "what calls the constructor that is given away is not known")
	require.Equal(t, []string{"A.java:13", "A.java:4", "A.java:5", "A.java:5", "A.java:6"}, places)
}

// TestSizes_cpp: new T[n] is made in the size n, of several dimensions in the outer one (the others are constants); an allocator that throws
// nothing gives a null pointer instead.
func TestSizes_cpp(t *testing.T) {
	t.Parallel()
	places, _, _ := sizesOf(t, "c++", map[string]string{"a.cpp": `struct S { S(); int v; };
namespace std { struct nothrow_t {}; extern const nothrow_t nothrow; }
void *operator new[](unsigned long n, const std::nothrow_t &) noexcept;
static int *one(int n) { return new int[n]; }
static int (*two(int n))[4] { return new int[n][4]; }
static S *made(int n) { return new S[n]; }
static int *checked(int n) {
  if (n > 10) { return nullptr; }
  return new int[n];
}
static const int eight = 8;
static int *fixed() { delete[] new int[eight]; return new int[8]; }
static int *quiet(int n) { return new (std::nothrow) int[n]; }
int main(int argc, char **argv) { one(argc); two(argc); made(argc); checked(argc); fixed(); quiet(argc); return 0; }
`})
	require.Equal(t, []string{"a.cpp:4", "a.cpp:5", "a.cpp:6"}, places)
}

// TestSizes_c: the length of an array computed as its declaration runs must be greater than zero.
func TestSizes_c(t *testing.T) {
	t.Parallel()
	places, _, _ := sizesOf(t, "c", map[string]string{"a.c": `static int one(int n) { int a[n]; a[0] = 1; return a[0]; }
static int text(int n) { char a[n]; a[0] = 1; return a[0]; }
static int two(int n, int m) { int a[n][m]; a[0][0] = 1; return a[0][0]; }
static int checked(int n) {
  if (n < 1) { return 0; }
  int a[n];
  a[0] = 1;
  return a[0];
}
static int fixed(void) { int a[8]; a[0] = 1; return a[0]; }
int main(int argc, char **argv) { return one(argc) + text(argc) + two(argc, argc) + checked(argc) + fixed(); }
`})
	require.Equal(t, []string{"a.c:1", "a.c:2", "a.c:3", "a.c:3"}, places)
}

// TestUnguardedNil_methodValue: a method taken of an interface value fails where the value is nil: the value is what a check is about, and
// one such operation refuses no list. So is it where the method is called. The conditions of a function that is taken are asked of its
// calls, which are not known here: a gap at each of the two places.
func TestUnguardedNil_methodValue(t *testing.T) {
	t.Parallel()
	var got struct {
		Ops struct {
			Gaps, Rows []struct{ Place string }
		}
	}
	askGQL(t.Context(), t, languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "main.go": `package main

import "os"

type op interface{ do(int) int }

type one struct{}

func (one) do(n int) int { return n }

func checked(x op) func(int) int {
	if x != nil {
		return x.do
	}
	return nil
}

func bare(x op) func(int) int { return x.do }

func call(x op) int { return x.do(1) }

func checkedCall(x op) int {
	if x == nil {
		return 0
	}
	return x.do(1)
}

func main() {
	var x op
	if len(os.Args) > 3 {
		x = one{}
	}
	checked(x)
	bare(x)
	call(x)
	checkedCall(x)
}
`}), newSession(t), `{ ops(mayPanic: [NilDeref], unguardedBy: Nil) { gaps { place } rows(first: 100) { place } } }`, &got)
	require.ElementsMatch(t, []struct{ Place string }{{"main.go:13"}, {"main.go:18"}}, got.Ops.Gaps)
	require.Equal(t, []struct{ Place string }{{"main.go:20"}}, got.Ops.Rows)
}
