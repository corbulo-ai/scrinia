package golang

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/store"
)

// With a ceiling below a file's size, every file is a part of its own (the unit fragment rides in part 0), and
// every body is still found through the publication record; with the real ceiling it is one part.
func TestPartsSplitOnFileBoundaries(t *testing.T) {
	files := map[string]string{"go.mod": "module p\n\ngo 1.25\n"}
	for i := 0; i < 3; i++ {
		files[fmt.Sprintf("f%d.go", i)] = fmt.Sprintf("package p\n\nfunc F%d(x int) int {\n%s\treturn x\n}\n", i,
			strings.Repeat("\tx = x * 3\n", 200))
	}
	parts := func() (int, *translated) {
		tr := translateAll(t, files)
		require.Len(t, tr.bodies, 3)
		return len(tr.parts), tr
	}
	n, _ := parts()
	require.Equal(t, 1, n)
	saved := partCeiling
	partCeiling = 1024
	defer func() { partCeiling = saved }()
	n, tr := parts()
	require.Equal(t, 3, n)
	for _, b := range tr.parts {
		pb, err := store.Parse(b)
		require.NoError(t, err)
		files := map[uint32]bool{}
		for _, e := range pb.Entries() {
			if e.Kind == store.SecFile || e.Kind == store.SecBody {
				files[e.File] = true
			}
		}
		require.Len(t, files, 1, "a part holds whole files")
	}
}
