package testexec_test

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// TestWrite_runsWhileOtherTestsFork: executables written while other tests of the binary fork commands at the same
// moment always run. Written by the test itself (os.WriteFile and run), about a quarter of such runs failed with
// "text file busy" on 16 goroutines.
func TestWrite_runsWhileOtherTestsFork(t *testing.T) {
	dir := t.TempDir()
	for g := range 16 {
		t.Run(fmt.Sprint(g), func(t *testing.T) {
			t.Parallel()
			for i := range 50 {
				p := testexec.Write(t, filepath.Join(dir, fmt.Sprintf("tool-%d-%d", g, i)), "#!/bin/sh\nexit 0\n")
				require.NoError(t, exec.Command(p).Run())
			}
		})
	}
}
