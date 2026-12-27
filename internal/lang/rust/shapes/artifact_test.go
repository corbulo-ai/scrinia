package shapes

import (
	"bytes"
	_ "embed"
	"testing"

	"github.com/stretchr/testify/require"
)

//go:embed std.list
var stdList string

//go:embed stubs.list
var stubList string

// The embedded artifacts are intact (Decode verifies every blob and the digest), hold exactly the producer, crates,
// versions, checksums and input digests their lists record, and are written in the format this build reads: the
// gate's check, in-process from in-repo inputs. Regenerating them from the toolchain and the registry
// cache is the developer command rsstubgen (-check compares a regeneration byte for byte).
func TestArtifactsMatchTheirLists(t *testing.T) {
	for _, c := range []struct {
		name string
		load func() (*Artifact, error)
		list string
	}{{"std", Std, stdList}, {"stubs", Stubs, stubList}} {
		a, err := c.load()
		require.NoError(t, err, c.name)
		require.Equal(t, Format, a.Header.Format)
		require.Equal(t, Target, a.Header.Target)
		require.Equal(t, c.list, ListText(&a.Header, c.name), c.name)
	}
	std, err := Std()
	require.NoError(t, err)
	for _, name := range []string{"core", "alloc", "std"} {
		require.Len(t, std.Versions(name), 1, name)
	}
}

func TestDecodeRejectsCorruption(t *testing.T) {
	var buf bytes.Buffer
	h := Header{Generator: "g", Toolchain: "rustc 0", Target: Target, Format: Format,
		Crates: []Crate{{Name: "a", Version: "1.0.0", Source: "s", Blob: 0}}}
	require.NoError(t, Encode(&buf, h, [][]byte{[]byte("one")}))
	a, err := Decode(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, "one", string(a.Record(a.Versions("a")[0])))
	h.Format = Format + 1
	buf.Reset()
	require.NoError(t, Encode(&buf, h, [][]byte{[]byte("one")}))
	_, err = Decode(bytes.NewReader(buf.Bytes()))
	require.ErrorContains(t, err, "format")
}
