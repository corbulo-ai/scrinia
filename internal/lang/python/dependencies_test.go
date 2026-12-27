package python

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

const lockTwo = "version = 1\n\n[[package]]\nname = \"Sphinx_Tabs\"\nversion = \"3.4.7\"\nsource = { registry = \"https://pypi.org/simple\" }\n\n" +
	"[[package]]\nname = \"six\"\nversion = \"1.16.0\"\nsource = { registry = \"https://pypi.org/simple\" }\n\n" +
	"[[package]]\nname = \"six\"\nversion = \"1.17.0\"\nsource = { registry = \"https://pypi.org/simple\" }\n\n" +
	"[[package]]\nname = \"local\"\nversion = \"0.1\"\nsource = { editable = \".\" }\n"

// An external import names a dependency only when the module portion of the same manifests holds its row: for
// every state of pyproject.toml and uv.lock, whatever Dependency answers is a dependency row of Modules.
func TestDependencyHasModuleRow(t *testing.T) {
	tests := []struct {
		name      string
		pyproject string // "" for no file
		lock      string
		wantRepo  model.Completeness // CompletenessInvalid for no module portion
		// want is Dependency's answer for py:sphinx_tabs, py:six, py:local as "name version"; "" for none
		want [3]string
	}{
		{name: "locked packages no requirement declares", pyproject: "[project]\nname = \"a\"\ndependencies = []\n", lock: lockTwo,
			wantRepo: model.CompletenessExact, want: [3]string{"Sphinx_Tabs 3.4.7", "six ", ""}},
		{name: "no pyproject", lock: lockTwo, wantRepo: model.CompletenessInvalid},
		{name: "pyproject does not parse", pyproject: "[project\n", lock: lockTwo, wantRepo: model.CompletenessOpen},
		{name: "lock does not parse", pyproject: "[project]\nname = \"a\"\n", lock: "[[package\n", wantRepo: model.CompletenessOpen},
		{name: "a requirement names no distribution", pyproject: "[project]\nname = \"a\"\ndependencies = [\">=2\"]\n", lock: lockTwo,
			wantRepo: model.CompletenessOpen},
		{name: "a group includes itself", pyproject: "[project]\nname = \"a\"\n[dependency-groups]\nx = [{include-group = \"y\"}]\ny = [{include-group = \"x\"}]\n",
			lock: lockTwo, wantRepo: model.CompletenessOpen},
		{name: "a group includes a group the table lacks", pyproject: "[project]\nname = \"a\"\n[dependency-groups]\nx = [{include-group = \"z\"}]\n",
			lock: lockTwo, wantRepo: model.CompletenessOpen},
		{name: "no lock", pyproject: "[project]\nname = \"a\"\ndependencies = [\"six\"]\n", wantRepo: model.CompletenessExact},
	}
	l := &Language{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contents := map[string][]byte{}
			if tt.pyproject != "" {
				contents[pyproject] = []byte(tt.pyproject)
			}
			if tt.lock != "" {
				contents[uvLock] = []byte(tt.lock)
			}
			f, err := l.Modules(contents)
			require.NoError(t, err)
			rows := map[string]bool{}
			if tt.wantRepo == model.CompletenessInvalid {
				require.Nil(t, f)
			} else {
				require.Equal(t, model.ModuleRepository, f.Modules.Kind[0])
				require.Equal(t, tt.wantRepo, f.Modules.Compl[0])
				if tt.wantRepo == model.CompletenessOpen {
					require.Equal(t, model.ReasonConfiguration, f.Modules.Reason[0])
					require.Len(t, f.Modules.Kind, 1, "an unreadable project has no dependency rows")
					require.Empty(t, f.Requirements.From)
				}
				for i, k := range f.Modules.Kind {
					if k != model.ModuleDependency {
						continue
					}
					ver := ""
					if v := f.Modules.Version[i]; v != model.NoStr {
						ver = f.Strings.At(v)
					}
					rows[f.Strings.At(f.Modules.Name[i])+" "+ver] = true
				}
			}
			for i, pkg := range []string{"py:sphinx_tabs.tabs", "py:six", "py:local"} {
				d, ok := l.Dependency(contents, pkg)
				got := ""
				if ok {
					got = d.Name + " " + d.Version
					require.True(t, rows[got], "%s: Dependency answers %q, which Modules has no row of", pkg, got)
				}
				require.Equal(t, tt.want[i], got, pkg)
			}
		})
	}
}

// A product checkout holds each repository under its own directory: the project's pyproject.toml and poetry.lock are
// at holmes/, not at the checkout's root. The unit's manifests are read there, so the import of requests names its
// locked distribution (what PlannedLibraries plans and the module portion states), at the lock's own path.
func TestManifestsOfAProjectBelowTheCheckoutRoot(t *testing.T) {
	l := &Language{}
	paths := l.Manifests([]string{"holmes/pkg/m.py"})
	require.Contains(t, paths, "holmes/pyproject.toml")
	require.Contains(t, paths, "holmes/poetry.lock")
	require.Contains(t, paths, "holmes/requirements.txt")
	contents := map[string][]byte{
		"holmes/pyproject.toml": []byte("[project]\nname = \"holmes\"\nversion = \"0.1.0\"\ndependencies = [\"requests==2.19.0\"]\n"),
		"holmes/poetry.lock":    []byte("[[package]]\nname = \"requests\"\nversion = \"2.19.0\"\n"),
	}
	d, ok := l.Dependency(contents, "py:requests.adapters")
	require.True(t, ok, "the import of requests names its locked distribution")
	require.Equal(t, "requests", d.Name)
	require.Equal(t, "2.19.0", d.Version)
	f, err := l.Modules(contents)
	require.NoError(t, err)
	require.NotNil(t, f, "the project below the checkout's root is read")
	require.Equal(t, model.CompletenessExact, f.Modules.Compl[0])
	require.Equal(t, "holmes/pyproject.toml", f.Strings.At(f.Modules.Manifest[0]))
}

// Two projects of one checkout: each root's locked versions are read; a distribution both lock at one version is one
// locked version, and one they lock at different versions is the environment's choice (no version).
func TestManifestsOfTwoProjectRoots(t *testing.T) {
	l := &Language{}
	contents := map[string][]byte{
		"a/pyproject.toml": []byte("[project]\nname = \"a\"\n"),
		"a/poetry.lock":    []byte("[[package]]\nname = \"requests\"\nversion = \"2.19.0\"\n\n[[package]]\nname = \"six\"\nversion = \"1.16.0\"\n"),
		"b/pyproject.toml": []byte("[project]\nname = \"b\"\n"),
		"b/poetry.lock":    []byte("[[package]]\nname = \"requests\"\nversion = \"2.19.0\"\n\n[[package]]\nname = \"six\"\nversion = \"1.17.0\"\n"),
	}
	d, ok := l.Dependency(contents, "py:requests")
	require.True(t, ok)
	require.Equal(t, "2.19.0", d.Version)
	d, ok = l.Dependency(contents, "py:six")
	require.True(t, ok)
	require.Empty(t, d.Version, "two roots lock six at different versions")
}
