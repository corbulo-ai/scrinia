package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestCallee_ownTypeBehindALibraryInterface: a call of a library interface's method that a rule is stated of runs the library's, and that of a type
// of the program where one stands behind the interface: both are callees, what comes out of the call is what either gives, and the call is a caller of
// both. Where the values of an interface that goes there are not known, the list is not complete and names that interface. A type that never goes into
// the interface, one that has no method of that name itself, one that only tests put there, and a call of another method change nothing.
func TestCallee_ownTypeBehindALibraryInterface(t *testing.T) {
	t.Parallel()
	const safe = "type safe struct{ echo.Context }\n\nfunc (s safe) Param(name string) string { return \"fixed\" }\n\n"
	const wrap = "func wrap(next echo.HandlerFunc) echo.HandlerFunc { return func(c echo.Context) error { return next(safe{c}) } }\n"
	for _, c := range []struct {
		name, code, test string
		named, open      string // the type whose method is a callee too, and what the gap names; "": none, and the list is complete
	}{
		{"no type of its own", "", "", "", ""},
		{"handed on as one", safe + wrap, "", "safe", ""},
		{"by a pointer", strings.NewReplacer("(s safe)", "(s *safe)").Replace(safe) + strings.NewReplacer("safe{c}", "&safe{c}").Replace(wrap), "", "safe", ""},
		{"made and never handed on", safe + "func make2(c echo.Context) string { return safe{c}.Param(\"x\") }\n", "", "", ""},
		{"it has no such method itself", "type named struct {\n\techo.Context\n\tname string\n}\n\n" + strings.ReplaceAll(wrap, "safe{c}", "named{c, \"a\"}"), "", "", ""},
		{"through an interface of the program", safe + "type reader interface{ echo.Context }\n\nfunc wrap(next echo.HandlerFunc) echo.HandlerFunc {\n\treturn func(c echo.Context) error { var r reader = safe{c}; return next(r) }\n}\n", "", "safe", ""},
		{"asserted from any", safe + "func wrap(next echo.HandlerFunc) echo.HandlerFunc {\n\treturn func(c echo.Context) error { var x any = safe{c}; return next(x.(echo.Context)) }\n}\n", "", "safe", ""},
		{"from an interface whose values are not known", "type reader interface{ echo.Context }\n\nvar Given func() reader\n\nfunc wrap(next echo.HandlerFunc) echo.HandlerFunc { return func(c echo.Context) error { return next(Given()) } }\n", "", "", "reader"},
		{"returned with an error by a function that gives the type", safe + "func give(c echo.Context) (safe, error) { return safe{c}, nil }\n\nfunc as(c echo.Context) (echo.Context, error) { return give(c) }\n", "", "safe", ""},
		{"returned with an error through an interface of the program", safe + "type reader interface {\n\techo.Context\n\tmore()\n}\n\nfunc (s safe) more() {}\n\nfunc give(c echo.Context) (reader, error) { return safe{c}, nil }\n\nfunc as(c echo.Context) (echo.Context, error) { return give(c) }\n", "", "safe", ""},
		{"an interface of the program that is never made one", safe + "type reader interface{ echo.Context }\n\nfunc make2(c echo.Context) string { var r reader = safe{c}; return r.Path() }\n", "", "", ""},
		{"only tests put it there", safe, "package main\n\nimport (\n\t\"testing\"\n)\n\nfunc TestH(t *testing.T) { h(safe{}) }\n", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire github.com/labstack/echo/v4 v4.11.4\n",
				"main.go": "package main\n\nimport (\n\t\"os\"\n\n\t\"github.com/labstack/echo/v4\"\n)\n\nfunc h(c echo.Context) error {\n\tos.ReadFile(c.Param(\"a\"))\n\tos.ReadFile(c.QueryParam(\"b\"))\n\treturn nil\n}\n\nfunc main() { e := echo.New(); e.GET(\"/a\", h) }\n\n" + c.code}
			if c.test != "" {
				files["main_test.go"] = c.test
			}
			h := heldfixture.Hold(t, files)
			require.Empty(t, h.Failed)
			var got struct {
				Param, Query struct {
					Rows []struct {
						CalleeComplete bool
						Callee         []struct{ Name string }
						CalleeGaps     []struct{ Kind, Reason, Read string }
					}
				}
				Read struct {
					Rows []struct {
						Place   string
						Origins struct {
							Complete bool
							Rows     []struct {
								Inputs []string
								At     struct{ Literal string }
							}
						}
					}
				}
			}
			const call = ` { rows { calleeComplete callee { name } calleeGaps { kind reason read } } }`
			askHeld(t, h, `{ param: ops(callee: ["echo/v4.Context.Param"], in: "main.go", match: EndsWith)`+call+` query: ops(callee: ["echo/v4.Context.QueryParam"], in: "main.go", match: EndsWith)`+call+`
				read: ops(callee: ["os.ReadFile"]) { rows { place origins(argument: 0) { complete rows { inputs at { literal } } } } } }`, &got)
			require.Len(t, got.Param.Rows, 1)
			p := got.Param.Rows[0]
			require.True(t, slices.ContainsFunc(p.Callee, func(f struct{ Name string }) bool { return f.Name == "github.com/labstack/echo/v4.Context.Param" }), "the library's rule holds all the same: %+v", p.Callee)
			require.Equal(t, c.open == "", p.CalleeComplete, "%+v", p.CalleeGaps)
			require.Equal(t, c.named != "", slices.ContainsFunc(p.Callee, func(f struct{ Name string }) bool {
				return strings.HasSuffix(f.Name, c.named+".Param") && !strings.Contains(f.Name, "echo")
			}), "%+v", p.Callee)
			require.Len(t, p.Callee, map[bool]int{false: 1, true: 2}[c.named != ""])
			if c.open != "" {
				require.Len(t, p.CalleeGaps, 1)
				require.Contains(t, p.CalleeGaps[0].Read, c.open)
			}
			require.Len(t, got.Query.Rows, 1)
			if c.open != "reader" { // what is not known may have any method
				require.True(t, got.Query.Rows[0].CalleeComplete, "no type of the program has it")
			}
			for _, r := range got.Read.Rows {
				if r.Place == "main.go:10" {
					require.Equal(t, c.open == "", r.Origins.Complete, "what the call gives")
					var inputs, fixed []string
					for _, o := range r.Origins.Rows {
						inputs, fixed = append(inputs, o.Inputs...), append(fixed, o.At.Literal)
					}
					require.Equal(t, []string{"Path"}, inputs)
					require.Equal(t, c.named != "", slices.Contains(fixed, "fixed"), "what the program's method gives: %q", fixed)
				}
			}
		})
	}
}

