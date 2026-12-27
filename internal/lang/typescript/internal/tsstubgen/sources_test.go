package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// tarball packs files under package/ as npm does.
func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, name := range []string{"package.json", "index.d.ts", "index.js", "node_modules/x/index.d.ts"} {
		body, ok := files[name]
		if !ok {
			continue
		}
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: "package/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}))
		_, err := tw.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// The npm cache is read as data: the index entry names the tarball's integrity, the content blob is checked
// against it, and only package.json and declaration files outside a nested node_modules are kept.
func TestNPMCache(t *testing.T) {
	dir := t.TempDir()
	tgz := tarball(t, map[string]string{"package.json": `{"name":"p","version":"1.0.0"}`, "index.d.ts": "export {};",
		"index.js": "module.exports = 1", "node_modules/x/index.d.ts": "export {};"})
	sum := sha512.Sum512(tgz)
	h := hex.EncodeToString(sum[:])
	blob := filepath.Join(dir, "content-v2", "sha512", h[:2], h[2:4], h[4:])
	require.NoError(t, os.MkdirAll(filepath.Dir(blob), 0o755))
	require.NoError(t, os.WriteFile(blob, tgz, 0o644))
	idx := filepath.Join(dir, "index-v5", "aa", "bb", "entry")
	require.NoError(t, os.MkdirAll(filepath.Dir(idx), 0o755))
	line := "0000\t" + `{"key":"make-fetch-happen:request-cache:https://registry.npmjs.org/p/-/p-1.0.0.tgz","integrity":"sha512-` +
		base64.StdEncoding.EncodeToString(sum[:]) + `"}` + "\n"
	require.NoError(t, os.WriteFile(idx, []byte("torn line\n"+line), 0o644))

	c, err := openNPMCache(dir)
	require.NoError(t, err)
	f, ok, err := c.find("p", "1.0.0")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "npm-cache", f.origin)
	require.Equal(t, map[string][]byte{"package.json": []byte(`{"name":"p","version":"1.0.0"}`), "index.d.ts": []byte("export {};")}, f.files)
	_, ok, err = c.find("p", "2.0.0")
	require.NoError(t, err)
	require.False(t, ok)

	require.NoError(t, os.WriteFile(blob, append(tgz, 0), 0o644))
	_, _, err = c.find("p", "1.0.0")
	require.ErrorContains(t, err, "does not match its integrity")
}

func TestParseSpecs(t *testing.T) {
	got, err := parseSpecs("react=@types/react@19.2.14, @tanstack/react-query@5.90.21,clsx@2.1.1")
	require.NoError(t, err)
	require.Equal(t, []spec{{name: "react", from: "@types/react", version: "19.2.14"},
		{name: "@tanstack/react-query", from: "@tanstack/react-query", version: "5.90.21"}, {name: "clsx", from: "clsx", version: "2.1.1"}}, got)
	_, err = parseSpecs("@scope/noversion")
	require.ErrorContains(t, err, "has no version")
}

func TestLicence(t *testing.T) {
	for _, tc := range []struct{ pj, want string }{
		{`{"license": "MIT"}`, "MIT"},
		{`{"license": {"type": "BSD-3-Clause"}}`, "BSD-3-Clause"},
		{`{"licenses": [{"type": "MIT"}, {"type": "Apache-2.0"}]}`, "MIT OR Apache-2.0"},
		{`{}`, "UNSPECIFIED"},
	} {
		got, err := licence([]byte(tc.pj))
		require.NoError(t, err)
		require.Equal(t, tc.want, got, tc.pj)
	}
}
