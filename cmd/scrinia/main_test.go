package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The tests run commands as main does. They set SCRINIA_HOME, so none is parallel.

// scrinia runs one command line.
func scrinia(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errs bytes.Buffer
	code = run(context.Background(), streams{&out, &errs}, args)
	return out.String(), errs.String(), code
}

// repo is a git repository of files with one commit.
func repo(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	write(t, dir, files)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "one"}} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	real, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return real
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(text), 0o644))
	}
}

var small = []string{"-memory", "4G", "-cpus", "4"}

func with(command string, rest ...string) []string {
	return append(append([]string{command}, small...), rest...)
}

var api = map[string]string{
	"go.mod": "module example.com/api\n\ngo 1.22\n",
	"main.go": `package main

import "net/http"

func main() {
	http.HandleFunc("GET /orders/{id}", getOrder)
	http.ListenAndServe(":8080", nil)
}

func getOrder(w http.ResponseWriter, r *http.Request) { w.Write([]byte(find(r.PathValue("id")))) }

func find(id string) string { return id }
`,
}

// TestIndexThenAsk: a checkout is indexed by its path, asked by its name, by a path in it and from inside it; new, deleted and ignored
// files are read as the working tree has them; and removing it leaves the checkout.
func TestIndexThenAsk(t *testing.T) {
	t.Setenv(envHome, t.TempDir())
	dir := repo(t, filepath.Join(t.TempDir(), "api"), api)

	out, errs, code := scrinia(t, with("index", dir)...)
	require.Equal(t, exitOK, code, errs)
	require.Contains(t, out, "api is indexed: graph 1")

	const callers = `{ function(name: "find") { function { callers { total complete rows { place } } } } }`
	for _, in := range []string{"api", dir, filepath.Join(dir, "main.go")} {
		out, errs, code = scrinia(t, with("ask", "-json", "-in", in, callers)...)
		require.Equal(t, exitOK, code, errs)
		require.JSONEq(t, `{"data":{"function":{"function":{"callers":{"total":1,"complete":true,"rows":[{"place":"main.go:10"}]}}}}}`, out)
		require.Empty(t, errs)
	}

	// the graph follows the files, not the commit
	write(t, dir, map[string]string{".gitignore": "ignored.go\n", "ignored.go": "package main\n\nfunc ignored() {}\n", "new.go": "package main\n\nfunc added() string { return find(\"x\") }\n"})
	out, errs, code = scrinia(t, with("index", dir)...)
	require.Equal(t, exitOK, code, errs)
	require.Contains(t, out, "graph 2")
	require.Contains(t, out, changedMark)
	t.Chdir(dir)
	out, errs, code = scrinia(t, with("ask", "-json", `{ functions { rows { name } } }`, callers)...)
	require.Equal(t, exitOK, code, errs)
	require.Contains(t, out, "added")
	require.NotContains(t, out, "ignored")
	require.Contains(t, out, `"total":2`)
	require.Len(t, strings.Split(strings.TrimSpace(out), "\n"), 2, "a line per document")

	out, _, code = scrinia(t, with("overview")...)
	require.Equal(t, exitOK, code)
	require.Contains(t, out, "/orders/{id}")

	// a line and a function as code: the source, with who calls it; a file changed since is named and not shown
	for _, what := range []string{"main.go:12", "find"} {
		out, errs, code = scrinia(t, with("code", what)...)
		require.Equal(t, exitOK, code, errs)
		require.Contains(t, out, "func find(id string) string { return id }")
		require.Contains(t, out, "main.go:10")
	}
	write(t, dir, map[string]string{"main.go": "// moved\n" + api["main.go"]})
	out, _, code = scrinia(t, with("ask", "-code", callers)...)
	require.Equal(t, exitOK, code)
	require.Contains(t, out, "differs from the indexed file")
	require.NotContains(t, out, "find(r.PathValue")

	out, _, code = scrinia(t, "list")
	require.Equal(t, exitOK, code)
	require.Contains(t, out, dir)

	_, _, code = scrinia(t, "remove", "api")
	require.Equal(t, exitOK, code)
	require.FileExists(t, filepath.Join(dir, "main.go"))
	out, _, _ = scrinia(t, "list")
	require.Contains(t, out, "Nothing is indexed")
	_, errs, code = scrinia(t, with("ask", callers)...)
	require.Equal(t, exitUsage, code)
	require.Contains(t, errs, "is not indexed yet")
}

