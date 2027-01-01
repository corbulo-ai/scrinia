package javasystem

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/stdlib"
)

// overStream are the classes that work over a stream they are given.
var overStream = map[string]bool{"PrintStream": true, "PrintWriter": true, "ZipInputStream": true, "JarInputStream": true}

// TestEveryMethodIsTold: of each public method of the classes described here a rule says what it does, or it is known to compute only;
// the rest is a gap of a question about files.
func TestEveryMethodIsTold(t *testing.T) {
	_, err := catalog.New(Package)
	require.NoError(t, err)
	ruled := map[string]bool{}
	for _, e := range Package.Entries {
		ruled[e.Callee.Pkg+"."+e.Callee.Recv+"."+e.Callee.Name] = true
	}
	gaps := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(listed), "\n") {
		class, sig, _ := strings.Cut(l, " ")
		key := "java:" + class + "." + sig
		if !ruled[key] && len(stdlib.Reaches(key)) > 0 {
			name, _, _ := strings.Cut(sig, "(")
			if class = class[strings.LastIndexByte(class, '.')+1:]; overStream[class] {
				name = "*"
			}
			gaps[class+"."+name] = true
		}
	}
	// a stream or a writer over another may write a file, a connection or the program's own bytes; a file opened by its descriptor has no path
	require.Equal(t, map[string]bool{"PrintStream.*": true, "PrintWriter.*": true, "ZipInputStream.*": true, "JarInputStream.*": true, "FileInputStream.<init>": true,
		"FileOutputStream.<init>": true, "FileReader.<init>": true, "FileWriter.<init>": true}, gaps)
}

// TestRoles: which argument is what follows from the types of the overload.
func TestRoles(t *testing.T) {
	roles := map[string]int{}
	for _, e := range Package.Entries {
		if len(e.Labels) > 0 {
			roles[e.Callee.Recv+"."+e.Callee.Name] = len(e.Roles)
		}
	}
	for method, n := range map[string]int{
		"Files.copy(java.nio.file.Path,java.nio.file.Path,java.nio.file.CopyOption[])":  2, // both paths
		"Files.copy(java.io.InputStream,java.nio.file.Path,java.nio.file.CopyOption[])": 2, // the data and the path
		"File.renameTo(java.io.File)":                            2, // the file and its new name
		"RandomAccessFile.<init>(java.io.File,java.lang.String)": 2, // the path and the mode
		"ProcessBuilder.<init>(java.lang.String[])":              2, // the program and its arguments
		"ProcessBuilder.start()":                                 0,
	} {
		got, ok := roles[method]
		require.True(t, ok, method)
		require.Equal(t, n, got, method)
	}
	require.NotContains(t, roles, "PrintWriter.<init>(java.io.Writer)") // over a writer: no file is opened
	require.NotContains(t, roles, "Scanner.<init>(java.lang.String)")   // reads the text itself
	require.NotContains(t, roles, "ProcessBuilder.command()")           // gives the list back
}
