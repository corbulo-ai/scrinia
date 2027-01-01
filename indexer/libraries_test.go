package indexer_test

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/libfetch"
)

// hold writes a dependency version into the held directory as a fetch leaves it: its files under
// <held>/<ecosystem>/<module>/@v/<version> and VERIFIED stating the lock hash.
func hold(t *testing.T, held, ecosystem, module, version, hash string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(held, ecosystem, filepath.FromSlash(module), "@v", version)
	for p, c := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "VERIFIED"), []byte(hash+"\n"), 0o644))
}

func planned(eco, module, version, hash string, held bool) libfetch.Planned {
	return libfetch.Planned{Dependency: libfetch.Dependency{Ecosystem: eco, Module: module, Version: version}, Hash: hash, Held: held}
}

// goApp is a Go module whose handle calls a.Track of example.com/a v1.0.0; its go.mod also requires example.com/b
// v1.2.0, which nothing of the repository imports: only a does (Track returns a b.Tag). go.sum locks both.
var goApp = map[string]string{
	"go.mod": "module example.com/app\n\ngo 1.22\n\nrequire (\n\texample.com/a v1.0.0\n\texample.com/b v1.2.0 // indirect\n\texample.com/unused v0.3.0 // indirect\n)\n",
	"go.sum": "example.com/a v1.0.0 h1:aaaa=\nexample.com/a v1.0.0/go.mod h1:amod=\n" +
		"example.com/b v1.2.0 h1:bbbb=\nexample.com/b v1.2.0/go.mod h1:bmod=\n" +
		"example.com/unused v0.3.0 h1:uuuu=\nexample.com/unused v0.3.0/go.mod h1:umod=\n",
	"main.go": "package main\n\nimport \"example.com/a\"\n\nfunc handle(s string) string { return string(a.Track(s)) }\n\nfunc main() { println(handle(\"x\")) }\n",
}

var (
	libA = map[string]string{
		"go.mod": "module example.com/a\n\ngo 1.22\n\nrequire example.com/b v1.2.0\n",
		"a.go":   "package a\n\nimport \"example.com/b\"\n\n// Track tags s.\nfunc Track(s string) b.Tag { return b.Of(s) }\n",
	}
	libB = map[string]string{
		"go.mod": "module example.com/b\n\ngo 1.22\n",
		"b.go":   "package b\n\n// Tag is a tagged string.\ntype Tag string\n\n// Of tags s.\nfunc Of(s string) Tag { return Tag(s + \"!\") }\n",
	}
)

// TestPlanLibraries_go: the fetch list of a checkout is what the repository's own code imports, known when the
// resolve step is planned, with no generation published. The plan, with nothing held, names the one dependency the
// repository imports, with the hash go.sum states for its code — not the dependency only that dependency imports,
// and not the one nothing imports. With that version held the plan is the same version, held: the dependency it
// imports is still none of the plan, so nothing more is fetched. The run that follows reuses every parse unit the
// plans settled and publishes the generation in one build, and its report counts the one call inside the held
// library that goes into the library not held.
func TestPlanLibraries_go(t *testing.T) {
	ctx := context.Background()
	cfg := config(t, goApp, "c1")
	held := filepath.Join(t.TempDir(), "held")
	require.NoError(t, os.MkdirAll(held, 0o755))
	cfg.Libraries = held
	plan := func() []libfetch.Planned {
		got, exit, err := indexer.PlanLibraries(ctx, cfg, indexer.WalkSource(), &recorder{})
		require.NoError(t, err)
		require.Equal(t, indexer.ExitClean, exit)
		return got
	}

	first := plan()
	require.Equal(t, []libfetch.Planned{planned("go", "example.com/a", "v1.0.0", "h1:aaaa=", false)}, first)
	list, err := libfetch.Plan(first, held)
	require.NoError(t, err)
	require.Equal(t, []string{"go example.com/a v1.0.0 h1:aaaa="}, list.Lines())

	hold(t, held, "go", "example.com/a", "v1.0.0", "h1:aaaa=", libA)
	second := plan()
	require.Equal(t, []libfetch.Planned{planned("go", "example.com/a", "v1.0.0", "h1:aaaa=", true)}, second,
		"the dependency a held one imports is not planned")
	list, err = libfetch.Plan(second, held)
	require.NoError(t, err)
	require.Empty(t, list.Lines(), "nothing more is wanted")
	require.Len(t, list.Selected, 1)

	res, err := indexer.Index(ctx, cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit, res.Report.Text)
	require.NotNil(t, res.Pointer)
	require.Equal(t, 1, res.Pointer.Generation, "the plans published nothing: the run's generation is the repository's first")
	require.Regexp(t, `library calls into libraries not held +1\n`, res.Report.Text)
	require.Regexp(t, `library calls into a library not held: example\.com/b@v1\.2\.0 +1\n`, res.Report.Text)
	for _, s := range res.Report.Steps {
		if s.Step == "Parse" {
			require.Equal(t, s.Units, s.Reused, "every parse unit is the plans'")
			require.Zero(t, s.Done)
		}
	}

	// A version both the repository and a held library import is planned, and read once held: the call into it is
	// followed, and nothing is counted.
	direct := maps.Clone(goApp)
	direct["extra.go"] = "package main\n\nimport \"example.com/b\"\n\nfunc tag(s string) string { return string(b.Of(s)) }\n"
	cfg = config(t, direct, "c2")
	cfg.Libraries = held
	both := plan()
	require.Equal(t, []libfetch.Planned{planned("go", "example.com/a", "v1.0.0", "h1:aaaa=", true),
		planned("go", "example.com/b", "v1.2.0", "h1:bbbb=", false)}, both)
	hold(t, held, "go", "example.com/b", "v1.2.0", "h1:bbbb=", libB)
	res, err = indexer.Index(ctx, cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit, res.Report.Text)
	require.Regexp(t, `library calls into libraries not held +0\n`, res.Report.Text)
}

