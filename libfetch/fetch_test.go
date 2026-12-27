package libfetch

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"golang.org/x/mod/sumdb/dirhash"
)

// entry is one archive entry: a file with its content, or (link) a symbolic link to target.
type entry struct {
	name, body string
	link       bool
}

func zipOf(t *testing.T, es ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, e := range es {
		require.False(t, e.link, "zip fixtures hold files only")
		f, err := w.Create(e.name)
		require.NoError(t, err)
		_, err = f.Write([]byte(e.body))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return b.Bytes()
}

func tgzOf(t *testing.T, es ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	for _, e := range es {
		h := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if e.link {
			h = &tar.Header{Name: e.name, Linkname: e.body, Typeflag: tar.TypeSymlink}
		}
		require.NoError(t, w.WriteHeader(h))
		if !e.link {
			_, err := w.Write([]byte(e.body))
			require.NoError(t, err)
		}
	}
	require.NoError(t, w.Close())
	require.NoError(t, gz.Close())
	return b.Bytes()
}

// h1 is the go.sum hash of a module zip.
func h1(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "m.zip")
	require.NoError(t, os.WriteFile(p, data, 0o644))
	h, err := dirhash.HashZip(p, dirhash.Hash1)
	require.NoError(t, err)
	return h
}

func sri(data []byte) string {
	s := sha512.Sum512(data)
	return "sha512-" + base64.StdEncoding.EncodeToString(s[:])
}

func sha256hex(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// server serves archives by path and counts the requests.
type server struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string][]byte
	hits  map[string]int
}

func serve(t *testing.T, files map[string][]byte) *server {
	t.Helper()
	s := &server{files: files, hits: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hits[r.URL.Path]++
		s.mu.Unlock()
		b, ok := s.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, err := w.Write(b)
		require.NoError(t, err)
	}))
	t.Cleanup(s.Close)
	return s
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	return string(b)
}

// One archive per ecosystem is fetched from the configured URL, checked against its lock hash and unpacked as data
// (an npm package, a crate and an sdist lose their top directory; a wheel keeps its layout; a Go zip its files below
// module@version/); a second run fetches nothing (VERIFIED is there).
func TestFetchEveryEcosystem(t *testing.T) {
	goZip := zipOf(t, entry{name: "example.com/Lib@v1.2.0/go.mod", body: "module example.com/Lib\n"},
		entry{name: "example.com/Lib@v1.2.0/lib.go", body: "package lib\n\nfunc Copy(s string) string { return s }\n"})
	npm := tgzOf(t, entry{name: "package/package.json", body: `{"name":"@scope/left-pad","version":"1.0.0"}`},
		entry{name: "package/index.js", body: "module.exports = (s) => s\n"})
	crate := tgzOf(t, entry{name: "itoa-1.0.11/Cargo.toml", body: "[package]\nname = \"itoa\"\n"},
		entry{name: "itoa-1.0.11/src/lib.rs", body: "pub fn f() {}\n"})
	wheel := zipOf(t, entry{name: "mdurl/__init__.py", body: "def decode(s):\n    return s\n"},
		entry{name: "mdurl-0.1.2.dist-info/METADATA", body: "Name: mdurl\n"})
	sdist := tgzOf(t, entry{name: "blinker-1.9.0/src/blinker/__init__.py", body: "x = 1\n"})
	srv := serve(t, map[string][]byte{
		"/goproxy/example.com/!lib/@v/v1.2.0.zip":        goZip,
		"/npm/@scope/left-pad/-/left-pad-1.0.0.tgz":      npm,
		"/crates/itoa/itoa-1.0.11.crate":                 crate,
		"/pypi/packages/aa/mdurl-0.1.2-py3-none-any.whl": wheel,
		"/pypi/packages/bb/blinker-1.9.0.tar.gz":         sdist,
	})
	reg := registries{goProxy: srv.URL + "/goproxy", npm: srv.URL + "/npm", crates: srv.URL + "/crates", pypiFiles: srv.URL + "/pypi"}
	items := []item{
		{eco: ecoGo, module: "example.com/Lib", version: "v1.2.0", hash: h1(t, goZip)},
		{eco: ecoNPM, module: "@scope/left-pad", version: "1.0.0", hash: sri(npm)},
		{eco: ecoCrates, module: "itoa", version: "1.0.11", hash: sha256hex(crate)},
		{eco: ecoPyPI, module: "mdurl", version: "0.1.2", hash: "sha256:" + sha256hex(wheel), url: srv.URL + "/pypi/packages/aa/mdurl-0.1.2-py3-none-any.whl"},
		{eco: ecoPyPI, module: "blinker", version: "1.9.0", hash: "sha256:" + sha256hex(sdist), url: srv.URL + "/pypi/packages/bb/blinker-1.9.0.tar.gz"},
	}
	held := t.TempDir()
	var out bytes.Buffer
	require.NoError(t, fetchAll(context.Background(), srv.Client(), reg, nil, held, items, &out))
	for p, want := range map[string]string{
		"go/example.com/!lib/@v/v1.2.0/lib.go":              "package lib\n\nfunc Copy(s string) string { return s }\n",
		"npm/@scope/left-pad/@v/1.0.0/index.js":             "module.exports = (s) => s\n",
		"npm/@scope/left-pad/@v/1.0.0/package.json":         `{"name":"@scope/left-pad","version":"1.0.0"}`, // at the version's root, where the TypeScript front end reads it
		"crates.io/itoa/@v/1.0.11/src/lib.rs":               "pub fn f() {}\n",
		"pypi/mdurl/@v/0.1.2/mdurl/__init__.py":             "def decode(s):\n    return s\n",
		"pypi/blinker/@v/1.9.0/src/blinker/__init__.py":     "x = 1\n",
		"npm/@scope/left-pad/@v/1.0.0/" + lang.HeldVerified: sri(npm) + "\n",
	} {
		require.Equal(t, want, read(t, filepath.Join(held, p)), p)
	}
	st, err := os.Stat(filepath.Join(held, "crates.io/itoa/@v/1.0.11/src/lib.rs"))
	require.NoError(t, err)
	require.Zero(t, st.Mode()&0o111, "nothing unpacked is executable (the tar entry was 0755)")

	out.Reset()
	require.NoError(t, fetchAll(context.Background(), srv.Client(), reg, nil, held, items, &out))
	require.Equal(t, 5, strings.Count(out.String(), "held "), out.String())
	for p, n := range srv.hits {
		require.Equal(t, 1, n, "%s fetched again", p)
	}
}

