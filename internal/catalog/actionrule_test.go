package catalog

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestNamedBy: only a whole commit and an image's digest always name the same code.
func TestNamedBy(t *testing.T) {
	t.Parallel()
	r := &RunnerRule{Images: "docker://"}
	commit, digest := strings.Repeat("0a", 20), "sha256:"+strings.Repeat("0a", 32)
	for reference, want := range map[string]model.UsedBy{
		"a/b@v1": model.UsedName, "a/b@main": model.UsedName, "a/b": model.UsedName, "a/b@" + commit[:7]: model.UsedName, "a/b@" + commit + "0": model.UsedName,
		"a/b@" + commit: model.UsedCommit, "a/b/.github/workflows/c.yml@" + commit: model.UsedCommit,
		"docker://a": model.UsedName, "docker://a:1": model.UsedName, "docker://a:" + commit: model.UsedName, "docker://a@" + digest: model.UsedDigest, "docker://a:1@" + digest: model.UsedDigest,
		"docker://a@" + digest[:20]: model.UsedName,
	} {
		require.Equal(t, want, r.NamedBy(reference), reference)
	}
}
