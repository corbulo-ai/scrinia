package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/dirhash"

	"github.com/corbulo-ai/scrinia/internal/local"
	"github.com/corbulo-ai/scrinia/libfetch"
)

// TestMain keeps the tests off the network: they ask a server that has nothing, unless a test names one of its own.
func TestMain(m *testing.M) {
	srv := httptest.NewServer(http.NotFoundHandler())
	public = serversAt(srv.URL)
	code := m.Run()
	srv.Close()
	os.Exit(code)
}

func serversAt(url string) libfetch.Registries {
	return libfetch.Registries{GoProxy: url + "/go", NPM: url + "/npm", CratesDL: url + "/crates",
		PyPIFiles: url + "/files/", PyPIIndex: url + "/simple", GitURLs: []string{url + "/git/"}}
}

// moduleZip is a Go module's zip as a proxy serves it, and its go.sum hash.
func moduleZip(t *testing.T, path, version string, files map[string]string) (data []byte, hash string) {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range files {
		w, err := z.Create(path + "@" + version + "/" + name)
		require.NoError(t, err)
		_, err = w.Write([]byte(text))
		require.NoError(t, err)
	}
	require.NoError(t, z.Close())
	p := filepath.Join(t.TempDir(), "m.zip")
	require.NoError(t, os.WriteFile(p, b.Bytes(), 0o600))
	hash, err := dirhash.HashZip(p, dirhash.Hash1)
	require.NoError(t, err)
	return b.Bytes(), hash
}

// fakeRegistry is a Go proxy, and what it was asked.
type fakeRegistry struct {
	mu    sync.Mutex
	files map[string][]byte
	asked []string
}

func (r *fakeRegistry) requests() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := strings.Join(r.asked, "\n")
	r.asked = nil
	return s
}

func (r *fakeRegistry) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, "get "+req.URL.Path)
	b, ok := r.files[req.URL.Path]
	if !ok {
		http.NotFound(w, req)
		return
	}
	if strings.HasPrefix(req.URL.Path, "/simple/") {
		w.Header().Set("Content-Type", "application/vnd.pypi.simple.v1+json")
	}
	_, _ = w.Write(b)
}

const zipOfWipe = "/go/example.com/wipe/@v/v1.0.0.zip"

// wiping is a repository that calls example.com/wipe, whose Clean deletes a file: only its source says so.
func wiping(t *testing.T) (dir string, r *fakeRegistry) {
	t.Helper()
	data, hash := moduleZip(t, "example.com/wipe", "v1.0.0", map[string]string{"go.mod": "module example.com/wipe\n\ngo 1.22\n",
		"wipe.go": "package wipe\n\nimport \"os\"\n\n// Clean deletes p.\nfunc Clean(p string) error { return os.Remove(p) }\n"})
	dir = repo(t, filepath.Join(t.TempDir(), "app"), map[string]string{
		"go.mod":  "module example.com/app\n\ngo 1.22\n\nrequire example.com/wipe v1.0.0\n",
		"go.sum":  "example.com/wipe v1.0.0 " + hash + "\nexample.com/wipe v1.0.0/go.mod h1:aaaa=\n",
		"main.go": "package main\n\nimport \"example.com/wipe\"\n\nfunc main() {\n\t_ = wipe.Clean(\"a\")\n}\n",
	})
	r = &fakeRegistry{files: map[string][]byte{zipOfWipe: data}}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	was := public
	public = serversAt(srv.URL)
	t.Cleanup(func() { public = was })
	t.Setenv(local.EnvHome, t.TempDir())
	t.Setenv("GOPROXY", "https://proxy.golang.org,direct")
	t.Setenv("GOPRIVATE", "")
	t.Setenv("GONOPROXY", "")
	return dir, r
}

// deletes are the calls that reach a file, as the graph of dir has them.
func deletes(t *testing.T, dir string) string {
	t.Helper()
	out, errs, code := scrinia(t, with("ask", "-in", dir, "-json", "-no-hints", `{ ops(effect: [File], op: [Call]) { rows { place } } }`)...)
	require.Zero(t, code, errs)
	return out
}

// TestIndex_libraries: the library a checkout calls is fetched, checked and read, so what its code
// does is known at the call. A second run fetches nothing; -offline asks nothing and reads what is held.
func TestIndex_libraries(t *testing.T) {
	dir, r := wiping(t)
	_, errs, code := scrinia(t, with("index", dir)...)
	require.Zero(t, code, errs)
	require.Contains(t, errs, "1 libraries are read from their sources (1 fetched now)")
	require.Equal(t, "get "+zipOfWipe, r.requests())
	require.Contains(t, deletes(t, dir), `"main.go:6"`)

	_, errs, code = scrinia(t, with("index", dir)...)
	require.Zero(t, code, errs)
	require.Contains(t, errs, "(0 fetched now)")
	require.Empty(t, r.requests())

	_, errs, code = scrinia(t, with("index", "-offline", dir)...)
	require.Zero(t, code, errs)
	require.Empty(t, r.requests())
	require.Contains(t, deletes(t, dir), `"main.go:6"`)

	_, errs, code = scrinia(t, "remove", dir)
	require.Zero(t, code, errs)
	left, err := filepath.Glob(filepath.Join(os.Getenv(local.EnvHome), "libraries", "*"))
	require.NoError(t, err)
	require.Empty(t, left)
}

// TestIndex_librariesNotFetched: a library that is not to be fetched, or cannot be, leaves the checkout indexed; why is told, and what
// must not be asked for is not.
func TestIndex_librariesNotFetched(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*testing.T, *fakeRegistry)
		says string // on screen or in the file it names
		asks string // every request
	}{
		"changed":   {func(_ *testing.T, r *fakeRegistry) { r.files[zipOfWipe] = []byte("other") }, "example.com/wipe", "get " + zipOfWipe},
		"no answer": {func(_ *testing.T, r *fakeRegistry) { delete(r.files, zipOfWipe) }, "404", "get " + zipOfWipe},
		"private":   {func(t *testing.T, _ *fakeRegistry) { t.Setenv("GOPRIVATE", "example.com/*") }, "GOPRIVATE or GONOPROXY names it", ""},
		"no proxy":  {func(t *testing.T, _ *fakeRegistry) { t.Setenv("GOPROXY", "off") }, "GOPROXY names no proxy", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir, r := wiping(t)
			c.set(t, r)
			_, errs, code := scrinia(t, with("index", dir)...)
			require.Zero(t, code, errs)
			logs, err := filepath.Glob(filepath.Join(os.Getenv(local.EnvHome), "runs", "*", "*", "libraries.txt"))
			require.NoError(t, err)
			for _, l := range logs {
				b, err := os.ReadFile(l)
				require.NoError(t, err)
				errs += string(b)
			}
			require.Contains(t, errs, c.says)
			require.Equal(t, c.asks, r.requests())
			require.NotContains(t, deletes(t, dir), "main.go:6")
		})
	}
}
