package stdlib_test

import (
	"bytes"
	_ "embed"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/typescript"
	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stdlib"
)

//go:embed std.list
var list string

// The embedded artifact is intact, is of the pinned typescript and @types/node, holds exactly the inputs std.list
// records, and is what this build's translator writes from them: of its formats and translated by it (the record
// holds values of the translator's version, so an artifact of another translator is stale: tsstubgen -check fails
// on it, and so does this test).
func TestArtifactMatchesItsRecordedInputs(t *testing.T) {
	a, err := stdlib.Load()
	require.NoError(t, err)
	require.Equal(t, "5.9.3", a.Header.TypeScript)
	require.Equal(t, "25.3.3", a.Header.Node)
	got := []string{"typescript " + a.Header.TypeScript, "@types/node " + a.Header.Node}
	for _, l := range a.Header.Libs {
		got = append(got, stdlib.ListLine(l.Name, l.File))
	}
	for _, f := range a.Header.NodeFiles {
		got = append(got, stdlib.ListLine("@types/node", f))
	}
	var want []string
	for _, l := range strings.Split(strings.TrimSpace(list), "\n") {
		if !strings.HasPrefix(l, "#") {
			want = append(want, l)
		}
	}
	require.Equal(t, want, got)
	require.Equal(t, typescript.RecordLayout(), a.Header.Records, "regenerate std.bin.gz with tsstubgen -mode standard")
}

// lib.d.ts (the ES5 target's default) references es5, dom, webworker.importscripts and scripthost, and es5
// references decorators and decorators.legacy, as their /// <reference lib> lines say (in artifact order: lib.d.ts
// sorts first); es2015 reaches its parts and es5 but not the DOM.
func TestLibClosure(t *testing.T) {
	a, err := stdlib.Load()
	require.NoError(t, err)
	libs, missing := a.Closure([]string{"lib"})
	require.Empty(t, missing)
	require.Equal(t, []string{"lib", "decorators", "decorators.legacy", "dom", "es5", "scripthost", "webworker.importscripts"}, libs)
	libs, _ = a.Closure([]string{"es2015"})
	require.Contains(t, libs, "es2015.collection")
	require.Contains(t, libs, "es5")
	require.NotContains(t, libs, "dom")
	_, missing = a.Closure([]string{"es1999"})
	require.Equal(t, []string{"es1999"}, missing)
	require.Equal(t, []string{"es2020", "esnext.disposable", "esnext.float16"}, a.Header.NodeRefs)
}

func TestDecodeRejectsCorruption(t *testing.T) {
	h := stdlib.Header{Generator: "g", Libs: []stdlib.Lib{{Name: "es5", Refs: []string{"missing"}}}}
	var buf bytes.Buffer
	require.NoError(t, stdlib.Encode(&buf, h, []byte("record")))
	_, err := stdlib.Decode(bytes.NewReader(buf.Bytes()))
	require.ErrorContains(t, err, "references lib missing")
	h.Libs[0].Refs = nil
	buf.Reset()
	require.NoError(t, stdlib.Encode(&buf, h, []byte("record")))
	a, err := stdlib.Decode(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	require.Equal(t, "record", string(a.Record))
	_, err = stdlib.Decode(bytes.NewReader(buf.Bytes()[:buf.Len()-3]))
	require.Error(t, err)
}
