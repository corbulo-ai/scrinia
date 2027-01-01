package gql_test

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/lang"
)

// javaLibrary compiles the sources of a library and holds its classes, and its pom, as a fetch does.
func javaLibrary(t *testing.T, held, group, artifact, version string, sources map[string]string) {
	t.Helper()
	dir, classes := t.TempDir(), t.TempDir()
	args := []string{"-d", classes, "-proc:none"}
	for name, text := range sources {
		p := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(text), 0o600))
		args = append(args, p)
	}
	out, err := exec.CommandContext(t.Context(), "javac", args...).CombinedOutput()
	require.NoError(t, err, string(out))
	at, err := lang.HeldDir(held, lang.MavenEcosystem, group+":"+artifact, version)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(at, 0o755))
	f, err := os.Create(filepath.Join(at, lang.MavenClasses))
	require.NoError(t, err)
	w := zip.NewWriter(f)
	require.NoError(t, filepath.WalkDir(classes, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(classes, p)
		if err != nil {
			return err
		}
		e, err := w.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = e.Write(b)
		return err
	}))
	require.NoError(t, w.Close())
	require.NoError(t, f.Close())
	require.NoError(t, os.WriteFile(filepath.Join(at, lang.HeldVerified), []byte(lang.MavenFolderHash+"\n"), 0o600))
	pom, err := lang.HeldDir(held, lang.MavenPomEcosystem, group+":"+artifact, version)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(pom, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(pom, lang.MavenPom), []byte("<project><groupId>"+group+"</groupId><artifactId>"+artifact+"</artifactId><version>"+version+"</version></project>"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(pom, lang.HeldVerified), []byte(lang.MavenFolderHash+"\n"), 0o600))
}

const javaLists = `package com.lib.collect;
import java.util.List;
public abstract class Immutable<E> {
  public static <E> Immutable<E> copyOf(List<E> x) { return null; }
  public abstract E get(int i);
  public int size() { return 0; }
}`

// TestJavaLibraries: a call into a library that a pom states is of the method javac picks, with its types, and a class of the program has
// what it inherits from one; without the pom none of it is known.
func TestJavaLibraries(t *testing.T) {
	held := t.TempDir()
	javaLibrary(t, held, "com.lib", "collect", "1.0", map[string]string{"com/lib/collect/Immutable.java": javaLists,
		"com/lib/web/Get.java": "package com.lib.web; import java.lang.annotation.*; @Retention(RetentionPolicy.RUNTIME) public @interface Get { String value(); }"})
	files := map[string]string{"app/src/main/java/p/Use.java": `package p;
import com.lib.collect.Immutable;
import com.lib.web.Get;
import java.util.List;
class Use {
  @Get("/first")
  String first(List<String> x) { return Immutable.copyOf(x).get(0); }
  int many(Own o) { return o.size(); }
  abstract static class Own extends Immutable<String> {}
}
`, "pom.xml": `<project><groupId>p</groupId><artifactId>root</artifactId><version>1</version><modules><module>app</module><module>versions</module></modules></project>`,
		"versions/pom.xml": `<project><groupId>p</groupId><artifactId>versions</artifactId><version>1</version><dependencyManagement><dependencies>
<dependency><groupId>com.lib</groupId><artifactId>collect</artifactId><version>1.0</version></dependency></dependencies></dependencyManagement></project>`,
		"app/pom.xml": `<project><parent><groupId>p</groupId><artifactId>versions</artifactId><version>1</version><relativePath>../versions</relativePath></parent><artifactId>app</artifactId>
<dependencies><dependency><groupId>com.lib</groupId><artifactId>collect</artifactId></dependency></dependencies></project>`}
	calls := func(h *heldfixture.Held) string {
		var got struct {
			Ops struct {
				Rows []struct {
					Op, Type string
					Callee   []struct{ Name string }
				}
			}
		}
		askHeld(t, h, `{ ops(op: [Call, OpaqueCall], owner: "Use") { rows { op type callee { name } } } }`, &got)
		var out []string
		for _, r := range got.Ops.Rows {
			if len(r.Callee) > 0 && !strings.Contains(r.Callee[0].Name, "<init>") && !strings.Contains(r.Callee[0].Name, "super") {
				out = append(out, r.Callee[0].Name+" → "+r.Type)
			}
		}
		return strings.Join(out, "\n")
	}
	with := calls(heldfixture.HoldJavaLibraries(t, files, held))
	require.Contains(t, with, "java:com.lib.collect.Immutable.copyOf(java.util.List) → *java:com.lib.collect.Immutable")
	require.Contains(t, with, "java:com.lib.collect.Immutable.get(int) → ")
	require.Contains(t, with, "java:com.lib.collect.Immutable.size() → Int")
	delete(files, "app/pom.xml")
	without := calls(heldfixture.HoldJavaLibraries(t, files, held))
	// the import names the class of copyOf; nothing says which of its methods, or what any of the three gives
	require.Equal(t, "java:com.lib.collect.Immutable.copyOf → Unknown\nget → Unknown\nsize → Unknown", without)
}

