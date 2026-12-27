package scope

import (
	"path/filepath"
	"slices"
	"strings"
)

// The ONE implementation of "is this path test code" — test or benchmark code,
// where intentional repeated calls, deliberately partial conventions, and
// assertion-only helpers are the NORM. Eight divergent copies once coexisted
// (graph/relationship — whose "/__test__/" singular was a typo; graph/
// rule_filters; graph/classify — whose unanchored "/test" substring matched
// "latest/"; graph/enrichment; onboarding — whose unguarded "test_" filename
// prefix matched production files like test_quality_analysis.go; engine H's
// slash-delimited substring set, blind to any repo-root "tests/" tree; engine
// K's python-aware wrapper around it; and this package's own, whose lowercase
// "test.java" suffix matched "contest.java").
// DataRole keeps its role-priority control flow (vendor outranks test on the
// same path) but consumes THIS vocabulary; everything boolean delegates here.
// Segment matching is exact set membership — never substring — so "latest" or
// "contest" can never classify as test code, and a REPO-ROOT tree
// ("tests/conftest.py") matches without slash-prefix tricks.

// testNameSuffixes match case-insensitively against the basename.
var testNameSuffixes = []string{
	"_test.go",             // go
	"_test.rs",             // rust
	"_test.py", "_test.rb", // python / ruby
	"_spec.rb",                                                    // ruby rspec
	"_test.exs",                                                   // elixir
	".test.ts", ".test.tsx", ".test.js", ".test.jsx", ".test.mjs", // js/ts
	".spec.ts", ".spec.tsx", ".spec.js", ".spec.jsx", ".spec.mjs", // js/ts
	"_test.ts", "_test.tsx", "_test.js", "_test.jsx", // js/ts, Deno and Google style
	".e2e-spec.ts", // nestjs e2e convention
	".t.sol",       // solidity (Foundry; lives directly in test/ so the name must carry it)
	// C and C++: GoogleTest, Catch2 and cmocka suites beside the sources
	// (foo_test.cc, foo_test.c), and Chromium-style GoogleTest units
	// (foo_unittest.cc).
	"_test.c", "_test.cc", "_test.cpp", "_test.cxx",
	"_unittest.c", "_unittest.cc", "_unittest.cpp", "_unittest.cxx",
	// Go test helpers kept beside the package they exercise: the toolchain
	// compiles them into the package, but the name declares them support
	// for its tests (finality-provider's service/fp_test_helper.go builds
	// the unsafe signer only its tests use).
	"_test_helper.go", "_test_helpers.go",
}

// testPrefixExtensions are the extensions whose "test_" filename prefix marks
// test code: Python and Ruby, and C and C++, where Unity, cmocka and
// Check suites name each test file test_<unit>.c. Unguarded the prefix
// false-matches production files that merely start with "test_"
// (test_quality_analysis.go).
var testPrefixExtensions = []string{".py", ".rb", ".c", ".cc", ".cpp", ".cxx"}

// testNameExact are basenames that mark test-support code on their own. Exact
// equality, so no production name ending in "test.py" is caught by it.
//   - conftest.py: pytest loads it as fixture scaffolding, commonly at the
//     repo root rather than inside a test tree.
//   - tests.py: the test module Django's startapp creates in every app and its
//     test runner discovers (weblate keeps 15 of them, 63k lines, beside the
//     app's production modules).
//   - setupTests.*, vitest.setup.*, jest.setup.*: the setup file Create React
//     App, Vitest (setupFiles) and Jest (setupFilesAfterEnv) run before every
//     test file; it installs mocks and matchers, never product code.
var testNameExact = map[string]bool{
	"conftest.py": true, "tests.py": true,
	"setuptests.js": true, "setuptests.jsx": true, "setuptests.ts": true, "setuptests.tsx": true,
	"vitest.setup.js": true, "vitest.setup.ts": true, "jest.setup.js": true, "jest.setup.ts": true,
}

// testNameSuffixesCased match against the ORIGINAL-case basename. JVM/.NET
// conventions are case-significant, and case is load-bearing: a lowercase
// "test.java" suffix matches "contest.java", and lowercase "it.java" would
// match "profit.java".
var testNameSuffixesCased = []string{
	"Test.java", "Tests.java", "IT.java", "Test.kt", "Test.cs", "Tests.cs", "Spec.scala",
}

