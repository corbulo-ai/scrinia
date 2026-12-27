package solidity

import (
	"context"
	"crypto/sha256"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestLibraryFilesThatDoNotRead: a .gitmodules that does not read leaves the project's libraries unknown, so its module
// row is Open Configuration and no library is stated; a foundry.lock that does not read leaves a library that is only
// declared Open Configuration (the file that names its commit is there), and one in the checkout as it was. Both are
// counted in the coverage, and neither fails the project's files, whose translation does not depend on them.
func TestLibraryFilesThatDoNotRead(t *testing.T) {
	const declared = "[submodule \"a\"]\n\tpath = lib/a\n\turl = https://example.com/a\n"
	tests := []struct {
		name, gitmodules, lock string
		project                model.Reason
		want                   map[string]model.Reason // by library directory
	}{
		{"both read", declared, `{"lib/a": {"rev": "1f"}}`, model.ReasonInvalid,
			map[string]model.Reason{"lib/a": model.ReasonInvalid, "lib/b": model.ReasonInvalid}},
		{"lock is not JSON", declared, `{"lib/a": `, model.ReasonInvalid,
			map[string]model.Reason{"lib/a": model.ReasonConfiguration, "lib/b": model.ReasonInvalid}},
		{"lock entry with no commit", declared, `{"lib/a": {"tag": {"name": "v1"}}}`, model.ReasonInvalid,
			map[string]model.Reason{"lib/a": model.ReasonConfiguration, "lib/b": model.ReasonInvalid}},
		{"section with no ]", "[submodule \"a\"\n\tpath = lib/a\n", `{}`, model.ReasonConfiguration, map[string]model.Reason{}},
		{"a key on the section's line", "[submodule \"a\"] path = lib/a\n", `{}`, model.ReasonConfiguration, map[string]model.Reason{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := sharedLanguage(t)
			src := langtest.Src{".gitmodules": []byte(tt.gitmodules), "foundry.lock": []byte(tt.lock)}
			var lf []lang.File
			for _, f := range [][2]string{{"foundry.toml", "[profile.default]\n"}, {"lib/b/src/B.sol", "contract B {}"}, {"src/A.sol", "contract A {}"}} {
				b := []byte(f[1])
				src[f[0]] = b
				c, err := l.Classify(f[0], b, src)
				require.NoError(t, err)
				lf = append(lf, lang.File{Path: f[0], Size: int64(len(b)), Content: sha256.Sum256(b), Class: c.Class, Role: c.Role})
			}
			lim, err := capacity.Effective(4<<30, 2)
			require.NoError(t, err)
			st := l.Steps().(*steps)
			parsed := parsedAll(t, st.Parse(lf, src, lim))
			_, err = st.Resolve(context.Background(), lf, parsed, src, lim)
			require.NoError(t, err)
			require.Len(t, st.plan.units, 2)
			for _, u := range st.plan.units {
				require.Empty(t, u.err, u.name)
			}
			f, err := st.Modules()
			require.NoError(t, err)
			require.Equal(t, tt.project, f.Modules.Reason[0])
			got := map[string]model.Reason{}
			for i, d := range f.Requirements.Requested {
				got[f.Strings.At(d)] = f.Requirements.Reason[i]
			}
			require.Equal(t, tt.want, got)
			unread := 0
			if tt.name != "both read" {
				unread = 1
			}
			require.Len(t, st.plan.unreadManifests, unread)
		})
	}
}
