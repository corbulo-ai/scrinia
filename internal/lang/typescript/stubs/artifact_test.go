package stubs_test

import (
	"bytes"
	_ "embed"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/typescript"
	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stdlib"
	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stubs"
)

//go:embed stubs.list
var list string

// The embedded artifact is intact, holds exactly the packages, versions, input digests and licences stubs.list
// records, and is what this build's translator writes from them: of its formats, over its Standard types and
// translated by it (the check that needs no package source; the artifact is regenerated only by running tsstubgen by
// hand, and tsstubgen -check compares it with its inputs).
func TestArtifactMatchesItsRecordedInputs(t *testing.T) {
	a, err := stubs.Load()
	require.NoError(t, err)
	var got []string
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
	require.Equal(t, typescript.RecordLayout(), a.Header.Records, "regenerate stubs.bin.gz with tsstubgen: the record layout changed")
	std, err := stdlib.Load()
	require.NoError(t, err)
	require.Equal(t, std.Header.Digest, a.Header.Standard, "regenerate stubs.bin.gz with tsstubgen: the Standard types changed")
	s, ok := a.Lookup("npm:react/jsx-runtime")
	require.True(t, ok)
	require.Equal(t, "react", s.Package.Name)
	require.Equal(t, "@types/react", s.Package.TypesPackage())
	require.Equal(t, "jsx-runtime.d.ts", s.Entry.File)
	_, ok = a.Lookup("npm:react/no-such-entry")
	require.False(t, ok)
}

func TestDecodeRejectsCorruption(t *testing.T) {
	h := stubs.Header{Generator: "g", Packages: []stubs.Package{{Name: "p", Version: "1.0.0", Entries: []stubs.Entry{{Module: "npm:p", File: "index.d.ts"}}}}}
	var buf bytes.Buffer
	require.NoError(t, stubs.Encode(&buf, h, [][]byte{[]byte("record")}))
	a, err := stubs.Decode(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	s, ok := a.Lookup("npm:p")
	require.True(t, ok)
	require.Equal(t, "record", string(s.Data))

	bad := buf.Bytes()[:buf.Len()-4]
	_, err = stubs.Decode(bytes.NewReader(bad))
	require.Error(t, err)

	h.Packages[0].Blob = 3
	buf.Reset()
	require.NoError(t, stubs.Encode(&buf, h, [][]byte{[]byte("record")}))
	_, err = stubs.Decode(bytes.NewReader(buf.Bytes()))
	require.ErrorContains(t, err, "names blob 3")
}