// TestPlanLibraries_goHashOfAnotherModule: two modules of one checkout import the same dependency version, and only
// one go.sum states its hash. The plan names the version once, with that hash, whichever module's go.sum has it.
func TestPlanLibraries_goHashOfAnotherModule(t *testing.T) {
	const sum = "example.com/a v1.0.0 h1:aaaa=\nexample.com/a v1.0.0/go.mod h1:amod=\n"
	for _, with := range []string{"one", "two"} {
		t.Run("the go.sum of module "+with+" states it", func(t *testing.T) {
			files := map[string]string{}
			for _, m := range []string{"one", "two"} {
				files[m+"/go.mod"] = "module example.com/" + m + "\n\ngo 1.22\n\nrequire example.com/a v1.0.0\n"
				files[m+"/"+m+".go"] = "package " + m + "\n\nimport \"example.com/a\"\n\nfunc handle(s string) string { return string(a.Track(s)) }\n"
			}
			files[with+"/go.sum"] = sum
			cfg := config(t, files, "c1")
			held := filepath.Join(t.TempDir(), "held")
			require.NoError(t, os.MkdirAll(held, 0o755))
			cfg.Libraries = held
			got, exit, err := indexer.PlanLibraries(context.Background(), cfg, indexer.WalkSource(), &recorder{})
			require.NoError(t, err)
			require.Equal(t, indexer.ExitClean, exit)
			require.Equal(t, []libfetch.Planned{planned("go", "example.com/a", "v1.0.0", "h1:aaaa=", false)}, got)
		})
	}
}

// npmApp is a TypeScript package importing three packages its package-lock.json installs: one from the default
// registry, one from another registry, and one from a git repository.
var npmApp = map[string]string{
	"package.json": `{"name": "app", "version": "1.0.0", "dependencies": {"zz-pad-fixture": "^1.3.0", "@zz-scope/util-fixture": "^2.0.0", "zz-forked-fixture": "github:example/forked"}}`,
	"package-lock.json": `{
  "name": "app", "version": "1.0.0", "lockfileVersion": 3, "requires": true,
  "packages": {
    "": {"name": "app", "version": "1.0.0", "dependencies": {"zz-pad-fixture": "^1.3.0", "@zz-scope/util-fixture": "^2.0.0", "zz-forked-fixture": "github:example/forked"}},
    "node_modules/zz-pad-fixture": {"version": "1.3.0", "resolved": "https://registry.npmjs.org/zz-pad-fixture/-/zz-pad-fixture-1.3.0.tgz", "integrity": "sha512-cGFk"},
    "node_modules/@zz-scope/util-fixture": {"version": "2.0.0", "resolved": "https://npm.corp.example/api/npm/@zz-scope/util-fixture/-/util-fixture-2.0.0.tgz", "integrity": "sha512-dXRpbA=="},
    "node_modules/zz-forked-fixture": {"version": "0.9.0", "resolved": "git+ssh://git@github.com/example/forked.git#0123456789abcdef0123456789abcdef01234567", "integrity": "sha512-Zm9yaw=="}
  }
}
`,
	"index.ts": "import pad from \"zz-pad-fixture\";\nimport { util } from \"@zz-scope/util-fixture\";\nimport forked from \"zz-forked-fixture\";\n\nexport function run(s: string): string { return pad(util(forked(s))); }\n",
}

