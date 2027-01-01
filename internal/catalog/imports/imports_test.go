package imports

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHidden(t *testing.T) {
	for path, want := range map[string]bool{"m.example/m/internal": true, "m.example/m/internal/kv": true, "internal/kv": true, "m.example/m/kv": false,
		"m.example/m/internals": false, "m.example/internal.d/kv": false, "": false} {
		require.Equal(t, want, Hidden(path), path)
	}
}

func TestProgram(t *testing.T) {
	require.True(t, Program("main"))
	require.False(t, Program("main_test"))
	require.True(t, ProgramTest("main_test"))
	require.False(t, ProgramTest("main"))
}

func TestStandard(t *testing.T) {
	for path, want := range map[string]bool{"fmt": true, "net/http": true, "database/sql/driver": true, "C": true, "unsafe": true, "plugin": false,
		"example.com/driver": false, "driver": false, "fmtx": false, "": false} {
		require.Equal(t, want, Standard(path), path)
	}
}
