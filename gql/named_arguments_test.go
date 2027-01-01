package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// A function given by the name of a parameter that no position binds (after the *) is called where that parameter is, and nowhere else. One that
// goes into *args or **kwargs may be called by whoever takes it from there.
func TestNamedArguments(t *testing.T) {
	const given = "def given(s):\n    return s\ndef other(s):\n    return s\n"
	for name, c := range map[string]struct {
		body         string
		given, other []string // the places of its callers; nil: not all known, and none named
	}{
		"by name":                  {"def run(x, *, f):\n    return f(x)\nrun(1, f=given)\n", []string{"app/m.py:6"}, []string{}},
		"with a default":           {"def run(x, *, f=None):\n    return f(x)\nrun(1, f=given)\nrun(2)\n", []string{"app/m.py:6"}, []string{}},
		"after the gathered":       {"def run(x, *a, f=None):\n    return f(x)\nrun(1, 2, 3, f=given)\n", []string{"app/m.py:6"}, []string{}},
		"called further in":        {"def run(x, *, f=None):\n    def g(s):\n        return f(s)\n    return g(x)\nrun(1, f=given if run else None)\n", []string{"app/m.py:7"}, []string{}},
		"two parameters":           {"def run(x, *, f=None, k=None):\n    return f(x)\nrun(1, k=other)\nrun(1, f=given)\n", []string{"app/m.py:6"}, []string{}},
		"gathered by position":     {"def run(x, *fs):\n    return 1\nrun(1, given)\n", nil, []string{}},
		"gathered by name":         {"def run(x, **kw):\n    return 1\nrun(1, f=given)\n", nil, []string{}},
		"a parameter with a place": {"def run(x, f=None, **kw):\n    return f(x)\nrun(1, f=given)\n", []string{"app/m.py:6"}, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := heldfixture.Hold(t, map[string]string{"app/__init__.py": "", "app/m.py": given + c.body})
			for of, want := range map[string][]string{"given": c.given, "other": c.other} {
				var v struct {
					Functions struct {
						Rows []struct {
							Callers struct {
								Complete bool
								Rows     []struct{ Place string }
							}
						}
					}
				}
				askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(named: "app.m.`+of+`") { rows { callers { complete rows { place } } } } }`, &v)
				require.Len(t, v.Functions.Rows, 1)
				got := []string{}
				for _, r := range v.Functions.Rows[0].Callers.Rows {
					got = append(got, r.Place)
				}
				require.Equal(t, want != nil, v.Functions.Rows[0].Callers.Complete, of)
				require.ElementsMatch(t, want, got, of)
			}
		})
	}
}
