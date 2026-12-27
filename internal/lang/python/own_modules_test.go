package python

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOwnModules: which module of the repository an absolute import names, from the files alone and from what the
// manifests state (own_modules.go); each answer is Python's, worked out from the layout.
func TestOwnModules(t *testing.T) {
	for _, c := range []struct {
		name          string
		files         []string
		manifests     map[string][]byte
		from, imports string
		member, want  string
		open          bool
	}{
		{name: "the folder above the importer's package", files: []string{"r/a/__init__.py", "r/a/m.py", "r/a/b/__init__.py", "r/a/b/n.py"},
			from: "r/a/b/n.py", imports: "a.m", want: "r.a.m"},
		{name: "a file beside the importer inside a package is not found by its bare name", files: []string{"r/a/__init__.py", "r/a/m.py", "r/a/n.py"},
			from: "r/a/n.py", imports: "m", want: "m"},
		{name: "a script's folder", files: []string{"r/tools/help.py", "r/tools/run.py"}, from: "r/tools/run.py", imports: "help", want: "r.tools.help"},
		{name: "a library of a file's name", files: []string{"r/core/redis.py", "r/core/cache.py"}, from: "r/core/cache.py", imports: "redis",
			manifests: map[string][]byte{"r/pyproject.toml": []byte("[project]\nname = \"r\"\ndependencies = [\"redis>=4\"]\n")}, want: "redis"},
		{name: "the repository's package is locked as a distribution too", files: []string{"r/a/__init__.py", "r/a/m.py", "r/t/x.py"}, from: "r/t/x.py", imports: "a.m",
			manifests: map[string][]byte{"r/pyproject.toml": []byte("[project]\nname = \"z\"\ndependencies = [\"a\"]\n")}, want: "r.a.m"},
		{name: "a library that an example's folder has a package of", files: []string{"r/examples/flask/__init__.py", "r/a/__init__.py", "r/a/m.py"}, from: "r/a/m.py", imports: "flask",
			manifests: map[string][]byte{"r/pyproject.toml": []byte("[project]\nname = \"a\"\ndependencies = [\"Flask\"]\n")}, want: "flask"},
		{name: "a folder without __init__ that has no such module", files: []string{"r/redis/setup_it.py", "r/a.py"}, from: "r/a.py", imports: "redis", member: "Redis", want: "redis"},
		{name: "a from-import of a module of such a folder", files: []string{"r/jobs/nightly.py", "r/a.py"}, from: "r/a.py", imports: "jobs", member: "nightly", want: "r.jobs"},
		{name: "src/ below the project", files: []string{"r/src/a/m.py", "r/tests/t.py"}, from: "r/tests/t.py", imports: "a.m", want: "a.m"},
		{name: "setup.cfg's folder", files: []string{"r/lib/a/m.py", "r/tests/t.py"}, from: "r/tests/t.py", imports: "a.m", want: "r.lib.a.m",
			manifests: map[string][]byte{"r/setup.cfg": []byte("[metadata]\nname = a\n[options]\npackage_dir =\n    = lib\n")}},
		{name: "setup.cfg's find", files: []string{"r/lib/a/m.py", "r/tests/t.py"}, from: "r/tests/t.py", imports: "a.m", want: "r.lib.a.m",
			manifests: map[string][]byte{"r/setup.cfg": []byte("[options.packages.find]\nwhere = lib\n")}},
		{name: "setuptools' find", files: []string{"r/lib/a/m.py", "r/tests/t.py"}, from: "r/tests/t.py", imports: "a.m", want: "r.lib.a.m",
			manifests: map[string][]byte{"r/pyproject.toml": []byte("[project]\nname = \"a\"\n[tool.setuptools.packages.find]\nwhere = [\"lib\"]\n")}},
		{name: "Poetry's from", files: []string{"r/lib/a/m.py", "r/tests/t.py"}, from: "r/tests/t.py", imports: "a.m", want: "r.lib.a.m",
			manifests: map[string][]byte{"r/pyproject.toml": []byte("[tool.poetry]\nname = \"a\"\npackages = [{include = \"a\", from = \"lib\"}]\n")}},
		{name: "Hatch's package", files: []string{"r/lib/a/m.py", "r/tests/t.py"}, from: "r/tests/t.py", imports: "a.m", want: "r.lib.a.m",
			manifests: map[string][]byte{"r/pyproject.toml": []byte("[project]\nname = \"a\"\n[tool.hatch.build.targets.wheel]\npackages = [\"lib/a\"]\n")}},
		{name: "two other projects have it", files: []string{"x/a/__init__.py", "y/a/__init__.py", "z/t.py"}, from: "z/t.py", imports: "a", want: "a", open: true},
		{name: "a package below a folder without __init__", files: []string{"r/ns/pkg/__init__.py", "r/ns/pkg/m.py", "r/run.py"},
			from: "r/run.py", imports: "ns.pkg.m", want: "r.ns.pkg.m"},
		{name: "a stated folder that holds only a folder without __init__", files: []string{"r/lib/google/cloud/__init__.py", "r/tests/t.py"},
			from: "r/tests/t.py", imports: "google.cloud", want: "r.lib.google.cloud",
			manifests: map[string][]byte{"r/setup.cfg": []byte("[options.packages.find]\nwhere = lib\n")}},
		{name: "a stub of a library whose distribution has another name", files: []string{"r/tests/stubs/yaml/__init__.py", "r/app/main.py"},
			from: "r/app/main.py", imports: "yaml", want: "yaml", open: true,
			manifests: map[string][]byte{"r/pyproject.toml": []byte("[project]\nname = \"r\"\ndependencies = [\"PyYAML\"]\n")}},
		{name: "a package elsewhere that nothing states", files: []string{"x/a/__init__.py", "z/t.py"}, from: "z/t.py", imports: "a", want: "a", open: true},
		{name: "another project's package beside its manifest", files: []string{"x/a/__init__.py", "z/t.py"}, from: "z/t.py", imports: "a", want: "x.a",
			manifests: map[string][]byte{"x/pyproject.toml": []byte("[project]\nname = \"a\"\n")}},
		{name: "another project's package in the folder it states", files: []string{"x/lib/a/__init__.py", "z/t.py"}, from: "z/t.py", imports: "a", want: "x.lib.a",
			manifests: map[string][]byte{"x/setup.cfg": []byte("[options.packages.find]\nwhere = lib\n")}},
		{name: "a package beside a manifest that states another folder", files: []string{"x/lib/b/__init__.py", "x/a/__init__.py", "z/t.py"}, from: "z/t.py", imports: "a", want: "a", open: true,
			manifests: map[string][]byte{"x/setup.cfg": []byte("[options.packages.find]\nwhere = lib\n")}},
		{name: "a standard module", files: []string{"r/app/types.py", "r/app/m.py"}, from: "r/app/m.py", imports: "types", want: "types"},
	} {
		t.Run(c.name, func(t *testing.T) {
			roots := srcLayoutRoots(c.files)
			names := map[string]string{}
			for _, f := range c.files {
				names[f] = moduleName(f, roots.of(f))
			}
			needs := repositoryNeeds(readManifestsOf(c.manifests))
			o := newOwnModules(names, roots, readDistributions(c.files, c.manifests), func(top string) bool { return needs[NormalizedName(top)] })
			got, known := o.own(c.from, c.imports, c.member)
			require.Equal(t, c.want, got)
			require.Equal(t, !c.open, known)
		})
	}
}

func readManifestsOf(files map[string][]byte) *manifests {
	m, _ := readManifests(files)
	return m
}
