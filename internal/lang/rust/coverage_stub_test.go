package rust

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// A crate read from a stub of another version than Cargo.lock locks (chooseStub's proximity choice: anyhow
// locked at 1.0.99, read from 1.0.100's stub) is counted per resolve unit that reads it, so the run's coverage shows
// how often the choice was made; the uses themselves are Open StubVersion. crate_stubs' two units (the library and
// its test target) each read anyhow so; the locked crates count nothing.
func TestCoverage_countsStubsOfAnotherVersion(t *testing.T) {
	t.Parallel()
	ar, err := txtar.ParseFile("testdata/resolve/crate_stubs.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if !strings.HasPrefix(f.Name, "want") {
			files[f.Name] = string(f.Data)
		}
	}
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	require.Empty(t, tr.Errs)
	resolved := make([]run.Result, 0, len(tr.Outs))
	for _, out := range tr.Outs {
		resolved = append(resolved, run.Result{State: run.StateDone, Output: out})
	}
	resolved = append(resolved, run.Result{State: run.StateFailed}) // a failed unit has no record
	n, err := stubVersionUses(resolved)
	require.NoError(t, err)
	require.Equal(t, int64(2), n)
}