// An archive whose hash is not the lock's is refused and nothing of it is held; so is an archive with a link or a
// path leaving its root. A line of an ecosystem whose registry URL is not given, or a pypi URL outside -pypi-files,
// is refused before any request. A held version whose VERIFIED states another hash is an error, never re-fetched.
func TestFetchRefused(t *testing.T) {
	good := tgzOf(t, entry{name: "package/index.js", body: "x\n"})
	link := tgzOf(t, entry{name: "package/index.js", body: "/etc/passwd", link: true})
	escape := tgzOf(t, entry{name: "package/../../evil.js", body: "x\n"})
	srv := serve(t, map[string][]byte{"/npm/a/-/a-1.0.0.tgz": good, "/npm/b/-/b-1.0.0.tgz": link, "/npm/c/-/c-1.0.0.tgz": escape})
	reg := registries{npm: srv.URL + "/npm", pypiFiles: srv.URL + "/pypi"}
	for _, tt := range []struct {
		name string
		reg  registries
		it   item
		want string
	}{
		{"wrong hash", reg, item{eco: ecoNPM, module: "a", version: "1.0.0", hash: sri([]byte("other"))}, "the lock states"},
		{"a link", reg, item{eco: ecoNPM, module: "b", version: "1.0.0", hash: sri(link)}, "only files and directories"},
		{"a path leaving the root", reg, item{eco: ecoNPM, module: "c", version: "1.0.0", hash: sri(escape)}, "leaves the archive's root"},
		{"no registry URL", registries{}, item{eco: ecoNPM, module: "a", version: "1.0.0", hash: sri(good)}, "-npm-registry is not given"},
		{"no proxy URL", registries{}, item{eco: ecoGo, module: "example.com/x", version: "v1.0.0", hash: "h1:x"}, "-go-proxy is not given"},
		{"a pypi URL outside -pypi-files", reg, item{eco: ecoPyPI, module: "x", version: "1.0", hash: "sha256:" + sha256hex(good), url: "https://elsewhere/x-1.0.tar.gz"}, "is not under -pypi-files"},
		{"a 404", reg, item{eco: ecoNPM, module: "d", version: "1.0.0", hash: sri(good)}, "404"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			held := t.TempDir()
			err := fetchAll(context.Background(), srv.Client(), tt.reg, nil, held, []item{tt.it}, io.Discard)
			require.ErrorContains(t, err, tt.want)
			dir, derr := heldDir(held, tt.it)
			require.NoError(t, derr)
			_, serr := os.Stat(dir)
			require.True(t, os.IsNotExist(serr), "nothing of a refused archive is held")
		})
	}

	held := t.TempDir()
	it := item{eco: ecoNPM, module: "a", version: "1.0.0", hash: sri(good)}
	require.NoError(t, fetchAll(context.Background(), srv.Client(), reg, nil, held, []item{it}, io.Discard))
	other := it
	other.hash = sri([]byte("another lock"))
	require.ErrorContains(t, fetchAll(context.Background(), srv.Client(), reg, nil, held, []item{other}, io.Discard), "is held with hash")
}

