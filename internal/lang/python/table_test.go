package python

import (
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
)

// TestClassListMatchesPython: the embedded class list is the node classes each supported interpreter's parser
// produces (the direct subclasses of ast.stmt and ast.expr of every python3.10 to python3.13 on PATH: the list's
// classes of that version or before), so every class a tree can hold has a row; Python 3.10's are in its order.
func TestClassListMatchesPython(t *testing.T) {
	ran := 0
	for _, v := range pyemit.Versions {
		py, err := exec.LookPath("python" + v)
		if err != nil {
			continue
		}
		ran++
		out, err := exec.Command(py, "-I", "-S", "-B", "-c",
			"import ast, sys\nprint('%d.%d' % sys.version_info[:2])\nfor b in (ast.stmt, ast.expr):\n    for c in b.__subclasses__():\n        print(b.__name__, c.__name__)").Output()
		require.NoError(t, err)
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		require.Equal(t, v, lines[0], py)
		var want []string
		for _, l := range strings.Split(classList, "\n") {
			f := strings.Fields(l)
			if l == "" || strings.HasPrefix(l, "#") || len(f) == 3 && versionAfter(f[2], v) {
				continue
			}
			want = append(want, f[0]+" "+f[1])
		}
		got := lines[1:]
		if v == "3.10" {
			require.Equal(t, want, got, "Python 3.10's classes, in its order")
			continue
		}
		sort.Strings(got)
		sort.Strings(want)
		require.Equal(t, want, got, "Python %s's classes", v)
	}
	require.Positive(t, ran, "no python3.10 to python3.13 on PATH")
}

// versionAfter reports whether Python version a ("3.12") is after b.
func versionAfter(a, b string) bool {
	minor := func(v string) int {
		n, err := strconv.Atoi(strings.TrimPrefix(v, "3."))
		if err != nil {
			panic(v)
		}
		return n
	}
	return minor(a) > minor(b)
}

// TestModuleName: a file's module is its path without .py; a package's __init__ is named by its directory.
func TestModuleName(t *testing.T) {
	for in, want := range map[string]string{"main.py": "main", "lib/util.py": "lib.util", "lib/__init__.py": "lib", "a/b/c.py": "a.b.c",
		"src/flask/app.py": "src.flask.app"} {
		require.Equal(t, want, moduleName(in, ""), in)
	}
	// the src layout: src/ is no package, its packages are imported by their names below it
	require.Equal(t, "flask.app", moduleName("src/flask/app.py", "src/"))
	require.Equal(t, "flask", moduleName("src/flask/__init__.py", "src/"))
	require.Equal(t, "tests.test_basic", moduleName("tests/test_basic.py", ""))
}

// TestSrcLayoutRoots: a src/ directory holding no __init__.py is a src layout root, at the checkout's root or below
// it (a repository under its name in a project's checkout: requests/src/requests is requests); a src/ that is a
// package is none; a file is named below the longest root holding it.
func TestSrcLayoutRoots(t *testing.T) {
	roots := srcLayoutRoots([]string{"requests/src/requests/__init__.py", "requests/src/requests/models.py",
		"requests/tests/test_requests.py", "lib/src/__init__.py", "lib/src/x.py", "mysrc/y.py", "src/flask/app.py"})
	require.Equal(t, srcRoots{"requests/src/", "src/"}, roots)
	require.Equal(t, "requests/src/", roots.of("requests/src/requests/models.py"))
	require.Equal(t, "", roots.of("lib/src/x.py"), "lib/src is a package")
	require.Equal(t, "", roots.of("requests/tests/test_requests.py"))
	require.Equal(t, "requests.models", moduleName("requests/src/requests/models.py", roots.of("requests/src/requests/models.py")))
	require.Equal(t, "requests.src", rootPackage("requests/src/"))
}
