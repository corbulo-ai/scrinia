package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOwnFields: a field of an object of the program, two fields deep, does not come from the object: what is put into another of its fields is
// not in it. With an object that a library declares it is otherwise: nothing here says what its members hold, so they come from where it does.
func TestOwnFields(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		language string
		files    map[string]string
	}{
		"go": {"go", map[string]string{"go.mod": "module m\n\ngo 1.25\n", "m.go": `package m

type in struct{ a, b string }
type out struct{ in *in }

func made() string { return "x" }
func sinkA(s string) { println(s) }
func sinkB(s string) { println(s) }
func read(o *out) {
	sinkA(o.in.a)
	sinkB(o.in.b)
}
func run() {
	i := &in{a: made(), b: "y"}
	read(&out{in: i})
}
`}},
		"typescript": {"typescript", map[string]string{"package.json": `{"name":"m"}`, "m.ts": `class In { constructor(public a: string, public b: string) {} }
class Out { constructor(public inner: In) {} }
function made(): string { return "x"; }
function sinkA(s: string) { console.log(s); }
function sinkB(s: string) { console.log(s); }
function read(o: Out) {
  sinkA(o.inner.a);
  sinkB(o.inner.b);
}
export function run() {
  read(new Out(new In(made(), "y")));
}
`}},
		"java": {"java", map[string]string{"m/A.java": `package m;
public class A {
  static class In { String a; String b; }
  static class Out { In in; }
  static String made() { return "x"; }
  static void sinkA(String s) { System.out.println(s); }
  static void sinkB(String s) { System.out.println(s); }
  static void read(Out o) {
    sinkA(o.in.a);
    sinkB(o.in.b);
  }
  public static void run() {
    In i = new In();
    i.a = made();
    i.b = "y";
    Out o = new Out();
    o.in = i;
    read(o);
  }
}
`}},
		"python": {"python", map[string]string{"m.py": `class In:
    def __init__(self, a, b):
        self.a = a
        self.b = b
class Out:
    def __init__(self, inner):
        self.inner = inner
def made():
    return "x"
def sinkA(s):
    print(s)
def sinkB(s):
    print(s)
def read(o: Out):
    sinkA(o.inner.a)
    sinkB(o.inner.b)
def run():
    read(Out(In(made(), "y")))
`}},
		"rust": {"rust", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/lib.rs": `pub struct In { a: String, b: String }
pub struct Out<'a> { inner: &'a In }
fn made() -> String { String::from("x") }
fn sink_a(s: &String) { println!("{}", s); }
fn sink_b(s: &String) { println!("{}", s); }
fn read(o: &Out) {
    sink_a(&o.inner.a);
    sink_b(&o.inner.b);
}
pub fn run() {
    let i = In { a: made(), b: String::from("y") };
    read(&Out { inner: &i });
}
`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got struct {
				Ops struct {
					Rows []struct {
						Callee    []struct{ Name string }
						Arguments []struct {
							Op struct {
								Origins struct {
									Complete bool
									Rows     []struct {
										Kind string
										At   struct{ Place string }
									}
								}
							}
						}
					}
				}
			}
			askGQL(t.Context(), t, languageReader(t, tt.language, tt.files), newSession(t),
				`{ ops(op: [Call]) { rows(first: 100) { callee { name } arguments { op { origins { complete rows { kind at { place } } } } } } } }`, &got)
			asked := 0
			for _, r := range got.Ops.Rows {
				if len(r.Callee) != 1 || !strings.Contains(strings.ToLower(r.Callee[0].Name), "sink") {
					continue
				}
				asked++
				for _, a := range r.Arguments {
					for _, o := range a.Op.Origins.Rows {
						require.NotEqual(t, "Allocation", o.Kind, "%s: the object the field is in, made at %s", r.Callee[0].Name, o.At.Place)
					}
				}
			}
			require.Equal(t, 2, asked)
		})
	}
}
