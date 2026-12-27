package python

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// hold writes distribution name at ver into held (lang.HeldDir's layout) with files; verified writes VERIFIED last,
// as a finished fetch does.
func hold(t *testing.T, held, name, ver string, files map[string]string, verified bool) {
	t.Helper()
	dir, err := lang.HeldDir(held, ecosystem, name, ver)
	require.NoError(t, err)
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}
	if verified {
		require.NoError(t, os.WriteFile(filepath.Join(dir, lang.HeldVerified), []byte("sha256:"+name+"\n"), 0o644))
	}
}

// uvLockOf is a uv.lock selecting each "name version" of entries from the registry.
func uvLockOf(entries ...[2]string) string {
	s := "version = 1\n"
	for _, e := range entries {
		s += "\n[[package]]\nname = \"" + e[0] + "\"\nversion = \"" + e[1] + "\"\nsource = { registry = \"https://pypi.org/simple\" }\n" +
			"sdist = { url = \"https://files.example/" + e[0] + "-" + e[1] + ".tar.gz\", hash = \"sha256:" + e[0] + "\" }\n"
	}
	return s
}

// registryOf is the library registry of a run holding held, with lockfile lock and the checkout's library files.
func registryOf(t *testing.T, held, lock string, checkout map[string]string) *registry {
	t.Helper()
	src := memFiles{}
	var files []lang.File
	for p, body := range checkout {
		src[p] = body
	}
	for _, p := range sortedKeys(checkout) {
		files = append(files, lang.File{Path: p, Content: sha256.Sum256([]byte(checkout[p])), Class: model.CodeClassVendored})
	}
	contents := map[string][]byte{pyproject: []byte("[project]\nname = \"app\"\n")}
	if lock != "" {
		contents[uvLock] = []byte(lock)
	}
	m, ok := readManifests(contents)
	require.True(t, ok)
	var libs *lang.Libraries
	if held != "" {
		libs = &lang.Libraries{Held: held}
	}
	r, err := newRegistry(&front.LibraryRun{Libs: libs, Checkout: files, Manifests: contents, Source: src}, m)
	require.NoError(t, err)
	return r
}

type memFiles map[string]string

func (m memFiles) Read(p string) ([]byte, error) {
	b, ok := m[p]
	if !ok {
		return nil, os.ErrNotExist
	}
	return []byte(b), nil
}

// located is module name as the registry locates it: "kind run-path ecosystem module version", or the reason it is
// not located.
func located(r *registry, name string) string {
	m, why := r.locate(name)
	if m == nil {
		return "none " + why.String()
	}
	return m.kind.String() + " " + m.path + " " + m.lib.lib.Ecosystem + " " + m.lib.lib.Module + " " + m.lib.lib.Version
}

// A wheel is unpacked as it is: its import packages are at the root of the held directory, beside its dist-info.
// pad 1.0.0 holds pad/__init__.py and pad/core.py; unverified 2.0.0 holds a package but its fetch never finished.
func TestRegistryWheel(t *testing.T) {
	held := t.TempDir()
	hold(t, held, "pad", "1.0.0", map[string]string{"pad/__init__.py": "", "pad/core.py": "", "pad-1.0.0.dist-info/METADATA": "Name: pad\nVersion: 1.0.0\n"}, true)
	hold(t, held, "unverified", "2.0.0", map[string]string{"unverified/__init__.py": ""}, false)
	r := registryOf(t, held, uvLockOf([2]string{"pad", "1.0.0"}, [2]string{"unverified", "2.0.0"}, [2]string{"absent", "3.0.0"}), nil)
	require.Equal(t, "source @lib/pypi/pad@1.0.0/pad/__init__.py pypi pad 1.0.0", located(r, "pad"))
	require.Equal(t, "source @lib/pypi/pad@1.0.0/pad/core.py pypi pad 1.0.0", located(r, "pad.core"))
	require.Equal(t, "none Invalid", located(r, "pad.nothing"))
	require.Equal(t, "none Invalid", located(r, "unverified"), "a held directory without VERIFIED is not held")
	require.Equal(t, "none Invalid", located(r, "absent"))
	require.Equal(t, "none Invalid", located(r, "os"), "the standard library is in no distribution")
	m, _ := r.locate("pad")
	require.Equal(t, "sha256:pad", m.lib.lib.Hash)
	require.True(t, m.pkg)
}

