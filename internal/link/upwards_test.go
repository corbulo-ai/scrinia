package link

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestUpwards: the ends of a climb, each once.
func TestUpwards(t *testing.T) {
	t.Parallel()
	for dir, want := range map[string][]string{
		"/a/b": {"/a/b", "/a", "/"}, "/": {"/"}, "a/b": {"a/b", "a", "."}, "a": {"a", "."}, ".": {"."}, "..": {"..", "."}, "../a": {"../a", "..", "."}, "": nil,
	} {
		require.Equal(t, want, slices.Collect(upwards(dir)), dir)
	}
	for d := range upwards("/a/b") {
		require.Equal(t, "/a/b", d, "a climb stopped goes no further")
		break
	}
}

// TestClimbsEnd: what looks for a file in a directory and those above it ends where none holds one, also in a directory not written from the root.
func TestClimbsEnd(t *testing.T) {
	t.Parallel()
	command := func(words ...string) func(r *scripter, dir string) {
		return func(r *scripter, dir string) {
			c := &buildstep.Command{Dir: dir}
			for _, w := range words {
				c.Words = append(c.Words, catalog.CommandWord{Text: w, Exact: true})
			}
			r.command(c, nil)
		}
	}
	rules := []catalog.CommandRule{
		{Words: []string{"pk"}, Scripts: &catalog.ScriptForms{File: "pk.json", Above: true, Run: []string{"run"}}},
		{Words: []string{"cc"}, Compiles: &catalog.CompileForm{File: "cc.json"}},
		{Words: []string{"ld"}, Settings: []string{"ld.json"}, Loads: []catalog.LoadForm{{Names: []string{"*"}}}},
		{Words: []string{"tt"}, Tests: true, TestFiles: &catalog.TestForm{Config: []string{"tt.json"}}},
	}
	for name, do := range map[string]func(r *scripter, dir string){
		"scripts of a package": command("pk", "run", "s"), "configuration of a compiler": command("cc"), "settings of a tool": command("ld", "x"), "configuration of tests": command("tt"),
		"manager":              func(r *scripter, dir string) { r.manager(&catalog.ScriptCall{File: "pk.json", Lock: "pk.lock"}, dir) },
		"packages it is of":    func(r *scripter, dir string) { r.installs(&catalog.ScriptCall{File: "pk.json"}, dir, "pk.json") },
		"programs of packages": func(_ *scripter, dir string) { binPaths(dir) },
		"nearest file":         func(r *scripter, dir string) { r.nearest(dir, "m") },
		"file above":           func(r *scripter, dir string) { r.fileAbove(dir, "m") },
	} {
		for _, dir := range []string{"app/x", "app", ".", "..", "/app", "/", ""} {
			done := make(chan struct{})
			go func() {
				defer close(done)
				do(&scripter{files: &startFiles{}, tree: &tree{}, rules: rules, in: map[string]bool{}, look: func(string, bool) startWay { return startWay{none: true} }}, dir)
			}()
			ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
			select {
			case <-done:
				stop()
			case <-ctx.Done():
				stop()
				require.FailNow(t, "it does not end", "%s in %q", name, dir)
			}
		}
	}
}