func TestParseList(t *testing.T) {
	items, err := parseList(strings.NewReader("# plan\n\ngo example.com/lib v1.2.0 h1:abc=\npypi mdurl 0.1.2 sha256:00 https://f/mdurl.whl\n" +
		"pypi pyyaml 6.0.2 sha256:01,sha256:02\n"))
	require.NoError(t, err)
	require.Equal(t, []item{{eco: ecoGo, module: "example.com/lib", version: "v1.2.0", hash: "h1:abc="},
		{eco: ecoPyPI, module: "mdurl", version: "0.1.2", hash: "sha256:00", url: "https://f/mdurl.whl"},
		{eco: ecoPyPI, module: "pyyaml", version: "6.0.2", hash: "sha256:01,sha256:02"}}, items)
	for _, bad := range []string{"go example.com/lib v1.2.0\n", "maven a 1 x\n", "npm a 1 sha512-x https://u\n"} {
		_, err := parseList(strings.NewReader(bad))
		require.Error(t, err, bad)
	}
}

// The plan lists each planned version once with its lock hash, leaves out the held ones, and names every one that
// cannot be fetched by hash (no version selected, no lock hash, a source that is no registry, an ecosystem with no
// acquisition, a held source that is not the one the lock names) as a "# not fetchable" line. Every planned version,
// held or not, is selected: what a prune keeps.
func TestPlan(t *testing.T) {
	p := func(eco, mod, ver, hash string) Planned {
		return Planned{Dependency: Dependency{Ecosystem: eco, Module: mod, Version: ver}, Hash: hash}
	}
	forked := p("npm", "forked", "2.0.0", "sha512-x")
	forked.NotFetchable = "its lock entry installs it from git+ssh://git@example.com/forked.git, which is no registry"
	planned := []Planned{p("go", "example.com/lib", "v1.2.0", "h1:lib="), p("go", "example.com/lib", "v1.2.0", "h1:lib="),
		p("go", "example.com/held", "v1.0.0", "h1:held="), p("go", "example.com/other", "v1.0.0", "h1:lock="), p("npm", "left-pad", "", ""),
		p("npm", "nohash", "1.0.0", ""), forked, p("foundry", "oz", "4.9.6", "x")}
	held := t.TempDir()
	for mod, verified := range map[string]string{"example.com/held": "h1:held=", "example.com/other": "h1:another="} {
		dir, err := heldDir(held, item{eco: "go", module: mod, version: "v1.0.0"})
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, lang.HeldVerified), []byte(verified+"\n"), 0o644))
	}
	list, err := Plan(planned, held)
	require.NoError(t, err)
	require.Equal(t, []string{
		"go example.com/lib v1.2.0 h1:lib=",
		"# not fetchable: foundry oz 4.9.6: no acquisition of ecosystem foundry",
		"# not fetchable: go example.com/other v1.0.0: go example.com/other@v1.0.0 is held with hash h1:another=, the lock states h1:lock=",
		"# not fetchable: npm forked 2.0.0: its lock entry installs it from git+ssh://git@example.com/forked.git, which is no registry",
		"# not fetchable: npm left-pad: no version selected (Unpinned)",
		"# not fetchable: npm nohash 1.0.0: its lock entry states no hash",
	}, list.Lines())
	require.Equal(t, []Dependency{{"foundry", "oz", "4.9.6"}, {"go", "example.com/held", "v1.0.0"}, {"go", "example.com/lib", "v1.2.0"},
		{"go", "example.com/other", "v1.0.0"}, {"npm", "forked", "2.0.0"}, {"npm", "nohash", "1.0.0"}}, list.Selected)
}

