package flag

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
	text := "recv"
	if e.Kind != model.PositionReceiver {
		text = fmt.Sprintf("%s %d", map[model.PositionKind]string{model.PositionArg: "arg", model.PositionResult: "res"}[e.Kind], e.Index)
	}
	if e.Below {
		text = "below " + text
	}
	return text
}

// Every summary of the package has an oracle line read from the library source — its flows and the external
// sources it states — and the catalogue assembles.
func TestOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/oracles.txt")
	require.NoError(t, err)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 4)
		require.Len(t, f, 4, line)
		require.NotEmpty(t, f[3], "%s: an oracle line cites the library lines", f[0])
		want[f[0]] = f[1] + "|" + f[2]
	}
	got := map[string]string{}
	for _, e := range Package.Entries {
		if e.Summary == nil || len(e.Summary.Externals) == 0 {
			continue
		}
		var flows, externals []string
		for _, f := range e.Summary.Flows {
			flows = append(flows, endpointText(f.From)+" -> "+endpointText(f.To)+" "+map[c.How]string{c.HowCopy: "copy", c.HowDerived: "derived"}[f.How])
		}
		for _, x := range e.Summary.Externals {
			externals = append(externals, endpointText(x.To)+" "+x.Source.String())
		}
		got[e.Callee.String()] = strings.Join(flows, ";") + "|" + strings.Join(externals, ";")
	}
	require.Equal(t, want, got)
	_, err = c.New(Package)
	require.NoError(t, err)
}
