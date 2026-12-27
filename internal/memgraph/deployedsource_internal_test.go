package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// TestSourceOf: a record's commit is a prefix of the checkout's; what is no commit is not compared.
func TestSourceOf(t *testing.T) {
	t.Parallel()
	for _, x := range [][3]string{
		{"645fbc2e", "645fbc2e00", query.SourceOfRecordedCommit}, {"645FBC2E", "645fbc2e00", query.SourceOfRecordedCommit},
		{"645fbc2e", "1e1d8e9a00", query.SourceOfOtherCommit}, {"", "1e1d8e9a00", query.SourceOfUnknownCommit},
		{"645fbc2e", "", query.SourceOfUnknownCommit}, {"645fbc2e", "main", query.SourceOfUnknownCommit},
	} {
		require.Equal(t, x[2], sourceOf(x[0], x[1]), "%q against %q", x[0], x[1])
	}
}

// TestLibraryOf: a path below a library's directory is of that library, at the commit its requirement states, and the
// deepest directory above it counts. Project p requires lib/core at a commit and lib/core/lib/inner at none.
func TestLibraryOf(t *testing.T) {
	t.Parallel()
	gr := &Graph{g: &store.Generation{}}
	m := &gr.g.Manifest
	in := model.NewInterner(&m.Strings)
	m.Modules.Name = []model.StrIx{in.Intern("p"), in.Intern("core"), in.Intern("inner")}
	m.Modules.Manifest = []model.StrIx{in.Intern("p/build.toml"), model.NoStr, model.NoStr}
	q := &m.Requirements
	q.From, q.To = []uint32{0, 0}, []uint32{1, 2}
	q.Form = []model.RequireForm{model.FormPath, model.FormPath}
	q.Requested = []model.StrIx{in.Intern("lib/core"), in.Intern("lib/core/lib/inner")}
	q.Revision = []model.StrIx{in.Intern("59d3ecf5"), model.NoStr}
	require.Equal(t, "a file of the library core (p/lib/core) at its commit 59d3ecf5", gr.libraryOf("p/lib/core/src/Pool.sol"))
	require.Equal(t, "a file of the library inner (p/lib/core/lib/inner), whose commit no file read states", gr.libraryOf("p/lib/core/lib/inner/A.sol"))
	require.Equal(t, "there is no file lib/core/src/Pool.sol", gr.libraryOf("lib/core/src/Pool.sol"), "another project's directory")
	require.Equal(t, "there is no file p/lib/core2/A.sol", gr.libraryOf("p/lib/core2/A.sol"))
}
