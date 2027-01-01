package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestHints_noCallerAndYetRun: the code of a file outside its functions has no caller, and the list says that it is all. It runs when the file is
// loaded, so an answer that doesn't ask for the entry is told of it, once. Where the entry is asked, or a list has a gap or a row, nothing is said.
func TestHints_noCallerAndYetRun(t *testing.T) {
	t.Parallel()
	for _, p := range []struct {
		name, file string
		hold       func(testing.TB, map[string]string) *heldfixture.Held
		files      map[string]string
	}{
		{"ruby", "b.rb", heldfixture.HoldRuby, map[string]string{"b.rb": "puts 1\n", "c.rb": "require_relative 'b'\ndef f = 1\nf\n"}},
		{"python", "b.py", heldfixture.Hold, map[string]string{"b.py": "print(1)\n", "c.py": "import b\n\ndef f():\n    return 1\n\nf()\n"}},
		{"javascript", "b.js", heldfixture.Hold, map[string]string{"package.json": `{"name": "x", "version": "1.0.0"}`, "b.js": "console.log(1)\n", "c.js": "require('./b')\nfunction f() { return 1 }\nf()\n"}},
	} {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			h := p.hold(t, p.files)
			require.Empty(t, h.Failed)
			cfg := gql.Config{Reader: h.Reader, Session: newSession(t)}
			said := func(doc string) (out []string) {
				hints, _ := hinted(t, cfg, doc)
				for _, x := range hints {
					if strings.Contains(x, "`entry`") {
						out = append(out, x)
					}
				}
				return out
			}
			got := said(`{ functions(in: "` + p.file + `") { total complete rows { name callers { total complete } } } }`)
			require.Len(t, got, 1)
			assert.Contains(t, got[0], "functions.rows.callers: 1 of 1 have none, and no call is missing")
			assert.Empty(t, said(`{ functions(in: "`+p.file+`") { total complete rows { name entry callers { total complete } } } }`), "the entry is asked")
			assert.Empty(t, said(`{ functions(named: "f", match: EndsWith) { total complete rows { name callers { total complete } } } }`), "it has a caller")
			assert.Empty(t, said(`{ functions(in: "`+p.file+`") { total complete rows { name callers { total } } } }`), "whether it is all isn't asked")
		})
	}
}
