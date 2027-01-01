package rbemit

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// realRuby is the machine's Ruby of the emitter's release, on PATH by its name (ruby3.4, as the Python is python3.13).
func realRuby(t *testing.T) Interpreter {
	ruby, err := exec.LookPath("ruby" + Versions[0])
	require.NoError(t, err, "the Ruby emitter's tests run the Ruby %s on PATH as ruby%s", Versions[0], Versions[0])
	in, err := New(context.Background(), ruby)
	require.NoError(t, err, "the Ruby emitter's tests run the Ruby %s: %s", Versions[0], ruby)
	return in
}

func write(t *testing.T, root string, files map[string]string) {
	for p, src := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(src), 0o644))
	}
}

// types are every node type of the Ruby construct table (lang/ruby's prism_node_types.txt).
func types(t *testing.T) []string {
	b, err := os.ReadFile(filepath.Join("..", "prism_node_types.txt"))
	require.NoError(t, err)
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 0 && !strings.HasPrefix(l, "#") {
			out = append(out, f[0])
		}
	}
	return out
}

// TestNewPinsTheVersion: a Ruby of another version is refused, named; a relative path is refused.
func TestNewPinsTheVersion(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "ruby")
	testexec.Write(t, fake, "#!/bin/sh\nprintf '3.3.6 0.19.0'\n")
	_, err := New(context.Background(), fake)
	require.ErrorContains(t, err, "is Ruby 3.3.6 0.19.0")
	_, err = New(context.Background(), "ruby")
	require.ErrorContains(t, err, "an absolute path is required")
	testexec.Write(t, fake, "#!/bin/sh\nprintf '3.4.6 1.5.1'\n")
	a, err := New(context.Background(), fake)
	require.NoError(t, err)
	b, err := New(context.Background(), fake)
	require.NoError(t, err)
	require.Equal(t, a.Identity, b.Identity)
}

// TestRunWritesEachFileInOrder: a batch's documents come in its files' order, each naming its file; a file Prism
// rejects is a document with its errors, a missing file one naming why it was not read, a node type outside the
// table one naming it; the batch's other files stand. A local read in a block carries the depth of its scope.
func TestRunWritesEachFileInOrder(t *testing.T) {
	in := realRuby(t)
	root := t.TempDir()
	write(t, root, map[string]string{
		"lib/a.rb":   "x = 1\n[1].each { |y| puts x + y }\n",
		"lib/bad.rb": "def f(\n",
		"lib/w.rb":   "while true; end\n",
	})
	var got []string
	docs := map[string]map[string]json.RawMessage{}
	err := in.Run(context.Background(), root, types(t), []string{"lib/a.rb", "lib/bad.rb", "lib/gone.rb", "lib/w.rb"},
		func(p string, doc []byte) error {
			got = append(got, p)
			var d map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(doc, &d))
			docs[p] = d
			return nil
		})
	require.NoError(t, err)
	require.Equal(t, []string{"lib/a.rb", "lib/bad.rb", "lib/gone.rb", "lib/w.rb"}, got)
	require.Contains(t, string(docs["lib/a.rb"]["tree"]), `{"t":"LocalVariableReadNode","s":26,"e":27,"name":"x","depth":1}`)
	require.Contains(t, docs["lib/bad.rb"], "errors")
	require.Contains(t, docs["lib/gone.rb"], "unread")

	tys := types(t)
	var without []string
	for _, ty := range tys {
		if ty != "WhileNode" {
			without = append(without, ty)
		}
	}
	require.NoError(t, in.Run(context.Background(), root, without, []string{"lib/w.rb"}, func(_ string, doc []byte) error {
		require.Contains(t, string(doc), `"unknown":"WhileNode"`)
		return nil
	}))
}

// TestRunReadsNoEnvironment: the emitter's process has none of the worker's environment: a RUBYOPT that would load
// code into it is not seen.
func TestRunReadsNoEnvironment(t *testing.T) {
	in := realRuby(t)
	root := t.TempDir()
	write(t, root, map[string]string{"evil.rb": "raise 'loaded'\n", "a.rb": "1\n"})
	t.Setenv("RUBYOPT", "-r"+filepath.Join(root, "evil.rb"))
	t.Setenv("RUBYLIB", root)
	n := 0
	require.NoError(t, in.Run(context.Background(), root, types(t), []string{"a.rb"}, func(string, []byte) error {
		n++
		return nil
	}))
	require.Equal(t, 1, n)
}

// TestRunReadsAnyName: a line break in a file's name is part of the name, and the batch's other files stand.
func TestRunReadsAnyName(t *testing.T) {
	in := realRuby(t)
	root := t.TempDir()
	files := []string{"a.rb", "x\nb.rb", "y\r.rb", "c.rb"}
	for _, f := range files {
		write(t, root, map[string]string{f: "1\n"})
	}
	var got []string
	require.NoError(t, in.Run(context.Background(), root, types(t), files, func(p string, doc []byte) error {
		require.Contains(t, string(doc), `"tree"`)
		got = append(got, p)
		return nil
	}))
	require.Equal(t, files, got)
}
