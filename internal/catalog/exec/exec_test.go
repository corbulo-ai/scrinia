package exec

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func endpointText(e c.Endpoint) string {
	if e.Kind == model.PositionReceiver {
		return "recv"
	}
	return fmt.Sprintf("%s %d", map[model.PositionKind]string{model.PositionArg: "arg", model.PositionResult: "res"}[e.Kind], e.Index)
}

// ruleText prints a summary in the oracle file's columns: complete|flows|writes, a write being the object written and its field.
func ruleText(s *c.Summary) string {
	complete := "incomplete"
	if s.Complete {
		complete = "complete"
	}
	var flows, writes []string
	for _, f := range s.Flows {
		flows = append(flows, endpointText(f.From)+" -> "+endpointText(f.To)+" "+map[c.How]string{c.HowCopy: "copy", c.HowDerived: "derived"}[f.How])
	}
	for _, w := range s.Writes {
		writes = append(writes, endpointText(w)+" "+strings.TrimPrefix(w.Field, "os/exec.Cmd."))
	}
	return complete + "|" + strings.Join(flows, ";") + "|" + strings.Join(writes, ";")
}

// Every summary of the package has an oracle line read from the library source, and the catalogue assembles. The error a
// Cmd method returns is decided by the process and the operating system too: Start alone states that (Externals) and is
// the whole boundary.
func TestOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/oracles.txt")
	require.NoError(t, err)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 5)
		require.Len(t, f, 5, line)
		require.NotEmpty(t, f[4], "%s: an oracle line cites the library lines", f[0])
		want[f[0]] = strings.Join(f[1:4], "|")
	}
	got := map[string]string{}
	for _, e := range Package.Entries {
		if e.Summary == nil {
			continue
		}
		got[e.Callee.String()] = ruleText(e.Summary)
		require.Contains(t, e.Source, "src/os/exec/exec.go:", e.Callee.String())
	}
	require.Equal(t, want, got)
	cat, err := c.New(Package)
	require.NoError(t, err)
	require.Nil(t, cat.LookupAt(c.M(pkg, "Cmd", "Run"), "go1.25.7").Missing)
}
