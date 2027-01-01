package libfetch

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// classFile is the beginning of a class file of the version, which is all of one that is looked at here.
func classFile(version byte, body string) string {
	return "\xCA\xFE\xBA\xBE\x00\x00\x00" + string([]byte{version}) + body
}

func jarOf(t *testing.T, entries ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i := 0; i < len(entries); i += 2 {
		e, err := w.CreateHeader(&zip.FileHeader{Name: entries[i], Method: zip.Deflate})
		require.NoError(t, err)
		_, err = e.Write([]byte(entries[i+1]))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return b.Bytes()
}

// folderOf is a Maven folder with the files, by their paths below it.
func folderOf(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, b, 0o600))
	}
	return dir
}

// readFrom reads one version out of the folders, with a client that makes every request fail the test.
func readFrom(t *testing.T, it item, folders ...string) (held string, r Result) {
	t.Helper()
	held = t.TempDir()
	c := &http.Client{Transport: noRequests{t}}
	require.NoError(t, fetchEach(context.Background(), c, registries{maven: folders}, nil, held, 0, []item{it}, 1, nil, func(got Result) error {
		r = got
		return nil
	}))
	return held, r
}

type noRequests struct{ t *testing.T }

func (n noRequests) RoundTrip(r *http.Request) (*http.Response, error) {
	n.t.Errorf("a request was made: %s", r.URL)
	return nil, http.ErrUseLastResponse
}

func entriesOf(t *testing.T, name string) map[string]string {
	t.Helper()
	z, err := zip.OpenReader(name)
	require.NoError(t, err)
	defer func() { require.NoError(t, z.Close()) }()
	out := map[string]string{}
	for _, f := range z.File {
		b, err := classBytes(f)
		require.NoError(t, err)
		out[f.Name] = string(b[8:])
	}
	return out
}

// TestMaven_keepsClassesAlone: of a jar the class files are held, of each the one for the newest release that is read, and nothing that
// javac would act on by itself. Classes of a later Java are left out and counted.
func TestMaven_keepsClassesAlone(t *testing.T) {
	folder := folderOf(t, map[string][]byte{"com/g/a/1.0/a-1.0.jar": jarOf(t,
		"META-INF/MANIFEST.MF", "Class-Path: ../../../../../etc/other.jar\n", "META-INF/services/com.sun.source.util.Plugin", "com.g.Evil\n",
		"com/g/A.class", classFile(52, "old"), "META-INF/versions/17/com/g/A.class", classFile(61, "new"), "META-INF/versions/25/com/g/A.class", classFile(69, "newest"),
		"com/g/Late.class", classFile(69, ""), "module-info.class", classFile(53, ""), "a.txt", "text")})
	held, r := readFrom(t, item{eco: ecoMaven, module: "com.g:a", version: "1.0", hash: lang.MavenFolderHash}, folder)
	require.Equal(t, Fetched, r.Outcome, r.Err)
	require.Equal(t, map[string]string{"com/g/A.class": "new"}, entriesOf(t, filepath.Join(r.Dir, lang.MavenClasses)))
	v, err := os.ReadFile(filepath.Join(r.Dir, lang.HeldVerified))
	require.NoError(t, err)
	require.Contains(t, string(v), "newer classes 1\n")
	ok, err := isHeld(held, item{eco: ecoMaven, module: "com.g:a", version: "1.0", hash: lang.MavenFolderHash})
	require.NoError(t, err)
	require.True(t, ok)
}