// TestPlanLibraries_npm: the plan of a checkout with an npm lockfile names the package versions its code imports,
// each with the integrity its lock entry states — the fetch list no published generation gave. A version the lock
// takes from another registry names that registry; one it takes from a git repository cannot be fetched by hash and
// says where it comes from.
func TestPlanLibraries_npm(t *testing.T) {
	ctx := context.Background()
	cfg := config(t, npmApp, "c1")
	held := filepath.Join(t.TempDir(), "held")
	require.NoError(t, os.MkdirAll(held, 0o755))
	cfg.Libraries = held
	got, exit, err := indexer.PlanLibraries(ctx, cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, exit)

	private := planned("npm", "@zz-scope/util-fixture", "2.0.0", "sha512-dXRpbA==", false)
	private.Registry = "https://npm.corp.example/api/npm"
	forked := planned("npm", "zz-forked-fixture", "0.9.0", "sha512-Zm9yaw==", false)
	forked.NotFetchable = "its lock entry installs it from git+ssh://git@github.com/example/forked.git#0123456789abcdef0123456789abcdef01234567, which is no registry"
	require.Equal(t, []libfetch.Planned{private, forked, planned("npm", "zz-pad-fixture", "1.3.0", "sha512-cGFk", false)}, got)

	list, err := libfetch.Plan(got, held)
	require.NoError(t, err)
	require.Equal(t, []string{
		"npm @zz-scope/util-fixture 2.0.0 sha512-dXRpbA== registry=https://npm.corp.example/api/npm",
		"npm zz-pad-fixture 1.3.0 sha512-cGFk",
		"# not fetchable: npm zz-forked-fixture 0.9.0: " + forked.NotFetchable,
	}, list.Lines())
}

// typesApp is finos/git-proxy's shape: CommonJS Express typed by @types/express, whose declaration file names its
// router type from @types/express-serve-static-core (`core.Router`), a package the repository does not import
// itself; @types/express's package.json depends on it, and package-lock.json installs both.
var typesApp = map[string]string{
	"package.json": `{"name": "app", "version": "1.0.0", "dependencies": {"zz-web-fixture": "^4.0.0"}, "devDependencies": {"@types/zz-web-fixture": "^5.0.0"}}`,
	"package-lock.json": `{
  "name": "app", "version": "1.0.0", "lockfileVersion": 3, "requires": true,
  "packages": {
    "": {"name": "app", "version": "1.0.0", "dependencies": {"zz-web-fixture": "^4.0.0"}, "devDependencies": {"@types/zz-web-fixture": "^5.0.0"}},
    "node_modules/zz-web-fixture": {"version": "4.21.2", "resolved": "https://registry.npmjs.org/zz-web-fixture/-/zz-web-fixture-4.21.2.tgz", "integrity": "sha512-d2Vi"},
    "node_modules/@types/zz-web-fixture": {"version": "5.0.1", "resolved": "https://registry.npmjs.org/@types/zz-web-fixture/-/zz-web-fixture-5.0.1.tgz", "integrity": "sha512-dHlw", "dependencies": {"@types/zz-core-fixture": "^5.0.0"}},
    "node_modules/@types/zz-core-fixture": {"version": "5.0.6", "resolved": "https://registry.npmjs.org/@types/zz-core-fixture/-/zz-core-fixture-5.0.6.tgz", "integrity": "sha512-Y29y"}
  }
}
`,
	"healthcheck.js": "const web = require('zz-web-fixture');\nconst router = new web.Router();\nrouter.get('/', function (req, res) { res.send('ok'); });\nmodule.exports = router;\n",
}

// TestPlanLibraries_npmDeclarationImports: the types a held declaration file names from another package are part of
// what the repository's calls need: with @types/zz-web-fixture held, the plan names the package its index.d.ts
// imports (@types/zz-core-fixture, at the version the lock installs for it) — the run's fetch rounds then hold it, and
// router.get is typed. The code of a held package importing another is not followed (TestPlanLibraries_go).
func TestPlanLibraries_npmDeclarationImports(t *testing.T) {
	ctx := context.Background()
	cfg := config(t, typesApp, "c1")
	held := filepath.Join(t.TempDir(), "held")
	require.NoError(t, os.MkdirAll(held, 0o755))
	cfg.Libraries = held
	plan := func() []libfetch.Planned {
		got, exit, err := indexer.PlanLibraries(ctx, cfg, indexer.WalkSource(), &recorder{})
		require.NoError(t, err)
		require.Equal(t, indexer.ExitClean, exit)
		return got
	}
	web, types := planned("npm", "zz-web-fixture", "4.21.2", "sha512-d2Vi", false), planned("npm", "@types/zz-web-fixture", "5.0.1", "sha512-dHlw", false)
	require.Equal(t, []libfetch.Planned{types, web}, plan())

	hold(t, held, "npm", "zz-web-fixture", "4.21.2", "sha512-d2Vi", map[string]string{
		"package.json": `{"name": "zz-web-fixture", "version": "4.21.2", "main": "index.js"}`,
		"index.js":     "exports.Router = function Router() { return {}; };\n"})
	hold(t, held, "npm", "@types/zz-web-fixture", "5.0.1", "sha512-dHlw", map[string]string{
		"package.json": `{"name": "@types/zz-web-fixture", "version": "5.0.1", "types": "index.d.ts", "dependencies": {"@types/zz-core-fixture": "*"}}`,
		"index.d.ts": "import * as core from \"zz-core-fixture\";\n\ndeclare function e(): core.Express;\ndeclare namespace e {\n" +
			"  export function Router(): core.Router;\n  interface Router extends core.Router {}\n}\nexport = e;\n"})
	web.Held, types.Held = true, true
	require.Equal(t, []libfetch.Planned{planned("npm", "@types/zz-core-fixture", "5.0.6", "sha512-Y29y", false), types, web}, plan(),
		"the package a held declaration file imports is planned")
}

