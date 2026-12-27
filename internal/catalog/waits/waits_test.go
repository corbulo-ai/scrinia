package waits

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Every rule has an oracle line read from the callee's source, and the catalogue assembles.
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
		var rs []string
		for _, r := range e.Roles {
			text := strings.TrimPrefix(r.Role.String(), "Effect")
			switch r.At.Kind {
			case model.PositionReceiver:
				text += " recv"
			case model.PositionArg:
				text += fmt.Sprintf(" arg %d", r.At.Index)
			case model.PositionInvalid, model.PositionResult, model.PositionWhole:
			}
			rs = append(rs, text)
		}
		got[e.Callee.String()] = strings.Join(rs, "; ")
	}
	require.Equal(t, want, got)
	_, err = c.New(Package)
	require.NoError(t, err)
}
