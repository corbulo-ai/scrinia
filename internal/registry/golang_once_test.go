package registry

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The Go language is built once per process and shared by the language list and the catalogue's Standard tier:
// building it hashes the language's sources and the shared helpers, so a second build repeats that work. The
// registry names golang.New in one place, and the language list holds that one instance.
func TestGoLanguageBuiltOnce(t *testing.T) {
	src, err := os.ReadFile("registry.go")
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(string(src), "golang.New"), "registry.go must build the Go language in exactly one place")
	g, err := goLanguage()
	require.NoError(t, err)
	ls, err := Languages()
	require.NoError(t, err)
	require.Same(t, g, ls[0], "the language list holds the one Go language")
}
