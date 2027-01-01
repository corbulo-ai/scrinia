package gql_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOrigins_ofAField: a function given the address of a field reads what was put into the field last, too: a list that has only the
// first value is not all there is.
func TestOrigins_ofAField(t *testing.T) {
	t.Parallel()
	cargo := "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"
	for name, tt := range map[string]struct {
		language string
		files    map[string]string
		reader   string
		want     cameFrom
	}{
		"rust, a pointer": {"rust", map[string]string{"Cargo.toml": cargo, "src/lib.rs": `pub struct S { n: u32 }
fn sink(_id: u32) {}
fn reads(p: *const u32) { unsafe { sink(*p) } }
pub fn run() {
    let mut s = S { n: 11 };
    let p = &raw const s.n;
    s.n = 22;
    reads(p);
}
`}, "reads", cameFrom{[]string{"src/lib.rs:5", "src/lib.rs:7"}, true}},
		"rust, a reference": {"rust", map[string]string{"Cargo.toml": cargo, "src/lib.rs": `pub struct S { n: u32 }
fn sink(_id: u32) {}
fn reads(p: &u32) { sink(*p) }
pub fn run() {
    let mut s = S { n: 11 };
    s.n = 22;
    reads(&s.n);
}
`}, "reads", cameFrom{[]string{"src/lib.rs:5", "src/lib.rs:6"}, true}},
		"c": {"c", map[string]string{"a.c": `struct S { int n; int m; };
static void sink(int id) {}
static void reads(int *p) { sink(*p); }
int main() {
  struct S s = {11, 1};
  int *p = &s.n;
  s.n = 22;
  reads(p);
}
`}, "reads", cameFrom{[]string{"a.c:5", "a.c:7"}, true}},
		"c++, a pointer": {"c++", map[string]string{"a.cpp": `struct S { int n; int m; };
static void sink(int id) {}
static void reads(int *p) { sink(*p); }
int main() {
  S s;
  s.n = 11;
  int *p = &s.n;
  s.n = 22;
  reads(p);
}
`}, "reads", cameFrom{[]string{"a.cpp:6", "a.cpp:8"}, false}},
		"c++, a reference": {"c++", map[string]string{"a.cpp": `struct S { int n; int m; };
static void sink(int id) {}
static void reads(int &p) { sink(p); }
int main() {
  S s;
  s.n = 11;
  int &p = s.n;
  s.n = 22;
  reads(p);
}
`}, "reads", cameFrom{[]string{"a.cpp:6", "a.cpp:8"}, false}},
		"go": goField(`func Run() {
	s := S{N: "first"}
	p := &s.N
	s.N = "later"
	reads(p)
}`, "reads", 9, 11),
		"go, one way": goField(`func Run(b bool) {
	s := S{N: "first"}
	p := &s.N
	if b {
		s.N = "later"
	}
	reads(p)
}`, "reads", 9, 12),
		"go, through two functions": goField(`func between(p *string) { reads(p) }
func Run() {
	s := S{N: "first"}
	s.N = "later"
	between(&s.N)
}`, "reads", 10, 11),
		"go, a field or a local": goField(`func Run(b bool) {
	s, l := S{N: "first"}, "l"
	p := &s.N
	if b {
		p = &l
	}
	s.N = "later"
	l = "l later"
	reads(p)
}`, "reads", 9, 9, 14, 15),
		"go, a type parameter": goField(`func generic[T any](p *T, f func(T)) { f(*p) }
func Run() {
	s := S{N: "first"}
	s.N = "later"
	generic(&s.N, sink)
}`, "generic", 10, 11),
		"go, another field": goField(`func Run() {
	s := S{N: "first"}
	p := &s.N
	s.M = "other"
	reads(p)
}`, "reads", 9),
		"go, after the call": goField(`func Run() {
	s := S{N: "first"}
	reads(&s.N)
	s.N = "after"
}`, "reads", 9),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := sinkOrigins(t, tt.language, tt.files)[tt.reader]
			require.ElementsMatch(t, tt.want.Places, got.Places)
			require.Equal(t, tt.want.Complete, got.Complete)
		})
	}
	t.Run("go, a callee writes", func(t *testing.T) {
		t.Parallel()
		tt := goField(`func set(p *string) { *p = "set" }
func Run() {
	s := S{N: "first"}
	set(&s.N)
	reads(&s.N)
}`, "reads", 8)
		require.Contains(t, sinkOrigins(t, "go", tt.files)["reads"].Places, "a.go:8", "what the callee put there")
	})
}

// goField is a Go case: the code after a struct with two fields, a sink and a function that reads a pointer; the function asked,
// and the lines its value comes from.
func goField(run, reader string, lines ...int) (c struct {
	language string
	files    map[string]string
	reader   string
	want     cameFrom
}) {
	c.language, c.reader, c.want.Complete = "go", reader, true
	c.files = map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": "package m\n\ntype S struct{ N, M string }\n\nfunc sink(id string)  {}\nfunc reads(p *string) { sink(*p) }\n\n" + run + "\n"}
	for _, l := range lines {
		c.want.Places = append(c.want.Places, "a.go:"+strconv.Itoa(l))
	}
	return c
}
