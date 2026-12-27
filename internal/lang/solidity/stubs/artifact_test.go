package stubs_test

import (
	"bytes"
	_ "embed"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/solidity"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity/stubs"
)

//go:embed stubs.list
var list string

// The embedded artifact is intact (Decode checks every blob and the digest), was produced as stubs.list records
// (producer lines, then every package's version, layout, tag, commit, input digest, file count and licence), and is
// written in the formats this build reads: the gate's check, which needs no clone of any package. The artifact is
// regenerated only by running solstubgen by hand; solstubgen -check compares it with its inputs.
func TestArtifactMatchesItsList(t *testing.T) {
	a, err := stubs.Load()
	require.NoError(t, err)
	got := a.Header.ProducerLines()
	for i := range a.Header.Packages {
		got = append(got, stubs.ListLine(&a.Header.Packages[i]))
	}
	var want []string
	for _, l := range strings.Split(strings.TrimSpace(list), "\n") {
		if !strings.HasPrefix(l, "#") {
			want = append(want, l)
		}
	}
	require.Equal(t, want, got)
	regen := "regenerate stubs.bin.gz with solstubgen (CHANGING.md): "
	require.Equal(t, solidity.RecordLayout(), a.Header.Records, regen+"the header record layout changed")
	v := a.Versions("@openzeppelin/contracts")
	require.Len(t, v, 2)
	require.Equal(t, "openzeppelin-contracts", v[0].Repo)
	require.Equal(t, "contracts", v[0].Root)
}

func TestDecodeRejectsCorruption(t *testing.T) {
	files := []stubs.File{{Path: "A.sol", SHA: "aa", Len: 1}}
	h := stubs.Header{Generator: "g", Packages: []stubs.Package{{Name: "p", Version: "1.0.0", Files: files,
		InputDigest: stubs.InputDigest(files)}}}
	var buf bytes.Buffer
	require.NoError(t, stubs.Encode(&buf, h, [][]byte{[]byte("record")}))
	a, err := stubs.Decode(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, "record", string(a.Data(a.Versions("p")[0])))

	_, err = stubs.Decode(bytes.NewReader(buf.Bytes()[:buf.Len()-4]))
	require.Error(t, err)

	// A package whose recorded files do not hash to its input digest.
	bad := h
	bad.Packages = []stubs.Package{h.Packages[0]}
	bad.Packages[0].Files = []stubs.File{{Path: "A.sol", SHA: "bb", Len: 1}}
	buf.Reset()
	require.NoError(t, stubs.Encode(&buf, bad, [][]byte{[]byte("record")}))
	_, err = stubs.Decode(bytes.NewReader(buf.Bytes()))
	require.ErrorContains(t, err, "input digest")

	h.Packages = append(h.Packages, h.Packages[0])
	buf.Reset()
	require.NoError(t, stubs.Encode(&buf, h, [][]byte{[]byte("record")}))
	_, err = stubs.Decode(bytes.NewReader(buf.Bytes()))
	require.ErrorContains(t, err, "twice")
}
