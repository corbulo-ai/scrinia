package main

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/local"
)

// TestIndex_javaLibraries: a Java library is read from the folder that Maven keeps it in, without a request, -offline or not, and nothing
// is written there. One that is in no folder is named with what fetches it, and is read once it is there.
func TestIndex_javaLibraries(t *testing.T) {
	dir := repo(t, filepath.Join(t.TempDir(), "app"), map[string]string{
		"pom.xml": `<project><groupId>p</groupId><artifactId>app</artifactId><version>1</version><dependencies>
<dependency><groupId>com.lib</groupId><artifactId>lists</artifactId><version>2.0</version></dependency></dependencies></project>`,
		"src/main/java/p/Use.java": "package p;\nimport com.lib.Lists;\nclass Use {\n  static final Lists ALL = Lists.copyOf(null);\n  String first(java.util.List<String> x) { return Lists.copyOf(x).get(0); }\n}\n",
	})
	maven, work := t.TempDir(), t.TempDir()
	t.Setenv(local.EnvHome, t.TempDir())
	index := func() (said, log string) {
		_, errs, code := scrinia(t, with("index", "-offline", "-maven", maven, dir)...)
		require.Zero(t, code, errs)
		logs, err := filepath.Glob(filepath.Join(os.Getenv(local.EnvHome), "runs", "*", "*", "libraries.txt"))
		require.NoError(t, err)
		for _, l := range logs {
			b, err := os.ReadFile(l)
			require.NoError(t, err)
			log += string(b)
		}
		return errs, log
	}
	callees := func() string {
		out, errs, code := scrinia(t, with("ask", "-in", dir, "-json", "-no-hints", `{ ops(op: [Call, OpaqueCall], owner: "first") { rows { type callee { name } } } }`)...)
		require.Zero(t, code, errs)
		return out
	}
	_, log := index()
	require.Contains(t, log, "com.lib:lists 2.0")
	require.Contains(t, log, "a build of the project fetches it")
	require.NotContains(t, callees(), "java:com.lib.Lists.get(int)")

	src := filepath.Join(work, "Lists.java")
	require.NoError(t, os.WriteFile(src, []byte("package com.lib; public class Lists { public static Lists copyOf(java.util.List<String> x) { return null; } public String get(int i) { return null; } }"), 0o600))
	out, err := exec.CommandContext(t.Context(), "javac", "-proc:none", "-d", work, src).CombinedOutput()
	require.NoError(t, err, string(out))
	class, err := os.ReadFile(filepath.Join(work, "com", "lib", "Lists.class"))
	require.NoError(t, err)
	at := filepath.Join(maven, "com", "lib", "lists", "2.0")
	require.NoError(t, os.MkdirAll(at, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(at, "lists-2.0.pom"), []byte("<project><groupId>com.lib</groupId><artifactId>lists</artifactId><version>2.0</version></project>"), 0o600))
	f, err := os.Create(filepath.Join(at, "lists-2.0.jar"))
	require.NoError(t, err)
	w := zip.NewWriter(f)
	e, err := w.Create("com/lib/Lists.class")
	require.NoError(t, err)
	_, err = e.Write(class)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	require.NoError(t, f.Close())

	said, _ := index()
	require.Contains(t, said, "1 libraries are read")
	require.NotContains(t, said, "fetch")
	got := callees()
	require.Contains(t, got, "java:com.lib.Lists.copyOf(java.util.List)")
	require.Contains(t, got, "java:com.lib.Lists.get(int)")
	var left []string
	require.NoError(t, filepath.WalkDir(maven, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			left = append(left, d.Name())
		}
		return err
	}))
	require.Equal(t, "lists-2.0.jar lists-2.0.pom", strings.Join(left, " "))
}

// TestMavenFolders_theOneAbove: Maven's folder is named by the one that is in it, or by the one it is in: read as it stands, the second has
// no library, and a program was indexed without any.
func TestMavenFolders_theOneAbove(t *testing.T) {
	for _, in := range []string{"repository", filepath.Join("caches", "modules-2")} {
		above := t.TempDir()
		folder := filepath.Join(above, in)
		require.NoError(t, os.MkdirAll(filepath.Join(folder, "com"), 0o755))
		for _, named := range []string{above, folder} {
			got, err := mavenFolders(named)
			require.NoError(t, err)
			require.Equal(t, []string{folder}, got)
		}
	}
}