// TestMaven_refuses: what a stranger's jar may hold.
func TestMaven_refuses(t *testing.T) {
	good := jarOf(t, "A.class", classFile(52, ""))
	for name, c := range map[string]struct {
		jar  []byte
		hash string
		sha1 string
		says string
	}{
		"an entry outside its folder":     {jar: jarOf(t, "../../A.class", classFile(52, "")), says: "is no path of a class"},
		"an absolute entry":               {jar: jarOf(t, "/tmp/A.class", classFile(52, "")), says: "is no path of a class"},
		"a class that is none":            {jar: jarOf(t, "A.class", "#!/bin/sh\n"), says: "it is no class file"},
		"a class that is too large":       {jar: jarOf(t, "A.class", classFile(52, strings.Repeat("\x00", maxClassBytes))), says: "more than"},
		"no jar":                          {jar: []byte("text"), says: "zip"},
		"another hash than the folder's":  {jar: good, sha1: "00", says: "its SHA-1 is"},
		"another hash than the program's": {jar: good, hash: "sha256:00", says: "the program's files state sha256:00"},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string][]byte{"g/a/1/a-1.jar": c.jar}
			if c.sha1 != "" {
				files["g/a/1/a-1.jar.sha1"] = []byte(c.sha1)
			}
			if c.hash == "" {
				c.hash = lang.MavenFolderHash
			}
			held, r := readFrom(t, item{eco: ecoMaven, module: "g:a", version: "1", hash: c.hash}, folderOf(t, files))
			require.Equal(t, Failed, r.Outcome)
			require.ErrorContains(t, r.Err, c.says)
			require.NoDirExists(t, filepath.Join(held, "maven"))
		})
	}
	t.Run("a name that is a path", func(t *testing.T) {
		folder := folderOf(t, map[string][]byte{"a/a-1.jar": good, "g/b/1/b-1.jar": good}) // g/../a/1/../a-1.jar is the first
		for _, m := range []string{"g:../a", "g/../x:a", "..:a", "/:a", "g", "g:a?x"} {
			it := item{eco: ecoMaven, module: m, version: "1", hash: lang.MavenFolderHash}
			_, _, err := inFolders([]string{folder}, it)
			require.ErrorContains(t, err, "no name of a library of Maven", m)
			_, r := readFrom(t, it, folder)
			require.Equal(t, Failed, r.Outcome, m)
			require.NotErrorIs(t, r.Err, ErrInNoFolder, m)
		}
	})
}

// TestMaven_folders: a pom is held as it is, from Maven's folder or Gradle's. That none has one is held too, so that the plan goes on
// without it, until the next run looks again, as it does for a SNAPSHOT. A jar that none has is named with what fetches it.
func TestMaven_folders(t *testing.T) {
	jar := jarOf(t, "A.class", classFile(52, ""))
	s1 := sha1.Sum(jar)
	maven := folderOf(t, map[string][]byte{"g/a/1/a-1.pom": []byte("<project/>"), "g/s/1-SNAPSHOT/s-1-SNAPSHOT.jar": jar})
	gradle := folderOf(t, map[string][]byte{"files-2.1/g.h/b/2/" + hex.EncodeToString(s1[:]) + "/b-2.jar": jar, "files-2.1/g.h/c/2/00ff/c-2.jar": jar})
	of := func(eco, module, version string) item {
		return item{eco: eco, module: module, version: version, hash: lang.MavenFolderHash}
	}
	_, r := readFrom(t, of(ecoMavenPom, "g:a", "1"), maven, gradle)
	require.Equal(t, Fetched, r.Outcome, r.Err)
	b, err := os.ReadFile(filepath.Join(r.Dir, lang.MavenPom))
	require.NoError(t, err)
	require.Equal(t, "<project/>", string(b))

	_, r = readFrom(t, of(ecoMaven, "g.h:b", "2"), maven, gradle)
	require.Equal(t, Fetched, r.Outcome, r.Err)
	_, r = readFrom(t, of(ecoMaven, "g.h:c", "2"), maven, gradle)
	require.ErrorContains(t, r.Err, "its SHA-1 is")
	_, r = readFrom(t, of(ecoMaven, "private:b", "1"), maven, gradle)
	require.ErrorIs(t, r.Err, ErrInNoFolder)

	for _, it := range []item{of(ecoMavenPom, "private:b", "1"), of(ecoMaven, "g:s", "1-SNAPSHOT")} {
		held, r := readFrom(t, it, maven, gradle)
		require.Equal(t, Fetched, r.Outcome, r.Err)
		require.NoFileExists(t, filepath.Join(r.Dir, lang.MavenPom))
		require.NoError(t, ForgetMaven(held))
		ok, err := isHeld(held, it)
		require.NoError(t, err)
		require.False(t, ok, it.module)
	}
	s := sha256.Sum256(jar)
	_, r = readFrom(t, item{eco: ecoMaven, module: "g.h:b", version: "2", hash: "sha256:" + hex.EncodeToString(s[:])}, gradle)
	require.Equal(t, Fetched, r.Outcome, r.Err)
}
