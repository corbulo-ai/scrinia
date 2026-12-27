package java

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestLayoutOf: a variant tree declaring the main tree's classes is a program of its own, a root sharing no class
// with another is on every program's source path, and each class two places declare is named with its place.
func TestLayoutOf(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"core/src/a/B.java":                    "package a; class B {}",
		"core/src/a/C.java":                    "package a; class C {}",
		"android/core/src/a/B.java":            "package a; class B {}",
		"android/core/src/a/Only.java":         "package a; class Only {}",
		"tools/src/t/T.java":                   "/* tool */ @Deprecated package t; class T {}",
		"core/src/a/package-info.java":         "package a;",
		"android/core/src/a/package-info.java": "package a;",
		"misc/Loose.java":                      "package elsewhere; class Loose {}",
		"core/src/a/Two.java":                  "package a; public class Two {} class Second {}",
	}
	var paths []string
	for p, src := range files {
		f := filepath.Join(dir, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(f), 0o755))
		require.NoError(t, os.WriteFile(f, []byte(src), 0o644))
		paths = append(paths, p)
	}
	lay, err := layoutOf(dir, paths)
	require.NoError(t, err)
	require.Equal(t, map[string]int{
		"core/src/a/B.java": 0, "core/src/a/C.java": 0, "core/src/a/Two.java": 0, "core/src/a/package-info.java": 0, "tools/src/t/T.java": 0,
		"misc/Loose.java":           0,
		"android/core/src/a/B.java": 1, "android/core/src/a/Only.java": 1, "android/core/src/a/package-info.java": 1,
	}, lay.program)
	require.Equal(t, [][]string{{"core/src", "tools/src"}, {"android/core/src", "tools/src"}}, lay.sourcePath)
	require.Equal(t, []map[string]string{{"a.B": "core/src"}, {"a.B": "android/core/src"}}, lay.declared)
	require.Equal(t, [][]string{{"core/src/a/Two.java", "misc/Loose.java"}, nil}, lay.context,
		"the files the source path cannot find by a class's name")
}

// TestLayoutOfRenamedCopy: a variant tree's copy of a class in a file not named after it (the variant renamed the
// file) is a copy all the same: the variant is a program of its own and each copy is named with its place.
func TestLayoutOfRenamedCopy(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"main/src/a/Logic.java":          "package a; class Logic {}",
		"main/src/a/Other.java":          "package a; class Other {}",
		"copy/main/src/a/Renamed.java":   "package a; class Logic {}",
		"copy/main/src/a/Unrelated.java": "package a; class Unrelated {}",
	}
	var paths []string
	for p, src := range files {
		f := filepath.Join(dir, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(f), 0o755))
		require.NoError(t, os.WriteFile(f, []byte(src), 0o644))
		paths = append(paths, p)
	}
	lay, err := layoutOf(dir, paths)
	require.NoError(t, err)
	require.Equal(t, map[string]int{"main/src/a/Logic.java": 0, "main/src/a/Other.java": 0,
		"copy/main/src/a/Renamed.java": 1, "copy/main/src/a/Unrelated.java": 1}, lay.program)
	require.Equal(t, []map[string]string{{"a.Logic": "main/src"}, {"a.Logic": "copy/main/src"}}, lay.declared)
}

// TestTopLevelTypes: the types a source declares outside every brace and parenthesis, past comments, strings, text
// blocks and class literals.
func TestTopLevelTypes(t *testing.T) {
	src := `package a;
import x.Y; // class Comment
/* interface Block */
@Ann(value = Foo.class, s = "class Str", c = '{')
public final class Main<T> { class Inner {} String s = """
  enum InText { }
  """; }
record Point(int x, int y) {}
@interface Marker {}
enum Color { RED; class Nested {} }
interface Shape { record R() {} }
`
	require.Equal(t, []string{"Main", "Point", "Marker", "Color", "Shape"}, topLevelTypes([]byte(src)))
}