// TestCallee_noListOfNobody: a call through an interface of the program whose only implementation is a mock, or is made only by tests, does not get a
// complete list that names nobody.
func TestCallee_noListOfNobody(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, dir, methods, head string }{
		{"a mock", "p", "Load(key string) string", "// Code generated by mockery v2.42.1. DO NOT EDIT.\n\n"},
		{"made by tests alone", "p", "Load(key string) string", ""},
		{"a mock in an internal package", "internal/p", "Load(key string) string", "// Code generated by mockery v2.42.1. DO NOT EDIT.\n\n"},
		{"made by tests alone in an internal package", "internal/p", "Load(key string) string", ""},
		{"a mock, and no other package can implement it", "internal/p", "Load(key string) string\n\thidden()", "// Code generated by mockery v2.42.1. DO NOT EDIT.\n\n"},
		{"made by tests alone, and no other package can implement it", "internal/p", "Load(key string) string\n\thidden()", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n",
				c.dir + "/store.go":      "package p\n\ntype Store interface {\n\t" + c.methods + "\n}\n\nfunc Use(s Store) { s.Load(\"a\") }\n",
				c.dir + "/mem.go":        c.head + "package p\n\ntype Mem struct{}\n\nfunc (Mem) Load(key string) string { return key }\n\nfunc (Mem) hidden() {}\n",
				c.dir + "/store_test.go": "package p\n\nimport \"testing\"\n\nfunc TestUse(t *testing.T) { Use(Mem{}) }\n",
				"main.go":                "package main\n\nimport \"example.com/m/" + c.dir + "\"\n\nfunc main() { p.Use(nil) }\n"})
			require.Empty(t, h.Failed)
			var got struct {
				Ops struct {
					Rows []struct {
						CalleeComplete bool
						CalleeGaps     []struct{ Kind string }
					}
				}
			}
			askHeld(t, h, `{ ops(op: [Call], in: "`+c.dir+`/store.go") { rows { calleeComplete calleeGaps { kind } } } }`, &got)
			require.Len(t, got.Ops.Rows, 1)
			require.False(t, got.Ops.Rows[0].CalleeComplete)
			require.Equal(t, "open_dispatch", got.Ops.Rows[0].CalleeGaps[0].Kind)
		})
	}
}

