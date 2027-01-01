package gql_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// partsHash is the hash that the lock files of the programs of these tests give their library.
const partsHash = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

// withHeld is the reader of files, indexed with the library files held beside it: by path from the directory of held libraries.
func withHeld(t *testing.T, files, library map[string]string) query.Reader {
	t.Helper()
	held := t.TempDir()
	for p, text := range library {
		p = filepath.Join(held, p)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(text), 0o644))
	}
	pin := pinnedWith(t, files, func(c *indexer.Config) { c.Libraries = held })
	return pin.Internal().Reader
}
