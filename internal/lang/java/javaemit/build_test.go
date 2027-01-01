package javaemit

import (
	"context"
	"encoding/json"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// fakeJDK is a JDK directory whose java prints version line ver, with a javac beside it.
func fakeJDK(t *testing.T, ver string) string {
	dir := filepath.Join(t.TempDir(), "bin")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	testexec.Write(t, filepath.Join(dir, "java"), "#!/bin/sh\necho 'Picked up _JAVA_OPTIONS: -Xfoo' >&2\necho '"+ver+"' >&2\n")
	testexec.Write(t, filepath.Join(dir, "javac"), "#!/bin/sh\nexit 0\n")
	return filepath.Join(dir, "java")
}

// TestIdentifyPinsTheRelease: a JDK of the emitter's release is taken, one of another release fails, named; the
// options a JVM picked up from the environment are no part of the identity.
func TestIdentifyPinsTheRelease(t *testing.T) {
	e, err := Identify(context.Background(), fakeJDK(t, `openjdk version "21.0.13" 2026-11-17`), t.TempDir())
	require.NoError(t, err)
	e2, err := Identify(context.Background(), fakeJDK(t, `openjdk version "21.0.13" 2026-11-17`), t.TempDir())
	require.NoError(t, err)
	require.Equal(t, e.Identity, e2.Identity)
	for _, v := range []string{`openjdk version "17.0.9" 2023-10-17`, `openjdk version "22" 2024-03-19`, `java version "1.8.0_391"`} {
		_, err := Identify(context.Background(), fakeJDK(t, v), t.TempDir())
		require.ErrorContains(t, err, "is not JDK 21", v)
	}
}

// TestIdentifyNeedsAJDK: a java with no javac beside it (a runtime) is refused, as is a relative path.
func TestIdentifyNeedsAJDK(t *testing.T) {
	java := fakeJDK(t, `openjdk version "21.0.13" 2026-11-17`)
	require.NoError(t, os.Remove(filepath.Join(filepath.Dir(java), "javac")))
	_, err := Identify(context.Background(), java, t.TempDir())
	require.ErrorContains(t, err, "no javac beside it")
	_, err = Identify(context.Background(), "java", t.TempDir())
	require.ErrorContains(t, err, "an absolute path is required")
}

// realEmitter is the emitter of the machine's JDK, compiled into the test's directory.
func realEmitter(t *testing.T) *Emitter {
	java, err := osexec.LookPath("java")
	require.NoError(t, err, "the Java emitter's tests run the machine's JDK %s (java on PATH)", Major)
	e, err := Identify(context.Background(), java, t.TempDir())
	require.NoError(t, err)
	return e
}

func write(t *testing.T, root string, files map[string]string) {
	for p, src := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(src), 0o644))
	}
}

// TestRunWritesEachFileInOrder: a batch's documents come in the order its files were given, each naming its file;
// a name declared by a file outside the batch resolves through the source path; a name nothing declares is an
// error of the file naming it, never the batch's failure.
func TestRunWritesEachFileInOrder(t *testing.T) {
	e := realEmitter(t)
	root := t.TempDir()
	write(t, root, map[string]string{
		"src/main/java/a/B.java": "package a;\npublic class B { int f() { return new C().g() + Missing.h(); } }\n",
		"src/main/java/a/A.java": "package a;\npublic class A { B b = new B(); }\n",
		"src/main/java/a/C.java": "package a;\nclass C { int g() { return 1; } }\n",
	})
	var got []string
	var docs []map[string]json.RawMessage
	err := e.Run(context.Background(), Batch{Root: root, Files: []string{"src/main/java/a/B.java", "src/main/java/a/A.java"},
		SourcePath: []string{"src/main/java"}, Release: "21", Kinds: []string{"CLASS", "METHOD"}, Memory: Memory(2, 0)},
		func(o Output) error {
			got = append(got, o.Path)
			var d map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(o.Bytes, &d))
			docs = append(docs, d)
			return nil
		})
	require.NoError(t, err)
	require.Equal(t, []string{"src/main/java/a/B.java", "src/main/java/a/A.java"}, got)
	var f struct {
		Errors []struct {
			Code   string `json:"code"`
			Syntax bool   `json:"syntax"`
		} `json:"errors"`
	}
	require.NoError(t, json.Unmarshal(docs[0]["file"], &f))
	require.Len(t, f.Errors, 1)
	require.Equal(t, "compiler.err.cant.resolve.location", f.Errors[0].Code)
	require.False(t, f.Errors[0].Syntax)
	require.Contains(t, string(docs[0]["refs"]), `"bin":"a.C"`, "C, read from the source path, is resolved")
}

