package indexer

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/testexec"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// workerPython is the Python the worker image runs the index with: the newest release the Python front end is
// written for (PythonReleases). The product's cmd/worker test holds the image (backend-go/Dockerfile's
// PYTHON_VERSION) and the deploy manifests to that release, so this module reads no file of the product.
var workerPython = "python" + PythonReleases()[len(PythonReleases())-1]

// machineToolchains are the machine's worker Python (workerPython), clang 14, JDK 21's java and the Ruby on PATH by
// its release's name (ruby3.4, as the Python is python3.13), with a cache whose
// emitter directory is the one the e2e tests build the emitters in, so each is compiled once per machine rather than
// once per test.
func machineToolchains(t *testing.T) (Toolchains, string) {
	t.Helper()
	var paths []string
	for _, name := range []string{workerPython, "clang-14", "clang++-14", "llvm-config-14", "java", "ruby" + RubyReleases()[0]} {
		p, err := exec.LookPath(name)
		require.NoError(t, err, "the pinned toolchain %s", name)
		paths = append(paths, p)
	}
	cache := t.TempDir()
	shared, err := heldfixture.EmitterDir()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(shared, 0o755))
	require.NoError(t, os.Symlink(shared, filepath.Join(cache, "emitters")))
	return Toolchains{Python: paths[0], ClangCC: paths[1], ClangCXX: paths[2], LLVMConfig: paths[3], Java: paths[4],
		Ruby: paths[5]}, cache
}

// script writes an executable shell script and returns its path.
func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tool")
	testexec.Write(t, p, "#!/bin/sh\n"+body+"\n")
	return p
}

// TestCheckToolchains: the machine's pinned toolchains pass; every missing, unrunnable or other-release toolchain is
// refused with the program named, so a process that indexes never leaves a language's files unclaimed.
func TestCheckToolchains(t *testing.T) {
	ok, cache := machineToolchains(t)
	require.NoError(t, CheckToolchains(context.Background(), ok, cache))
	built, err := filepath.Glob(filepath.Join(cache, "emitters", "okemit-*.so"))
	require.NoError(t, err)
	require.NotEmpty(t, built, "the emitter is built where an index run with this cache finds it")

	python314 := script(t, `echo "3.14.0 (main, Oct 7 2025) [GCC 13.2.0]"`)
	java17 := script(t, `echo 'openjdk version "17.0.9" 2023-10-17' >&2`)
	testexec.Write(t, filepath.Join(filepath.Dir(java17), "javac"), "#!/bin/sh\n")
	ruby33 := script(t, `echo "3.3.6 0.19.0"`)
	noHeaders := script(t, `case "$1" in --version) exec `+ok.ClangCC+` --version;; esac; echo "fatal error: 'stdio.h' file not found" >&2; exit 1`)
	for _, tt := range []struct {
		name string
		edit func(*Toolchains)
		want string
	}{
		{"no Python", func(tc *Toolchains) { tc.Python = "" }, "the Python interpreter not given"},
		{"no clang", func(tc *Toolchains) { tc.ClangCC, tc.ClangCXX, tc.LLVMConfig = "", "", "" },
			"the clang C driver, the clang C++ driver, llvm-config not given"},
		{"Python that does not run", func(tc *Toolchains) { tc.Python = filepath.Join(t.TempDir(), workerPython) }, "reading its version"},
		{"another Python", func(tc *Toolchains) { tc.Python = python314 }, "is Python 3.14.0"},
		{"llvm-config that does not run", func(tc *Toolchains) { tc.LLVMConfig = filepath.Join(t.TempDir(), "llvm-config") }, "--version"},
		{"a C driver without its headers", func(tc *Toolchains) { tc.ClangCC = noHeaders }, "does not resolve the c standard headers"},
		{"no Java", func(tc *Toolchains) { tc.Java = "" }, "the JDK's java not given"},
		{"a Java runtime without javac", func(tc *Toolchains) { tc.Java = python314 }, "no javac beside it"},
		{"another JDK", func(tc *Toolchains) { tc.Java = java17 }, "is not JDK 21"},
		{"no Ruby", func(tc *Toolchains) { tc.Ruby = "" }, "the Ruby interpreter not given"},
		{"a relative Ruby", func(tc *Toolchains) { tc.Ruby = "ruby" }, "an absolute path is required"},
		{"another Ruby", func(tc *Toolchains) { tc.Ruby = ruby33 }, "is Ruby 3.3.6"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tc := ok
			tt.edit(&tc)
			require.ErrorContains(t, CheckToolchains(context.Background(), tc, cache), tt.want)
		})
	}
}