// TestJoined: checkouts indexed as one graph: the browser's request is a call of the handler in the other repository.
func TestJoined(t *testing.T) {
	t.Setenv(envHome, t.TempDir())
	root := t.TempDir()
	a := repo(t, filepath.Join(root, "api"), api)
	w := repo(t, filepath.Join(root, "web"), map[string]string{"package.json": `{"name":"web","version":"1.0.0"}`,
		"src/orders.ts": "export async function load(id: string) {\n  return fetch(`http://localhost:8080/orders/${id}`);\n}\n"})
	_, errs, code := scrinia(t, with("index", "-as", "shop", a, w)...)
	require.Equal(t, exitOK, code, errs)
	out, errs, code := scrinia(t, with("ask", "-in", "shop", "-json", "-no-hints", `{ ops(callee: ["fetch"]) { rows { place invokes { rows { place } } } } }`)...)
	require.Equal(t, exitOK, code, errs)
	require.JSONEq(t, `{"data":{"ops":{"rows":[{"place":"web/src/orders.ts:2","invokes":{"rows":[{"place":"api/main.go:10"}]}}]}}}`, out)
	_, _, code = scrinia(t, "remove", "shop")
	require.Equal(t, exitOK, code)
	require.FileExists(t, filepath.Join(w, "src/orders.ts"))
}

// TestWithoutGit: a directory outside git is read whole, and a language whose program is missing is said to be left
// out, by the run (status 3) and by every answer after it.
func TestWithoutGit(t *testing.T) {
	t.Setenv(envHome, t.TempDir())
	dir := filepath.Join(t.TempDir(), "plain")
	write(t, dir, map[string]string{"go.mod": api["go.mod"], "main.go": api["main.go"], "a.rb": "def hi\nend\n"})
	gitOnly := t.TempDir()
	g, err := exec.LookPath("git")
	require.NoError(t, err)
	require.NoError(t, os.Symlink(g, filepath.Join(gitOnly, "git")))
	t.Setenv("PATH", gitOnly)
	_, errs, code := scrinia(t, with("index", dir)...)
	require.Equal(t, exitPartial, code, errs)
	require.Contains(t, errs, "Ruby files are left out: reading them needs Ruby 3.4 (not found)")
	out, errs, _ := scrinia(t, with("ask", "-in", "plain", "-json", `{ functions { total } }`)...)
	require.JSONEq(t, `{"data":{"functions":{"total":3}},"extensions":{"unread":["Ruby files are left out: reading them needs Ruby 3.4"]}}`, out)
	require.Contains(t, errs, "note: Ruby files are left out")
}