// An sdist is the project's tree: with the src layout its packages are under src/, which is no package. pad2 1.0.0
// holds pyproject.toml and src/pad2/__init__.py; flat 1.0.0 holds its package at the root; both 1.0.0 holds one
// top-level name at the root and under src/, two candidates.
func TestRegistrySdist(t *testing.T) {
	held := t.TempDir()
	hold(t, held, "pad2", "1.0.0", map[string]string{"pyproject.toml": "", "src/pad2/__init__.py": "", "src/pad2/util.py": ""}, true)
	hold(t, held, "flat", "1.0.0", map[string]string{"setup.py": "", "flat/__init__.py": ""}, true)
	hold(t, held, "both", "1.0.0", map[string]string{"both.py": "", "src/both/__init__.py": ""}, true)
	r := registryOf(t, held, uvLockOf([2]string{"pad2", "1.0.0"}, [2]string{"flat", "1.0.0"}, [2]string{"both", "1.0.0"}), nil)
	require.Equal(t, "source @lib/pypi/pad2@1.0.0/src/pad2/__init__.py pypi pad2 1.0.0", located(r, "pad2"))
	require.Equal(t, "source @lib/pypi/pad2@1.0.0/src/pad2/util.py pypi pad2 1.0.0", located(r, "pad2.util"))
	require.Equal(t, "source @lib/pypi/flat@1.0.0/flat/__init__.py pypi flat 1.0.0", located(r, "flat"))
	require.Equal(t, "none Configuration", located(r, "both"), "two candidate roots are never a pick")
}

// The import-name table: PyYAML 6.0.2's wheel holds the top-level package yaml, so yaml is PyYAML's; common is a
// top-level name of two held distributions, so it is neither's; twice is locked at two versions, so none is read.
func TestRegistryImportNames(t *testing.T) {
	held := t.TempDir()
	hold(t, held, "pyyaml", "6.0.2", map[string]string{"yaml/__init__.py": "", "_yaml/__init__.py": "", "PyYAML-6.0.2.dist-info/METADATA": ""}, true)
	hold(t, held, "one", "1.0.0", map[string]string{"common/__init__.py": "", "one/__init__.py": "", "one-1.0.0.dist-info/METADATA": ""}, true)
	hold(t, held, "two", "1.0.0", map[string]string{"common/__init__.py": "", "two-1.0.0.dist-info/METADATA": ""}, true)
	hold(t, held, "twice", "1.0.0", map[string]string{"twice/__init__.py": "", "twice-1.0.0.dist-info/METADATA": ""}, true)
	hold(t, held, "twice", "2.0.0", map[string]string{"twice/__init__.py": "", "twice-2.0.0.dist-info/METADATA": ""}, true)
	r := registryOf(t, held, uvLockOf([2]string{"pyyaml", "6.0.2"}, [2]string{"one", "1.0.0"}, [2]string{"two", "1.0.0"},
		[2]string{"twice", "1.0.0"}, [2]string{"twice", "2.0.0"}), nil)
	require.Equal(t, "source @lib/pypi/pyyaml@6.0.2/yaml/__init__.py pypi pyyaml 6.0.2", located(r, "yaml"))
	require.Equal(t, "source @lib/pypi/one@1.0.0/one/__init__.py pypi one 1.0.0", located(r, "one"))
	require.Equal(t, "none Configuration", located(r, "common"), "two providers of one import name are never a pick")
	require.Equal(t, "none Configuration", located(r, "twice"), "two locked versions: none is selected, none is read")
	d, ok := r.dependency("py:yaml.loader")
	require.True(t, ok)
	require.Equal(t, front.Dependency{Ecosystem: "pypi", Name: "pyyaml", Version: "6.0.2"}, d)
	_, ok = r.dependency("py:common")
	require.False(t, ok)
	_, ok = r.dependency("py:nothing")
	require.False(t, ok)
}

// Foreign code and stubs. fast's wheel holds an extension module fast/_speed (a .so) and no source of it; typed's
// holds the same with a stub beside it; stubs is a stub-only package; ns is a namespace package (a directory with
// no __init__.py) of a wheel.
func TestRegistryForeignAndStubs(t *testing.T) {
	held := t.TempDir()
	hold(t, held, "fast", "1.0.0", map[string]string{"fast/__init__.py": "", "fast/_speed.cpython-312-x86_64-linux-gnu.so": "ELF",
		"fast-1.0.0.dist-info/METADATA": ""}, true)
	hold(t, held, "typed", "1.0.0", map[string]string{"typed/__init__.py": "", "typed/_speed.cpython-312-x86_64-linux-gnu.so": "ELF",
		"typed/_speed.pyi": "", "typed-1.0.0.dist-info/METADATA": ""}, true)
	hold(t, held, "stubs", "1.0.0", map[string]string{"stubs/__init__.pyi": "", "stubs-1.0.0.dist-info/METADATA": ""}, true)
	hold(t, held, "ns", "1.0.0", map[string]string{"ns/part/__init__.py": "", "ns-1.0.0.dist-info/METADATA": ""}, true)
	hold(t, held, "csrc", "1.0.0", map[string]string{"setup.py": "", "src/csrc/__init__.py": "", "src/csrc/_speedups.c": ""}, true)
	r := registryOf(t, held, uvLockOf([2]string{"fast", "1.0.0"}, [2]string{"typed", "1.0.0"}, [2]string{"stubs", "1.0.0"},
		[2]string{"ns", "1.0.0"}, [2]string{"csrc", "1.0.0"}), nil)
	require.Equal(t, "foreign  pypi fast 1.0.0", located(r, "fast._speed"))
	require.Equal(t, "stub @lib/pypi/typed@1.0.0/typed/_speed.pyi pypi typed 1.0.0", located(r, "typed._speed"))
	require.Equal(t, "stub @lib/pypi/stubs@1.0.0/stubs/__init__.pyi pypi stubs 1.0.0", located(r, "stubs"))
	require.Equal(t, "namespace  pypi ns 1.0.0", located(r, "ns"))
	require.Equal(t, "source @lib/pypi/ns@1.0.0/ns/part/__init__.py pypi ns 1.0.0", located(r, "ns.part"))
	require.Equal(t, "foreign  pypi csrc 1.0.0", located(r, "csrc._speedups"))
}

