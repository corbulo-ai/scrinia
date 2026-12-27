package context

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func cellEndpoint(e c.Endpoint) string {
	text := "recv"
	if e.Kind != model.PositionReceiver {
		text = fmt.Sprintf("%s %d", map[model.PositionKind]string{model.PositionArg: "arg", model.PositionResult: "res"}[e.Kind], e.Index)
	}
	if e.Field != "" {
		text += "[" + e.Field + "]"
	}
	return text
}

// cellRuleText prints a rule's value relations, its sourceless writes and what it passes a callback, in the oracle
// file's form.
func cellRuleText(s *c.Summary) string {
	var out []string
	for _, f := range s.Flows {
		out = append(out, cellEndpoint(f.From)+" -> "+cellEndpoint(f.To)+" "+map[c.How]string{c.HowCopy: "copy", c.HowDerived: "derived"}[f.How])
	}
	for _, x := range s.Externals {
		out = append(out, "outside "+x.Source.String()+" -> "+cellEndpoint(x.To))
	}
	for _, r := range s.Results {
		if r.Bound != nil {
			out = append(out, fmt.Sprintf("res %d bound to res %d", r.Slot, *r.Bound))
		}
	}
	for _, w := range s.Writes {
		out = append(out, "writes "+cellEndpoint(w))
	}
	for _, cb := range s.Callbacks {
		var ps []string
		for _, p := range cb.Params {
			if p.From == nil {
				ps = append(ps, "made")
				continue
			}
			ps = append(ps, cellEndpoint(*p.From))
		}
		called := cellEndpoint(cb.Function)
		if cb.Method != nil {
			called += "." + cb.Method.Name
		}
		line := "calls " + called + "(" + strings.Join(ps, ", ") + ")"
		for _, r := range cb.Results {
			if r.To != nil {
				line += " -> " + cellEndpoint(*r.To)
			}
		}
		out = append(out, line)
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}

// Every rule naming a declared cell has an oracle line read from the library source; every declared cell cites
// where the library keeps it; the catalogue assembles.
func TestCellOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/cell_oracles.txt")
	require.NoError(t, err)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 3)
		require.Len(t, f, 3, line)
		require.NotEmpty(t, f[2], "%s: an oracle line cites the library lines", f[0])
		for _, callee := range strings.Split(f[0], ",") {
			want[callee] = f[1]
		}
	}
	got := map[string]string{}
	for _, e := range Package.Entries {
		if e.Summary == nil {
			continue
		}
		got[e.Callee.String()] = cellRuleText(e.Summary)
	}
	require.Equal(t, want, got)
	for _, cl := range Package.Cells {
		require.NotEmpty(t, cl.Source, cl.Name)
	}
	_, err = c.New(Package)
	require.NoError(t, err)
}