// pyLock is a uv.lock locking the project app and, from the default index, the distributions of entries ("name
// version" → the archive lines of its entry).
func pyLock(entries ...[2]string) string {
	lock := "version = 1\nrequires-python = \">=3.10\"\n\n[[package]]\nname = \"app\"\nversion = \"0.1.0\"\nsource = { virtual = \".\" }\n"
	for _, e := range entries {
		f := strings.Fields(e[0])
		lock += "\n[[package]]\nname = \"" + f[0] + "\"\nversion = \"" + f[1] + "\"\nsource = { registry = \"https://pypi.org/simple\" }\n" + e[1]
	}
	return lock
}

// pyArchives are the archive lines of the fixture's locked distributions: alpha has a pure-Python wheel (the
// archive taken) beside its sdist, beta-tools an sdist only, gamma a wheel.
var (
	alphaLock = [2]string{"alpha 1.2.0", "sdist = { url = \"https://files.pythonhosted.org/packages/aa/alpha-1.2.0.tar.gz\", hash = \"sha256:a0\", size = 10 }\n" +
		"wheels = [\n    { url = \"https://files.pythonhosted.org/packages/ab/alpha-1.2.0-py3-none-any.whl\", hash = \"sha256:a1\", size = 9 },\n]\n"}
	betaLock  = [2]string{"beta-tools 2.0.0", "sdist = { url = \"https://files.pythonhosted.org/packages/bb/beta_tools-2.0.0.tar.gz\", hash = \"sha256:b0\", size = 10 }\n"}
	gammaLock = [2]string{"gamma 0.3.0", "wheels = [\n    { url = \"https://files.pythonhosted.org/packages/cc/gamma-0.3.0-py3-none-any.whl\", hash = \"sha256:c1\", size = 9 },\n]\n"}
	yamlLock  = [2]string{"pyyaml 6.0.2", "sdist = { url = \"https://files.pythonhosted.org/packages/dd/pyyaml-6.0.2.tar.gz\", hash = \"sha256:d0\", size = 10 }\n" +
		"wheels = [\n    { url = \"https://files.pythonhosted.org/packages/de/PyYAML-6.0.2-cp310-cp310-manylinux_2_17_x86_64.whl\", hash = \"sha256:d1\", size = 9 },\n]\n"}
	mdLock = [2]string{"markdown-it-py 3.0.0",
		"wheels = [\n    { url = \"https://files.pythonhosted.org/packages/ee/markdown_it_py-3.0.0-py3-none-any.whl\", hash = \"sha256:e1\", size = 9 },\n]\n"}
)

// pyPlanConfig is the configuration of a Python checkout of files, read with python3.
func pyPlanConfig(t *testing.T, files map[string]string) indexer.Config {
	t.Helper()
	py, err := exec.LookPath("python3")
	require.NoError(t, err, "Python needs python3 on PATH")
	cfg := config(t, files, "c1")
	cfg.Python = py
	held := filepath.Join(t.TempDir(), "held")
	require.NoError(t, os.MkdirAll(held, 0o755))
	cfg.Libraries = held
	return cfg
}

func pyPlanned(module, version, hash, url string, held bool) libfetch.Planned {
	p := planned("pypi", module, version, hash, held)
	p.URL = url
	return p
}

