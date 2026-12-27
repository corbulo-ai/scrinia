package libfetch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// A pypi entry listing several hashes (a Pipfile.lock entry, a requirements line with several --hash options) is
// fetched and verified against any one of them; an archive matching none is refused. Its VERIFIED states the
// entry's hash as the lock writes it, the list.
func TestFetchPyPIAnyListedHash(t *testing.T) {
	sdist := tgzOf(t, entry{name: "pyyaml-6.0.2/yaml/__init__.py", body: "def safe_load(s):\n    return s\n"})
	srv := serve(t, map[string][]byte{"/pypi/pyyaml-6.0.2.tar.gz": sdist})
	reg := registries{pypiFiles: srv.URL + "/pypi"}
	other := "sha256:" + sha256hex([]byte("the platform wheel"))
	listed := other + lang.HashListSep + "sha256:" + sha256hex(sdist)
	it := item{eco: ecoPyPI, module: "PyYAML", version: "6.0.2", hash: listed, url: srv.URL + "/pypi/pyyaml-6.0.2.tar.gz"}
	held := t.TempDir()
	require.NoError(t, fetchAll(context.Background(), srv.Client(), reg, nil, held, []item{it}, io.Discard))
	require.Equal(t, "def safe_load(s):\n    return s\n", read(t, filepath.Join(held, "pypi/pyyaml/@v/6.0.2/yaml/__init__.py")))
	require.Equal(t, listed+"\n", read(t, filepath.Join(held, "pypi/pyyaml/@v/6.0.2", lang.HeldVerified)))

	none := it
	none.hash = other + lang.HashListSep + "sha256:" + sha256hex([]byte("another archive"))
	require.ErrorContains(t, fetchAll(context.Background(), srv.Client(), reg, nil, t.TempDir(), []item{none}, io.Discard),
		"matches none of the hashes the lock states")
}

// simpleFile is one file of a simpleIndex project.
type simpleFile struct {
	name string
	body []byte
	hash string // the sha256 the index states; "" states the body's own
}

// simpleIndex serves a PEP 691 JSON project page per distribution (path /simple/<PEP 503 name>/), its files' URLs
// relative to the page, and the archives under /files; it records every Accept header the index was asked with.
func simpleIndex(t *testing.T, projects map[string][]simpleFile) (*httptest.Server, *sync.Map) {
	t.Helper()
	files := map[string][]byte{}
	pages := map[string][]byte{}
	for project, fs := range projects {
		type file struct {
			Filename string            `json:"filename"`
			URL      string            `json:"url"`
			Hashes   map[string]string `json:"hashes"`
		}
		var page struct {
			Meta  map[string]string `json:"meta"`
			Name  string            `json:"name"`
			Files []file            `json:"files"`
		}
		page.Meta, page.Name = map[string]string{"api-version": "1.1"}, project
		for _, f := range fs {
			h := f.hash
			if h == "" {
				h = sha256hex(f.body)
			}
			files["/files/"+f.name] = f.body
			page.Files = append(page.Files, file{Filename: f.name, URL: "../../files/" + f.name, Hashes: map[string]string{"sha256": h}})
		}
		b, err := json.Marshal(page)
		require.NoError(t, err)
		pages["/simple/"+project+"/"] = b
	}
	var accepts sync.Map
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := pages[r.URL.Path]; ok {
			accepts.Store(r.URL.Path, r.Header.Get("Accept"))
			w.Header().Set("Content-Type", "application/vnd.pypi.simple.v1+json")
			_, _ = w.Write(b)
			return
		}
		if b, ok := files[r.URL.Path]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &accepts
}

