package libfetch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// A version that is an address names no directory. It is held nowhere, and neither what is listed, nor what is removed, nor what an advisory
// names stops at it.
func TestVersionThatNamesNoDirectory(t *testing.T) {
	t.Parallel()
	held := t.TempDir()
	good := Dependency{Ecosystem: ecoNPM, Module: "good", Version: "1.0.0"}
	old := Dependency{Ecosystem: ecoNPM, Module: "good", Version: "0.9.0"}
	odd := Dependency{Ecosystem: ecoNPM, Module: "odd", Version: "https://h.example.com/odd/tar.gz/abc"}
	for _, d := range []Dependency{good, old} {
		dir, err := lang.HeldDir(held, d.Ecosystem, d.Module, d.Version)
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, lang.HeldVerified), []byte("h\n"), 0o600))
	}

	l, err := Plan([]Planned{{Dependency: odd, Hash: "sha512-eA=="},
		{Dependency: Dependency{ecoNPM, "other", "2.0.0"}, Hash: "sha512-eA=="}}, held)
	require.NoError(t, err)
	require.Equal(t, 1, l.Fetches(), "other is fetched")
	require.Len(t, l.NotFetchable, 1)
	require.Equal(t, odd, l.NotFetchable[0].Dependency)

	removed, _, err := Prune(held, []Dependency{odd, good})
	require.NoError(t, err)
	require.Equal(t, 1, removed, "the version no longer used")
	left, err := HeldVersions(held)
	require.NoError(t, err)
	require.Len(t, left, 1)
	require.Equal(t, good, left[0].Dependency)

	report := filepath.Join(t.TempDir(), "osv.json")
	pkg := func(name, version string) string {
		return `{"package": {"name": "` + name + `", "version": "` + version + `", "ecosystem": "npm"}, "vulnerabilities": [{"id": "MAL-2024-1"}]}`
	}
	require.NoError(t, os.WriteFile(report, []byte(`{"results": [{"packages": [`+pkg(odd.Module, odd.Version)+`, `+pkg(good.Module, good.Version)+`]}]}`), 0o600))
	bad, err := HeldMalicious(held, report)
	require.NoError(t, err)
	require.Equal(t, []Dependency{good}, bad)
}
