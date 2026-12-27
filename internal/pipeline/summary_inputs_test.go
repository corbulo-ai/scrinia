package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/discover"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// manifestsByName treats deps.lock as a manifest whose plan reads its lines that are not comments.
type manifestsByName struct{}

func (manifestsByName) Of(p string) []string {
	if filepath.Base(p) != "deps.lock" {
		return nil
	}
	return []string{"eco"}
}

func (manifestsByName) PlanDigest(_ string, raw []byte) string {
	var keep []string
	for _, l := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "//") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

func inputsOf(t *testing.T, checkout, held string, files map[string]string) run.Key {
	t.Helper()
	var rows []discover.Row
	for p, body := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(checkout, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(checkout, p), []byte(body), 0o644))
		rows = append(rows, discover.Row{Path: p})
	}
	k, err := summaryInputs(rows, discover.Walk{Root: checkout}, &Libraries{Held: held, Manifests: manifestsByName{}})
	require.NoError(t, err)
	return k
}

func holdVersion(t *testing.T, held, eco, module, version string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(held, eco, module, heldVersionsDir, version, "pkg"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(held, eco, module, heldVersionsDir, version, "pkg", "a.src"), []byte("unit pkg"), 0o644))
}

// The summaries' inputs key: a source edit or a manifest edit no plan reads keeps it; a manifest edit a plan reads or
// a held version added changes it.
func TestSummaryInputs(t *testing.T) {
	t.Parallel()
	held := t.TempDir()
	holdVersion(t, held, "eco", "example.com/lib", "v1.0.0")
	base := map[string]string{"deps.lock": "unit m\nneeds example.com/lib v1.0.0\n", "main.src": "unit main\n"}
	k0 := inputsOf(t, t.TempDir(), held, base)

	edited := map[string]string{"deps.lock": base["deps.lock"] + "// a comment no plan reads\n", "main.src": "unit main\n\nfn f\n"}
	require.Equal(t, k0, inputsOf(t, t.TempDir(), held, edited), "a source edit and a comment in the manifest keep the key")

	bumped := map[string]string{"deps.lock": "unit m\nneeds example.com/lib v1.1.0\n", "main.src": base["main.src"]}
	require.NotEqual(t, k0, inputsOf(t, t.TempDir(), held, bumped), "a requirement the plan reads changes the key")

	holdVersion(t, held, "eco", "example.com/other", "v0.2.0")
	require.NotEqual(t, k0, inputsOf(t, t.TempDir(), held, base), "a held version added changes the key")
}

// The held versions are listed to each versions directory and no deeper: a version's files are never walked.
func TestHeldVersions(t *testing.T) {
	t.Parallel()
	held := t.TempDir()
	holdVersion(t, held, "eco", "example.com/lib", "v1.0.0")
	holdVersion(t, held, "eco", "example.com/lib", "v1.1.0")
	holdVersion(t, held, "other", "left-pad", "1.3.0")
	// a directory named like a versions directory inside a version is part of the version, not another library
	require.NoError(t, os.MkdirAll(filepath.Join(held, "eco", "example.com/lib", heldVersionsDir, "v1.0.0", "x", heldVersionsDir, "v9"), 0o755))
	got, err := heldVersions(held)
	require.NoError(t, err)
	require.Equal(t, []string{"eco/example.com/lib/@v/v1.0.0", "eco/example.com/lib/@v/v1.1.0", "other/left-pad/@v/1.3.0"}, got)

	none, err := heldVersions(filepath.Join(held, "absent"))
	require.NoError(t, err)
	require.Empty(t, none)
}
