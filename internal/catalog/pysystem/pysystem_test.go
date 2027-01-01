package pysystem

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestWaits: every rule that says how long a call waits has a line read from the library's source, as in package waits.
func TestWaits(t *testing.T) {
	raw, err := os.ReadFile("testdata/waits.txt")
	require.NoError(t, err)
	want, got := map[string]string{}, map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 3)
		require.Len(t, f, 3, line)
		require.NotEmpty(t, f[2], "%s: a line cites the library lines", f[0])
		want[f[0]] = f[1]
	}
	for _, e := range Package.Entries {
		var rs []string
		for _, r := range e.Roles {
			if !r.Role.Waits() {
				continue
			}
			text := strings.TrimPrefix(r.Role.String(), "Effect")
			if r.At.Kind == model.PositionArg {
				text += fmt.Sprintf(" arg %d", r.At.Index)
			}
			rs = append(rs, text)
		}
		if len(rs) > 0 {
			got[e.Callee.String()] = strings.Join(rs, "; ")
		}
	}
	require.Equal(t, want, got)
	_, err = c.New(Package)
	require.NoError(t, err)
}

// TestDirections: every rule of a file says which way it goes, but where what opens it decides (chdir moves nothing).
func TestDirections(t *testing.T) {
	for _, e := range Package.Entries {
		if len(e.Labels) > 0 && e.Labels[0] == model.LabelFile && e.Callee.Name != "chdir" {
			require.Len(t, e.Access, 1, e.Callee.String())
		}
	}
}
