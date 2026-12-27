package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// defectCounts counts the defect lines of testdata files by directory, whatever their indentation, and nothing
// outside testdata nor a prose line that merely starts with the word.
func TestDefectCounts(t *testing.T) {
	root := t.TempDir()
	write := func(p, text string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, p), []byte(text), 0o644))
	}
	write("a/testdata/x/one.txtar", "defect [w] L3 `x` reads y\nL4 `z` reads w\n  defect e1 row\ndefect: prose, no line\n")
	write("a/testdata/x/two.txtar", "defect L1 `a` b c\n")
	write("a/testdata/y.txtar", "no defect here\ndefect only y\n")
	write("a/code.go", "defect not testdata\n")
	write("vendored/go.mod", "module v\n")
	write("vendored/testdata/z.txtar", "defect in a foreign module\n")
	got, err := defectCounts(root)
	require.NoError(t, err)
	require.Equal(t, map[string]int{
		filepath.Join(root, "a/testdata/x"): 3,
		filepath.Join(root, "a/testdata"):   1,
	}, got)
}

// staleDefects lists each grader's stale-defect message once, from any failed test's output, and nothing else.
func TestStaleDefects(t *testing.T) {
	failed := map[string][]string{
		"p TestA": {"    a_test.go:9: stale defect: \"defect L3 `x` reads y\": answered right now; delete its \"defect\"\n"},
		"p TestA/sub": {"        Messages:   \tstale defect: \"defect L3 `x` reads y\": answered right now; delete its \"defect\"\n",
			"        Error:  not equal\n"},
		"p TestB": {"    b_test.go:1: x does not hold\n"},
		"p TestC": {"Error: \n\t\t\tMessages: stale defect: coverage \"c\": 1 holds: the defect is fixed, drop its defect mark\n"},
	}
	require.Equal(t, []string{
		"stale defect: \"defect L3 `x` reads y\": answered right now; delete its \"defect\"",
		"stale defect: coverage \"c\": 1 holds: the defect is fixed, drop its defect mark",
	}, staleDefects(failed))
	require.Empty(t, staleDefects(map[string][]string{"p TestB": {"x does not hold\n"}}))
}