// TestRefusals: what is wrong with a command line is said, with status 2; a document that is wrong does not stop the next.
func TestRefusals(t *testing.T) {
	t.Setenv(envHome, t.TempDir())
	dir := repo(t, filepath.Join(t.TempDir(), "api"), api)
	for _, c := range []struct {
		says string
		args []string
	}{
		{"there is no command", []string{"frob"}},
		{"not defined", []string{"index", "-frob"}},
		{"want 1 or more", []string{"index", "-keep", "0", dir}},
		{"index them as one graph with -as", []string{"index", dir, dir}},
		{"give two or more", []string{"index", "-as", "x", dir}},
		{"have one name", with("index", "-as", "x", dir, dir)},
		{"less than the least", []string{"index", "-memory", "1M", dir}},
		{"is not a directory", with("index", filepath.Join(dir, "main.go"))},
		{"no such file", with("index", filepath.Join(dir, "none"))},
		{"-ruby", with("index", "-ruby", filepath.Join(dir, "main.go"), dir)},
		{"give a GraphQL document", []string{"ask"}},
		{"nothing is indexed under", []string{"ask", "-in", "none", "{ functions { total } }"}},
		{"give a line or a function", []string{"code"}},
		{"give one", []string{"ask", "-code", "-json", "-in", dir, "{ functions { total } }"}},
		{"remove takes one", []string{"remove"}},
	} {
		_, errs, code := scrinia(t, c.args...)
		require.Equal(t, exitUsage, code, "%v: %s", c.args, errs)
		require.Contains(t, errs, c.says, "%v", c.args)
	}
	_, errs, code := scrinia(t, with("index", dir)...)
	require.Equal(t, exitOK, code, errs)
	out, _, code := scrinia(t, with("ask", "-in", "api", "{ frob }", "{ functions { total } }")...)
	require.Equal(t, exitUsage, code)
	require.Contains(t, out, `Cannot query field "frob"`)
	require.Contains(t, out, "functions → a1 · 3")

	t.Setenv(envHome, filepath.Join(dir, ".scrinia"))
	_, errs, code = scrinia(t, with("index", dir)...)
	require.Equal(t, exitUsage, code)
	require.Contains(t, errs, "inside the checkout")
}

// TestSchema: the schema is printed whole and needs no index.
func TestSchema(t *testing.T) {
	out, _, code := scrinia(t, "schema")
	require.Equal(t, exitOK, code)
	require.Contains(t, out, "type Query")
	out, _, code = scrinia(t, "schema", "Op", "Verdict")
	require.Equal(t, exitOK, code)
	require.Contains(t, out, "type Op {")
	require.Contains(t, out, "type Verdict {")
	require.NotContains(t, out, "type Query")
	_, errs, code := scrinia(t, "schema", "Nowhere")
	require.Equal(t, exitUsage, code)
	require.Contains(t, errs, "Nowhere")
}

func TestByteSize(t *testing.T) {
	for in, want := range map[string]int64{"8G": 8 << 30, "8GB": 8 << 30, "1.5g": 3 << 29, "512M": 512 << 20, "4096": 4096, "2GiB": 2 << 30} {
		var b byteSize
		require.NoError(t, b.Set(in), in)
		require.Equal(t, want, int64(b), in)
	}
	for _, in := range []string{"", "G", "-1G", "0", "8X"} {
		var b byteSize
		require.Error(t, b.Set(in), in)
	}
}

// TestContainerMemory: what a container may still take is its limit less what it uses; "max" and a machine without control groups are
// no limit.
func TestContainerMemory(t *testing.T) {
	dir := t.TempDir()
	_, limited, err := containerMemory(dir)
	require.NoError(t, err)
	require.False(t, limited)
	write(t, dir, map[string]string{"memory.max": "1000\n", "memory.current": "400\n"})
	left, limited, err := containerMemory(dir)
	require.NoError(t, err)
	require.True(t, limited)
	require.EqualValues(t, 600, left)
	write(t, dir, map[string]string{"memory.max": "max\n"})
	_, limited, err = containerMemory(dir)
	require.NoError(t, err)
	require.False(t, limited)
}

// TestEntriesAreJSON: an index's entry is a file a program can read.
func TestEntriesAreJSON(t *testing.T) {
	t.Setenv(envHome, t.TempDir())
	h, err := openHome()
	require.NoError(t, err)
	x := newIndex("a b", "/src/a b")
	require.NoError(t, h.save(x))
	b, err := os.ReadFile(h.dir("indexes", x.ID+".json"))
	require.NoError(t, err)
	var got index
	require.NoError(t, json.Unmarshal(b, &got))
	require.Equal(t, x, got)
	require.NotContains(t, x.ID, " ")
	require.NotEqual(t, x.ID, newIndex("a b", "/other/a b").ID)
}
