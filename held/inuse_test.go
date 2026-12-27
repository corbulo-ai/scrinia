package held_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// A project is in use while a writer (a run publishing into it) or a reader holds a live lease in it; Projects lists
// the store's projects with generation pointers, never another directory.
func TestStore_InUseAndProjects(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "p1", "gen", "main"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "p2", "gen"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "not-a-project"), 0o755))
	st, err := held.OpenStore(root)
	require.NoError(t, err)

	projects, err := st.Projects()
	require.NoError(t, err)
	require.Equal(t, []string{"p1", "p2"}, projects)

	inUse, err := st.InUse("p1")
	require.NoError(t, err)
	require.False(t, inUse)

	pins, err := store.Dir{Root: root}.OpenPins("p1")
	require.NoError(t, err)
	inUse, err = st.InUse("p1")
	require.NoError(t, err)
	require.True(t, inUse, "a run's writer lease")
	require.NoError(t, pins.Close())
	inUse, err = st.InUse("p1")
	require.NoError(t, err)
	require.False(t, inUse, "the lease released")

	_, err = st.InUse("../p1")
	require.Error(t, err)
}

// A project whose runs never published (cancelled or failed before their first pointer) holds blobs, records and
// leases but no generation directory; Projects lists it, so the node disk budget's sweep reaches what it holds. The
// names directory at the store's root (file contents only) is not a project.
func TestStore_ProjectsListsANeverPublishedProject(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "published", "gen", "main"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "unpublished", "blob", "ab"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "unpublished", "record"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "names"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "names", "0011"), []byte("n"), 0o600))
	st, err := held.OpenStore(root)
	require.NoError(t, err)

	projects, err := st.Projects()
	require.NoError(t, err)
	require.Equal(t, []string{"published", "unpublished"}, projects)
}