// A pypi version whose lock states its hash but no archive URL (poetry.lock, Pipfile.lock, a hashed
// requirements.txt) is fetched from the index's file whose sha256 the lock lists: a pure wheel when the lock lists
// one, else the sdist, else a wheel of a platform; the archive is verified against the lock's hash. The index's own
// hash only finds the file: an index stating a lock hash for another archive is refused at verification. An index
// listing no archive of a hash the lock states, and a version whose project the index does not know, are refused.
func TestFetchPyPIByLockHash(t *testing.T) {
	pure := zipOf(t, entry{name: "click/__init__.py", body: "def echo(s):\n    return s\n"},
		entry{name: "click-8.1.7.dist-info/METADATA", body: "Name: click\n"})
	clickSdist := tgzOf(t, entry{name: "click-8.1.7/src/click/__init__.py", body: "def echo(s):\n    return None\n"})
	yamlSdist := tgzOf(t, entry{name: "PyYAML-6.0.2/lib/yaml/__init__.py", body: "def safe_load(s):\n    return s\n"})
	yamlPlatform := zipOf(t, entry{name: "yaml/__init__.py", body: "def safe_load(s):\n    return s\n"},
		entry{name: "yaml/_yaml.cpython-312-x86_64-linux-gnu.so", body: "\x7fELF"})
	onlyPlatform := zipOf(t, entry{name: "fast/__init__.py", body: "x = 1\n"})
	liar := tgzOf(t, entry{name: "liar-1.0/liar.py", body: "x = 1\n"})
	srv, accepts := simpleIndex(t, map[string][]simpleFile{
		"click":  {{name: "click-8.1.7-py3-none-any.whl", body: pure}, {name: "click-8.1.7.tar.gz", body: clickSdist}},
		"pyyaml": {{name: "PyYAML-6.0.2-cp312-cp312-manylinux_2_17_x86_64.whl", body: yamlPlatform}, {name: "pyyaml-6.0.2.tar.gz", body: yamlSdist}},
		"fast":   {{name: "fast-1.0-cp312-cp312-manylinux_2_17_x86_64.whl", body: onlyPlatform}},
		"liar":   {{name: "liar-1.0.tar.gz", body: liar, hash: sha256hex([]byte("the lock's archive"))}},
	})
	reg := registries{pypiIndex: srv.URL + "/simple", pypiFiles: srv.URL + "/files"}
	both := func(a, b []byte) string {
		return "sha256:" + sha256hex(a) + lang.HashListSep + "sha256:" + sha256hex(b)
	}
	items := []item{
		{eco: ecoPyPI, module: "click", version: "8.1.7", hash: both(clickSdist, pure)},           // pure wheel over the sdist
		{eco: ecoPyPI, module: "PyYAML", version: "6.0.2", hash: both(yamlPlatform, yamlSdist)},   // the sdist over a platform wheel
		{eco: ecoPyPI, module: "fast", version: "1.0", hash: "sha256:" + sha256hex(onlyPlatform)}, // a platform wheel, the only one
	}
	held := t.TempDir()
	require.NoError(t, fetchAll(context.Background(), srv.Client(), reg, nil, held, items, io.Discard))
	for p, want := range map[string]string{
		"pypi/click/@v/8.1.7/click/__init__.py":     "def echo(s):\n    return s\n",
		"pypi/pyyaml/@v/6.0.2/lib/yaml/__init__.py": "def safe_load(s):\n    return s\n",
		"pypi/fast/@v/1.0/fast/__init__.py":         "x = 1\n",
		"pypi/click/@v/8.1.7/" + lang.HeldVerified:  both(clickSdist, pure) + "\n",
	} {
		require.Equal(t, want, read(t, filepath.Join(held, p)), p)
	}
	a, _ := accepts.Load("/simple/click/")
	require.Equal(t, "application/vnd.pypi.simple.v1+json", a, "the index is asked for its JSON form (PEP 691)")

	for _, tt := range []struct {
		name string
		reg  registries
		it   item
		want string
	}{
		{"no archive of the lock's hash", reg, item{eco: ecoPyPI, module: "click", version: "8.1.7", hash: "sha256:" + sha256hex([]byte("x"))},
			"lists no archive of a hash the lock states"},
		{"the index states the lock's hash for another archive", reg,
			item{eco: ecoPyPI, module: "liar", version: "1.0", hash: "sha256:" + sha256hex([]byte("the lock's archive"))}, "matches none of the hashes the lock states"},
		{"a project the index does not know", reg, item{eco: ecoPyPI, module: "absent", version: "1.0", hash: "sha256:" + sha256hex(pure)}, "404"},
		{"no index URL", registries{pypiFiles: srv.URL + "/files"}, item{eco: ecoPyPI, module: "click", version: "8.1.7", hash: "sha256:" + sha256hex(pure)},
			"-pypi-index is not given"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			held := t.TempDir()
			require.ErrorContains(t, fetchAll(context.Background(), srv.Client(), tt.reg, nil, held, []item{tt.it}, io.Discard), tt.want)
			dir, err := heldDir(held, tt.it)
			require.NoError(t, err)
			_, serr := os.Stat(dir)
			require.True(t, os.IsNotExist(serr), "nothing of a refused version is held")
		})
	}
}
