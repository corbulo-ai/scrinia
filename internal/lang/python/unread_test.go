package python

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
)

// TestTrees_aFileItCannotReadFailsAlone: a file holding a node the reader cannot read (here a def's name written as
// a node, as the emitter writes a type statement's) fails alone: its tree carries the error, and the unit's other
// files are translated without it, what they import from it open. One such statement failed the whole Python program
// of Lido (its resolve is one unit).
func TestTrees_aFileItCannotReadFailsAlone(t *testing.T) {
	l := testLanguage(t)
	dir := t.TempDir()
	files := map[string]string{
		"b.py": "def helper():\n    return 1\n",
		"a.py": "from b import helper\n\n\ndef use():\n    return helper()\n\n\ndef own():\n    return use()\n",
	}
	var outs []front.Output
	for _, name := range []string{"a.py", "b.py"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(files[name]), 0o600))
		out, err := l.Emit(context.Background(), dir, name)
		require.NoError(t, err)
		if name == "b.py" {
			require.Equal(t, 1, bytes.Count(out, []byte(`"name":"helper"`)), "%s", out)
			out = bytes.Replace(out, []byte(`"name":"helper"`), []byte(`"name":{"c":"Name","id":"helper"}`), 1)
		}
		outs = append(outs, front.Output{Path: name, Bytes: out})
	}
	trees, err := l.Trees(outs)
	require.NoError(t, err, "a file the reader cannot read fails alone, never the unit")
	byPath := map[string][]string{}
	for _, f := range trees {
		if f.Err != nil {
			byPath[f.Path] = []string{"error: " + f.Err.Error()}
			continue
		}
		for _, fn := range f.Funcs {
			byPath[f.Path] = append(byPath[f.Path], fn.Name)
		}
	}
	require.Equal(t, map[string][]string{
		"a.py": {"a.use", "a.own", "init:a"},
		"b.py": {"error: FunctionDef at 0: field name: json: cannot unmarshal object into Go value of type string"},
	}, byPath)
}
