package main

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/readcmd"
)

// The program holds the generation that its flags name, writes what the command answers and gives the generation back; one that is not
// there is not answered. It is not run beside other tests, since it sets the memory limit of the process and its stdout.
func TestProgram(t *testing.T) {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(-1))
	store := storeOf(t, dividing)
	run := func(repository string, command ...string) (int, string) {
		t.Helper()
		to, err := os.Create(filepath.Join(t.TempDir(), "answers"))
		ok(t, err)
		before := os.Stdout
		os.Stdout = to
		code := answer(t.Context(), append([]string{"-store", store, "-project", "p", "-repository", repository, "-claim", "1073741824", "-width", "2"}, command...))
		os.Stdout = before
		ok(t, to.Close())
		text, err := os.ReadFile(to.Name())
		ok(t, err)
		return code, string(text)
	}
	for range 2 { // the second finds it given back
		if code, text := run("r", "map", "function", "m.never"); code != readcmd.ExitAnswered || !strings.Contains(text, "m.never") {
			t.Errorf("map: exit %d\n%s", code, text)
		}
	}
	if code, text := run("r", "model", "function", "m.always"); code != readcmd.ExitAnswered || !strings.Contains(text, "1 rows, ") {
		t.Errorf("model: exit %d\n%s", code, text)
	}
	if code, text := run("other", "map"); code == readcmd.ExitAnswered || text != "" {
		t.Errorf("a repository that is not there: exit %d\n%s", code, text)
	}
	if code, _ := run("r", "gql", "schema"); code != readcmd.ExitRefused {
		t.Errorf("no command of this program: exit %d", code)
	}
}
