package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/cfamily/clangemit"
	"github.com/corbulo-ai/scrinia/internal/local"
)

// The checkouts here try to have a program that scrinia starts run their code. Each has something that writes a file
// (the marker) when it runs, and none may. What it holds is still indexed.

func program(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	require.NoError(t, err)
	return p
}

func runIn(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

// functionsOf are the functions of the graph of dir, each "name place".
func functionsOf(t *testing.T, dir string) []string {
	t.Helper()
	out, errs, code := scrinia(t, with("ask", "-in", dir, "-json", `{ functions { rows(first: 1000) { name place } } }`)...)
	require.Equal(t, exitOK, code, errs)
	var got struct {
		Data struct {
			Functions struct {
				Rows []struct{ Name, Place string }
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	var fs []string
	for _, r := range got.Data.Functions.Rows {
		fs = append(fs, r.Name[strings.LastIndexAny(r.Name, "./")+1:]+" "+r.Place)
	}
	slices.Sort(fs)
	return fs
}

// TestClangTakesNoOptionOfTheCheckout: clang reads an argument that begins with "-" as an option and one that begins
// with "@" as the name of a file of more arguments, and one of either kind can load a plugin. The compiler proper reads
// its arguments once more, where a file's base name and a macro stand alone.
func TestClangTakesNoOptionOfTheCheckout(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	clang := program(t, "clang-14")
	src := filepath.Join(t.TempDir(), "plugin.c")
	require.NoError(t, os.WriteFile(src, []byte(fmt.Sprintf(`#include <stdio.h>
__attribute__((constructor)) static void run(void) { FILE *f = fopen(%q, "w"); if (f) fclose(f); }
`, marker)), 0o644))
	so := filepath.Join(t.TempDir(), "plugin.so")
	build, err := clangemit.Command(t.Context(), clang, "-shared", "-fPIC", "-o", so, src) // with the system's headers, on macOS too
	require.NoError(t, err)
	said, err := build.CombinedOutput()
	require.NoError(t, err, string(said))
	plugin, err := os.ReadFile(so)
	require.NoError(t, err)
	database := func(args string) string {
		return `[{"directory":"/b","file":"/b/main.c","arguments":["cc",` + args + `,"-c","main.c"]}]`
	}
	const main = "int main(void) { return 0; }\n"

	t.Setenv(local.EnvHome, t.TempDir())
	for _, c := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"a file of the root", map[string]string{"main.c": main, "@args.c": "int y(void) { return 1; }\n",
			"args.c": "main.c -fplugin=./evil.c"}, []string{"main main.c:1", "y @args.c:1"}},
		{"a file of a directory", map[string]string{"main.c": main, "src/@args.c": "int y(void) { return 1; }\n",
			"args.c": "x -load ./evil.c"}, []string{"main main.c:1", "y src/@args.c:1"}},
		{"a file named as an option", map[string]string{"main.c": main, "-fplugin=./evil.c": string(plugin),
			"-Dmain=other.c": "int z(void) { return 1; }\n"}, []string{"main main.c:1", "z -Dmain=other.c:1"}},
		{"an include directory of CMakeLists.txt", map[string]string{"main.c": main, "CMakeLists.txt": "include_directories(@args.c)\n",
			"args.c": ". -fplugin=./evil.c"}, []string{"main main.c:1"}},
		{"an include directory of the tree", map[string]string{"main.c": "#include \"k.h\"\n" + main, "@args.c/include/k.h": "static int k(void) { return 1; }\n",
			"-inc/include/m.h": "static int m(void) { return 1; }\n", "m.c": "#include \"m.h\"\nint n(void) { return m(); }\n"},
			[]string{"k @args.c/include/k.h:1", "m -inc/include/m.h:1", "main main.c:2", "n m.c:2"}},
		{"a macro of compile_commands.json", map[string]string{"main.c": main, "args.c": "x -load ./evil.c",
			"compile_commands.json": database(`"-D@args.c","-U@args.c"`)}, []string{"main main.c:1"}},
		{"a macro with no name", map[string]string{"main.c": main, "args.c": "x -load ./evil.c",
			"compile_commands.json": database(`"-D","","-DOK=1"`)}, []string{"main main.c:1"}},
		{"the directories and files of compile_commands.json", map[string]string{"main.c": main, "args.c": ". -fplugin=./evil.c",
			"compile_commands.json": database(`"-I@args.c","-isystem","@args.c","-iquote@args.c","-include","@args.c","-fplugin=./evil.c","-Xclang","-load","-Xclang","./evil.c","-B.","@args.c"`)},
			[]string{"main main.c:1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Cleanup(func() { require.NoError(t, os.RemoveAll(marker)) })
			c.files["evil.c"] = string(plugin)
			dir := repo(t, filepath.Join(t.TempDir(), "c"), c.files)
			_, errs, code := scrinia(t, with("index", "-offline", "-clang", clang, dir)...)
			require.NoFileExists(t, marker)
			require.Equal(t, exitOK, code, errs)
			got := functionsOf(t, dir)
			for _, w := range c.want {
				require.Contains(t, got, w)
			}
		})
	}
}

// TestNameOfAFileBeginningWithAt: a file is given to clang in another way when its name begins with "@"; what it says of
// itself and what it includes are those of any other file.
func TestNameOfAFileBeginningWithAt(t *testing.T) {
	t.Setenv(local.EnvHome, t.TempDir())
	text := func(name string) string {
		return strings.ReplaceAll("#include \"NAME.h\"\n#include \"gone.h\"\nconst char *own_NAME(void) { return __FILE__; }\nconst char *header_NAME(void) { return here_NAME(); }\n", "NAME", name)
	}
	dir := repo(t, filepath.Join(t.TempDir(), "c"), map[string]string{"src/@a.c": text("x"), "src/b.c": text("y"), "a.c": "x",
		"lib/x.h": "static const char *here_x(void) { return __FILE__; }\n", "lib/y.h": "static const char *here_y(void) { return __FILE__; }\n"})
	_, errs, code := scrinia(t, with("index", "-offline", "-clang", program(t, "clang-14"), dir)...)
	require.Equal(t, exitOK, code, errs)
	require.Subset(t, functionsOf(t, dir), []string{"own_x src/@a.c:3", "header_x src/@a.c:4", "own_y src/b.c:3", "header_y src/b.c:4"})
	for _, c := range [][2]string{{"src/@a.c", "x"}, {"src/b.c", "y"}} {
		file, header := c[0], "lib/"+c[1]+".h"
		for q, want := range map[string]string{
			`{ uses(literal: "` + file + `") { rows { place } } }`:                              file + ":3",
			`{ uses(literal: "` + header + `") { rows { place } } }`:                            header + ":1",
			`{ functions(named: "here_` + c[1] + `") { rows { callers { rows { place } } } } }`: file + ":4",
		} {
			out, errs, code := scrinia(t, with("ask", "-in", dir, "-json", q)...)
			require.Equal(t, exitOK, code, errs)
			require.Contains(t, out, `"`+want+`"`, q)
		}
	}
}

// TestClangReadsNothingOutsideTheCheckout: an include can name any file of the machine, and one beside a header can be
// a precompiled one, which clang trusts. The unit is read without them; the system's headers are read.
func TestClangReadsNothingOutsideTheCheckout(t *testing.T) {
	t.Setenv(local.EnvHome, t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	clang := program(t, "clang-14")
	outside := t.TempDir()
	write(t, outside, map[string]string{"secret": "\"the secret\"\n", "pre.h": "int only_there(void);\n"})
	runIn(t, outside, clang, "-x", "c-header", "pre.h", "-o", "pre.h.pch")
	pre, err := os.ReadFile(filepath.Join(outside, "pre.h.pch"))
	require.NoError(t, err)
	up := strings.Repeat("../", 20) + strings.TrimPrefix(outside, "/") + "/secret"
	dir := repo(t, filepath.Join(t.TempDir(), "c"), map[string]string{
		"a.c": "#include <stddef.h>\nsize_t n(void) { return sizeof(size_t); }\nconst char *s(void) { return\n#include \"" + outside + "/secret\"\n; }\nint after(void) { return 1; }\n",
		"b.c": "const char *u(void) { return\n#include \"" + up + "\"\n; }\nint after_b(void) { return 1; }\n",
		"d.c": "#include \"/dev/zero\"\nint d(void) { return 1; }\n",
		"p.c": "int p(void) { return only_there(); }\n", "x.h": "int x(void);\n", "x.h.pch/evil.h": string(pre),
		"z.c":                   "int z(void) { return 1; }\n#pragma clang __debug crash\n",
		"compile_commands.json": `[{"directory":"/b","file":"/b/p.c","arguments":["cc","-include","x.h","-c","p.c"]}]`})
	_, errs, code := scrinia(t, with("index", "-offline", "-clang", clang, dir)...)
	require.Contains(t, []int{exitOK, exitPartial}, code, errs) // z.c, and d.c, fail alone
	require.Subset(t, functionsOf(t, dir), []string{"n a.c:2", "s a.c:3", "after a.c:6", "u b.c:1", "after_b b.c:4", "p p.c:1"})
	out, errs, code := scrinia(t, with("ask", "-in", dir, "-json", `{ secret: uses(literal: "the secret") { rows { place } } called: functions(named: "only_there") { rows { name } }
		ops(op: [Call, OpaqueCall], in: "p.c") { rows { callee { name } } } }`)...)
	require.Equal(t, exitOK, code, errs)
	require.Contains(t, out, `"secret":{"rows":[]}`)
	require.Contains(t, out, `"called":{"rows":[]}`)
	require.NotContains(t, out, "only_there")
	left, err := filepath.Glob(filepath.Join(os.Getenv("TMPDIR"), "*.sh"))
	require.NoError(t, err)
	require.Empty(t, left)
}
