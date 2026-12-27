package scope

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A glob with a path names files by where they are: its segments match consecutive path segments starting at any
// directory (as a directory pattern matches anywhere), "**" stands for any number of directories, and a glob that
// ends at a directory names everything below it. A sibling directory, or a deeper file under a one-segment "*", is
// not named. A glob without a path stays a base-name glob.
func TestIgnoreMatcher_PathGlobs(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		path    string
		want    bool
	}{
		{"api/*.pb.go", "api/gobgp.pb.go", true},
		{"api/*.pb.go", "internal/api/gobgp.pb.go", true},
		{"api/*.pb.go", "api/gobgp.go", false},
		{"api/*.pb.go", "api/v2/gobgp.pb.go", false},
		{"api/*.pb.go", "webapi/gobgp.pb.go", false},
		{"api/*.pb.go", "apis/gobgp.pb.go", false},
		{"pkg/**/zz_generated*.go", "pkg/apis/v1/zz_generated.deepcopy.go", true},
		{"pkg/**/zz_generated*.go", "pkg/zz_generated.deepcopy.go", true},
		{"pkg/**/zz_generated*.go", "cmd/apis/zz_generated.deepcopy.go", false},
		{"pkg/**/zz_generated*.go", "pkg/apis/v1/types.go", false},
		{"**/*_test.go", "a/b/c_test.go", true},
		{"**/*_test.go", "c_test.go", true},
		{"**/*_test.go", "a/b/c.go", false},
		{"examples/*/dist/", "examples/react/dist/bundle.js", true},
		{"examples/*/dist/", "examples/react/dist/js/chunk.js", true},
		{"examples/*/dist/", "examples/react/src/app.js", false},
		{"examples/*/dist/", "dist/bundle.js", false},
		{"pkg/packet/bgp/*_string.go", "pkg/packet/bgp/attr_string.go", true},
		{"pkg/packet/bgp/*_string.go", "pkg/packet/bmp/attr_string.go", false},
		// no path: the file's base name, wherever it is — unchanged
		{"*.pb.go", "api/v2/gobgp.pb.go", true},
		{"*_test.*", "a/b/c_test.py", true},
	} {
		m := CompileIgnorePatterns([]string{tc.pattern})
		assert.Equal(t, tc.want, m.Match(tc.path), "%s on %s", tc.pattern, tc.path)
	}
	m := CompileIgnorePatterns([]string{"examples/*/dist/", "pkg/**/gen/"})
	assert.True(t, m.MatchDirectory("examples/react/dist"), "a walk skips the directory a path glob names")
	assert.True(t, m.MatchDirectory("examples/react/dist/js"))
	assert.False(t, m.MatchDirectory("examples/react"))
	assert.True(t, m.MatchDirectory("pkg/a/b/gen"))
	assert.False(t, m.MatchDirectory("pkg/a/b"))
	require.NoError(t, ValidateIgnorePatterns([]string{"api/*.pb.go", "pkg/**/zz_generated*.go"}))
	require.ErrorContains(t, ValidateIgnorePatterns([]string{"api/[bad"}), `"api/[bad"`)
}
