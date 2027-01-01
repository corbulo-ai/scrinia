package pyemit

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// TestNewPinsTheVersions: an interpreter of a version the construct table is written for is taken, one of another
// version fails, named.
func TestNewPinsTheVersions(t *testing.T) {
	fake := func(ver string) string {
		p := filepath.Join(t.TempDir(), "python3")
		testexec.Write(t, p, "#!/bin/sh\necho '"+ver+" (main, Jun  7 2023)'\n")
		return p
	}
	for _, v := range []string{"3.10.12", "3.11.4", "3.12.16", "3.13.1", "3.14.0"} {
		_, err := New(context.Background(), fake(v))
		require.NoError(t, err, v)
	}
	for _, v := range []string{"3.9.18", "3.15.0", "3.1.5"} {
		_, err := New(context.Background(), fake(v))
		require.ErrorContains(t, err, "is Python "+v+"; the emitter and its construct table are Python 3.10 to 3.14's")
	}
}
