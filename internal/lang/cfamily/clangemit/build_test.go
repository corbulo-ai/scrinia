package clangemit

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// fakeToolchain is a toolchain of shell scripts: C and C++ drivers that answer --version as clang 14 and, asked to
// compile, add a line to the file calls and then run compile (given the output path as $out), and an llvm-config
// that answers --version as LLVM 14 and prints one flag otherwise. It returns the toolchain and the calls file.
func fakeToolchain(t *testing.T, compile string) (Toolchain, string) {
	t.Helper()
	return fakeToolchainOf(t, "14.0.0", "14.0.0", compile)
}

// fakeToolchainOf is fakeToolchain with the drivers' clang version and llvm-config's version given.
func fakeToolchainOf(t *testing.T, clangVersion, llvmVersion, compile string) (Toolchain, string) {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	driver := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'clang version " + clangVersion + " (a stand-in)'; exit 0; fi\n" +
		"echo compile >> '" + calls + "'\nwhile [ $# -gt 1 ]; do [ \"$1\" = -o ] && out=\"$2\"; shift; done\n" + compile + "\n"
	tc := Toolchain{CC: filepath.Join(dir, "cc"), CXX: filepath.Join(dir, "cxx"), LLVMConfig: filepath.Join(dir, "llvm-config")}
	testexec.Write(t, tc.CC, driver)
	testexec.Write(t, tc.CXX, driver)
	llvm := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo " + llvmVersion + "; exit 0; fi\necho -I/stand-in/include\n"
	testexec.Write(t, tc.LLVMConfig, llvm)
	return tc, calls
}

// TestIdentifyRefusesAnotherClang: a driver or llvm-config of another release, or one that does not run, is refused
// by name: the emitter and its class list are clang 14's.
func TestIdentifyRefusesAnotherClang(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "emitters")
	other, _ := fakeToolchainOf(t, "15.0.7", "14.0.0", "")
	_, err := Identify(context.Background(), other, dir)
	require.ErrorContains(t, err, other.CC+" is not clang 14")
	llvm, _ := fakeToolchainOf(t, "14.0.0", "15.0.7", "")
	_, err = Identify(context.Background(), llvm, dir)
	require.ErrorContains(t, err, llvm.LLVMConfig+" is LLVM 15.0.7")
	ok, _ := fakeToolchain(t, "")
	missing := Toolchain{CC: filepath.Join(t.TempDir(), "no-clang"), CXX: ok.CXX, LLVMConfig: ok.LLVMConfig}
	_, err = Identify(context.Background(), missing, dir)
	require.ErrorContains(t, err, missing.CC+" --version")
}

// compiles is how many times the stand-in driver was asked to compile.
func compiles(t *testing.T, calls string) int {
	t.Helper()
	b, err := os.ReadFile(calls)
	if os.IsNotExist(err) {
		return 0
	}
	require.NoError(t, err)
	return bytes.Count(b, []byte("\n"))
}

// TestIdentifyCompilesNothing: the emitter's identity is known without building it. Identify runs the driver for
// its version and llvm-config for its flags, never a compile, writes no plugin, and gives one clang one identity.
func TestIdentifyCompilesNothing(t *testing.T) {
	tc, calls := fakeToolchain(t, "echo plugin > \"$out\"")
	dir := filepath.Join(t.TempDir(), "emitters")
	p, err := Identify(context.Background(), tc, dir)
	require.NoError(t, err)
	require.NotEqual(t, [32]byte{}, p.Identity)
	require.Zero(t, compiles(t, calls))
	require.NoDirExists(t, dir, "nothing is written before the first use")
	again, err := Identify(context.Background(), tc, dir)
	require.NoError(t, err)
	require.Equal(t, p.Identity, again.Identity)
	_, err = Identify(context.Background(), Toolchain{CC: tc.CC, CXX: tc.CXX}, dir)
	require.Error(t, err, "a toolchain without its llvm-config")
}

// TestPathBuildsOnceOnFirstUse: the plugin is compiled by its first use, exactly once when many files ask for it at
// once (the stand-in compile takes 200 ms, so the sixteen callers overlap), and a later run of the same identity
// over the same directory reuses the built file.
func TestPathBuildsOnceOnFirstUse(t *testing.T) {
	tc, calls := fakeToolchain(t, "sleep 0.2\necho plugin > \"$out\"")
	dir := filepath.Join(t.TempDir(), "emitters")
	p, err := Identify(context.Background(), tc, dir)
	require.NoError(t, err)
	paths, errs := make([]string, 16), make([]error, 16)
	var wg sync.WaitGroup
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			paths[i], errs[i] = p.Path(context.Background())
		}()
	}
	wg.Wait()
	for i := range paths {
		require.NoError(t, errs[i])
		require.Equal(t, paths[0], paths[i])
	}
	require.FileExists(t, paths[0])
	require.Equal(t, 1, compiles(t, calls), "one build for sixteen concurrent first uses")
	left, err := filepath.Glob(filepath.Join(dir, "*.tmp"))
	require.NoError(t, err)
	require.Empty(t, left, "the build's own file was renamed into place")
	next, err := Identify(context.Background(), tc, dir)
	require.NoError(t, err)
	got, err := next.Path(context.Background())
	require.NoError(t, err)
	require.Equal(t, paths[0], got)
	require.Equal(t, 1, compiles(t, calls), "a later run finds the plugin built")
}

// TestPathReportsAFailedBuild: a compile that fails is every use's error, with the compiler's own message, tried
// once and never retried by each file; nothing is left in the directory under the plugin's name. A build stopped
// by its caller's context decides nothing: the next use builds.
func TestPathReportsAFailedBuild(t *testing.T) {
	tc, calls := fakeToolchain(t, "echo 'no such header' >&2\nexit 1")
	dir := filepath.Join(t.TempDir(), "emitters")
	p, err := Identify(context.Background(), tc, dir)
	require.NoError(t, err)
	for range 3 {
		_, err = p.Path(context.Background())
		require.ErrorContains(t, err, "building the clang emitter")
		require.ErrorContains(t, err, "no such header")
	}
	require.Equal(t, 1, compiles(t, calls))
	built, err := filepath.Glob(filepath.Join(dir, "okemit-*.so*"))
	require.NoError(t, err)
	require.Empty(t, built)

	ok, okCalls := fakeToolchain(t, "echo plugin > \"$out\"")
	q, err := Identify(context.Background(), ok, filepath.Join(t.TempDir(), "emitters"))
	require.NoError(t, err)
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = q.Path(stopped)
	require.Error(t, err)
	path, err := q.Path(context.Background())
	require.NoError(t, err)
	require.FileExists(t, path)
	require.Equal(t, 1, compiles(t, okCalls), "the stopped build never ran the compiler")
}
