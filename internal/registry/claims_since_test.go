package registry

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/cfamily"
	"github.com/corbulo-ai/scrinia/internal/lang/golang"
	langjava "github.com/corbulo-ai/scrinia/internal/lang/java"
	langpython "github.com/corbulo-ai/scrinia/internal/lang/python"
	langruby "github.com/corbulo-ai/scrinia/internal/lang/ruby"
	"github.com/corbulo-ai/scrinia/internal/lang/rust"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity"
	"github.com/corbulo-ai/scrinia/internal/lang/typescript"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestClaimsSince: the languages with a rule that says what an assertion claims are the ones that state since which model
// version an index holds it: a language that gets its first such rule must, or an older index of it is taken for holding
// every claim.
func TestClaimsSince(t *testing.T) {
	t.Parallel()
	names := map[model.LanguageID]string{golang.ID: (*golang.Language)(nil).Name(), typescript.ID: (*typescript.Language)(nil).Name(),
		langpython.ID: (*langpython.Language)(nil).Name(), solidity.ID: (*solidity.Language)(nil).Name(), rust.ID: (*rust.Language)(nil).Name(),
		cfamily.ID: (*cfamily.Language)(nil).Name(), langjava.ID: (*langjava.Language)(nil).Name(), langruby.ID: (*langruby.Language)(nil).Name()}
	ps, err := Packages()
	require.NoError(t, err)
	claiming := map[string]bool{}
	for _, p := range ps {
		for i := range p.Entries {
			for _, r := range p.Entries[i].Roles {
				if strings.HasPrefix(r.Role.String(), "EffectClaim") {
					name, ok := names[p.Language]
					require.True(t, ok, "language %d", p.Language)
					claiming[name] = true
				}
			}
		}
	}
	require.Equal(t, slices.Sorted(maps.Keys(claiming)), slices.Sorted(maps.Keys(ClaimsSince())))
}