// testDirSegments is exact path-segment membership (DataRole's algorithm).
var testDirSegments = map[string]bool{
	"test": true, "tests": true, "testdata": true,
	// A whole test suite parked beside the product, built as its own module tree
	// (JVM/Maven "testsuite/" with its own src/main/java). Nothing BELOW the root
	// segment marks it, so without this the tree reads as production: Keycloak's
	// BackwardsCompatibilityUserStorage — a deliberately outdated provider kept
	// only to prove the suite still supports the old API — was adjudicated as
	// production behaviour. Exact membership keeps a "testsuites-runner" package
	// that merely names a suite on the production side.
	"testsuite": true, "testsuites": true,
	"fixtures": true, "fixture": true, "mocks": true, "mock": true,
	"__tests__": true, "__test__": true, "__mocks__": true,
	"e2e": true, "bdd": true,
	// Integration-test trees (lotus itests/, babylon itest/): the suite's
	// _test.go files sit beside its harness and fixtures, including contracts
	// that exist to fail (lotus itests/contracts/Errors.sol divides by zero
	// on purpose).
	"itest": true, "itests": true,
	// The same trees spelled out: a pytest or cucumber suite with the
	// contracts and harness it deploys (a Hardhat project of test contracts
	// under integration_tests/contracts), or a Rust workspace's
	// integration-test crate. Every such tree in the corpus (13 repositories,
	// 615 files) is a test suite.
	"integration_tests": true, "integration-tests": true,
	"cypress": true, "playwright": true, // browser end-to-end suites
	// Cucumber's step definitions: the Ruby/JS glue its .feature scenarios run.
	"step_definitions": true,
	"benches":          true, // rust criterion
	"static_repo":      true, // this codebase's analyzer-input fixture repos
}

// solidityTestTreeSegments mark a test tree only for Solidity files:
// contracts written to attack the product in its tests (a reentrant
// caller, a fee-on-transfer or reverting token), which the repository
// never deploys (thornode's chain/evm/contracts/attacks). Elsewhere an
// "attacks" package may be a security tool's product.
var solidityTestTreeSegments = map[string]bool{"attack": true, "attacks": true}

// specTreeSegments mark a test tree only for the languages whose test
// convention they are: RSpec and phpspec (spec/ beside lib/ or src/), and
// Jasmine/Mocha/Jest spec trees. Elsewhere "spec" names product code: a JVM
// module "spec" holds an Ethereum consensus client's whole state transition
// (ethereum/spec/src/main/java), and Go and Rust packages named spec hold
// chain specifications.
var specTreeSegments = map[string]bool{"spec": true, "specs": true}

// specTreeExtensions are the file extensions of the languages whose test
// trees are spec/ and specs/.
var specTreeExtensions = map[string]bool{
	".rb": true, ".rake": true, ".cr": true, ".php": true,
	".js": true, ".jsx": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".mts": true, ".cts": true,
	".coffee": true,
}

// jvmSourceSetLanguages are the language roots of a Maven/Gradle source set,
// src/<source set>/<language>/...
var jvmSourceSetLanguages = map[string]bool{
	"java": true, "kotlin": true, "scala": true, "groovy": true, "clojure": true, "resources": true,
}

// jvmSourceSet finds the Maven/Gradle source set of a lowercase directory
// path: the index of its "src" segment and the set's name. The build decides
// what a source set is, so inside one neither file names nor package
// directories mark test code: a "mock" or "playwright" package under
// src/main/java ships in the artifact, and a FooTest.java there is compiled
// into it.
func jvmSourceSet(dirs []string) (index int, set string, ok bool) {
	for i := 0; i+2 < len(dirs); i++ {
		if dirs[i] == "src" && jvmSourceSetLanguages[dirs[i+2]] {
			return i, dirs[i+1], true
		}
	}
	return 0, "", false
}

// jvmTestModuleWords are the words of a JVM module directory's name that
// make the whole module test code: acceptance-tests, detached-test-plugins,
// testutil, testfuzz. Such a module builds its harness, DSL or fixtures as its
// main source set, so nothing below src/ marks them.
var jvmTestModuleWords = map[string]bool{
	"test": true, "tests": true, "testutil": true, "testutils": true, "testsupport": true,
	"testfixtures": true, "testfuzz": true,
}

// isJVMTestModule reports whether a lowercase directory above a source set's
// src/ names a test module by one of its words (jvmTestModuleWords).
func isJVMTestModule(dir string) bool {
	for _, word := range strings.FieldsFunc(dir, func(r rune) bool { return r == '-' || r == '_' || r == '.' }) {
		if jvmTestModuleWords[word] {
			return true
		}
	}
	return false
}

// isTestSourceSet reports whether a lowercase source set name is a test
// source set: Maven's test and it (failsafe/invoker), Gradle's testFixtures,
// integrationTest, integration-test, test-support, Android's androidTest,
// Kotlin Multiplatform's commonTest/jvmTest, and JMH benchmarks. main and
// the other production sets (commonMain, debug, release, generated) are not.
func isTestSourceSet(name string) bool {
	return strings.HasPrefix(name, "test") || strings.HasSuffix(name, "test") || name == "it" || name == "jmh"
}