// Library code of the checkout. A distribution installed in a committed site-packages is identified by its
// dist-info (METADATA's name and version, RECORD's files); a third-party file under no distribution is a library
// of its own directory. A library of the checkout comes before a held one of the same import name.
func TestRegistryCheckout(t *testing.T) {
	held := t.TempDir()
	hold(t, held, "pad", "1.0.0", map[string]string{"pad/__init__.py": "", "pad-1.0.0.dist-info/METADATA": ""}, true)
	sp := ".venv/lib/python3.12/site-packages/"
	checkout := map[string]string{
		sp + "pad/__init__.py":              "def left(s, n): return s\n",
		sp + "pad-1.0.0.dist-info/METADATA": "Metadata-Version: 2.1\nName: Pad\nVersion: 1.0.0\nSummary: x\n\nbody Name: no\n",
		sp + "pad-1.0.0.dist-info/RECORD":   "pad/__init__.py,sha256=x,25\npad-1.0.0.dist-info/METADATA,sha256=y,10\npad-1.0.0.dist-info/RECORD,,\n",
		sp + "loose.py":                     "",
		"third_party/tiny/__init__.py":      "def f(): pass\n",
		"third_party/big.py":                "",
	}
	r := registryOf(t, held, uvLockOf([2]string{"pad", "1.0.0"}), checkout)
	m, why := r.locate("pad")
	require.NotNil(t, m, why)
	require.Equal(t, sp+"pad/__init__.py", m.path)
	require.Equal(t, "pypi pad 1.0.0", m.lib.lib.Ecosystem+" "+m.lib.lib.Module+" "+m.lib.lib.Version)
	require.Regexp(t, `^checkout:[0-9a-f]{64}$`, m.lib.lib.Hash)
	require.Equal(t, sp, m.lib.root+"/")
	loose, _ := r.locate("loose")
	require.NotNil(t, loose)
	require.Equal(t, "checkout", loose.lib.lib.Ecosystem)
	require.Equal(t, ".venv/lib/python3.12/site-packages", loose.lib.lib.Module)
	tiny, _ := r.locate("third_party.tiny")
	require.NotNil(t, tiny)
	require.Equal(t, "third_party/tiny/__init__.py", tiny.path)
	require.Equal(t, "checkout third_party/tiny", tiny.lib.lib.Ecosystem+" "+tiny.lib.lib.Module)
	require.Equal(t, "checkout:"+tiny.lib.lib.Version, tiny.lib.lib.Hash)
	big, _ := r.locate("third_party.big")
	require.NotNil(t, big)
	require.Equal(t, "checkout third_party", big.lib.lib.Ecosystem+" "+big.lib.lib.Module)
	require.NotEqual(t, tiny.lib.lib.Version, big.lib.lib.Version)
}

func TestToolVendoredAndClassify(t *testing.T) {
	l := &Language{}
	for p, want := range map[string]bool{
		".venv/lib/python3.12/site-packages/pad/__init__.py":              true,
		".venv/lib/python3.12/site-packages/pad-1.0.0.dist-info/METADATA": true,
		".venv/lib/python3.12/site-packages/pad-1.0.0.dist-info/RECORD":   true,
		".venv/lib/python3.12/site-packages/pad/data.json":                false,
		"site-packages/x.py":   true,
		"app/site_packages.py": false,
		"app/METADATA":         false,
		"app.py":               false,
	} {
		require.Equal(t, want, l.ToolVendored(p), p)
		require.Equal(t, want || filepath.Ext(p) == ".py", l.Claims(p), p)
		if !l.Claims(p) {
			continue
		}
		c, err := l.Classify(p, nil)
		require.NoError(t, err)
		if want {
			require.Equal(t, model.CodeClassVendored, c.Class, p)
			require.Equal(t, lang.IgnoredByToolRule, c.Ignored, p)
		} else {
			require.Equal(t, lang.NotIgnored, c.Ignored, p)
		}
	}
	c, err := l.Classify(".venv/lib/python3.12/site-packages/pad-1.0.0.dist-info/METADATA", nil)
	require.NoError(t, err)
	require.Equal(t, lang.RoleManifest, c.Role)
}