// TestPlanLibraries_python: the plan of a Python checkout names the distributions uv.lock locks that the
// repository's own code imports (beta_tools is the distribution beta-tools: PEP 503 names), each at its locked
// version with the hash and URL of the archive the lock names for it, and nothing else: not gamma, which the lock
// holds only for alpha, not the standard library's os, not the repository's own module util.
func TestPlanLibraries_python(t *testing.T) {
	cfg := pyPlanConfig(t, map[string]string{
		"pyproject.toml":  "[project]\nname = \"app\"\nversion = \"0.1.0\"\ndependencies = [\"alpha\", \"beta-tools\"]\n",
		"uv.lock":         pyLock(alphaLock, betaLock, gammaLock),
		"app/__init__.py": "",
		"app/util.py":     "def clean(s):\n    return s.strip()\n",
		"app/main.py": "import os\nimport alpha\nfrom .util import clean\n\n\ndef run(s):\n    from beta_tools.sub import helper\n" +
			"    return alpha.go(helper(clean(os.path.join(s, \"x\"))))\n",
	})
	got, exit, err := indexer.PlanLibraries(context.Background(), cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, exit)
	require.Equal(t, []libfetch.Planned{
		pyPlanned("alpha", "1.2.0", "sha256:a1", "https://files.pythonhosted.org/packages/ab/alpha-1.2.0-py3-none-any.whl", false),
		pyPlanned("beta-tools", "2.0.0", "sha256:b0", "https://files.pythonhosted.org/packages/bb/beta_tools-2.0.0.tar.gz", false),
	}, got)
	list, err := libfetch.Plan(got, cfg.Libraries)
	require.NoError(t, err)
	require.Equal(t, []string{
		"pypi alpha 1.2.0 sha256:a1 https://files.pythonhosted.org/packages/ab/alpha-1.2.0-py3-none-any.whl",
		"pypi beta-tools 2.0.0 sha256:b0 https://files.pythonhosted.org/packages/bb/beta_tools-2.0.0.tar.gz",
	}, list.Lines())
}

// TestPlanLibraries_pythonImportNameDiffers: PyYAML is imported as yaml. A lock states no distribution's import
// names, so before it is held no import is matched to it — never guessed from its name. As a production
// requirement the project declares, it is planned all the same: its files state its import names. Held (its files
// name yaml), the import is matched to it and it is planned, held. markdown-it-py is a production requirement no
// import names: planned, and once held still planned (held), so a prune keeps it and no round fetches it again.
func TestPlanLibraries_pythonImportNameDiffers(t *testing.T) {
	cfg := pyPlanConfig(t, map[string]string{
		"pyproject.toml": "[project]\nname = \"app\"\nversion = \"0.1.0\"\ndependencies = [\"alpha\", \"PyYAML>=6\", \"markdown-it-py\"]\n",
		"uv.lock":        pyLock(alphaLock, yamlLock, mdLock),
		"main.py":        "import alpha\nimport yaml\n\n\ndef run(s):\n    return alpha.go(yaml.safe_load(s))\n",
	})
	plan := func() []libfetch.Planned {
		got, exit, err := indexer.PlanLibraries(context.Background(), cfg, indexer.WalkSource(), &recorder{})
		require.NoError(t, err)
		require.Equal(t, indexer.ExitClean, exit)
		return got
	}
	alpha := pyPlanned("alpha", "1.2.0", "sha256:a1", "https://files.pythonhosted.org/packages/ab/alpha-1.2.0-py3-none-any.whl", false)
	yaml := pyPlanned("pyyaml", "6.0.2", "sha256:d0", "https://files.pythonhosted.org/packages/dd/pyyaml-6.0.2.tar.gz", false)
	md := pyPlanned("markdown-it-py", "3.0.0", "sha256:e1", "https://files.pythonhosted.org/packages/ee/markdown_it_py-3.0.0-py3-none-any.whl", false)
	require.Equal(t, []libfetch.Planned{alpha, md, yaml}, plan())
	list, err := libfetch.Plan(plan(), cfg.Libraries)
	require.NoError(t, err)
	require.Equal(t, []string{
		"pypi alpha 1.2.0 sha256:a1 https://files.pythonhosted.org/packages/ab/alpha-1.2.0-py3-none-any.whl",
		"pypi markdown-it-py 3.0.0 sha256:e1 https://files.pythonhosted.org/packages/ee/markdown_it_py-3.0.0-py3-none-any.whl",
		"pypi pyyaml 6.0.2 sha256:d0 https://files.pythonhosted.org/packages/dd/pyyaml-6.0.2.tar.gz",
	}, list.Lines())

	hold(t, cfg.Libraries, "pypi", "pyyaml", "6.0.2", "sha256:d0", map[string]string{
		"yaml/__init__.py":                     "def safe_load(s):\n    return s\n",
		"PyYAML-6.0.2.dist-info/METADATA":      "Metadata-Version: 2.1\nName: PyYAML\nVersion: 6.0.2\n",
		"PyYAML-6.0.2.dist-info/top_level.txt": "yaml\n",
	})
	hold(t, cfg.Libraries, "pypi", "markdown-it-py", "3.0.0", "sha256:e1", map[string]string{
		"markdown_it/__init__.py":                      "class MarkdownIt:\n    pass\n",
		"markdown_it_py-3.0.0.dist-info/METADATA":      "Metadata-Version: 2.1\nName: markdown-it-py\nVersion: 3.0.0\n",
		"markdown_it_py-3.0.0.dist-info/top_level.txt": "markdown_it\n",
	})
	yaml.Held, md.Held = true, true
	require.Equal(t, []libfetch.Planned{alpha, md, yaml}, plan(), "held, its files name the import; the one no import names stays planned")
}

