package indexer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/registry"
)

// Toolchains are the programs the languages read through an outside toolchain run in: Python's interpreter, C and
// C++'s clang, Java's JDK and Ruby's interpreter (Config.Python, Config.ClangCC, Config.ClangCXX, Config.LLVMConfig,
// Config.Java, Config.Ruby).
type Toolchains struct {
	Python                        string
	ClangCC, ClangCXX, LLVMConfig string
	Java                          string
	Ruby                          string
}

// EmittersDir is the directory under the cache root where the toolchains' emitters are built (the C-family and
// Java languages): the cache root's own, not a project's run cache.
const EmittersDir = "emitters"

// PythonReleases are the Python releases (major.minor) the Python front end is written for, oldest first: the
// interpreter an index process is given must be one (CheckToolchains). The worker image runs the newest.
func PythonReleases() []string { return registry.PythonReleases() }

// RubyReleases are the Ruby releases (major.minor) the Ruby front end is written for: the interpreter an index
// process is given must be one (CheckToolchains); a machine's is on PATH by its name, ruby<release> (the tests').
func RubyReleases() []string { return registry.RubyReleases() }

// CheckToolchains proves, for a process that indexes every language, that each toolchain of tc is given, runs and is
// a release its front end is written for (Python 3.10 to 3.14, clang 14, JDK 21, Ruby 3.4), that the clang emitter builds
// against clang's headers, and that the C and C++ standard headers an indexed file includes resolve: a header that does not resolve
// is read as an empty file (the emitter's stub), so a toolchain without them would read every unit short and never
// fail. The emitter is built into cache's emitter directory, where an index run with the same cache and clang finds
// it built, as is the Java emitter. A run given the same values then claims every Python, C, C++, Java and Ruby file.
func CheckToolchains(ctx context.Context, tc Toolchains, cache string) error {
	var missing []string
	for _, p := range []struct{ name, value string }{
		{"the Python interpreter", tc.Python}, {"the clang C driver", tc.ClangCC},
		{"the clang C++ driver", tc.ClangCXX}, {"llvm-config", tc.LLVMConfig}, {"the JDK's java", tc.Java},
		{"the Ruby interpreter", tc.Ruby},
	} {
		if p.value == "" {
			missing = append(missing, p.name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("toolchains: %s not given: their languages' files would be claimed by no language",
			strings.Join(missing, ", "))
	}
	if _, err := registry.PythonLanguages(ctx, tc.Python); err != nil {
		return fmt.Errorf("toolchains: Python: %w", err)
	}
	if err := registry.CheckClang(ctx, tc.ClangCC, tc.ClangCXX, tc.LLVMConfig, filepath.Join(cache, EmittersDir)); err != nil {
		return fmt.Errorf("toolchains: clang: %w", err)
	}
	if err := CheckJava(ctx, tc.Java, cache); err != nil {
		return fmt.Errorf("toolchains: Java: %w", err)
	}
	if err := CheckRuby(ctx, tc.Ruby); err != nil {
		return fmt.Errorf("toolchains: Ruby: %w", err)
	}
	for _, probe := range []struct{ driver, lang, source string }{
		{tc.ClangCC, "c", "#include <stdio.h>\n#include <stdlib.h>\n#include <string.h>\nint main(void) { return 0; }\n"},
		{tc.ClangCXX, "c++", "#include <string>\n#include <vector>\n#include <memory>\nint main() { return 0; }\n"},
	} {
		if err := compilesHeaders(ctx, probe.driver, probe.lang, probe.source); err != nil {
			return fmt.Errorf("toolchains: clang: %w", err)
		}
	}
	return nil
}

// CheckJava proves that java is a JDK 21's (it and its javac run and are the release the Java front end reads) and
// that the Java emitter compiles with it into cache's emitter directory, where an index run with the same cache finds
// it built.
func CheckJava(ctx context.Context, java, cache string) error {
	return registry.CheckJava(ctx, java, filepath.Join(cache, EmittersDir))
}

// CheckRuby proves that ruby is an interpreter of a release the Ruby front end reads (Ruby 3.4, with its Prism).
func CheckRuby(ctx context.Context, ruby string) error { return registry.CheckRuby(ctx, ruby) }

// compilesHeaders checks that driver parses source, a file of standard includes in language lang, with no error.
func compilesHeaders(ctx context.Context, driver, lang, source string) (rerr error) {
	dir, err := os.MkdirTemp("", "scrinia-toolchain-")
	if err != nil {
		return err
	}
	defer func() { rerr = errors.Join(rerr, os.RemoveAll(dir)) }()
	cmd, err := registry.ClangCommand(ctx, driver, "-fsyntax-only", "-x", lang, "-")
	if err != nil {
		return err
	}
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(source)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s does not resolve the %s standard headers: %w: %s", driver, lang, err,
			strings.TrimSpace(stderr.String()))
	}
	return nil
}
