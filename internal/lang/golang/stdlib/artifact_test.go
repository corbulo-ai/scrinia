package stdlib

import (
	"bytes"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// The embedded artifact matches the toolchain the code is built with, and its blobs and digest are intact.
func TestArtifactIsCurrent(t *testing.T) {
	a, err := Load()
	require.NoError(t, err)
	require.Equal(t, runtime.Version(), a.Header.Go, "regenerate std.bin.gz with stdgen for this toolchain")
	require.True(t, a.Has("linux/amd64"))
	_, ok := a.Lookup("linux/amd64", "net/http")
	require.True(t, ok)
	require.True(t, a.IsStd("unsafe"))
	require.False(t, a.IsStd("example.com/x"))
	require.Contains(t, a.Header.KnownOS, "plan9")
	// go/build matches every name it knows in file names, not only the ports the toolchain builds
	require.Contains(t, a.Header.KnownOS, "zos")
	require.Contains(t, a.Header.KnownArch, "sparc64")
}

func TestDecodeRejectsCorruption(t *testing.T) {
	var buf bytes.Buffer
	blobs := [][]byte{[]byte("one"), []byte("two")}
	idx := map[string]map[string]int{"linux/amd64": {"a": 0, "b": 1}}
	h := Header{Go: "go1.0", Blobs: []Blob{{SHA: sha("one"), Len: 3}, {SHA: sha("two"), Len: 3}}, Index: idx,
		Digest: Digest(blobs, idx, nil, nil)}
	require.NoError(t, Encode(&buf, h, blobs))
	a, err := Decode(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	got, _ := a.Lookup("linux/amd64", "b")
	require.Equal(t, "two", string(got))

	h.Digest = "0"
	buf.Reset()
	require.NoError(t, Encode(&buf, h, blobs))
	_, err = Decode(bytes.NewReader(buf.Bytes()))
	require.ErrorContains(t, err, "digest")
}
