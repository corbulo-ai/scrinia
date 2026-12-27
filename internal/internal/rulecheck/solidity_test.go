package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// solidityOptions checks rules against testdata/solidity/pkg, the package @acme/lib at 1.2.0, read through the
// Solidity front end.
func solidityOptions(rules ...string) options {
	return options{lang: "solidity", rules: rules, src: "testdata/solidity/pkg", module: "@acme/lib", version: "1.2.0"}
}

// A Solidity library's rules are checked against its declarations as the Solidity front end reads them: a name
// states the overload by its parameter types; a private function is no callee; a library function has no receiver;
// uint256 holds no memory and cannot be nil; a citation names the package at the rule's version. Control: the true
// rules of the package (two overloads of max, a function-typed parameter invoked) have no finding.
func TestRulecheck_solidity(t *testing.T) {
	t.Parallel()
	require.Empty(t, findings(t, solidityOptions("testdata/solidity/good.jsonl")))
	require.Equal(t, []string{
		"@acme/lib/math/M.sol#M.max: declaration: no function M.max in @acme/lib/math/M.sol (a name states its parameters' types: f(uint256,address))",
		"@acme/lib/math/M.sol#M.hidden(uint256): declaration: private: no caller outside its library or contract can call it",
		"@acme/lib/math/M.sol#M.max(uint256,uint256): invokes: cannot confirm a callable type (argument 0)",
		"@acme/lib/math/M.sol#M.max(uint256,uint256): types: write 0: memory below argument 1, whose type uint256 holds no pointer",
		`@acme/lib/math/M.sol#M.max(uint256,uint256): types: result row 0: nil contract "never", and result 0 (uint256) cannot be nil`,
		`@acme/lib/math/M.sol#M.max(uint256,uint256): sources: source "@acme/lib@1.1.0 math/M.sol:5: x": read at 1.1.0, but the rule's range starts at 1.2.0`,
		`@acme/lib/math/M.sol#M.max(uint256,uint256): sources: source "@other/pkg@1.2.0 math/M.sol:500: x": @other/pkg is not package @acme/lib: a source names the package`,
		`@acme/lib/math/M.sol#M.max(uint256,uint256): sources: source "@other/pkg@1.2.0 math/M.sol:500: x": line 500 is beyond the 29 lines of math/M.sol`,
		"@acme/lib/math/M.sol#M.max(uint256[]): signature: flow 0 from: the receiver, and the declaration takes none",
		"@acme/lib/M.sol#M.max(uint256,uint256): declaration: no function M.max(uint256,uint256) in @acme/lib/M.sol (a name states its parameters' types: f(uint256,address))",
	}, findings(t, solidityOptions("testdata/solidity/bad.jsonl")))
}

// -src must hold the package -module names, at its version (package.json), and -std is Go's only.
func TestRulecheck_solidityPackage(t *testing.T) {
	t.Parallel()
	o := solidityOptions("testdata/solidity/good.jsonl")
	o.version = "1.3.0"
	_, err := run(o)
	require.ErrorContains(t, err, "-src holds @acme/lib@1.2.0, not @acme/lib@1.3.0")
	o = solidityOptions("testdata/solidity/good.jsonl")
	o.std = "x"
	_, err = run(o)
	require.ErrorContains(t, err, "-std reads Go's standard library")
}

// The skeleton of a Solidity package: one incomplete rule per library and free function a caller can call (the
// private function and the interface's are not), citing its declaration line, and it passes the checker.
func TestSkeleton_solidity(t *testing.T) {
	t.Parallel()
	out := t.TempDir()
	rep, err := skeleton(skeletonOptions{lang: "solidity", src: "testdata/solidity/pkg", module: "@acme/lib", version: "1.2.0", out: out})
	require.NoError(t, err)
	require.Equal(t, 3, rep.rules)
	require.Empty(t, findings(t, solidityOptions(filepath.Join(out, "rules.jsonl"))))
}