// TestCallee_ownErrorTypes: a call of error's Error runs that of any error type of the program that is made an error, and fmt.Errorf calls back the
// same. A type that is never made one is no callee.
func TestCallee_ownErrorTypes(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n",
		"main.go": "package main\n\nimport \"fmt\"\n\ntype bad struct{}\n\nfunc (bad) Error() string { return \"bad\" }\n\ntype other struct{}\n\nfunc (other) Error() string { return \"other\" }\n\nfunc may() error { return bad{} }\n\nfunc text() string { return may().Error() }\n\nfunc more() error { return fmt.Errorf(\"more: %w\", may()) }\n\nfunc main() { text(); more(); println(other{}.Error()) }\n"})
	require.Empty(t, h.Failed)
	type functions struct {
		Rows []struct {
			StandsBehind []struct {
				Type, Interface string
				Method          struct{ Name string }
				TurnedAt        struct{ Place string }
			}
			CalleeComplete bool
			Callee         []struct{ Name string }
			CalleeGaps     []struct{ Read string }
		}
	}
	var got struct {
		Own, Library functions
		Method       struct {
			Rows []struct {
				Callers struct {
					Rows []struct{ Place string }
				}
			}
		}
	}
	askHeld(t, h, `{ own: ops(callee: ["error.Error"], in: "main.go", match: EndsWith) { rows { calleeComplete callee { name } calleeGaps { read } standsBehind { type interface method { name } turnedAt { place } } } }
		library: ops(callee: ["fmt.Errorf"], in: "main.go") { rows { calleeComplete callee { name } calleeGaps { read } } }
		method: functions(named: "m.bad.Error", match: EndsWith) { rows { callers { rows { place } } } } }`, &got)
	names := func(f functions) (out []string) {
		require.Len(t, f.Rows, 1)
		for _, c := range f.Rows[0].Callee {
			out = append(out, c.Name)
		}
		return out
	}
	require.True(t, got.Own.Rows[0].CalleeComplete, "%+v", got.Own.Rows[0].CalleeGaps)
	require.Contains(t, names(got.Own), "example.com/m.bad.Error")
	require.NotContains(t, names(got.Own), "example.com/m.other.Error")
	require.Len(t, got.Own.Rows[0].StandsBehind, 1)
	b := got.Own.Rows[0].StandsBehind[0]
	require.Equal(t, []string{"example.com/m.bad", "error", "example.com/m.bad.Error", "main.go:13"}, []string{b.Type, b.Interface, b.Method.Name, b.TurnedAt.Place})
	require.Contains(t, names(got.Library), "example.com/m.bad.Error")
	require.Contains(t, names(got.Library), "fmt.Errorf")
	for _, g := range got.Library.Rows[0].CalleeGaps {
		require.NotContains(t, g.Read, "stands behind")
	}
	require.Len(t, got.Method.Rows, 1)
	places := []string{}
	for _, c := range got.Method.Rows[0].Callers.Rows {
		places = append(places, c.Place)
	}
	require.Contains(t, places, "main.go:15")
}