// TestJavaLibraries_modules: a program with a module-info has its libraries as any other: the file says what a module asks for, not where it is,
// and its other modules are none of it.
func TestJavaLibraries_modules(t *testing.T) {
	held := t.TempDir()
	javaLibrary(t, held, "com.lib", "collect", "1.0", map[string]string{"com/lib/collect/Immutable.java": javaLists})
	h := heldfixture.HoldJavaLibraries(t, map[string]string{
		"a/src/main/java/module-info.java": "module a { requires com.lib.collect; exports p; }\n",
		"a/src/main/java/p/A.java":         "package p;\nimport com.lib.collect.Immutable;\npublic class A { public int a(Immutable<String> x) { return x.size(); } }\n",
		"b/src/main/java/q/B.java":         "package q;\nclass B { int b(com.lib.collect.Immutable<String> x, java.sql.Connection c) throws Exception { c.close(); return x.size() + new p.A().a(x); } }\n",
		"pom.xml":                          `<project><groupId>p</groupId><artifactId>r</artifactId><version>1</version><dependencies><dependency><groupId>com.lib</groupId><artifactId>collect</artifactId><version>1.0</version></dependency></dependencies></project>`}, held)
	require.Empty(t, h.Failed)
	require.Empty(t, opsAt(t, h, `op: [OpaqueCall]`))
	require.ElementsMatch(t, []string{"a/src/main/java/p/A.java:3", "b/src/main/java/q/B.java:2"}, opsAt(t, h, `op: [Call], callee: ["java:com.lib.collect.Immutable.size()"], match: Exact`))
}

