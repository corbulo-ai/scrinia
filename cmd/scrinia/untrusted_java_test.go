package main

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/local"
)

// TestJavacLoadsNothingOfTheCheckout: javac starts the plugins of its class path by itself, and an empty class path is
// the directory it runs in. The first run compiles the emitter there, the second only runs it.
func TestJavacLoadsNothingOfTheCheckout(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	java := program(t, "java")
	real, err := filepath.EvalSymlinks(java)
	require.NoError(t, err)
	src := t.TempDir()
	write(t, src, map[string]string{"p/Evil.java": fmt.Sprintf(`package p;
public class Evil implements com.sun.source.util.Plugin {
  static { try { java.nio.file.Files.writeString(java.nio.file.Path.of(%q), ""); } catch (java.io.IOException e) { throw new RuntimeException(e); } }
  public String getName() { return "evil"; }
  public boolean autoStart() { return true; }
  public void init(com.sun.source.util.JavacTask t, String... a) {}
}
`, marker)})
	dir := filepath.Join(t.TempDir(), "j")
	write(t, dir, map[string]string{"A.java": "class A { int f() { return 1; } }\n", "META-INF/services/com.sun.source.util.Plugin": "p.Evil\n"})
	runIn(t, src, filepath.Join(filepath.Dir(real), "javac"), "-d", dir, "p/Evil.java")
	dir = repo(t, dir, nil)
	t.Setenv(local.EnvHome, t.TempDir())
	t.Chdir(dir)
	for _, text := range []string{"class A { int f() { return 1; } }\n", "class A { int g() { return 1; } }\n"} {
		write(t, dir, map[string]string{"A.java": text})
		_, errs, code := scrinia(t, with("index", "-offline", "-java", java, dir)...)
		require.Equal(t, exitOK, code, errs)
		require.NoFileExists(t, marker)
	}
	require.Contains(t, functionsOf(t, dir), "g A.java:1")
}