// TestPlanLibraries_pythonPoetry: a poetry.lock names each archive by file name and hash, no URL: the plan lists
// the version with the hash of its pure wheel (else its sdist) and no URL — the fetch finds the archive on the index
// by that hash. A package the lock takes from another index (a legacy source) has no archive the default index
// serves: not fetchable, naming the index.
func TestPlanLibraries_pythonPoetry(t *testing.T) {
	cfg := pyPlanConfig(t, map[string]string{
		"pyproject.toml": "[tool.poetry]\nname = \"app\"\nversion = \"0.1.0\"\n\n[tool.poetry.dependencies]\npython = \"^3.10\"\nclick = \"^8\"\npriv = \"^1\"\n",
		"poetry.lock": "[[package]]\nname = \"click\"\nversion = \"8.1.7\"\nfiles = [\n" +
			"    {file = \"click-8.1.7-py3-none-any.whl\", hash = \"sha256:aa\"},\n    {file = \"click-8.1.7.tar.gz\", hash = \"sha256:bb\"},\n]\n\n" +
			"[[package]]\nname = \"priv\"\nversion = \"1.0.0\"\nfiles = [\n    {file = \"priv-1.0.0.tar.gz\", hash = \"sha256:dd\"},\n]\n\n" +
			"[package.source]\ntype = \"legacy\"\nurl = \"https://pypi.corp.example/simple\"\nreference = \"corp\"\n",
		"main.py": "import click\nimport priv\n\n\ndef run(s):\n    return priv.go(click.echo(s))\n",
	})
	got, exit, err := indexer.PlanLibraries(context.Background(), cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, exit)
	priv := pyPlanned("priv", "1.0.0", "sha256:dd", "", false)
	priv.NotFetchable = "its lock takes it from the index https://pypi.corp.example/simple and names no archive there"
	require.Equal(t, []libfetch.Planned{pyPlanned("click", "8.1.7", "sha256:aa", "", false), priv}, got)
	list, err := libfetch.Plan(got, cfg.Libraries)
	require.NoError(t, err)
	require.Equal(t, []string{"pypi click 8.1.7 sha256:aa", "# not fetchable: pypi priv 1.0.0: " + priv.NotFetchable}, list.Lines())
}

// A library plan is the start of a plain run: a configuration that names a mode or a step is refused.
func TestPlanLibraries_refusesAPartialRun(t *testing.T) {
	cfg := config(t, goApp, "c1")
	cfg.Until = "parse"
	_, exit, err := indexer.PlanLibraries(context.Background(), cfg, indexer.WalkSource(), &recorder{})
	require.Error(t, err)
	require.Equal(t, indexer.ExitConfig, exit)
}

// bunApp is npmApp's checkout with Bun's text lockfile (bun.lock, Bun 1.2) instead of package-lock.json: the same
// three packages, from the default registry, another registry, and a git repository.
var bunApp = map[string]string{
	"package.json": npmApp["package.json"],
	"bun.lock": `{
  "lockfileVersion": 1,
  "workspaces": {
    "": {
      "name": "app",
      "dependencies": { "zz-pad-fixture": "^1.3.0", "@zz-scope/util-fixture": "^2.0.0", "zz-forked-fixture": "github:example/forked" },
    },
  },
  "packages": {
    "@zz-scope/util-fixture": ["@zz-scope/util-fixture@2.0.0", "https://npm.corp.example/api/npm/", {}, "sha512-dXRpbA=="],

    "zz-forked-fixture": ["zz-forked-fixture@github:example/forked#0123456", {}, "example-forked-0123456"],

    "zz-pad-fixture": ["zz-pad-fixture@1.3.0", "", {}, "sha512-cGFk"],
  },
}
`,
	"index.ts": npmApp["index.ts"],
}

// TestPlanLibraries_bun: a Bun project's bun.lock pins its npm packages as package-lock.json does, each with
// the integrity of its npm archive (the hash the fetch checks it against, as an npm lock's): one from another
// registry names it, and one from a git repository cannot be fetched by hash and says where it comes from.
func TestPlanLibraries_bun(t *testing.T) {
	ctx := context.Background()
	cfg := config(t, bunApp, "c1")
	held := filepath.Join(t.TempDir(), "held")
	require.NoError(t, os.MkdirAll(held, 0o755))
	cfg.Libraries = held
	got, exit, err := indexer.PlanLibraries(ctx, cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, exit)

	private := planned("npm", "@zz-scope/util-fixture", "2.0.0", "sha512-dXRpbA==", false)
	private.Registry = "https://npm.corp.example/api/npm"
	forked := planned("npm", "zz-forked-fixture", "github:example/forked#0123456", "", false)
	forked.NotFetchable = "its lock entry installs it from zz-forked-fixture@github:example/forked#0123456, which is no registry"
	require.Equal(t, []libfetch.Planned{private, forked, planned("npm", "zz-pad-fixture", "1.3.0", "sha512-cGFk", false)}, got)
}

