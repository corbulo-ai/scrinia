package chi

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

// summaryText prints a summary in the oracle file's columns: flows|invoked input|later|passed per parameter.
func summaryText(s *c.Summary) string {
	var flows, passed []string
	for _, f := range s.Flows {
		flows = append(flows, endpointText(f.From)+" -> "+endpointText(f.To)+" "+map[c.How]string{c.HowCopy: "copy", c.HowDerived: "derived"}[f.How])
	}
	cb := s.Callbacks[0]
	for _, p := range cb.Params {
		switch p.Kind {
		case c.PassMade:
			passed = append(passed, "made")
		case c.PassExternal:
			passed = append(passed, "external "+p.Source.String())
		case c.PassBelow:
			passed = append(passed, "below "+endpointText(*p.From))
		case c.PassInvalid, c.PassValue:
			passed = append(passed, "input")
		}
	}
	later := ""
	if cb.When.Later() {
		later = "later"
	}
	invoked := endpointText(cb.Function)
	if cb.Method != nil {
		invoked += " ." + cb.Method.Name
	}
	return strings.Join(flows, ";") + "|" + invoked + "|" + later + "|" + strings.Join(passed, ";")
}

// Every summary with a callback has an oracle line read from the library source (the verbs and HandleFunc share the
// line "verb"), and the catalogue assembles: a handler registered with a verb is invoked later with a ResponseWriter
// the server makes and the request a client sent; Route and Group call their function with a router they make.
func TestOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/oracles.txt")
	require.NoError(t, err)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 6)
		require.Len(t, f, 6, line)
		require.NotEmpty(t, f[5], "%s: an oracle line cites the library lines", f[0])
		want[f[0]] = strings.Join(f[1:5], "|")
	}
	verbs := map[string]bool{"HandleFunc": true}
	for _, m := range methodOrder {
		verbs[m] = true
	}
	shared := map[string]bool{"Handle": true, "Mount": true, "Use": true, "With": true}
	seen := map[string]bool{}
	for _, e := range Package.Entries {
		if e.Summary == nil || len(e.Summary.Callbacks) == 0 {
			continue
		}
		key := e.Callee.String()
		switch {
		case verbs[e.Callee.Name]:
			key = "verb"
		case shared[e.Callee.Name]:
			key = e.Callee.Name
		}
		require.Equal(t, want[key], summaryText(e.Summary), e.Callee.String())
		seen[key] = true
	}
	require.Len(t, seen, len(want))
	_, err = c.New(Package)
	require.NoError(t, err)
}
