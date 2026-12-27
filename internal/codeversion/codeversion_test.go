package codeversion

import (
	"embed"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

// TestOf: a package's version moves with its own code only. A comment edit and a test file move nothing; a code
// edit does; no sources is an error, never a zero version.
func TestOf(t *testing.T) {
	src := fstest.MapFS{"a.go": {Data: []byte("package p\n\nfunc F() int { return 1 }\n")}}
	v, err := Of(src)
	require.NoError(t, err)
	require.NotEqual(t, [32]byte{}, v)

	commented := fstest.MapFS{
		"a.go":      {Data: []byte("package p\n\n// F is one.\nfunc F() int { return 1 } // one\n")},
		"a_test.go": {Data: []byte("package p\n\nfunc TestF() {}\n")},
	}
	w, err := Of(commented)
	require.NoError(t, err)
	require.Equal(t, v, w)

	changed := fstest.MapFS{"a.go": {Data: []byte("package p\n\nfunc F() int { return 2 }\n")}}
	x, err := Of(changed)
	require.NoError(t, err)
	require.NotEqual(t, v, x)

	_, err = Of(fstest.MapFS{"a_test.go": {Data: []byte("package p\n")}})
	require.Error(t, err)
}

//go:embed *.go
var ownSource embed.FS

//go:embed strip.go
var oneFile embed.FS

// TestOf_embeddedOnce: an embedded source's version is the one its files give, each source its own, and a second call works
// nothing out again. A source of another kind is read at every call: one that changed has another version.
func TestOf_embeddedOnce(t *testing.T) {
	for _, src := range []embed.FS{ownSource, oneFile} {
		v, err := Of(src)
		require.NoError(t, err)
		w, err := Of(struct{ fs.FS }{src}) // no embed.FS: worked out from the files
		require.NoError(t, err)
		require.Equal(t, w, v)
		require.LessOrEqual(t, testing.AllocsPerRun(10, func() { _, _ = Of(src) }), 2.0, "worked out again")
	}
	a, err := Of(ownSource)
	require.NoError(t, err)
	b, err := Of(oneFile)
	require.NoError(t, err)
	require.NotEqual(t, a, b)

	src := fstest.MapFS{"a.go": {Data: []byte("package p\n")}}
	v, err := Of(src)
	require.NoError(t, err)
	src["a.go"].Data = []byte("package q\n")
	w, err := Of(src)
	require.NoError(t, err)
	require.NotEqual(t, v, w)
}
