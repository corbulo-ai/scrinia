package jsonfile

import (
	"encoding/json"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// FuzzParse: the reader takes no text encoding/json does not, and every member it gives is where it says, inside the
// member holding it.
func FuzzParse(f *testing.F) {
	for _, s := range []string{`{"a":[1,"b",null,true,{"c":1e400}]}`, `{"a":1,"a":2}`, "\ufeff{}", `[[[[`, `"\ud800"`, `{"a":1}{`, ``} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, content []byte) {
		root, err := Parse(content, lastKey)
		if err != nil {
			return
		}
		if !json.Valid(content) {
			t.Fatalf("read %q, which is no JSON", content)
		}
		var inside func(n *lang.DataNode)
		inside = func(n *lang.DataNode) {
			for _, m := range n.Members {
				if m.Site.Start < n.Site.Start || m.Site.End > n.Site.End || m.Site.Start >= m.Site.End {
					t.Fatalf("a member at %v of one at %v in %q", m.Site, n.Site, content)
				}
				inside(m)
			}
		}
		inside(root)
	})
}
