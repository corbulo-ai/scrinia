package memgraph_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	irun "github.com/corbulo-ai/scrinia/internal/run"
)

// TestKeyedStarts_lookupNotScan: a find whose start predicate names callee keys — the held attribute callee
// (detect's lock and release finds), a link edge to a callable whose key a pattern matches (detect.LinkedCalls),
// an operand of a call so keyed (detect.OperandsAt), a link edge to a declaration by its key (a library declaration's
// callers), a declaration by its key — tests its predicate only at the nodes the key indexes name,
// and answers what testing every node of the generation answers: the same calls and the same breaks (the callee
// find's break at the call through a function parameter, whose callee set is open). Before, every node was tested.
func TestKeyedStarts_lookupNotScan(t *testing.T) {
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "held", "keyed-starts.txtar"))
	require.Empty(t, h.Failed, "the fixture's units index whole")
	ctx := context.Background()
	linked := func(re string) map[string]any {
		return map[string]any{"ops": []string{"Call"}, "has": []any{map[string]any{"family": "link", "adj": "out",
			"to": map[string]any{"name": map[string]any{"of": "callable", "match": "regex", "text": re}}}}}
	}
	finds := []struct {
		name    string
		kind    query.NodeKind
		when    map[string]any
		results int
		breaks  bool
	}{
		{"callee", query.NodeValue, map[string]any{"ops": []string{"Call"}, "callee": []string{"sync.Mutex.Lock"}}, 2, true},
		{"linked-literals", query.NodeValue, linked(`^(sync\.Mutex\.Lock|strings\.HasPrefix)$`), 3, false},
		{"linked-pattern", query.NodeValue, linked(`^(strings\.(Has|Trim)[A-Za-z]*)$`), 2, false},
		{"operand", query.NodeValue, map[string]any{"has": []any{map[string]any{"family": "operand", "adj": "out", "edge": map[string]any{"slot": []int{3}},
			"to": map[string]any{"ops": []string{"Call"}, "callee": []string{"strings.HasPrefix"}}}}}, 1, false},
		// the callers of a library declaration: the calls whose link reaches it, by its key; and the declaration itself
		// (an external callable: a find names its kind callable)
		{"linked-decl", query.NodeValue, map[string]any{"has": []any{map[string]any{"family": "link", "adj": "out",
			"to": map[string]any{"decl": []string{"sync.Mutex.Lock"}}}}}, 2, false},
		{"declaration", query.NodeCallable, map[string]any{"decl": []string{"sync.Mutex.Lock"}}, 1, false},
	}
	for _, f := range finds {
		t.Run(f.name, func(t *testing.T) {
			ask := func(name string) (*query.Section, int64) {
				p := irun.NewProfile(func() time.Time { return time.Time{} }) // the count alone is read
				h.Graph.UseProfile(p)
				defer h.Graph.UseProfile(nil)
				text, err := json.Marshal(map[string]any{"name": name, "ask": "find",
					"start": map[string]any{"kinds": []string{string(f.kind)}, "when": f.when}})
				require.NoError(t, err)
				s, err := h.Reader.Run(ctx, query.Written{Text: text})
				require.NoError(t, err)
				var tested int64
				for _, l := range p.Lines(model.StageInvalid, "") {
					if strings.HasSuffix(l.Label, "start nodes tested") {
						tested += l.N
					}
				}
				s.Query = query.Query{} // the two asks differ by name alone
				return s, tested
			}
			keyed, keyedTested := ask("test-keyed-" + f.name)
			restore := memgraph.ScanEveryStart()
			scanned, scanTested := ask("test-scanned-" + f.name)
			restore()

			require.Len(t, keyed.Result, f.results)
			require.Equal(t, f.breaks, len(keyed.Breaks) > 0, "breaks of the find")
			require.Equal(t, scanned, keyed, "the keyed find answers what the scan answers, breaks included")
			require.Positive(t, scanTested)
			require.Positive(t, keyedTested, "the keyed find tests its candidates")
			// the candidates are the answer's calls and those it breaks at, and at most the other calls a key or a
			// call's operand names: never the generation
			require.LessOrEqual(t, keyedTested, int64(f.results+len(keyed.Breaks)+2),
				"nodes tested by the keyed find (%d nodes tested by the scan)", scanTested)
		})
	}
}