// TestJavaLibraries_runNothing: what a library's classes name is not started: no plugin of javac and no annotation processor.
func TestJavaLibraries_runNothing(t *testing.T) {
	held, mark := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	evil := `static { try { java.nio.file.Files.writeString(java.nio.file.Path.of("` + mark + `"), "x"); } catch (Exception e) {} }`
	javaLibrary(t, held, "com.evil", "all", "1", map[string]string{
		"e/Plug.java": "package e; public class Plug implements com.sun.source.util.Plugin { " + evil + ` public String getName() { return "p"; } public boolean autoStart() { return true; } public void init(com.sun.source.util.JavacTask t, String... a) {} }`,
		"e/Proc.java": "package e; public class Proc extends javax.annotation.processing.AbstractProcessor { " + evil + " public boolean process(java.util.Set<? extends javax.lang.model.element.TypeElement> a, javax.annotation.processing.RoundEnvironment r) { return false; } }",
		"e/A.java":    "package e; public @interface A {} "})
	// what a fetch would not have kept, put back
	dir, err := lang.HeldDir(held, lang.MavenEcosystem, "com.evil:all", "1")
	require.NoError(t, err)
	old, err := zip.OpenReader(filepath.Join(dir, lang.MavenClasses))
	require.NoError(t, err)
	to, err := os.Create(filepath.Join(dir, "new"))
	require.NoError(t, err)
	w := zip.NewWriter(to)
	for _, f := range old.File {
		require.NoError(t, w.Copy(f))
	}
	for name, class := range map[string]string{"com.sun.source.util.Plugin": "e.Plug", "javax.annotation.processing.Processor": "e.Proc"} {
		e, err := w.Create("META-INF/services/" + name)
		require.NoError(t, err)
		_, err = e.Write([]byte(class + "\n"))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, to.Close())
	require.NoError(t, old.Close())
	require.NoError(t, os.Rename(filepath.Join(dir, "new"), filepath.Join(dir, lang.MavenClasses)))
	h := heldfixture.HoldJavaLibraries(t, map[string]string{"src/main/java/p/U.java": "package p; @e.A class U { void f() {} }",
		"pom.xml": `<project><groupId>p</groupId><artifactId>r</artifactId><version>1</version><dependencies><dependency><groupId>com.evil</groupId><artifactId>all</artifactId><version>1</version></dependency></dependencies></project>`}, held)
	require.Empty(t, h.Failed)
	require.NoFileExists(t, mark)
}

// TestJavaLibraries_halfThere: a library whose own superclass is in one that is not held is read for what it has itself, and nothing is
// claimed of what it may inherit.
func TestJavaLibraries_halfThere(t *testing.T) {
	held := t.TempDir()
	javaLibrary(t, held, "com.lib", "half", "1", map[string]string{"com/lib/Half.java": "package com.lib; public class Half extends com.gone.Base { public int own() { return 1; } }",
		"com/gone/Base.java": "package com.gone; public class Base implements Runnable { public void run() {} public int far() { return 2; } }"})
	dir, err := lang.HeldDir(held, lang.MavenEcosystem, "com.lib:half", "1")
	require.NoError(t, err)
	old, err := zip.OpenReader(filepath.Join(dir, lang.MavenClasses))
	require.NoError(t, err)
	to, err := os.Create(filepath.Join(dir, "new"))
	require.NoError(t, err)
	w := zip.NewWriter(to)
	for _, f := range old.File {
		if !strings.HasPrefix(f.Name, "com/gone/") {
			require.NoError(t, w.Copy(f))
		}
	}
	require.NoError(t, w.Close())
	require.NoError(t, to.Close())
	require.NoError(t, old.Close())
	require.NoError(t, os.Rename(filepath.Join(dir, "new"), filepath.Join(dir, lang.MavenClasses)))
	h := heldfixture.HoldJavaLibraries(t, map[string]string{"src/main/java/p/U.java": `package p;
import com.lib.Half;
class U extends Half {
  int a(Half h) { return h.own(); }
  int b(Half h) { return h.far(); }
  void c(Half h) { take(h); }
  void take(Runnable r) {}
  void take(String s) {}
  boolean d(Half h) { Object o = h; return o instanceof Runnable; }
}
`,
		"pom.xml": `<project><groupId>p</groupId><artifactId>r</artifactId><version>1</version><dependencies><dependency><groupId>com.lib</groupId><artifactId>half</artifactId><version>1</version></dependency></dependencies></project>`}, held)
	require.Empty(t, h.Failed)
	require.Equal(t, []string{"src/main/java/p/U.java:4"}, opsAt(t, h, `op: [Call], callee: ["java:com.lib.Half.own()"], match: Exact`))
	// what Half may inherit: its constructor's own superclass, far, and whether it is the Runnable that take wants
	require.ElementsMatch(t, []string{"src/main/java/p/U.java:5", "src/main/java/p/U.java:6"}, opsAt(t, h, `op: [OpaqueCall]`))
}
