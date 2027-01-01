package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestLineBreakInAName: a file with a line break in its name is read, and so are the files beside it.
func TestLineBreakInAName(t *testing.T) {
	t.Parallel()
	for language, files := range map[string]map[string]string{
		"java":       {"A.java": "class A { void one() {} }\n", "x\nB.java": "class B { void two() {} }\n"},
		"ruby":       {"a.rb": "def one\nend\n", "x\nb.rb": "def two\nend\n"},
		"python":     {"a.py": "def one(): pass\n", "x\nb.py": "def two(): pass\n"},
		"go":         {"go.mod": "module m\n\ngo 1.22\n", "a.go": "package m\n\nfunc one() {}\n", "x\nb.go": "package m\n\nfunc two() {}\n"},
		"typescript": {"package.json": `{"name": "m"}`, "a.ts": "export function one() {}\n", "x\nb.ts": "export function two() {}\n"},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			by := heldfixture.Hold
			switch language {
			case "java":
				by = heldfixture.HoldJava
			case "ruby":
				by = heldfixture.HoldRuby
			}
			h := by(t, files)
			require.Empty(t, h.Failed)
			for _, name := range []string{"one", "two"} {
				var got struct {
					Functions gqlRows[struct{ Name string }]
				}
				askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(named: "`+name+`", synthetic: false) { total rows { name } } }`, &got)
				require.NotEmpty(t, got.Functions.Rows, name)
			}
		})
	}
}
