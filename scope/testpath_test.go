package scope

import "testing"

// Every case here is a scar from one of the seven divergent copies this
// predicate replaced: each wrong answer below was a real misclassification
// some copy produced.
func TestIsTestPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
		why  string
	}{
		{"latest/release.go", false, "classify's unanchored /test substring matched 'latest/'"},
		{"src/contest.java", false, "engines' lowercase test.java suffix matched 'contest.java'"},
		{"src/profit.java", false, "a lowercase it.java suffix would match 'profit.java'"},
		{"internal/analysis/test_quality_analysis.go", false, "onboarding's unguarded test_ prefix matched production Go"},
		{"attestation/sign.go", false, "segment matching must be exact membership, not substring"},
		{"services/src/main/java/org/keycloak/testsuites-runner/Runner.java", false, "a package merely NAMED after a test suite ships to users"},
		{"src/main/java/com/acme/testsuiterunner/Runner.java", false, "'testsuite' inside a longer segment must not flip a production file"},

		{"network/fuzz/src/lib.rs", false, "a fuzz crate's library is not a cargo-fuzz harness"},
		{"src/fuzz_targets/parse.rs", false, "fuzz_targets/ marks a harness only inside a fuzz/ crate"},
		{"network/fuzz/fuzz_targets/fuzz_addr_manager.rs", true, "cargo-fuzz harness binaries"},
		{"fuzz/fuzz_targets/decode.rs", true, "cargo-fuzz harness at the repository root"},
		{"tests/helper.ts", true, "repo-root test tree must match without slash tricks"},
		{"pkg/foo/foo_test.go", true, "go suffix"},
		{"lib/util_test.rs", true, "rust suffix"},
		{"spec/models/user_spec.rb", true, "rspec"},
		{"tests/test_routes.py", true, "python prefix, guarded to .py"},
		{"test_helpers.rb", true, "ruby prefix, guarded to .rb"},
		{"src/App.test.tsx", true, "js/ts test suffix"},
		{"src/app.e2e-spec.ts", true, "nestjs e2e convention"},
		{"apps-e2e/checkout.spec.ts", true, "Nx-style -e2e tree"},
		{"bdd/steps/login.go", true, "bdd tree"},
		{"benches/parse.rs", true, "rust criterion tree"},
		{"src/__test__/a.js", true, "the singular __test__ dir — a typo in one copy matched almost nothing"},
		{"src/FooTest.java", true, "JVM cased suffix"},
		{"it/FlowIT.java", true, "JVM integration-test suffix, case-significant"},
		{"src/BarSpec.scala", true, "scala cased suffix"},
		{"src/Vault.t.sol", true, "Foundry name outside test/"},
		{"src/queue_test.c", true, "C suite beside its source (cmocka, Check)"},
		{"src/parser_test.cc", true, "GoogleTest suite beside its source"},
		{"src/Parser_Test.CPP", true, "C++ suffix, matched case-insensitively"},
		{"base/strings/split_unittest.cc", true, "Chromium-style GoogleTest unit"},
		{"src/test_queue.c", true, "Unity/cmocka test_<unit>.c"},
		{"src/test_parser.cpp", true, "C++ test_ prefix"},
		{"src/test_queue.h", false, "a header is not a test file by its prefix alone"},
		{"src/contest.c", false, "a C suffix must be the whole _test.c, not test.c"},
		{"src/latest_test_vectors.c", false, "_test inside a C name is not the suffix"},
		{"src/attest.cc", false, "a C++ name ending in test is production"},
		{"static_repo/app.py", true, "this codebase's analyzer-input fixtures"},
		{"web/__mocks__/api.ts", true, "mocks tree"},
		{"pkg/testdata/corpus.json", true, "testdata tree"},
		// Integration-test trees named itest/itests hold the suite's fixtures and
		// harness beside its _test.go files: lotus keeps Solidity contracts that
		// exist to revert (itests/contracts/Errors.sol failDivZero divides by
		// zero on purpose) and the itests/kit harness there.
		{"itests/contracts/Errors.sol", true, "integration-test contract fixture"},
		{"itests/kit/node_full.go", true, "integration-test harness"},
		{"itest/manager.go", true, "singular itest tree (babylon)"},
		{"pkg/bitests/sum.go", false, "'itests' inside a longer segment must not flip a production file"},
		{"integration_tests/contracts/contracts/TestICA.sol", true, "Hardhat test contracts inside a pytest suite (cronos)"},
		{"integration_tests/utils.py", true, "pytest suite harness"},
		{"integration-tests/src/tests/fees.rs", true, "Rust workspace integration-test crate"},
		{"rs/nns/integration_tests/src/lib.rs", true, "nested integration-test crate"},
		{"pkg/integration_testsuite_runner/run.go", false, "'integration_tests' inside a longer segment must not flip a production file"},

		// A `testsuite/` tree is a whole test SUITE parked beside the product, and the
		// JVM builds it like any other module — its own src/main/java, its own
		// providers, its own utilities. Nothing below the root segment says "test", so
		// without it the entire tree read as production: Keycloak's
		// BackwardsCompatibilityUserStorage is a deliberately outdated user-storage
		// provider that exists only to prove the suite still supports the old API, and
		// it was adjudicated as production behaviour.
		{"testsuite/integration-arquillian/servers/auth-server/services/testsuite-providers/src/main/java/org/keycloak/testsuite/federation/BackwardsCompatibilityUserStorage.java", true, "a test-double under testsuite/, built as a main-source module"},
		{"testsuite/utils/src/main/java/org/keycloak/testsuite/util/OAuthClient.java", true, "suite-only utility, no other segment marks it"},
		{"testsuite/model/src/main/java/org/keycloak/testsuite/model/KeycloakModelParameters.java", true, "suite-only parameter object"},

		// Build layout: in a Maven/Gradle source set the set decides; spec/ is
		// a test tree only in the languages whose convention it is.
		{"ethereum/spec/src/main/java/org/acme/spec/logic/BlockProcessor.java", false, "a JVM module named spec holds a consensus client's state transition"},
		{"ethereum/spec/src/main/java/org/acme/spec/Spec.java", false, "a spec package below a main source set is production"},
		{"lib/src/main/java/org/acme/mock/MockServer.java", false, "a mock package below a main source set ships in the artifact"},
		{"lib/src/main/java/org/acme/load/LoadTest.java", false, "a *Test.java compiled into the main source set is production"},
		{"lib/src/main/kotlin/org/acme/test/Assertions.kt", false, "a test package below a main source set ships in the artifact"},
		{"lib/src/commonMain/kotlin/org/acme/Chain.kt", false, "Kotlin Multiplatform production set"},
		{"ethereum/spec/src/test/java/org/acme/spec/SpecTest.java", true, "Maven test source set"},
		{"ethereum/spec/src/testFixtures/java/org/acme/spec/DataStructureUtil.java", true, "Gradle testFixtures source set"},
		{"ethereum/spec/src/jmh/java/org/acme/spec/EpochBenchmark.java", true, "JMH benchmark source set"},
		{"node/src/integration-test/java/org/acme/NodeIntegration.java", true, "Gradle integration-test source set"},
		{"node/src/integrationTest/java/org/acme/NodeIntegration.java", true, "Gradle integrationTest source set"},
		{"node/src/test-support/java/org/acme/Support.java", true, "Gradle test-support source set"},
		{"app/src/androidTest/java/org/acme/UiCheck.java", true, "Android instrumented-test source set"},
		{"testfuzz/src/main/java/org/acme/fuzz/EvmFuzz.java", true, "a fuzzing harness module"},
		{"acceptance-tests/dsl/src/main/java/org/acme/tests/acceptance/dsl/Node.java", true, "an acceptance-test module's DSL is its main source set"},
		{"testutil/src/main/java/org/acme/testutil/TestClock.java", true, "a test-utility module"},
		{"networking/p2p/src/main/java/org/acme/p2p/contest/Entry.java", false, "a module word is matched whole"},
		{"lib/src/reference-test/java/org/acme/vm/Tools.java", true, "a reference-test source set"},
		{"spec/support/helpers.rb", true, "an RSpec tree's support code"},
		{"spec/models/user.rb", true, "RSpec tree at the repo root"},
		{"packages/core/spec/helpers.ts", true, "a Jasmine spec tree in a JS package"},
		{"spec/ClientSpec.php", true, "phpspec tree"},
		{"src/app.spec.ts", true, "a *.spec.ts file stays test outside any spec tree"},
		{"src/spec/chain.go", false, "a Go package named spec is a chain specification"},
		{"finality-provider/service/fp_test_helper.go", true, "a Go test helper beside its package (finality-provider)"},
		{"x/keeper/keeper_test_helpers.go", true, "Go test helpers, plural"},
		{"x/keeper/contest_helper.go", false, "the helper suffix must be the whole _test_helper.go"},
		{"chain/evm/contracts/attacks/RebasingToken.sol", true, "Solidity attack fixtures a test deploys against the product (thornode)"},
		{"contracts/attack/Reentrant.sol", true, "singular attack tree"},
		{"src/attacks/replay.go", false, "an attacks package outside Solidity may be a security tool's product"},
		{"contracts/AttackGuard.sol", false, "a contract named for attacks is not an attack tree"},
		{"consensus/spec/src/lib.rs", false, "a Rust crate named spec"},
	}
	for _, c := range cases {
		if got := IsTestPath(c.path); got != c.want {
			t.Errorf("IsTestPath(%q) = %v, want %v — %s", c.path, got, c.want, c.why)
		}
	}
}
