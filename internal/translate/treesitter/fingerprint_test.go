package treesitter

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	sitter "github.com/corbulo-ai/scrinia/internal/third_party/go-tree-sitter"
	"github.com/stretchr/testify/require"
)

// sourceOf returns the source file a function of the runtime is compiled from (the vendored module, through
// go.mod's replacement).
func sourceOf(t *testing.T, f any) string {
	t.Helper()
	fn := runtime.FuncForPC(reflect.ValueOf(f).Pointer())
	require.NotNil(t, fn)
	file, _ := fn.FileLine(fn.Entry())
	// built with -trimpath the path begins with the module's name: below the checkout's root, three folders up from here
	if rest, ok := strings.CutPrefix(file, "github.com/corbulo-ai/scrinia/"); ok {
		file = filepath.Join("..", "..", "..", filepath.FromSlash(rest))
	}
	_, err := os.Stat(file)
	require.NoError(t, err, "the runtime's source is not at %s", file)
	return file
}

// TestRuntimeFingerprint recomputes the runtime's fingerprint from its files, as RuntimeFingerprint documents: its
// source files (in the language its functions are compiled from) and its C sources, tests and the value's file left out.
func TestRuntimeFingerprint(t *testing.T) {
	self := sourceOf(t, sitter.RuntimeFingerprint) // the file holding the value, left out of the hash
	dir, ext := filepath.Dir(self), filepath.Ext(self)
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case strings.HasSuffix(rel, "_test"+ext), rel == filepath.Base(self):
		case strings.HasSuffix(rel, ext), strings.HasSuffix(rel, ".c"), strings.HasSuffix(rel, ".h"):
			paths = append(paths, rel)
		}
		return nil
	})
	require.NoError(t, err)
	sort.Strings(paths)
	h := sha256.New()
	field := func(b []byte) {
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(b)))
		h.Write(n[:])
		h.Write(b)
	}
	for _, p := range paths {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		require.NoError(t, err)
		field([]byte(p))
		field(b)
	}
	require.Equal(t, hex.EncodeToString(h.Sum(nil)), sitter.RuntimeFingerprint(),
		"the runtime's sources changed: write the new value into %s (%d files)", self, len(paths))
}
