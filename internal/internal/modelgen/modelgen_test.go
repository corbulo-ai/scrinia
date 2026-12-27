package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/stretchr/testify/require"
)

// modelDir is the model package the generator reads.
func modelDir(t *testing.T) string {
	t.Helper()
	return repofile.Path(t, "internal/model")
}

// TestGeneratedFilesAreCurrent fails when a checked-in generated file differs from what the model source produces.
func TestGeneratedFilesAreCurrent(t *testing.T) {
	files, err := Generate(modelDir(t))
	require.NoError(t, err)
	require.Len(t, files, 3)
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(modelDir(t), name))
		require.NoError(t, err)
		require.True(t, bytes.Equal(want, got), "%s is stale: run go generate ./internal/model", name)
	}
}

func TestCommonPrefix(t *testing.T) {
	tests := []struct {
		names []string
		want  string
	}{
		{[]string{"PanicNilDeref", "PanicIndexRange"}, "Panic"},
		{[]string{"LocalAddressTaken", "LocalCaptured", "LocalCapturedWritten"}, "Local"},
		{[]string{"OpSpread", "OpImplicit"}, "Op"},
	}
	for _, tt := range tests {
		vals := make([]valueInfo, len(tt.names))
		for i, n := range tt.names {
			vals[i] = valueInfo{name: n}
		}
		require.Equal(t, tt.want, commonPrefix(vals))
	}
}

// A model file that declares an exported identifier without a doc comment must stop generation.
func TestGenerate_requiresDocComments(t *testing.T) {
	extra := map[string][]byte{"undocumented.go": []byte("package model\n\ntype Undocumented uint8\n")}
	_, err := generate(modelDir(t), extra)
	require.ErrorContains(t, err, "Undocumented")
}

// Constants of a type that are neither an enum nor single bits must stop generation.
func TestGenerate_rejectsMalformedEnum(t *testing.T) {
	extra := map[string][]byte{"malformed.go": []byte("package model\n\n// Bad is bad.\ntype Bad uint8\n\n" +
		"// Bad values.\nconst (\n\tBadInvalid Bad = iota // zero\n\tBadOne // one\n\tBadThree Bad = 3 // gap\n)\n")}
	_, err := generate(modelDir(t), extra)
	require.ErrorContains(t, err, "not contiguous")
}
