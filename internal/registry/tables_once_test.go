package registry

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// The data-file formats and the library of the process's own catalogue are made once per process and shared by its runs.
// The list of formats is the caller's own, and a catalogue the caller made has a library of its own.
func TestTablesBuiltOnce(t *testing.T) {
	f1, err := Formats()
	require.NoError(t, err)
	first := f1[0]
	f1[0] = nil
	f2, err := Formats()
	require.NoError(t, err)
	require.Same(t, first, f2[0], "one instance, and no caller writes another's list")

	cat, err := Catalogue()
	require.NoError(t, err)
	l1, err := Library(cat)
	require.NoError(t, err)
	l2, err := Library(cat)
	require.NoError(t, err)
	require.Same(t, l1, l2)

	other, err := catalog.New(cat.Packages()...)
	require.NoError(t, err)
	l3, err := Library(other)
	require.NoError(t, err)
	require.NotSame(t, l1, l3)
}