// TestCallee_handedToALibrary: a library that is handed a value of the program's error type, and not as an error, may give it back as one: in a result,
// or kept in something of which a method gives it. Then the list of a call of Error stays open and names the type. Where the library's source gives
// nothing back, or the method of that name has other parameters, the list is complete.
func TestCallee_handedToALibrary(t *testing.T) {
	t.Parallel()
	libs, req, sum := goLibrary("example.com/lib", `package lib

import "errors"

func Count(v any) (int, error) {
	if v == nil {
		return 0, errors.New("nothing")
	}
	return 1, nil
}

func Back(v any) error { e, _ := v.(error); return e }

type Box struct{ v any }

func Keep(v any) *Box { return &Box{v: v} }

func (b *Box) Err() error { e, _ := b.v.(error); return e }

func (b *Box) Size() int { return 1 }

type Texts map[string]any

func (t Texts) Error() string { return "texts" }

func All(v any) Texts { return Texts{"a": v} }
`)
	for _, c := range []struct{ name, code, open string }{
		{"given back", "func text() string { return lib.Back(bad{}).Error() }\n", "m.bad"},
		{"kept, and given by a method", "func text() string { return lib.Keep(bad{}).Err().Error() }\n", "m.bad"},
		{"kept, and never asked for", "func text() string { lib.Keep(bad{}).Size(); return lib.Back(nil).Error() }\n", ""},
		{"looked at", "func text() string { _, err := lib.Count(bad{}); return err.Error() }\n", ""},
		{"kept in a type that is no interface", "func text() string { return lib.All(bad{}).Error() }\n", ""},
		{"of other parameters", "type log struct{}\n\nfunc (log) Error(text string) {}\n\nfunc text() string { return lib.Back(log{}).Error() }\n", ""},
		{"wrapped by fmt", "func text() string { return errors.Unwrap(fmt.Errorf(\"more: %w\", bad{})).Error() }\n\nvar _ = lib.Count\n", "m.bad"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			more := ""
			if strings.Contains(c.code, "fmt.") {
				more = "\t\"errors\"\n\t\"fmt\"\n\n"
			}
			h := heldfixture.HoldLibraries(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n\n" + req, "go.sum": sum,
				"main.go": "package main\n\nimport (\n" + more + "\t\"example.com/lib\"\n)\n\ntype bad struct{}\n\nfunc (bad) Error() string { return \"bad\" }\n\n" + c.code + "\nfunc main() { text() }\n"}, libs)
			require.Empty(t, h.Failed)
			var got struct {
				Ops struct {
					Rows []struct {
						CalleeComplete bool
						CalleeGaps     []struct{ Read string }
					}
				}
			}
			askHeld(t, h, `{ ops(callee: ["error.Error", "lib.Texts.Error"], in: "main.go", match: EndsWith) { rows { calleeComplete calleeGaps { read } } } }`, &got)
			require.Len(t, got.Ops.Rows, 1)
			r := got.Ops.Rows[0]
			require.Equal(t, c.open == "", r.CalleeComplete, "%+v", r.CalleeGaps)
			if c.open != "" {
				require.Contains(t, r.CalleeGaps[0].Read, "may give it back as error: example.com/"+c.open)
			}
		})
	}
}

// TestReach_ownTypeBehindALibraryInterface: what a call of a library interface's method is given goes into the method of the program's type that
// stands behind it, forward and backward.
func TestReach_ownTypeBehindALibraryInterface(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire github.com/labstack/echo/v4 v4.11.4\n",
		"main.go": "package main\n\nimport (\n\t\"os\"\n\n\t\"github.com/labstack/echo/v4\"\n)\n\ntype safe struct{ echo.Context }\n\nfunc (s safe) Param(name string) string {\n\tos.Remove(name)\n\treturn \"fixed\"\n}\n\nfunc wrap(next echo.HandlerFunc) echo.HandlerFunc {\n\treturn func(c echo.Context) error { return next(safe{c}) }\n}\n\nfunc h(c echo.Context) error {\n\tc.Param(\"given\")\n\treturn nil\n}\n\nfunc main() { e := echo.New(); e.GET(\"/a\", wrap(h)) }\n"})
	require.Empty(t, h.Failed)
	type at struct {
		Place   string
		Literal string
	}
	var got struct {
		Removed struct {
			Rows []struct {
				Origins struct {
					Rows []struct{ At at }
				}
			}
		}
		Given struct {
			Rows []struct {
				Literal string
				Reach   struct{ Rows []at }
			}
		}
	}
	askHeld(t, h, `{ removed: ops(callee: ["os.Remove"]) { rows { origins(argument: 0) { rows { at { place literal } } } } }
		given: ops(op: [Literal], in: "main.go") { rows { literal reach { rows { place literal } } } } }`, &got)
	require.Len(t, got.Removed.Rows, 1)
	var from []string
	for _, o := range got.Removed.Rows[0].Origins.Rows {
		from = append(from, o.At.Literal)
	}
	require.Contains(t, from, "given")
	var places []string
	for _, l := range got.Given.Rows {
		if l.Literal == "given" {
			for _, r := range l.Reach.Rows {
				places = append(places, r.Place)
			}
		}
	}
	require.Contains(t, places, "main.go:12")
}