// A planned list's held versions are the selected ones it does not fetch and can fetch by hash: a version held with
// the lock's hash; neither one to fetch, nor one not fetchable (held with another hash, from no registry, unpinned).
func TestPlan_held(t *testing.T) {
	p := func(mod, ver, hash string) Planned {
		return Planned{Dependency: Dependency{Ecosystem: "go", Module: mod, Version: ver}, Hash: hash}
	}
	held := t.TempDir()
	for mod, verified := range map[string]string{"example.com/held": "h1:held=", "example.com/other": "h1:another="} {
		dir, err := heldDir(held, item{eco: "go", module: mod, version: "v1.0.0"})
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, lang.HeldVerified), []byte(verified+"\n"), 0o644))
	}
	list, err := Plan([]Planned{p("example.com/held", "v1.0.0", "h1:held="), p("example.com/other", "v1.0.0", "h1:lock="),
		p("example.com/lib", "v1.2.0", "h1:lib="), p("example.com/unpinned", "", "")}, held)
	require.NoError(t, err)
	require.Equal(t, map[Dependency]bool{{"go", "example.com/held", "v1.0.0"}: true}, list.Held())
}

// A private module: its archive comes from the registry its requirement names, with the project's
// credentials, which go only to requests under their prefix; the public registry's request carries none. A private
// registry refusing the request without credentials is an error, nothing held.
func TestFetchPrivate(t *testing.T) {
	pub := tgzOf(t, entry{name: "package/index.js", body: "pub\n"})
	priv := tgzOf(t, entry{name: "package/index.js", body: "priv\n"})
	var seen sync.Map
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.URL.Path, r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/public/a/-/a-1.0.0.tgz":
			_, _ = w.Write(pub)
		case "/private/b/-/b-1.0.0.tgz":
			if r.Header.Get("Authorization") != "Bearer project-token" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write(priv)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	creds, err := parseCredentials("# project credentials\n" + srv.URL + "/private Bearer project-token\n")
	require.NoError(t, err)
	reg := registries{npm: srv.URL + "/public", auth: creds}
	items := []item{{eco: ecoNPM, module: "a", version: "1.0.0", hash: sri(pub)},
		{eco: ecoNPM, module: "b", version: "1.0.0", hash: sri(priv), registry: srv.URL + "/private"}}
	held := t.TempDir()
	require.NoError(t, fetchAll(context.Background(), srv.Client(), reg, nil, held, items, io.Discard))
	require.Equal(t, "priv\n", read(t, filepath.Join(held, "npm/b/@v/1.0.0/index.js")))
	a, _ := seen.Load("/public/a/-/a-1.0.0.tgz")
	b, _ := seen.Load("/private/b/-/b-1.0.0.tgz")
	require.Equal(t, "", a, "the public registry gets no credential")
	require.Equal(t, "Bearer project-token", b)

	held2 := t.TempDir()
	require.ErrorContains(t, fetchAll(context.Background(), srv.Client(), registries{}, nil, held2, items[1:], io.Discard), "401")
	for _, bad := range []string{"nohost Bearer x\n", srv.URL + "/private\n"} {
		_, err := parseCredentials(bad)
		require.Error(t, err, bad)
	}
}

// The plan marks a version its lock takes from another registry private (registry=) — by where its code comes from,
// never by name — and gives a pypi version the archive URL its lock names; a pypi version whose lock names none is
// listed with its hash alone (the fetch finds its archive on the index by that hash), and an archive URL on a
// version of another ecosystem is refused.
func TestPlanPrivateAndPyPI(t *testing.T) {
	planned := []Planned{
		{Dependency: Dependency{"npm", "internal-lib", "2.0.0"}, Hash: sri([]byte("x")), Registry: "https://npm.corp.example"},
		{Dependency: Dependency{"pypi", "click", "8.1.7"}, Hash: "sha256:bb", URL: "https://files.example/click-8.1.7-py3-none-any.whl"},
		{Dependency: Dependency{"pypi", "rich", "13.0.0"}, Hash: "sha256:dd"},
	}
	list, err := Plan(planned, t.TempDir())
	require.NoError(t, err)
	lines := list.Lines()
	require.Equal(t, []string{
		"npm internal-lib 2.0.0 " + sri([]byte("x")) + " registry=https://npm.corp.example",
		"pypi click 8.1.7 sha256:bb https://files.example/click-8.1.7-py3-none-any.whl",
		"pypi rich 13.0.0 sha256:dd",
	}, lines)
	_, err = Plan([]Planned{{Dependency: Dependency{"npm", "a", "1.0.0"}, Hash: "sha512-x", URL: "https://elsewhere/a.tgz"}}, t.TempDir())
	require.ErrorIs(t, err, ErrUsage)
	items, err := parseList(strings.NewReader(strings.Join(lines, "\n")))
	require.NoError(t, err)
	require.Equal(t, "https://npm.corp.example", items[0].registry)
}