// TestRunReportsASyntaxError: a file the parser rejects is written with its syntax error; the batch's other files
// stand.
func TestRunReportsASyntaxError(t *testing.T) {
	e := realEmitter(t)
	root := t.TempDir()
	write(t, root, map[string]string{"a/Bad.java": "package a;\nclass Bad { void f( { }\n", "a/Ok.java": "package a;\nclass Ok {}\n"})
	n := 0
	err := e.Run(context.Background(), Batch{Root: root, Files: []string{"a/Bad.java", "a/Ok.java"}, Release: "21",
		Kinds: []string{"CLASS"}, Memory: Memory(2, 0)}, func(o Output) error {
		n++
		if o.Path == "a/Bad.java" {
			require.Contains(t, string(o.Bytes), `"syntax":true`)
		} else {
			require.Contains(t, string(o.Bytes), `"errors":[]`)
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 2, n)
}

// TestRunFailsOnAKindOutsideTheTable: a file holding a tree kind the construct table lacks is named in its document
// (the reader fails that file alone).
func TestRunFailsOnAKindOutsideTheTable(t *testing.T) {
	e := realEmitter(t)
	root := t.TempDir()
	write(t, root, map[string]string{"a/W.java": "package a;\nclass W { void f() { while (true) {} } }\n"})
	var doc string
	require.NoError(t, e.Run(context.Background(), Batch{Root: root, Files: []string{"a/W.java"}, Release: "21",
		Kinds: []string{"CLASS", "METHOD", "BLOCK", "EXPRESSION_STATEMENT", "METHOD_INVOCATION", "PARENTHESIZED",
			"BOOLEAN_LITERAL"}, Memory: Memory(1, 0)}, func(o Output) error {
		doc = string(o.Bytes)
		return nil
	}))
	require.Contains(t, doc, `"unknown":"WHILE_LOOP"`)
}

// TestRunReportsTheProcessFailure: a process that dies (here a heap too small for javac to start) is the batch's
// failure, wrapping ErrFailed, with what the process said.
func TestRunReportsTheProcessFailure(t *testing.T) {
	e := realEmitter(t)
	root := t.TempDir()
	write(t, root, map[string]string{"a/A.java": "package a;\nclass A {}\n"})
	err := e.Run(context.Background(), Batch{Root: root, Files: []string{"a/A.java"}, Release: "not-a-release",
		Kinds: []string{"CLASS"}, Memory: Memory(1, 0)}, func(Output) error { return nil })
	require.ErrorIs(t, err, ErrFailed)
	require.True(t, strings.Contains(err.Error(), "release"), err.Error())
}

// TestDirCompilesOnce: the emitter is compiled on the first Dir and found there by a second emitter of the same
// identity.
func TestDirCompilesOnce(t *testing.T) {
	e := realEmitter(t)
	d, err := e.Dir(context.Background())
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(d, "JavaEmit.class"))
	e2 := &Emitter{Identity: e.Identity, java: e.java, javac: "/nonexistent/javac", dir: e.dir}
	d2, err := e2.Dir(context.Background())
	require.NoError(t, err, "a second emitter of the identity finds the first's compile and compiles nothing")
	require.Equal(t, d, d2)
}

// TestRunSameDocumentInAnyBatch: a file's document is the same whether the files it names are in its batch or in the
// program's context: a second top-level class of another file and a class in a file outside its package's directory
// (neither found through the source path) resolve both ways, and only the batch's files are written.
func TestRunSameDocumentInAnyBatch(t *testing.T) {
	e := realEmitter(t)
	root := t.TempDir()
	write(t, root, map[string]string{
		"src/a/Foo.java": "package a;\npublic class Foo { static final int K = 3; }\nclass Helper { static int h() { return Foo.K; } }\n",
		"odd/Odd.java":   "package a;\nclass Odd { static int o() { return 2; } }\n",
		"src/a/Use.java": "package a;\nclass Use { int f() { return Helper.h() + Odd.o() + Foo.K; } }\n",
	})
	doc := func(files, others []string) string {
		var got string
		n := 0
		require.NoError(t, e.Run(context.Background(), Batch{Root: root, Files: files, Context: others,
			SourcePath: []string{"src"}, Release: "21", Kinds: kinds(t), Memory: Memory(3, 0)}, func(o Output) error {
			n++
			if o.Path == "src/a/Use.java" {
				got = string(o.Bytes)
			}
			return nil
		}))
		require.Equal(t, len(files), n, "only the batch's files are written")
		return got
	}
	together := doc([]string{"odd/Odd.java", "src/a/Foo.java", "src/a/Use.java"}, nil)
	alone := doc([]string{"src/a/Use.java"}, []string{"odd/Odd.java", "src/a/Foo.java"})
	require.Contains(t, together, `"errors":[]`)
	require.Contains(t, together, `"bin":"a.Helper"`)
	require.Equal(t, together, alone)
}

// kinds are every tree kind of the Java construct table (lang/java's jdk21_tree_kinds.txt).
func kinds(t *testing.T) []string {
	b, err := os.ReadFile(filepath.Join("..", "jdk21_tree_kinds.txt"))
	require.NoError(t, err)
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 0 && !strings.HasPrefix(l, "#") {
			out = append(out, f[0])
		}
	}
	return out
}

