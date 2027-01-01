package libfetch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// TestMaven_newestThatIsHere: the version that stands for one nobody states is the newest of which a folder has the jar, of Maven's and of
// Gradle's; a build may bring a newer one, so it is asked again.
func TestMaven_newestThatIsHere(t *testing.T) {
	jar := jarOf(t, "A.class", classFile(52, ""))
	mavens := folderOf(t, map[string][]byte{"g/a/1.9/a-1.9.jar": jar, "g/a/1.10/a-1.10.jar": jar, "g/a/2/a-2.pom": []byte("<project/>"), "g/only/1/only-1.pom": []byte("<project/>")})
	gradle := folderOf(t, map[string][]byte{"files-2.1/g/a/1.9.5/00ff/a-1.9.5.jar": jar})
	it := item{eco: ecoMavenPom, module: "g:a", version: lang.MavenAnyVersion, hash: lang.MavenFolderHash}
	held, r := readFrom(t, it, mavens, gradle)
	require.Equal(t, Fetched, r.Outcome, r.Err)
	b, err := os.ReadFile(filepath.Join(r.Dir, lang.MavenPom))
	require.NoError(t, err)
	require.Contains(t, string(b), "<version>1.10</version>")
	require.NoError(t, ForgetMaven(held))
	ok, err := isHeld(held, it)
	require.NoError(t, err)
	require.False(t, ok)
	it.module = "g:only"
	_, r = readFrom(t, it, mavens, gradle)
	require.Equal(t, Fetched, r.Outcome, r.Err)
	require.NoFileExists(t, filepath.Join(r.Dir, lang.MavenPom))
}
