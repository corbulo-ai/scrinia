package roles

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Every role rule has an oracle line read from the callee's source, states that its roles are complete, and the
// catalogue assembles.
func TestOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/oracles.txt")
	require.NoError(t, err)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 3)
		require.Len(t, f, 3, line)
		require.NotEmpty(t, f[2], "%s: an oracle line cites the library lines", f[0])
		want[f[0]] = f[1]
	}
	got := map[string]string{}
	for _, e := range Package.Entries {
		require.True(t, e.RolesComplete, e.Callee.String())
		var rs []string
		for n, r := range e.Roles {
			text := fmt.Sprintf("%s arg %d", strings.TrimPrefix(r.Role.String(), "Effect"), r.At.Index)
			switch r.At.Kind {
			case model.PositionReceiver:
				text = strings.TrimPrefix(r.Role.String(), "Effect") + " recv"
			case model.PositionInvalid:
				text = strings.TrimPrefix(r.Role.String(), "Effect")
				if r.Role == model.EffectMethod {
					text += " " + strings.ToUpper(r.Method.String())
				}
				if r.Text != "" {
					text += " " + r.Text
				}
			case model.PositionArg, model.PositionResult, model.PositionWhole:
			}
			if r.At.Field != "" { // the operand's declared cell
				text += " " + r.At.Field
			}
			if r.Of != "" {
				text += " of " + r.Of
			}
			if e.RolesVariadic && n == len(e.Roles)-1 {
				text += "…"
			}
			rs = append(rs, text)
		}
		got[e.Callee.String()] = strings.Join(rs, "; ")
	}
	require.Equal(t, want, got)
	_, err = c.New(Package)
	require.NoError(t, err)
}