// javaWith is the machine's JDK with options given to its java before the caller's: a JVM in the state they put it in.
func javaWith(t *testing.T, options string) string {
	java, err := osexec.LookPath("java")
	require.NoError(t, err)
	java, err = filepath.EvalSymlinks(java)
	require.NoError(t, err)
	dir := filepath.Join(t.TempDir(), "bin")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	testexec.Write(t, filepath.Join(dir, "java"), "#!/bin/sh\nexec '"+java+"' "+options+" \"$@\"\n")
	testexec.Write(t, filepath.Join(dir, "javac"), "#!/bin/sh\nexec '"+filepath.Join(filepath.Dir(java), "javac")+"' \"$@\"\n")
	return filepath.Join(dir, "java")
}

// unreadableArchive are the options of a JVM that warns as it starts and runs on: its shared archive is no archive.
func unreadableArchive(t *testing.T) string {
	archive := filepath.Join(t.TempDir(), "classes.jsa")
	require.NoError(t, os.WriteFile(archive, []byte("no archive\n"), 0o644))
	return "'-XX:SharedArchiveFile=" + archive + "'"
}

// TestRunReadsNoWarningAsADocument: a JVM that warns and runs on (HotSpot writes its warnings to stdout unless told
// otherwise) gives the batch's documents, and its warning is no part of the emitter's identity.
func TestRunReadsNoWarningAsADocument(t *testing.T) {
	java := javaWith(t, unreadableArchive(t))
	said, err := osexec.Command(java, "-version").Output()
	require.NoError(t, err)
	require.Contains(t, string(said), "[warning]", "this JVM warns, on stdout")

	e, err := Identify(context.Background(), java, t.TempDir())
	require.NoError(t, err)
	assert.Equal(t, realEmitter(t).Identity, e.Identity, "the same JDK and emitter, whatever the JVM warns of")

	root := t.TempDir()
	write(t, root, map[string]string{"a/A.java": "package a;\nclass A {}\n"})
	batch := Batch{Root: root, Files: []string{"a/A.java"}, Release: "21", Kinds: []string{"CLASS"}, Memory: Memory(1, 0)}
	var got []string
	require.NoError(t, e.Run(context.Background(), batch, func(o Output) error {
		got = append(got, o.Path)
		return nil
	}))
	require.Equal(t, []string{"a/A.java"}, got)

	batch.Release = "not-a-release"
	err = e.Run(context.Background(), batch, func(Output) error { return nil })
	require.ErrorIs(t, err, ErrFailed)
	require.ErrorContains(t, err, "[warning]", "a run that fails says what the JVM warned of")
}

// TestRunSaysWhyTheJVMDidNotStart: what a JVM that cannot start says (HotSpot: on stdout unless told otherwise) is
// the failure's text, not a document. Its initial heap here is above the most it may use.
func TestRunSaysWhyTheJVMDidNotStart(t *testing.T) {
	e, err := Identify(context.Background(), javaWith(t, "-Xms1g"), t.TempDir())
	require.NoError(t, err)
	root := t.TempDir()
	write(t, root, map[string]string{"a/A.java": "package a;\nclass A {}\n"})
	err = e.Run(context.Background(), Batch{Root: root, Files: []string{"a/A.java"}, Release: "21",
		Kinds: []string{"CLASS"}, Memory: Memory(1, 0)}, func(Output) error { return nil })
	require.ErrorIs(t, err, ErrFailed)
	require.ErrorContains(t, err, "Initial heap size set to a larger value than the maximum heap size")
	require.NotContains(t, err.Error(), "document 0")
}

// TestALineThatIsNoDocumentIsShown: the error for a line that is no document holds its first 200 characters.
func TestALineThatIsNoDocumentIsShown(t *testing.T) {
	line := "[0.012s][warning][cds] " + strings.Repeat("x", 177) + "END"
	b := Batch{Files: []string{"a/A.java"}}
	for n, says := range []string{"document 0: not an object", "a document past the batch's 1 files"} {
		err := (&Emitter{}).one([]byte(line), b, n, func(Output) error { return nil })
		require.ErrorIs(t, err, ErrFailed)
		require.ErrorContains(t, err, says)
		require.ErrorContains(t, err, line[:200])
		require.NotContains(t, err.Error(), "END")
	}
}

