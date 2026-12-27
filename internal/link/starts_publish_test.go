package link

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// TestPublishStored: a publish as it is read holds the values the files give its variables; the record of it holds none that is a secret, in the
// place, the environment, the reasons and what is not known, and has a mark for each. The keys are made up here.
func TestPublishStored(t *testing.T) {
	t.Parallel()
	const key, login = "aB3dE5fG7hJ9kL1mN2pQ4rS6", "secret-login"
	at := startPlace{path: "w", line: 3}
	for _, c := range []struct{ place, want string }{
		{"https://eth.example.org/v2/" + key, "https://eth.example.org/v2/_"},
		{"https://me:" + login + "@r.example.org/a", "https://_@r.example.org/a"},
		{"https://r.example.org/?access_token=" + login, "https://r.example.org/?access_token=_"},
		{"ghcr.io/o/a:1,https://eth.example.org/v2/" + key + ",ghcr.io/o/b", "ghcr.io/o/a:1,https://eth.example.org/v2/_,ghcr.io/o/b"},
		// what is no secret stays as it is
		{"ghcr.io/o/a:1,ghcr.io/o/a@sha256:" + strings.Repeat("0a", 32), "ghcr.io/o/a:1,ghcr.io/o/a@sha256:" + strings.Repeat("0a", 32)},
		{"ghcr.io/${{ github.repository }}", "ghcr.io/${{ github.repository }}"},
		{"mainnet", "mainnet"},
		{"", ""},
	} {
		r, pool := &model.StartRecord{}, &model.Strings{}
		in := model.NewInterner(pool)
		address := "https://me:" + login + "@h.example.org/v2/" + key
		j := &jobRun{inFile: "w", of: &startPart{row: 1}}
		j.add(r, in, startAnswer{
			startPublish: &startPublish{at: at, stated: at, place: c.place, places: []startGap{{model.ReasonConfiguration, at, "where it goes: what " + address + " is"}},
				with: []startLogin{{with: []startCredential{{model.CredentialText, "", at}}}}},
			why: "a credential is a text of the file, if: " + address, environment: address,
		})
		for i := range pool.Spans {
			require.NotContains(t, pool.At(model.StrIx(i)), key)
			require.NotContains(t, pool.At(model.StrIx(i)), login)
		}
		if c.want == "" {
			require.Equal(t, model.NoStr, r.Publish.Place[0])
			continue
		}
		require.Equal(t, c.want, strings.ReplaceAll(pool.At(r.Publish.Place[0]), withheld.Mark, "_"))
		require.Equal(t, "https://_@h.example.org/v2/_", strings.ReplaceAll(pool.At(r.Publish.Environment[0]), withheld.Mark, "_"))
	}
}
