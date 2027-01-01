package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/local"
)

// tarball is a gzipped archive of files under dir.
func tarball(t *testing.T, dir string, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	for name, text := range files {
		require.NoError(t, w.WriteHeader(&tar.Header{Name: dir + "/" + name, Mode: 0o644, Size: int64(len(text)), Typeflag: tar.TypeReg}))
		_, err := w.Write([]byte(text))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, g.Close())
	return b.Bytes()
}

func wheel(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range files {
		w, err := z.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(text))
		require.NoError(t, err)
	}
	require.NoError(t, z.Close())
	return b.Bytes()
}

func hexOf(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func sriOf(b []byte) string {
	s := sha512.Sum512(b)
	return "sha512-" + base64.StdEncoding.EncodeToString(s[:])
}

const (
	commit  = "0123456789abcdef0123456789abcdef01234567"
	address = "https://codeload.example.com/someone/odd/tar.gz/" + commit
)

// elsewhere is a program that uses two libraries: good installs it from its registry, odd from somewhere else.
type elsewhere struct {
	files map[string]string
	says  string // of odd, on screen or in the file it names; "" where it is code of the checkout, and nothing is to be told
}

// npmProgram uses both, each installed as its lock file says.
func npmProgram(lock, text, spec string, more map[string]string) map[string]string {
	files := map[string]string{
		"package.json": `{"name": "app", "version": "1.0.0", "dependencies": {"good": "1.0.0", "odd": "` + spec + `"}}`,
		"main.js":      "import { clean } from 'good'\nimport odd from 'odd'\n\nexport function run(p) {\n  odd(p)\n  return clean(p)\n}\n",
		lock:           text,
	}
	for name, text := range more {
		files[name] = text
	}
	return files
}

// TestIndex_librariesFromElsewhere: a library that does not come from its registry, whatever its lock file says in place of a version, is
// told with its name, and everything else goes on: the checkout is indexed, and the library beside it is fetched and read.
func TestIndex_librariesFromElsewhere(t *testing.T) {
	npm := tarball(t, "package", map[string]string{"package.json": `{"name": "good", "version": "1.0.0", "main": "index.js"}`,
		"index.js": "const fs = require('fs')\nexports.clean = p => fs.unlinkSync(p)\n"})
	crate := tarball(t, "good-1.0.0", map[string]string{"Cargo.toml": "[package]\nname = \"good\"\nversion = \"1.0.0\"\nedition = \"2021\"\n",
		"src/lib.rs": "pub fn clean(p: &str) { let _ = std::fs::remove_file(p); }\n"})
	whl := wheel(t, map[string]string{"good/__init__.py": "import os\n\ndef clean(p):\n    os.remove(p)\n", "good-1.0.0.dist-info/METADATA": "Name: good\nVersion: 1.0.0\n"})
	module, sum := moduleZip(t, "example.com/good", "v1.0.0", map[string]string{"go.mod": "module example.com/good\n\ngo 1.22\n",
		"good.go": "package good\n\nimport \"os\"\n\nfunc Clean(p string) error { return os.Remove(p) }\n"})
	r := &fakeRegistry{files: map[string][]byte{
		"/npm/good/-/good-1.0.0.tgz":         npm,
		"/crates/good/good-1.0.0.crate":      crate,
		"/files/good-1.0.0-py3-none-any.whl": whl,
		"/go/example.com/good/@v/v1.0.0.zip": module,
	}}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	was := public
	public = serversAt(srv.URL)
	t.Cleanup(func() { public = was })
	t.Setenv("GOPROXY", "https://proxy.golang.org,direct")
	t.Setenv("GOPRIVATE", "")
	t.Setenv("GONOPROXY", "")

	cases := map[string]elsewhere{}
	// npm: package-lock.json states an address beside a version
	npmLock := func(odd string) string {
		return `{"name": "app", "version": "1.0.0", "lockfileVersion": 3, "packages": {
  "": {"name": "app", "version": "1.0.0", "dependencies": {"good": "1.0.0", "odd": "x"}},
  "node_modules/good": {"version": "1.0.0", "resolved": "https://registry.npmjs.org/good/-/good-1.0.0.tgz", "integrity": "` + sriOf(npm) + `"},
  ` + odd + `}}`
	}
	for name, c := range map[string]struct{ entry, says string }{
		"address":   {`"node_modules/odd": {"version": "2.0.0", "resolved": "` + address + `", "integrity": "sha512-eA=="}`, "which is no registry"},
		"git":       {`"node_modules/odd": {"version": "2.0.0", "resolved": "git+ssh://git@github.com/someone/odd.git#` + commit + `"}`, "which is no registry"},
		"file":      {`"node_modules/odd": {"version": "file:../odd-2.0.0.tgz", "resolved": "file:../odd-2.0.0.tgz", "integrity": "sha512-eA=="}`, "which is no registry"},
		"private":   {`"node_modules/odd": {"version": "2.0.0", "resolved": "https://npm.example.com/odd/-/odd-2.0.0.tgz", "integrity": "sha512-eA=="}`, "it comes from a private registry"},
		"removed":   {`"node_modules/odd": {"version": "2.0.0", "resolved": "https://registry.npmjs.org/odd/-/odd-2.0.0.tgz", "integrity": "sha512-eA=="}`, "404"},
		"workspace": {`"odd": {"name": "odd", "version": "2.0.0"}, "node_modules/odd": {"resolved": "odd", "link": true}`, ""},
	} {
		more := map[string]string{}
		if name == "workspace" {
			more = map[string]string{"odd/package.json": `{"name": "odd", "version": "2.0.0", "main": "index.js"}`, "odd/index.js": "export default function odd(p) {}\n"}
		}
		cases["npm "+name] = elsewhere{npmProgram("package-lock.json", npmLock(c.entry), "x", more), c.says}
	}
	// pnpm writes the address where a version stands, with the name before it since lock version 9
	pnpmLock := func(version, key, resolution string) string {
		return "lockfileVersion: '9.0'\n\nimporters:\n\n  .:\n    dependencies:\n      good:\n        specifier: 1.0.0\n        version: 1.0.0\n      odd:\n        specifier: x\n        version: " + version +
			"\n\npackages:\n\n  good@1.0.0:\n    resolution: {integrity: " + sriOf(npm) + "}\n\n  " + key + ":\n    resolution: " + resolution + "\n    version: 2.0.0\n"
	}
	git := "git+https://git@git.example.com/someone/odd.git#" + commit
	for name, c := range map[string]struct{ version, key, resolution, says string }{
		"address":           {address, "odd@" + address, "{gitHosted: true, tarball: " + address + "}", "installs it from " + address},
		"address and name":  {"odd@" + address, "odd@" + address, "{tarball: " + address + "}", "installs it from " + address},
		"git":               {git, "odd@" + git, "{commit: " + commit + ", repo: https://git.example.com/someone/odd.git, type: git}", "installs it from git+https://git.example.com/someone/odd.git#" + commit},
		"git over ssh":      {"odd@git+ssh://git@git.example.com/someone/odd.git#" + commit, "odd@git+ssh://git@git.example.com/someone/odd.git#" + commit, "{commit: " + commit + ", type: git}", "installs it from git+ssh://"},
		"github, lock of 6": {"github.com/someone/odd/" + commit, "github.com/someone/odd/" + commit, "{tarball: " + address + "}", "installs it from github.com/someone/odd/" + commit},
		"file":              {"file:../odd-2.0.0.tgz", "odd@file:../odd-2.0.0.tgz", "{integrity: sha512-eA==, tarball: file:../odd-2.0.0.tgz}", "installs it from file:../odd-2.0.0.tgz"},
		"removed":           {"2.0.0", "odd@2.0.0", "{integrity: sha512-eA==}", "404"},
		"workspace":         {"link:odd", "other@1.0.0", "{integrity: sha512-eA==}", ""},
	} {
		more := map[string]string{}
		if name == "workspace" {
			more = map[string]string{"pnpm-workspace.yaml": "packages: [odd]\n", "odd/package.json": `{"name": "odd", "version": "2.0.0", "main": "index.js"}`, "odd/index.js": "export default function odd(p) {}\n"}
		}
		cases["pnpm "+name] = elsewhere{npmProgram("pnpm-lock.yaml", pnpmLock(c.version, c.key, c.resolution), "x", more), c.says}
	}
	// yarn, both of its formats
	for name, c := range map[string]struct{ spec, entry, says string }{
		"address": {address, "\"odd@" + address + "\":\n  version \"2.0.0\"\n  resolved \"" + address + "#abc\"\n", "which is no registry"},
		"git":     {"git+https://git.example.com/someone/odd.git", "\"odd@git+https://git.example.com/someone/odd.git\":\n  version \"2.0.0\"\n  resolved \"git+https://git.example.com/someone/odd.git#" + commit + "\"\n", "which is no registry"},
		"file":    {"file:../odd", "\"odd@file:../odd\":\n  version \"2.0.0\"\n", "no hash"},
		"private": {"2.0.0", "odd@2.0.0:\n  version \"2.0.0\"\n  resolved \"https://npm.example.com/odd/-/odd-2.0.0.tgz#abc\"\n  integrity sha512-eA==\n", "it comes from a private registry"},
		"removed": {"2.0.0", "odd@2.0.0:\n  version \"2.0.0\"\n  resolved \"https://registry.yarnpkg.com/odd/-/odd-2.0.0.tgz#abc\"\n  integrity sha512-eA==\n", "404"},
	} {
		lock := "# yarn lockfile v1\n\n\ngood@1.0.0:\n  version \"1.0.0\"\n  resolved \"https://registry.yarnpkg.com/good/-/good-1.0.0.tgz#abc\"\n  integrity " + sriOf(npm) + "\n\n" + c.entry
		cases["yarn "+name] = elsewhere{npmProgram("yarn.lock", lock, c.spec, nil), c.says}
	}
	berry := "__metadata:\n  version: 8\n  cacheKey: 10c0\n\n\"good@npm:1.0.0\":\n  version: 1.0.0\n  resolution: \"good@npm:1.0.0\"\n  checksum: 10c0/aa\n  languageName: node\n  linkType: hard\n\n" +
		"\"odd@" + address + "\":\n  version: 2.0.0\n  resolution: \"odd@" + address + "\"\n  checksum: 10c0/bb\n  languageName: node\n  linkType: hard\n"
	cases["yarn of today address"] = elsewhere{npmProgram("yarn.lock", berry, address, nil), "which is no registry"}
	for name, from := range map[string]string{"address": address, "github": "github:someone/odd#0123456", "file": "file:../odd-2.0.0.tgz"} {
		lock := `{"lockfileVersion": 1, "workspaces": {"": {"name": "app", "dependencies": {"good": "1.0.0", "odd": "x"}}}, "packages": {
  "good": ["good@1.0.0", "", {}, "` + sriOf(npm) + `"],
  "odd": ["odd@` + from + `", {}, "0123456"]}}`
		cases["bun "+name] = elsewhere{npmProgram("bun.lock", lock, "x", nil), "installs it from odd@" + from}
	}
	// Python
	python := func(lock, text string, more map[string]string) map[string]string {
		files := map[string]string{"main.py": "import good\nimport odd\n\ndef run(p):\n    odd.go(p)\n    good.clean(p)\n", lock: text}
		for name, text := range more {
			files[name] = text
		}
		return files
	}
	project := map[string]string{"pyproject.toml": "[project]\nname = \"app\"\nversion = \"1.0.0\"\ndependencies = [\"good\", \"odd\"]\n"}
	file := srv.URL + "/files/good-1.0.0-py3-none-any.whl"
	for name, c := range map[string]struct{ source, says string }{
		"address":   {`{ url = "` + address + `" }`, "which is no registry"},
		"git":       {`{ git = "https://git.example.com/someone/odd.git?rev=main#` + commit + `" }`, "which is no registry"},
		"file":      {`{ path = "../odd-2.0.0.tar.gz" }`, "which is no registry"},
		"directory": {`{ directory = "../odd" }`, "which is no registry"},
		"workspace": {`{ editable = "odd" }`, ""},
	} {
		lock := "version = 1\n\n[[package]]\nname = \"good\"\nversion = \"1.0.0\"\nsource = { registry = \"https://pypi.org/simple\" }\nwheels = [{ url = \"" + file + "\", hash = \"sha256:" + hexOf(whl) +
			"\" }]\n\n[[package]]\nname = \"odd\"\nversion = \"2.0.0\"\nsource = " + c.source + "\n"
		more := map[string]string{"pyproject.toml": project["pyproject.toml"]}
		if name == "workspace" {
			more["odd/pyproject.toml"], more["odd/odd/__init__.py"] = "[project]\nname = \"odd\"\nversion = \"2.0.0\"\n", "def go(p):\n    pass\n"
		}
		cases["uv "+name] = elsewhere{python("uv.lock", lock, more), c.says}
	}
	r.files["/simple/good/"] = []byte(`{"meta": {"api-version": "1.0"}, "name": "good", "files": [{"filename": "good-1.0.0-py3-none-any.whl", "url": "` + file + `", "hashes": {"sha256": "` + hexOf(whl) + `"}}]}`)
	for name, c := range map[string]struct{ source, says string }{
		"address": {"type = \"url\"\nurl = \"" + address + "\"\n", "which is no registry"},
		"git":     {"type = \"git\"\nurl = \"https://git.example.com/someone/odd.git\"\nreference = \"main\"\nresolved_reference = \"" + commit + "\"\n", "which is no registry"},
		"file":    {"type = \"file\"\nurl = \"../odd-2.0.0.tar.gz\"\n", "which is no registry"},
		"private": {"type = \"legacy\"\nurl = \"https://pypi.example.com/simple\"\nreference = \"corp\"\n", "names no archive there"},
	} {
		lock := "[[package]]\nname = \"good\"\nversion = \"1.0.0\"\nfiles = [{file = \"good-1.0.0-py3-none-any.whl\", hash = \"sha256:" + hexOf(whl) + "\"}]\n\n[[package]]\nname = \"odd\"\nversion = \"2.0.0\"\nfiles = []\n\n[package.source]\n" + c.source
		cases["poetry "+name] = elsewhere{python("poetry.lock", lock, map[string]string{"pyproject.toml": "[tool.poetry]\nname = \"app\"\nversion = \"1.0.0\"\n\n[tool.poetry.dependencies]\ngood = \"*\"\nodd = \"*\"\n"}), c.says}
	}
	for name, c := range map[string]struct{ line, says string }{
		"address": {"odd @ " + address, "which is no registry"},
		"git":     {"odd @ git+https://git.example.com/someone/odd.git@" + commit, "which is no registry"},
		"file":    {"odd @ file:///srv/odd-2.0.0.tar.gz", "which is no registry"},
		"removed": {"odd==2.0.0 --hash=sha256:aaaa", "odd"},
	} {
		cases["pip "+name] = elsewhere{python("requirements.txt", "good==1.0.0 --hash=sha256:"+hexOf(whl)+"\n"+c.line+"\n", nil), c.says}
	}
	cases["pipenv git"] = elsewhere{python("Pipfile.lock", `{"default": {"good": {"version": "==1.0.0", "hashes": ["sha256:`+hexOf(whl)+`"]}, "odd": {"git": "https://git.example.com/someone/odd.git", "ref": "`+commit+`"}}}`,
		map[string]string{"Pipfile": "[packages]\ngood = \"*\"\nodd = {git = \"https://git.example.com/someone/odd.git\"}\n"}), "which is no registry"}
	// Rust
	for name, c := range map[string]struct{ dep, source, says string }{
		"git":       {`{ git = "https://git.example.com/someone/odd.git" }`, "source = \"git+https://git.example.com/someone/odd.git#" + commit + "\"\n", "which is no registry"},
		"private":   {`{ version = "2.0.0", registry = "corp" }`, "source = \"registry+https://crates.example.com/index\"\nchecksum = \"aa\"\n", "which is not crates.io"},
		"path":      {`{ path = "../odd" }`, "", "outside the checkout"},
		"removed":   {`"2.0.0"`, "source = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"aa\"\n", "404"},
		"a version": {`"2.0.0"`, "source = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"aa\"\n#", "odd"},
		"workspace": {`{ path = "odd" }`, "", ""},
	} {
		version := "2.0.0"
		if name == "a version" { // no registry has one like it
			version = "2.0.0/../../x"
		}
		lock := "version = 3\n\n[[package]]\nname = \"app\"\nversion = \"1.0.0\"\ndependencies = [\"good\", \"odd\"]\n\n[[package]]\nname = \"good\"\nversion = \"1.0.0\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"" +
			hexOf(crate) + "\"\n\n[[package]]\nname = \"odd\"\nversion = \"" + version + "\"\n" + c.source
		files := map[string]string{"Cargo.toml": "[package]\nname = \"app\"\nversion = \"1.0.0\"\nedition = \"2021\"\n\n[dependencies]\ngood = \"1.0.0\"\nodd = " + c.dep + "\n", "Cargo.lock": lock,
			"src/lib.rs": "pub fn run(p: &str) {\n    odd::go(p);\n    good::clean(p);\n}\n"}
		if name == "workspace" {
			files["odd/Cargo.toml"], files["odd/src/lib.rs"] = "[package]\nname = \"odd\"\nversion = \"2.0.0\"\nedition = \"2021\"\n", "pub fn go(_p: &str) {}\n"
		}
		cases["cargo "+name] = elsewhere{files, c.says}
	}
	// Go
	for name, c := range map[string]struct{ mod, sum, says string }{
		"removed":                         {"", "example.com/odd v1.0.0 h1:aaaa=\n", "404"},
		"replaced by a directory outside": {"\nreplace example.com/odd => ../odd\n", "", ""},
		"replaced by a directory":         {"\nreplace example.com/odd => ./odd\n", "", ""},
		"replaced by a commit":            {"\nreplace example.com/odd => example.com/fork/odd v0.0.0-20240102030405-0123456789ab\n", "example.com/fork/odd v0.0.0-20240102030405-0123456789ab h1:aaaa=\n", "404"},
		"replaced twice":                  {"\nrequire example.com/other v1.0.0\n\nreplace example.com/odd => example.com/fork v1.0.0\n\nreplace example.com/other => example.com/fork v1.0.0\n", "", ""},
		"no hash":                         {"", "", "no hash"},
	} {
		files := map[string]string{"go.mod": "module example.com/app\n\ngo 1.22\n\nrequire (\n\texample.com/good v1.0.0\n\texample.com/odd v1.0.0\n)\n" + c.mod,
			"go.sum": "example.com/good v1.0.0 " + sum + "\n" + c.sum, "main.go": "package main\n\nimport (\n\t\"example.com/good\"\n\t\"example.com/odd\"\n)\n\nfunc main() {\n\todd.Go(\"a\")\n\t_ = good.Clean(\"a\")\n}\n"}
		if name == "replaced by a directory" {
			files["odd/go.mod"], files["odd/odd.go"] = "module example.com/odd\n\ngo 1.22\n", "package odd\n\nfunc Go(string) {}\n"
		}
		if name == "replaced twice" {
			files["other.go"] = "package main\n\nimport _ \"example.com/other\"\n"
		}
		cases["go "+name] = elsewhere{files, c.says}
	}
	// Bundler, Maven and Gradle: their libraries are not fetched, whatever their files say
	cases["bundler git"] = elsewhere{map[string]string{"Gemfile": "source 'https://rubygems.org'\ngem 'odd', git: 'https://git.example.com/someone/odd.git'\n",
		"Gemfile.lock": "GIT\n  remote: https://git.example.com/someone/odd.git\n  revision: " + commit + "\n  specs:\n    odd (2.0.0)\n\nGEM\n  remote: https://rubygems.org/\n  specs:\n\nDEPENDENCIES\n  odd!\n",
		"main.rb":      "require 'odd'\n\ndef run(p)\n  Odd.go(p)\n  File.delete(p)\nend\n"}, ""}
	cases["maven system path"] = elsewhere{map[string]string{"pom.xml": "<project><modelVersion>4.0.0</modelVersion><groupId>a</groupId><artifactId>app</artifactId><version>1</version><dependencies><dependency><groupId>x</groupId><artifactId>odd</artifactId><version>2.0.0</version><scope>system</scope><systemPath>/srv/odd.jar</systemPath></dependency></dependencies></project>\n",
		"src/main/java/App.java": "import java.io.File;\n\nclass App {\n  void run(String p) { new File(p).delete(); }\n}\n"}, ""}
	cases["gradle address"] = elsewhere{map[string]string{"build.gradle": "repositories { maven { url 'https://maven.example.com' } }\ndependencies { implementation files('../odd.jar') }\n",
		"src/main/java/App.java": "import java.io.File;\n\nclass App {\n  void run(String p) { new File(p).delete(); }\n}\n"}, ""}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv(local.EnvHome, t.TempDir())
			dir := repo(t, filepath.Join(t.TempDir(), "app"), c.files)
			r.requests()
			_, errs, code := scrinia(t, with("index", dir)...)
			require.Zero(t, code, errs)
			asked := r.requests()
			logs, err := filepath.Glob(filepath.Join(os.Getenv(local.EnvHome), "runs", "*", "*", "libraries.txt"))
			require.NoError(t, err)
			for _, l := range logs {
				b, err := os.ReadFile(l)
				require.NoError(t, err)
				errs += string(b)
			}
			manager, _, _ := strings.Cut(name, " ")
			if name == "yarn of today address" { // good's archive is checked against what its registry signs, and this one signs nothing
				require.Contains(t, errs, "npm good 1.0.0: ")
				return
			}
			if manager != "bundler" && manager != "maven" && manager != "gradle" {
				require.Contains(t, errs, "1 libraries are read from their sources (1 fetched now)")
				require.Contains(t, asked, "good")
			}
			if strings.HasSuffix(name, " workspace") {
				require.NotContains(t, errs, " odd", "code of the checkout is no library that could not be had")
			}
			if c.says != "" {
				var of []string
				for _, line := range strings.Split(errs, "\n") {
					if strings.Contains(line, "odd") {
						of = append(of, line)
					}
				}
				require.Contains(t, strings.Join(of, "\n"), c.says, errs)
			}
			out, errs, code := scrinia(t, with("ask", "-in", dir, "-json", "-no-hints", `{ functions { total } ops(effect: [File], op: [Call, OpaqueCall]) { rows { place } } }`)...)
			require.Zero(t, code, errs)
			require.NotContains(t, out, `"total":0`)
			switch manager {
			case "cargo", "maven", "gradle": // a crate is read for its declarations alone, and a Java library not at all
			default:
				require.Regexp(t, `"place":"main\.[a-z]+:\d+"`, out, "that good deletes a file is not known where it is called")
			}
		})
	}
}
