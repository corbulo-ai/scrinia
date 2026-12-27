package memgraph

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestClaimedByNamesEveryClaim: the written question claimed-by ends at every role that says what an assertion claims of an
// operand, and at the operand it is compared with: a claim it does not name would be missing from a complete answer.
func TestClaimedByNamesEveryClaim(t *testing.T) {
	t.Parallel()
	files, err := embeddedQueryFiles()
	require.NoError(t, err)
	text := ""
	for _, b := range files {
		if strings.Contains(string(b), `"name": "claimed-by"`) {
			text = string(b)
		}
	}
	require.NotEmpty(t, text)
	claims := 0
	for r := model.EffectRole(1); r.Valid(); r++ {
		if name := r.String(); strings.HasPrefix(name, "EffectClaim") || r == model.EffectExpected {
			claims++
			require.Contains(t, text, `"`+name+`"`)
		}
	}
	require.Greater(t, claims, 20)
}

// TestClaimsRecorded: an index holds the claims of each language since its own version; one whose names hold the last kind
// of claim holds all; a reader not told the versions takes an older one for holding none.
func TestClaimsRecorded(t *testing.T) {
	t.Parallel()
	since := map[string]int{"early": 252, "late": 261}
	for _, c := range []struct {
		made     int
		last     bool
		since    map[string]int
		language string
		want     bool
	}{
		{251, false, since, "early", false}, {252, false, since, "early", true}, {260, false, since, "early", true},
		{260, false, since, "late", false}, {261, false, since, "late", true}, {260, true, since, "late", true},
		{260, false, since, "states none", true}, {251, false, since, "states none", false},
		{260, false, nil, "early", false}, {260, true, nil, "late", true},
	} {
		require.Equal(t, c.want, claimsRecorded(c.made, c.last, c.since, c.language), "%+v", c)
	}
}