// A version the OSV report names with a malicious-package advisory (a MAL- id, or a MAL- alias of another id) is
// refused before any request, also when an earlier fetch holds it; a version with an advisory that is not malicious,
// and a version the report does not name, are fetched. The report is a local fixture: no network.
func TestFetchRefusesMalicious(t *testing.T) {
	f, err := os.Open("testdata/osv-report.json")
	require.NoError(t, err)
	mal, err := readMalicious(f)
	require.NoError(t, f.Close())
	require.NoError(t, err)
	require.Equal(t, malicious{
		{eco: ecoNPM, module: "a", version: "1.0.0"}:                 {"MAL-2025-1234"},
		{eco: ecoNPM, module: "b", version: "2.0.0"}:                 {"GHSA-xxxx-yyyy-zzzz"},
		{eco: ecoGo, module: "example.com/evil", version: "v1.0.0"}:  {"MAL-2025-77"},
		{eco: ecoGo, module: "example.com/evil2", version: "v2.0.0"}: {"MAL-2025-78"}, // osv-scanner writes a Go version without its "v"
		{eco: ecoPyPI, module: "evil-pkg", version: "0.1"}:           {"MAL-2025-5"},
	}, mal)

	pkg := tgzOf(t, entry{name: "package/index.js", body: "x\n"})
	requests := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests[r.URL.Path]++
		_, _ = w.Write(pkg)
	}))
	t.Cleanup(srv.Close)
	reg := registries{npm: srv.URL + "/npm", goProxy: srv.URL + "/go", pypiFiles: srv.URL + "/pypi"}
	items := []item{
		{eco: ecoNPM, module: "a", version: "1.0.0", hash: sri(pkg)},
		{eco: ecoNPM, module: "b", version: "2.0.0", hash: sri(pkg)},
		{eco: ecoGo, module: "example.com/evil", version: "v1.0.0", hash: "h1:x"},
		{eco: ecoGo, module: "example.com/evil2", version: "v2.0.0", hash: "h1:y"},
		{eco: ecoPyPI, module: "Evil.Pkg", version: "0.1", hash: "sha256:" + sha256hex(pkg), url: srv.URL + "/pypi/evil-0.1.tar.gz"},
		{eco: ecoNPM, module: "c", version: "1.0.0", hash: sri(pkg)},
		{eco: ecoNPM, module: "a", version: "1.0.1", hash: sri(pkg)},
	}
	held := t.TempDir()
	err = fetchAll(context.Background(), srv.Client(), reg, mal, held, items, io.Discard)
	for _, want := range []string{"npm a@1.0.0: OSV lists it as a malicious package (MAL-2025-1234)",
		"npm b@2.0.0: OSV lists it as a malicious package (GHSA-xxxx-yyyy-zzzz)", "go example.com/evil@v1.0.0: OSV lists",
		"go example.com/evil2@v2.0.0: OSV lists it as a malicious package (MAL-2025-78)",
		"pypi Evil.Pkg@0.1: OSV lists it as a malicious package (MAL-2025-5)"} {
		require.ErrorContains(t, err, want)
	}
	require.Equal(t, map[string]int{"/npm/c/-/c-1.0.0.tgz": 1, "/npm/a/-/a-1.0.1.tgz": 1}, requests,
		"no request for a malicious version; the non-malicious advisory and the other version are fetched")
	for _, it := range items[:5] {
		dir, derr := heldDir(held, it)
		require.NoError(t, derr)
		_, serr := os.Stat(dir)
		require.True(t, os.IsNotExist(serr), "nothing of %s is held", it)
	}

	// held before the advisory arrived: still refused, never reported held
	clean := t.TempDir()
	require.NoError(t, fetchAll(context.Background(), srv.Client(), reg, nil, clean, items[:1], io.Discard))
	var out bytes.Buffer
	require.ErrorContains(t, fetchAll(context.Background(), srv.Client(), reg, mal, clean, items[:1], &out), "MAL-2025-1234")
	require.Empty(t, out.String())

	_, err = readMalicious(strings.NewReader(`{"results": [{"packages": [{"package": {"name": "x", "version": "1", "ecosystem": "Maven"}, "vulnerabilities": [{"id": "MAL-1"}]}]}]}`))
	require.ErrorContains(t, err, "an ecosystem libfetch does not name")
	_, err = readMalicious(strings.NewReader(`{"results": [{"packages": [{"package": {"name": "x", "ecosystem": "npm"}}]}]}`))
	require.ErrorContains(t, err, "without its name, version or ecosystem")
}
