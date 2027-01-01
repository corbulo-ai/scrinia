package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPatternCovers(t *testing.T) {
	for _, tt := range []struct {
		pattern, path string
		yes, known    bool
	}{
		{"/**", "/", true, true}, {"/a/**", "/a", true, true}, {"/a/**", "/a/b/c", true, true}, {"/a/**", "/ab", false, true},
		{"/a/*", "/a/b", true, true}, {"/a/*", "/a/b/c", false, true}, {"/a/*", "/a/{id}", true, true},
		{"/a/me", "/a/{id}", false, false}, {"/a/me", "/b/{id}", false, true}, {"/a/me/x", "/a/{id}/y", false, true},
		{"/a/{id}", "/a/b", true, true}, {"/**/x", "/a/b/x", true, true}, {"/**/x", "/a/b/y", false, true}, {"/**/x", "/a/{v}", false, false},
		{"/*.js", "/m.js", true, true}, {"/*.js", "/m.css", false, true}, {"/a/{id:[0-9]+}", "/a/b", false, false},
		{"/a", "/${app}/x", false, true}, {"/a/x", "/${app}/x", false, false},
	} {
		yes, known := patternCovers(tt.pattern, tt.path)
		require.Equal(t, [2]bool{tt.yes, tt.known}, [2]bool{yes && known, known}, "%s over %s", tt.pattern, tt.path)
	}
}
