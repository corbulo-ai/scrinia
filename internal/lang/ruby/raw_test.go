package ruby

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang/ruby/rbemit"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// asJSON is node n as encoding/json reads the object it was written from.
func asJSON(n *Node) any {
	if n == nil {
		return nil
	}
	out := map[string]any{"t": n.T, "s": json.Number(fmt.Sprint(n.S)), "e": json.Number(fmt.Sprint(n.E))}
	if n.Flags != nil {
		fs := []any{}
		for _, f := range n.Flags {
			fs = append(fs, f)
		}
		out["f"] = fs
	}
	if n.Lossy {
		out["lossy"] = true
	}
	for _, f := range n.fields {
		switch f.kind {
		case fNode:
			out[f.name] = asJSON(f.node)
		case fList, fStrs:
			l := []any{}
			for _, x := range f.list {
				l = append(l, asJSON(x))
			}
			for _, x := range f.strs {
				l = append(l, x)
			}
			out[f.name] = l
		case fStr:
			out[f.name] = f.str
		case fNum:
			out[f.name] = json.Number(f.str)
		case fNull:
			out[f.name] = nil
		}
	}
	return out
}

// emitted are the documents the emitter writes of files.
func emitted(t *testing.T, files map[string]string) map[string][]byte {
	t.Helper()
	ruby, err := exec.LookPath("ruby" + rbemit.Versions[0])
	require.NoError(t, err)
	rb, err := rbemit.New(t.Context(), ruby)
	require.NoError(t, err)
	tb, err := newTable()
	require.NoError(t, err)
	dir, paths := t.TempDir(), []string{}
	for p, text := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, p), []byte(text), 0o600))
		paths = append(paths, p)
	}
	out := map[string][]byte{}
	require.NoError(t, rb.Run(t.Context(), dir, tb.types, paths, func(p string, b []byte) error {
		out[p] = append([]byte{}, b...)
		return nil
	}))
	return out
}

// TestDecode: a document is read as encoding/json reads it, whatever its strings and numbers hold.
func TestDecode(t *testing.T) {
	core, err := os.ReadFile("core.rb")
	require.NoError(t, err)
	docs := emitted(t, map[string]string{
		"core.rb":  string(core),
		"empty.rb": "",
		"odd.rb": "# a comment\nx = \"tab\\t quote \\\" back\\\\ nul\\0 \\u00e9 \\u{1f600} é 😀 </script> \\u2028\"\n" +
			"y = [1, -2, 123456789012345678901234567890, 1.5e300, 2.0, 3r, 4i, nil, :sym, %w[a b], /re\\/x/mi]\n" +
			"def m(a, b = 1, *c, d:, e: 2, **f, &g) = a&.b(*c, **f, &g)\nz = <<~T\n  text #{x}\nT\n__END__\ndata\n",
		"lossy.rb": "s = \"\xff\xfe bytes\"\n",
		"bad.rb":   "def (\n",
	})
	require.Len(t, docs, 5)
	for p, b := range docs {
		var want struct {
			Path     string      `json:"path"`
			Tree     any         `json:"tree"`
			Comments [][2]uint32 `json:"comments"`
			End      *int64      `json:"end"`
			Errors   []rejection `json:"errors"`
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		require.NoError(t, dec.Decode(&want), p)
		d, err := decode(b)
		require.NoError(t, err, p)
		require.Equal(t, want.Path, d.path)
		require.Equal(t, want.Tree, asJSON(d.tree), p)
		require.Equal(t, want.Comments, d.comments, p)
		require.Equal(t, want.Errors, d.errors, p)
		if want.End == nil {
			require.Equal(t, int64(-1), d.end, p)
		} else {
			require.Equal(t, *want.End, d.end, p)
		}
	}
	require.True(t, docs["lossy.rb"] != nil && len(docs["odd.rb"]) > 0)
	require.Equal(t, "a document with no tree", decodeTree(docs["bad.rb"]).err.Error())

	// a document cut off anywhere is an error, never a tree of what came before
	odd := docs["odd.rb"]
	for i := range len(odd) {
		if _, err := decode(odd[:i]); i < len(odd)-1 || odd[len(odd)-1] == '}' {
			require.Error(t, err, "cut at %d of %d", i, len(odd))
		}
	}
	for _, b := range []string{
		`{"tree": {"t": "X", "s": 0, "e": 1, "f": 1}}`, `{"tree": {"t": "X", "s": -1, "e": 1}}`, `{"tree": {"t": "X", "s": 0, "e": 1, "v": true}}`,
		`{"tree": {"t": "X", "s": 0, "e": 1, "v": 01}}`, `{"tree": {"t": "X", "s": 0, "e": 1, "v": [1]}}`, `{"tree": {"t": "X" "s": 0}}`,
		`{"tree": {"t": "X", "s": 0, "e": 1,}}`, "{\"tree\": {\"t\": \"a\nb\"}}", `{"other": 1}`, `[]`, `{"tree": "x"}`,
	} {
		_, err := decode([]byte(b))
		require.Error(t, err, b)
	}
}

// TestPatternFlags: a pattern keeps the flags written behind it, as a literal and where a part of it is put in: /^\/a/i takes
// what /^\/a/ refuses.
func TestPatternFlags(t *testing.T) {
	ruby, err := exec.LookPath("ruby" + rbemit.Versions[0])
	require.NoError(t, err)
	rb, err := rbemit.New(t.Context(), ruby)
	require.NoError(t, err)
	l, err := New(rb)
	require.NoError(t, err)
	tr := langtest.Translate(t, l, map[string]string{"a.rb": `def f(a)
  [/a/, /b/i, %r{/c/d}mx, /e/n, /f/o]
end

def g(a)
  [/x#{a}/, /y#{a}/mi]
end
`}, func([]byte) (struct{}, error) { return struct{}{}, nil })
	require.Empty(t, tr.Errs)
	literals := func(name string, kind model.LitKind) (out []string) {
		for n, b := range tr.Bodies {
			if !strings.HasSuffix(n, name) {
				continue
			}
			for i, k := range b.Lits.Kind {
				if k == kind {
					out = append(out, b.Strings.At(b.Lits.Text[i]))
				}
			}
		}
		return out
	}
	require.Equal(t, []string{"/a/", "/b/i", "//c/d/mx", "/e/n", "/f/o"}, literals("#f", model.LitRegex))
	require.Contains(t, literals("#g", model.LitInt), "5", "Regexp::IGNORECASE and MULTILINE, as Regexp.new takes them")
}