// TestDeclarationsAreReadOnce: the declarations that say how a missing type is written are read once for a file's
// local variables and once for each class whose members are asked, however many calls ask.
func TestDeclarationsAreReadOnce(t *testing.T) {
	e := realEmitter(t)
	dir, err := e.Dir(t.Context())
	require.NoError(t, err)
	// a program beside the emitter that runs it and then prints the count
	src := filepath.Join(t.TempDir(), "Scans.java")
	require.NoError(t, os.WriteFile(src, []byte("public class Scans { public static void main(String[] a) throws Exception "+
		"{ JavaEmit.main(a); System.out.println(JavaEmit.scans); } }\n"), 0o644))
	out, err := osexec.CommandContext(t.Context(), e.javac, "-proc:none", "-cp", dir, "-d", filepath.Dir(src), src).CombinedOutput()
	require.NoError(t, err, string(out))
	scans := func(calls int) string {
		root := t.TempDir()
		write(t, root, map[string]string{
			"a/Own.java": "package a;\nimport missing.*;\nclass Own {\n  static int f(X x) { return 1; }\n  static int f(Y y) { return 2; }\n" +
				"  void use(X p, Y q) {\n" + strings.Repeat("    f(p); f(q); Other.g(Other.x); Other.g(Other.y);\n", calls) + "  }\n}\n",
			"a/Other.java": "package a;\nimport missing.*;\nclass Other {\n  static X x; static Y y;\n" +
				"  static int g(X x) { return 1; }\n  static int g(Y y) { return 2; }\n}\n",
		})
		args := append([]string{"-Xmx256m", "-XX:TieredStopAtLevel=1"}, exports...)
		cmd := osexec.CommandContext(t.Context(), e.java, append(args, "-cp", dir+string(os.PathListSeparator)+filepath.Dir(src),
			"Scans", root, Major, "CLASS")...)
		cmd.Env = jvmEnv()
		cmd.Stdin = strings.NewReader(stdin(Batch{Files: []string{"a/Own.java"}, Context: []string{"a/Other.java"}}))
		said, err := cmd.Output()
		require.NoError(t, err)
		lines := strings.Split(strings.TrimSpace(string(said)), "\n")
		require.Len(t, lines, 2)
		require.NotContains(t, lines[0], `"crash"`)
		return lines[1]
	}
	// Own's local variables, Own's members, Other's members
	require.Equal(t, "3", scans(1))
	require.Equal(t, "3", scans(40))
}

// TestADirectoryWithAColonIsOneDirectory: the source path's directories are the repository's names. One with a ":" in
// its name is read as itself, and the part after the ":" as no directory of the machine.
func TestADirectoryWithAColonIsOneDirectory(t *testing.T) {
	e := realEmitter(t)
	outside := t.TempDir()
	write(t, outside, map[string]string{"a/Outside.java": "package a;\nclass Outside {}\n"})
	root := t.TempDir()
	dir := "src:" + filepath.ToSlash(outside)
	write(t, root, map[string]string{dir + "/a/A.java": "package a;\nclass A { C c; Outside o; }\n", dir + "/a/C.java": "package a;\nclass C {}\n"})
	var doc string
	err := e.Run(context.Background(), Batch{Root: root, Files: []string{dir + "/a/A.java"}, SourcePath: []string{dir}, Release: "21",
		Kinds: []string{"CLASS", "METHOD"}, Memory: Memory(1, 0)}, func(o Output) error { doc = string(o.Bytes); return nil })
	require.NoError(t, err)
	require.Contains(t, doc, `"bin":"a.C"`)
	require.NotContains(t, doc, `"bin":"a.Outside"`)
}

// TestRunReadsAnyName: a line break in a file's name is part of the name, and the batch's other files stand.
func TestRunReadsAnyName(t *testing.T) {
	e := realEmitter(t)
	root := t.TempDir()
	files := []string{"A.java", "x\nB.java", "y\r/C.java", "D.java"}
	write(t, root, map[string]string{files[0]: "class A { B b; }\n", files[1]: "class B {}\n", files[2]: "class C {}\n", files[3]: "class D {}\n", "e\nf/E.java": "class E {}\n"})
	var got []string
	require.NoError(t, e.Run(context.Background(), Batch{Root: root, Files: files, Context: []string{"e\nf/E.java"}, SourcePath: []string{"e\nf"},
		Declared: map[string]string{"C": "y\r"}, Release: "21", Kinds: []string{"CLASS", "VARIABLE", "IDENTIFIER"}, Memory: Memory(5, 0)}, func(o Output) error {
		require.Contains(t, string(o.Bytes), `"errors":[]`)
		got = append(got, o.Path)
		return nil
	}))
	require.Equal(t, files, got)
}
