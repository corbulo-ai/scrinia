package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOrigins_putInto: where a collection comes from is where what is put into it comes from, and so it is for an object that a library makes
// of what it is given, and for what is read out of it again. Each line that calls sink says what the answer to it is: "a", the parameter is
// there; "gap", the answer says that it is not whole. Neither the value nor a gap would be an answer that is wrong and looks whole.
func TestOrigins_putInto(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		language, file string
		others         map[string]string
		src            string
	}{
		"typescript": {"typescript", "m.ts", map[string]string{"package.json": "{}", "tsconfig.json": storeLayers["typescript"]["tsconfig.json"]}, `export function sink(x: any) {}
function look(x: any) { return x[0]; }
function fill(x: string[], y: string) { x.push(y); }
export function f(a: string) {
  sink(new URL(a).href); // a
  const u = new URL(a); sink(u.hostname); // a
  const v = new URL("http://h"); v.pathname = a; sink(v.href); // gap
  const v2 = new URL("http://h"); v2.searchParams.set("x", a); sink(v2.href); // gap
  sink(new Error(a).message); // a
  sink(new Error("x").message); // other
  sink(new Error(a)); // a
  sink(new Error("x", { cause: a }).cause); // a
  sink(new Error("x", { cause: a }).message); // other
  const o = { cause: a }; sink(new Error("x", o).cause); // gap
  sink(new CustomEvent("x", { detail: a }).detail); // a
  sink(new Request(a).url); // a
  sink([a]); // a
  const l: string[] = []; l.push(a); sink(l); // a
  const n = ["x"]; look(n); sink(n); // other
  const m: string[] = []; fill(m, a); sink(m); // gap
  const h = new Headers(); h.set("x", a); sink(h); // a
  const s = new Set<string>(); s.add(a); sink(s); // a
  sink(new Map([["x", "y"]])); // other
}
`},
		"java": {"java", "M.java", nil, `import java.io.*;
import java.util.*;
class M {
  static void sink(Object x) {}
  void f(String a) throws Exception {
    sink(List.of("ls", a)); // a
    sink(Arrays.asList("ls", a)); // a
    List<String> l = new ArrayList<>(); l.add(a); sink(l); // a
    Map<String, String> m = new HashMap<>(); m.put("x", a); sink(m); // a
    sink(List.of("ls")); // other
    sink(new StringReader(a)); // gap
    sink(new ArrayList<>(List.of(a))); // gap
  }
}
`},
		"python": {"python", "m.py", nil, `def sink(x):
    pass


def f(a):
    sink({"x": a})  # a
    l = []; l.append(a); sink(l)  # a
    d = {}; d.update(x=a); sink(d["x"])  # a
    e = {"y": "z"}; e.update({"w": 1}, x=a); sink(e)  # a
    s = set(); s.add(a); sink(s)  # a
    sink(["x"])  # other
`},
		"ruby": {"ruby", "m.rb", nil, `def sink(x)
end

def f(a)
  sink({ x: a }) # a
  l = []; l << a; sink(l) # a
  sink(["x"]) # other
end
`},
		"go": {"go", "m.go", map[string]string{"go.mod": "module m\n\ngo 1.25\n"}, `package m

import (
	"bytes"
	"net/http"
)

func sink(x any) {}

func F(a string) {
	sink([]string{"ls", a}) // a
	m := map[string]string{}
	m["x"] = a
	sink(m) // a
	h := http.Header{}
	h.Set("x", a)
	sink(h) // a
	var b bytes.Buffer
	b.WriteString(a)
	sink(b.Bytes()) // gap
	sink([]string{"ls"}) // other
}
`},
		"rust": {"rust", "src/lib.rs", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"}, `pub fn sink<T>(_x: T) {}
pub fn f(a: &str) {
    sink(vec![a]); // a
    let mut v = Vec::new(); v.push(a); sink(v); // a
}
pub fn g(n: usize) {
    sink(std::cmp::Reverse(n).0); // a
    sink(std::ops::Range { start: n, end: 3 }.start); // a
    sink(std::ops::Range { start: n, end: 3 }.end); // other
    let r = std::num::Wrapping(n); sink(r.0); // a
}
`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{tt.file: tt.src}
			for n, text := range tt.others {
				files[n] = text
			}
			var got struct {
				Ops struct {
					Rows []struct {
						Place     string
						Callee    []struct{ Name string }
						Arguments []struct {
							Op struct {
								Origins struct {
									Complete bool
									Rows     []struct{ At struct{ Op string } }
								}
							}
						}
					}
				}
			}
			askGQL(t.Context(), t, languageReader(t, tt.language, files), newSession(t),
				`{ ops(op: [Call]) { rows(first: 200) { place callee { name } arguments { op { origins { complete rows { at { op } } } } } } } }`, &got)
			said, want := map[string]string{}, map[string]string{}
			for _, line := range strings.Split(tt.src, "\n") {
				for _, mark := range []string{"// ", "# "} {
					if _, says, ok := strings.Cut(line, mark); ok && strings.Contains(line, "sink(") {
						want[strings.TrimSpace(line)] = says
					}
				}
			}
			for _, r := range got.Ops.Rows {
				line := strings.TrimSpace(lineOf(t, files, r.Place))
				if len(r.Callee) != 1 || !strings.Contains(r.Callee[0].Name, "sink") || want[line] == "" {
					continue
				}
				o := r.Arguments[len(r.Arguments)-1].Op.Origins
				said[line] = "other"
				if !o.Complete {
					said[line] = "gap"
				}
				for _, x := range o.Rows {
					if x.At.Op == "Param" {
						said[line] = "a"
					}
				}
			}
			require.Equal(t, want, said)
		})
	}
}
