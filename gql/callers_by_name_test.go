package gql_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCallers_openByName: the callers of a function name each call of its name that has no known callee, as it may run it, in
// each language that has such calls; a call of another name, and one of that name in another language, are not named.
func TestCallers_openByName(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"s.rb": "class S\n  def execute(x = nil) = 1\n  def other = 1\nend\ndef go(service) = service.execute(1)\n" +
			"def sure = S.new.execute\ndef unlike(service) = service.executes\n",
		"s.py": "class S:\n    def execute(self, x=None):\n        return 1\n\n    def other(self):\n        return 1\n\n\n" +
			"def go(service):\n    return service.execute(1)\n\n\ndef sure():\n    return S().execute()\n\n\ndef unlike(service):\n    return service.executes()\n",
		"S.java": "class S {\n  int execute() { return 1; }\n  int other() { return 1; }\n  static int go(lib.Gone service) { return service.execute(); }\n" +
			"  static int sure() { return new S().execute(); }\n}\n",
	}
	for language, want := range map[string]struct{ file, open, sure string }{
		"ruby": {"s.rb", "s.rb:5", "s.rb:6"}, "python": {"s.py", "s.py:10", "s.py:14"}, "java": {"S.java", "S.java:4", "S.java:5"},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			program := map[string]string{want.file: files[want.file]}
			if language == "ruby" {
				program["s.py"] = files["s.py"] // the same names in another language
			}
			var res struct {
				Functions struct {
					Rows []struct {
						Name    string
						Callers struct {
							Complete bool
							Rows     []struct{ Place string }
							Gaps     []struct{ Reason, Place string }
						}
					}
				}
			}
			askGQL(t.Context(), t, languageReader(t, language, program), newSession(t), `{ functions(in: "`+want.file+
				`", synthetic: false) { rows { name callers { complete rows { place } gaps { reason place } } } } }`, &res)
			named := map[string][]string{}
			for _, f := range res.Functions.Rows {
				key := f.Name[len(f.Name)-min(len(f.Name), 9):]
				named[key] = []string{}
				for _, g := range f.Callers.Gaps {
					if g.Reason == "MissingType" {
						named[key] = append(named[key], g.Place)
					}
				}
				if key == "S.execute" {
					require.False(t, f.Callers.Complete)
					require.Len(t, f.Callers.Rows, 1)
					require.Equal(t, want.sure, f.Callers.Rows[0].Place)
				}
			}
			require.Equal(t, []string{want.open}, named["S.execute"])
			for name, places := range named {
				if name != "S.execute" {
					require.Empty(t, places, name)
				}
			}
		})
	}
}

// TestCallers_openByNameArguments: a call that passes fewer arguments than the function requires can't run it, unless it
// spreads a value; of many, a text names the ones whose files share the function's words first.
func TestCallers_openByNameArguments(t *testing.T) {
	t.Parallel()
	many := ""
	for i := range 15 {
		many += fmt.Sprintf("def many%d(x) = x.execute(%d)\n", i, i)
	}
	h := languageReader(t, "ruby", map[string]string{
		"ci/create_order.rb":    "class CreateOrder\n  def execute(source, extra = nil, keep: false) = 1\nend\nclass Sum\n  def total = 1\n  def total2(a, b:) = 1\nend\n",
		"a/few.rb":              "def none(x) = x.execute\ndef block(x) = x.execute { 1 }\ndef spread(x, *all) = x.execute(*all)\ndef keyword(x) = x.execute(keep: true)\n",
		"a/many.rb":             many,
		"graph/create/order.rb": "def near(x) = x.execute(1, keep: true)\n",
	})
	var res struct {
		Function struct {
			Function struct {
				Callers struct {
					Gaps []struct{ Reason, Place, Read string }
				}
			}
		}
	}
	askGQL(t.Context(), t, h, newSession(t), `{ function(name: "CreateOrder.execute") { function { callers { gaps { reason place read } } } } }`, &res)
	var places []string
	var first string
	for _, g := range res.Function.Function.Callers.Gaps {
		if g.Reason == "MissingType" {
			if places == nil {
				first = g.Read
			}
			places = append(places, g.Place)
		}
	}
	require.Len(t, places, 18)
	require.Equal(t, "graph/create/order.rb:1", places[0])
	require.Contains(t, places, "a/few.rb:3", "spread")
	require.Contains(t, places, "a/few.rb:4", "a keyword argument counts, as it may be a hash")
	require.NotContains(t, places, "a/few.rb:1")
	require.NotContains(t, places, "a/few.rb:2")
	require.Contains(t, first, "Next by the names in their paths: a/")
	require.Contains(t, first, `ops(op: [OpaqueCall], callee: ["execute"], language: "Ruby")`)
}