// TestPlanLibraries_oneVersionTwoLanguages: a Hardhat project's contract and its deployment script import one npm package.
// Each language plans the version the lockfile installs, with the same hash, and the fetch takes it once; held, both say so,
// and nothing is left to fetch.
func TestPlanLibraries_oneVersionTwoLanguages(t *testing.T) {
	files := map[string]string{
		"package.json": `{"name": "app", "version": "1.0.0", "dependencies": {"zz-vaults-fixture": "^1.0.0"}}`,
		"package-lock.json": `{"name": "app", "lockfileVersion": 3, "packages": {
  "": {"name": "app", "version": "1.0.0", "dependencies": {"zz-vaults-fixture": "^1.0.0"}},
  "node_modules/zz-vaults-fixture": {"version": "1.0.3", "resolved": "https://registry.npmjs.org/zz-vaults-fixture/-/zz-vaults-fixture-1.0.3.tgz", "integrity": "sha512-dmF1"}}}
`,
		"contracts/Pool.sol": "pragma solidity ^0.8.20;\nimport {Vault} from \"zz-vaults-fixture/contracts/Vault.sol\";\ncontract Pool is Vault {}\n",
		"scripts/deploy.ts":  "import { deploy } from \"zz-vaults-fixture\";\n\nexport function run(): string { return deploy(\"Pool\"); }\n",
	}
	held := filepath.Join(t.TempDir(), "held")
	require.NoError(t, os.MkdirAll(held, 0o755))
	plan := func() []libfetch.Planned {
		cfg := config(t, files, "c1")
		cfg.Libraries = held
		got, exit, err := indexer.PlanLibraries(context.Background(), cfg, indexer.WalkSource(), &recorder{})
		require.NoError(t, err)
		require.Equal(t, indexer.ExitClean, exit)
		return got
	}
	got := plan()
	one := planned("npm", "zz-vaults-fixture", "1.0.3", "sha512-dmF1", false)
	require.Equal(t, []libfetch.Planned{one, one}, got, "one of each language")
	list, err := libfetch.Plan(got, held)
	require.NoError(t, err)
	require.Equal(t, []string{"npm zz-vaults-fixture 1.0.3 sha512-dmF1"}, list.Lines())

	dir := filepath.Join(held, "npm", "zz-vaults-fixture", "@v", "1.0.3")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "contracts"), 0o755))
	for name, text := range map[string]string{"package.json": `{"name": "zz-vaults-fixture", "version": "1.0.3", "main": "index.js"}`,
		"index.js": "exports.deploy = function (name) { return name; };\n", "contracts/Vault.sol": "abstract contract Vault {}\n", "VERIFIED": "sha512-dmF1\n"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644))
	}
	one.Held = true
	got = plan()
	require.Equal(t, []libfetch.Planned{one, one}, got)
	list, err = libfetch.Plan(got, held)
	require.NoError(t, err)
	require.Empty(t, list.Lines())
}

// TestPlanLibrariesOf_theOtherEcosystem: a round that added a submodule plans its language alone, and returns the npm package
// that a contract of the submodule, now read, brings into a contract of the repository.
func TestPlanLibrariesOf_theOtherEcosystem(t *testing.T) {
	const commit = "1111111111111111111111111111111111111111"
	files := map[string]string{
		".gitmodules":       "[submodule \"vaults\"]\n\tpath = lib/vaults\n\turl = https://example.com/vaults\n",
		"foundry.lock":      `{"lib/vaults": {"rev": "` + commit + `"}}`,
		"foundry.toml":      "[profile.default]\n",
		"remappings.txt":    "@zz/=node_modules/@zz/\n",
		"package-lock.json": `{"lockfileVersion": 3, "packages": {"node_modules/@zz/base": {"version": "2.0.0", "resolved": "https://registry.npmjs.org/@zz/base/-/base-2.0.0.tgz", "integrity": "sha512-YmFz"}}}`,
		"src/Pool.sol":      "import {Vault} from \"vaults/Vault.sol\";\ncontract Pool is Vault {}\n",
	}
	held := filepath.Join(t.TempDir(), "held")
	require.NoError(t, os.MkdirAll(held, 0o755))
	plan := func(of map[string]bool) []libfetch.Planned {
		cfg := config(t, files, "c1")
		cfg.Libraries = held
		got, exit, err := indexer.PlanLibrariesOf(context.Background(), cfg, indexer.WalkSource(), &recorder{}, of)
		require.NoError(t, err)
		require.Equal(t, indexer.ExitClean, exit)
		return got
	}
	vaults := planned("git", "example.com/vaults", commit, "git-commit:"+commit, false)
	vaults.URL = "https://example.com/vaults"
	require.Equal(t, []libfetch.Planned{vaults}, plan(nil))

	dir := filepath.Join(held, "git", "example.com/vaults", "@v", commit)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "src/Vault.sol"), []byte("import {Base} from \"@zz/base/Base.sol\";\nabstract contract Vault is Base {}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "VERIFIED"), []byte("git-commit:"+commit+"\n"), 0o644))
	vaults.Held = true
	require.Equal(t, []libfetch.Planned{vaults, planned("npm", "@zz/base", "2.0.0", "sha512-YmFz", false)}, plan(map[string]bool{"git": true}))
}

