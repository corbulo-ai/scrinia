package store

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestFilesOfAnUnsortedTable: a stored file table in a crate's module order (lib.rs, b.rs, a.rs, the last twice: two
// units own it) gives every path its rows.
func TestFilesOfAnUnsortedTable(t *testing.T) {
	g := &Generation{}
	f := &g.Manifest.Files
	in := model.NewInterner(&f.Strings)
	for i, p := range []string{"lib.rs", "b.rs", "a.rs", "a.rs"} {
		f.Path, f.Unit, f.Part, f.File = append(f.Path, in.Intern(p)), append(f.Unit, uint32(i/3)), append(f.Part, 0), append(f.File, uint32(i))
		f.Skip, f.Lang, f.Class = append(f.Skip, model.SkipIndexed), append(f.Lang, 1), append(f.Class, model.CodeClassSource)
		f.Size = append(f.Size, 1)
	}
	for p, want := range map[string][]uint32{"lib.rs": {0}, "b.rs": {1}, "a.rs": {2, 3}, "c.rs": nil} {
		rows, err := g.Files(context.Background(), p)
		require.NoError(t, err)
		entries, err := g.File(p)
		require.NoError(t, err)
		var keys, files []uint32
		for _, r := range rows {
			keys = append(keys, r.Key)
		}
		for _, e := range entries {
			files = append(files, e.Key)
		}
		require.Equal(t, want, keys, p)
		require.Equal(t, want, files, p)
	}
}
