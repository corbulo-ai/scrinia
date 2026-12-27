package fmt

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func endpointText(e c.Endpoint) string {
	text := "recv"
	if e.Kind != model.PositionReceiver {
		text = map[model.PositionKind]string{model.PositionArg: "arg", model.PositionResult: "res"}[e.Kind] + " " + strconv.Itoa(int(e.Index))
	}
	if e.Below {
		text = "below " + text
	}
	return text
}

func passedText(p c.Passed) string {
	switch p.Kind {
	case c.PassMade:
		return "made"
	case c.PassValue:
		if p.Derived {
			return "derived " + endpointText(*p.From)
		}
		return endpointText(*p.From)
	case c.PassInvalid, c.PassBelow, c.PassExternal:
	}
	return "?"
}

// Every rule of the package has an oracle line read from fmt's source (testdata/oracles.txt), and the catalogue
// assembles: its flows, the methods it calls on an argument (with what they are passed, where their results go,
// how often), the inputs entering from outside, and its effects.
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
		s := e.Summary
		var flows, other []string
		for _, f := range s.Flows {
			flows = append(flows, endpointText(f.From)+" -> "+endpointText(f.To)+" "+map[c.How]string{c.HowCopy: "copy", c.HowDerived: "derived"}[f.How])
		}
		for _, cb := range s.Callbacks {
			var ps, rs []string
			for _, p := range cb.Params {
				ps = append(ps, passedText(p))
			}
			for _, r := range cb.Results {
				rs = append(rs, endpointText(*r.To))
			}
			text := endpointText(cb.Function) + " " + cb.Method.Name + "(" + strings.Join(ps, ", ") + ")"
			if len(rs) > 0 {
				text += " -> " + strings.Join(rs, ", ")
			}
			if cb.When == c.WhenEach {
				text += " each"
			}
			other = append(other, text)
		}
		for _, x := range s.Externals {
			other = append(other, endpointText(x.To)+" "+x.Source.String())
		}
		for _, l := range e.Labels {
			other = append(other, "effect "+l.String())
		}
		got[e.Callee.String()] = strings.Join(flows, ";") + "|" + strings.Join(other, ";")
	}
	require.Equal(t, want, got)
	_, err = c.New(Package)
	require.NoError(t, err)
}