// TestPlanLibraries_ownVersionBehindInTheLock: the project's own version was raised after its lockfile was written.
// Every client reads the libraries' versions of such a lock, so the plan is that of the lock of the same version.
// (TestPlanLibraries_rustRaisedVersion: the same for Cargo.)
func TestPlanLibraries_ownVersionBehindInTheLock(t *testing.T) {
	yarn := map[string]string{"package.json": npmApp["package.json"], "index.ts": npmApp["index.ts"],
		"yarn.lock": "# yarn lockfile v1\n\n\nzz-pad-fixture@^1.3.0:\n  version \"1.3.0\"\n  resolved \"https://registry.yarnpkg.com/zz-pad-fixture/-/zz-pad-fixture-1.3.0.tgz#aa\"\n  integrity sha512-cGFk\n"}
	pnpm := map[string]string{"package.json": npmApp["package.json"], "index.ts": npmApp["index.ts"],
		"pnpm-lock.yaml": "lockfileVersion: '9.0'\nimporters:\n  .:\n    dependencies:\n      zz-pad-fixture:\n        specifier: ^1.3.0\n        version: 1.3.0\npackages:\n  zz-pad-fixture@1.3.0:\n    resolution: {integrity: sha512-cGFk}\n"}
	python := func(lock string, content string) map[string]string {
		return map[string]string{"pyproject.toml": "[project]\nname = \"app\"\nversion = \"0.1.0\"\ndependencies = [\"alpha\"]\n",
			lock: content, "app/__init__.py": "", "app/main.py": "import alpha\n\n\ndef run(s):\n    return alpha.go(s)\n"}
	}
	poetry := "[[package]]\nname = \"alpha\"\nversion = \"1.2.0\"\nfiles = [\n    {file = \"alpha-1.2.0-py3-none-any.whl\", hash = \"sha256:a1\"},\n]\n"
	for _, tc := range []struct {
		name, manifest, from, to string
		files                    map[string]string
		module                   string
	}{
		{"npm", "package.json", `"version": "1.0.0"`, `"version": "1.1.0"`, npmApp, "zz-pad-fixture"},
		{"bun", "package.json", `"version": "1.0.0"`, `"version": "1.1.0"`, bunApp, "zz-pad-fixture"},
		{"yarn", "package.json", `"version": "1.0.0"`, `"version": "1.1.0"`, yarn, "zz-pad-fixture"},
		{"pnpm", "package.json", `"version": "1.0.0"`, `"version": "1.1.0"`, pnpm, "zz-pad-fixture"},
		{"uv", "pyproject.toml", `version = "0.1.0"`, `version = "0.2.0"`, python("uv.lock", pyLock(alphaLock)), "alpha"},
		{"poetry", "pyproject.toml", `version = "0.1.0"`, `version = "0.2.0"`, python("poetry.lock", poetry), "alpha"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := func(files map[string]string) []libfetch.Planned {
				got, exit, err := indexer.PlanLibraries(context.Background(), pyPlanConfig(t, files), indexer.WalkSource(), &recorder{})
				require.NoError(t, err)
				require.Equal(t, indexer.ExitClean, exit)
				return got
			}
			raised := maps.Clone(tc.files)
			raised[tc.manifest] = strings.Replace(raised[tc.manifest], tc.from, tc.to, 1)
			require.NotEqual(t, tc.files[tc.manifest], raised[tc.manifest])
			want, locked := plan(tc.files), false
			for _, p := range want {
				locked = locked || p.Module == tc.module && p.Version != "" && p.Hash != ""
			}
			require.True(t, locked, "the lock selects %s: %+v", tc.module, want)
			require.Equal(t, want, plan(raised))
		})
	}
}
