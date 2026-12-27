package python

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDistributions_importable: which modules code outside the repository can import, from the packaging manifests
// beside or above them (distribution.go).
func TestDistributions_importable(t *testing.T) {
	tests := []struct {
		name      string
		paths     []string
		manifests map[string][]byte // nil: not read
		in, out   []string
	}{
		{name: "manifests not read: every module", paths: []string{"a.py"}, manifests: nil, in: []string{"a.py"}},
		{name: "no manifest: an application", paths: []string{"main.py", "pkg/__init__.py", "pkg/m.py"},
			manifests: map[string][]byte{}, out: []string{"main.py", "pkg/__init__.py", "pkg/m.py"}},
		{name: "a tool's configuration only", paths: []string{"main.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[tool.black]\nline-length = 100\n")}, out: []string{"main.py"}},
		{name: "a project listing nothing: every module below it", paths: []string{"main.py", "pkg/m.py", "pkg/__main__.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[project]\nname = \"p\"\n")},
			in:        []string{"main.py", "pkg/m.py"}, out: []string{"pkg/__main__.py"}},
		{name: "setuptools py-modules", paths: []string{"lib.py", "main.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[project]\nname = \"p\"\n[tool.setuptools]\npy-modules = [\"lib\"]\n")},
			in:        []string{"lib.py"}, out: []string{"main.py"}},
		{name: "setuptools packages under package-dir", paths: []string{"src/pkg/__init__.py", "src/pkg/sub/m.py", "scripts/run.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[project]\nname = \"p\"\n[tool.setuptools]\npackages = [\"pkg\"]\npackage-dir = {\"\" = \"src\"}\n")},
			in:        []string{"src/pkg/__init__.py", "src/pkg/sub/m.py"}, out: []string{"scripts/run.py"}},
		{name: "setuptools find: every module", paths: []string{"pkg/m.py", "tools/x.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[project]\nname = \"p\"\n[tool.setuptools.packages.find]\nwhere = [\".\"]\n")},
			in:        []string{"pkg/m.py", "tools/x.py"}},
		{name: "poetry packages from src", paths: []string{"src/app/m.py", "manage.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[tool.poetry]\nname = \"p\"\npackages = [{include = \"app\", from = \"src\"}]\n")},
			in:        []string{"src/app/m.py"}, out: []string{"manage.py"}},
		{name: "poetry listing nothing: the package named after the project", paths: []string{"tiny_scientist/m.py", "backend/app.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[tool.poetry]\nname = \"tiny-scientist\"\n[build-system]\nbuild-backend = \"poetry.core.masonry.api\"\n")},
			in:        []string{"tiny_scientist/m.py"}, out: []string{"backend/app.py"}},
		{name: "poetry listing nothing, no such package: every module", paths: []string{"other/m.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[tool.poetry]\nname = \"p\"\n")}, in: []string{"other/m.py"}},
		{name: "setuptools src layout", paths: []string{"src/p/m.py", "scripts/run.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[project]\nname = \"p\"\n[build-system]\nbuild-backend = \"setuptools.build_meta\"\n")},
			in:        []string{"src/p/m.py"}, out: []string{"scripts/run.py"}},
		{name: "poetry package-mode false: an application", paths: []string{"app/m.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[tool.poetry]\nname = \"p\"\npackage-mode = false\n")}, out: []string{"app/m.py"}},
		{name: "uv package false: an application", paths: []string{"app/m.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[project]\nname = \"p\"\n[tool.uv]\npackage = false\n")}, out: []string{"app/m.py"}},
		{name: "hatch wheel packages", paths: []string{"src/lib/m.py", "bench/b.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[project]\nname = \"p\"\n[tool.hatch.build.targets.wheel]\npackages = [\"src/lib\"]\n")},
			in:        []string{"src/lib/m.py"}, out: []string{"bench/b.py"}},
		{name: "unreadable pyproject: every module", paths: []string{"m.py"},
			manifests: map[string][]byte{"pyproject.toml": []byte("[project\n")}, in: []string{"m.py"}},
		{name: "a setup.py: every module below it", paths: []string{"lib/setup.py", "lib/pkg/m.py", "app/main.py"},
			manifests: map[string][]byte{}, in: []string{"lib/pkg/m.py"}, out: []string{"app/main.py"}},
		{name: "a setup.cfg below the root", paths: []string{"lib/pkg/m.py", "app/main.py"},
			manifests: map[string][]byte{"lib/setup.cfg": []byte("[metadata]\nname = p\n")}, in: []string{"lib/pkg/m.py"}, out: []string{"app/main.py"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ds := readDistributions(tt.paths, tt.manifests)
			for _, p := range tt.in {
				require.True(t, ds.importable(p), p)
			}
			for _, p := range tt.out {
				require.False(t, ds.importable(p), p)
			}
		})
	}
}

// TestManifestDirs: the manifests read are those beside and above each file of the unit, never a site-packages
// directory's.
func TestManifestDirs(t *testing.T) {
	got := manifestDirs([]string{"a/b/m.py", "c.py", "venv/lib/site-packages/x/y.py"},
		func(p string) bool { return p == "venv/lib/site-packages/x/y.py" })
	require.Equal(t, []string{"", "a/", "a/b/"}, got)
}
