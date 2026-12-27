package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// TestCopiesUnnamed_ofAnOlderIndex: an index made before the published names were stored says how many copies of library files
// it holds without them; one that stores the names, and one with no copies, says none.
func TestCopiesUnnamed_ofAnOlderIndex(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		version int
		label   string
		want    int64
	}{{publishedSince - 1, model.CoverageSharedIdentity, 6}, {publishedSince, model.CoverageSharedIdentity, 0},
		{publishedSince - 1, "another line", 0}, {publishedSince - 1, "Alang " + model.CoverageSharedIdentity, 6}} {
		m := &store.ManifestRecord{}
		in := model.NewInterner(&m.Strings)
		m.Coverage.Stage, m.Coverage.Label, m.Coverage.N = []model.Stage{model.StageResolve}, []model.StrIx{in.Intern(tt.label)}, []int64{6}
		gr := &Graph{g: &store.Generation{Pointer: store.Pointer{Model: tt.version}, Manifest: *m}}
		require.Equal(t, tt.want, (&reader{gr: gr}).CopiesUnnamed(), "model %d, %s", tt.version, tt.label)
	}
}