// IsTestName reports whether the FILENAME alone marks test code. base must be
// lowercase; orig keeps original case for the case-significant suffixes. The
// "test_" prefix is restricted to testPrefixExtensions — unguarded it
// false-matches production files that merely start with "test_"
// (e.g. test_quality_analysis.go), skewing every test metric.
func IsTestName(base, orig string) bool {
	if testNameExact[base] {
		return true
	}
	for _, s := range testNameSuffixes {
		if strings.HasSuffix(base, s) {
			return true
		}
	}
	if strings.HasPrefix(base, "test_") && slices.Contains(testPrefixExtensions, filepath.Ext(base)) {
		return true
	}
	for _, s := range testNameSuffixesCased {
		if strings.HasSuffix(orig, s) {
			return true
		}
	}
	return false
}

// IsTestDirSegment reports whether one lowercase path segment marks a test
// tree wherever it sits. The "-e2e" suffix covers Nx-style "apps-e2e" trees
// and the "e2e-" prefix "e2e-test" suites, which are whole-segment
// conventions rather than set members. spec/ and specs/ are not members: the
// file's language decides them (HasTestDirectory, IsTestTreeName).
func IsTestDirSegment(seg string) bool {
	return testDirSegments[seg] || strings.HasSuffix(seg, "-e2e") || strings.HasPrefix(seg, "e2e-")
}

// IsTestTreeName reports whether a lowercase directory name names a test tree
// in some language's convention: a test-tree segment, or spec/ and specs/.
// It reads a directory pattern, which names no file to decide spec/ by.
func IsTestTreeName(seg string) bool {
	return IsTestDirSegment(seg) || specTreeSegments[seg]
}

// IsTestPath reports whether a repo-relative path is test code, by its
// filename (IsTestFileName) or its directories (HasTestDirectory).
func IsTestPath(path string) bool {
	return IsTestFileName(path) || HasTestDirectory(path)
}

// IsTestFileName reports whether a repo-relative path's filename marks test
// code (IsTestName). Inside a Maven/Gradle source set the source set decides
// instead (HasTestDirectory), so a name never does.
func IsTestFileName(path string) bool {
	norm := strings.ReplaceAll(path, "\\", "/")
	lower := strings.ToLower(norm)
	segments := strings.Split(lower, "/")
	if _, _, ok := jvmSourceSet(segments[:len(segments)-1]); ok {
		return false
	}
	return IsTestName(filepath.Base(lower), filepath.Base(norm))
}

// HasTestDirectory reports whether a repo-relative path lies in a test tree.
//   - In a Maven/Gradle source set (src/<set>/<language>/...), the set
//     decides: a test source set is test code, any other set is production,
//     and the directories below src/ say nothing. A directory above src/
//     still marks a whole test module: a test-tree segment (testsuite/,
//     itests/) or a module named as one (isJVMTestModule).
//   - spec/ and specs/ mark a test tree only for a file of a language whose
//     test convention they are (specTreeExtensions); attack/ and attacks/
//     only for a Solidity file (solidityTestTreeSegments).
//   - Any other directory marks one when it is a test-tree segment
//     (IsTestDirSegment), or cargo-fuzz's fuzz/fuzz_targets/ harness
//     directory.
func HasTestDirectory(path string) bool {
	_, ok := TestTreeRoot(path)
	return ok
}

// TestTreeRoot returns the test tree a repository-relative path lies in, by
// HasTestDirectory's rules: the slash-separated directory, in the path's own
// case, that makes it test code (the test-tree segment, spec/ or specs/, a
// JVM test source set src/<set> or test module, or fuzz/fuzz_targets). ok is
// false when the path lies in no test tree.
func TestTreeRoot(path string) (root string, ok bool) {
	original := strings.Split(strings.ReplaceAll(path, "\\", "/"), "/")
	lower := strings.ToLower(strings.Join(original, "/"))
	segments := strings.Split(lower, "/")
	dirs := segments[:len(segments)-1]
	through := func(index int) (string, bool) { return strings.Join(original[:index+1], "/"), true }
	if src, set, found := jvmSourceSet(dirs); found {
		if isTestSourceSet(set) {
			return through(src + 1)
		}
		dirs = dirs[:src]
		for i, dir := range dirs {
			if isJVMTestModule(dir) {
				return through(i)
			}
		}
	}
	specTree := specTreeExtensions[filepath.Ext(lower)]
	solidity := filepath.Ext(lower) == ".sol"
	for i, seg := range dirs {
		// cargo-fuzz's layout: a fuzz crate fuzz/ whose harness binaries live
		// in fuzz/fuzz_targets/, built only by `cargo fuzz`.
		if seg == "fuzz_targets" && i > 0 && dirs[i-1] == "fuzz" {
			return through(i)
		}
		if specTreeSegments[seg] {
			if specTree {
				return through(i)
			}
			continue
		}
		if IsTestDirSegment(seg) || solidity && solidityTestTreeSegments[seg] {
			return through(i)
		}
	}
	return "", false
}
