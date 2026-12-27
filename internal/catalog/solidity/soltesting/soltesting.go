// Package soltesting is the catalogue of the Solidity test libraries Foundry tests assert with: ds-test's DSTest
// (the assertions solmate-era tests inherit) and forge-std's StdAssertions (what forge-std's Test inherits), and
// forge-std's Vm expectation cheatcodes (vm.expectRevert and the like: the test fails when the expectation is not
// met). It also states the calls that take a compiled contract's code by a text naming it (vm.getCode, vm.deployCode and
// StdCheats' deployCode): what a script puts on a chain that way is in none of its imports; and
// the calls that read a variable of the environment or take a private key (variables.go). A rule is keyed by the exact source unit name the stub (lang/solidity/stubs) or a vendored copy carries as
// its identity, the declaring contract and the function's overload key, read from the releases the stubs hold
// (ds-test 1.0.0 at e282159, forge-std 1.17.0): a contract that only names a function alike is never matched.
package soltesting

import (
	"slices"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the Solidity test libraries' catalogue package.
var Package = &c.Package{ID: 63, Name: "soltesting", Entries: entries()}

// dsTest are DSTest's assertions (ds-test src/test.sol).
var dsTest = []string{"fail()", "assertTrue(bool)", "assertTrue(bool,string)", "assertEq(address,address)",
	"assertEq(address,address,string)", "assertEq(bytes32,bytes32)", "assertEq(bytes32,bytes32,string)",
	"assertEq32(bytes32,bytes32)", "assertEq32(bytes32,bytes32,string)", "assertEq(int256,int256)",
	"assertEq(int256,int256,string)", "assertEq(uint256,uint256)", "assertEq(uint256,uint256,string)",
	"assertEqDecimal(int256,int256,uint256)", "assertEqDecimal(int256,int256,uint256,string)",
	"assertEqDecimal(uint256,uint256,uint256)", "assertEqDecimal(uint256,uint256,uint256,string)",
	"assertNotEq(address,address)", "assertNotEq(address,address,string)", "assertNotEq(bytes32,bytes32)",
	"assertNotEq(bytes32,bytes32,string)", "assertNotEq32(bytes32,bytes32)", "assertNotEq32(bytes32,bytes32,string)",
	"assertNotEq(int256,int256)", "assertNotEq(int256,int256,string)", "assertNotEq(uint256,uint256)",
	"assertNotEq(uint256,uint256,string)", "assertNotEqDecimal(int256,int256,uint256)",
	"assertNotEqDecimal(int256,int256,uint256,string)", "assertNotEqDecimal(uint256,uint256,uint256)",
	"assertNotEqDecimal(uint256,uint256,uint256,string)", "assertGt(uint256,uint256)", "assertGt(uint256,uint256,string)",
	"assertGt(int256,int256)", "assertGt(int256,int256,string)", "assertGtDecimal(int256,int256,uint256)",
	"assertGtDecimal(int256,int256,uint256,string)", "assertGtDecimal(uint256,uint256,uint256)",
	"assertGtDecimal(uint256,uint256,uint256,string)", "assertGe(uint256,uint256)", "assertGe(uint256,uint256,string)",
	"assertGe(int256,int256)", "assertGe(int256,int256,string)", "assertGeDecimal(int256,int256,uint256)",
	"assertGeDecimal(int256,int256,uint256,string)", "assertGeDecimal(uint256,uint256,uint256)",
	"assertGeDecimal(uint256,uint256,uint256,string)", "assertLt(uint256,uint256)", "assertLt(uint256,uint256,string)",
	"assertLt(int256,int256)", "assertLt(int256,int256,string)", "assertLtDecimal(int256,int256,uint256)",
	"assertLtDecimal(int256,int256,uint256,string)", "assertLtDecimal(uint256,uint256,uint256)",
	"assertLtDecimal(uint256,uint256,uint256,string)", "assertLe(uint256,uint256)", "assertLe(uint256,uint256,string)",
	"assertLe(int256,int256)", "assertLe(int256,int256,string)", "assertLeDecimal(int256,int256,uint256)",
	"assertLeDecimal(int256,int256,uint256,string)", "assertLeDecimal(uint256,uint256,uint256)",
	"assertLeDecimal(uint256,uint256,uint256,string)", "assertEq(string,string)", "assertEq(string,string,string)",
	"assertNotEq(string,string)", "assertNotEq(string,string,string)", "assertEq0(bytes,bytes)",
	"assertEq0(bytes,bytes,string)", "assertNotEq0(bytes,bytes)", "assertNotEq0(bytes,bytes,string)"}

// stdAssertions are forge-std's StdAssertions (src/StdAssertions.sol at 1.17.0).
var stdAssertions = []string{"fail()", "fail(string)", "assertTrue(bool)", "assertTrue(bool,string)", "assertFalse(bool)",
	"assertFalse(bool,string)", "assertEq(bool,bool)", "assertEq(bool,bool,string)", "assertEq(uint256,uint256)",
	"assertEq(uint256,uint256,string)", "assertEqDecimal(uint256,uint256,uint256)",
	"assertEqDecimal(uint256,uint256,uint256,string)", "assertEq(int256,int256)", "assertEq(int256,int256,string)",
	"assertEqDecimal(int256,int256,uint256)", "assertEqDecimal(int256,int256,uint256,string)",
	"assertEq(address,address)", "assertEq(address,address,string)", "assertEq(bytes32,bytes32)",
	"assertEq(bytes32,bytes32,string)", "assertEq32(bytes32,bytes32)", "assertEq32(bytes32,bytes32,string)",
	"assertEq(string,string)", "assertEq(string,string,string)", "assertEq(bytes,bytes)",
	"assertEq(bytes,bytes,string)", "assertEq(bool[],bool[])", "assertEq(bool[],bool[],string)",
	"assertEq(uint256[],uint256[])", "assertEq(uint256[],uint256[],string)", "assertEq(int256[],int256[])",
	"assertEq(int256[],int256[],string)", "assertEq(address[],address[])", "assertEq(address[],address[],string)",
	"assertEq(bytes32[],bytes32[])", "assertEq(bytes32[],bytes32[],string)", "assertEq(string[],string[])",
	"assertEq(string[],string[],string)", "assertEq(bytes[],bytes[])", "assertEq(bytes[],bytes[],string)",
	"assertEqUint(uint256,uint256)", "assertNotEq(bool,bool)", "assertNotEq(bool,bool,string)",
	"assertNotEq(uint256,uint256)", "assertNotEq(uint256,uint256,string)",
	"assertNotEqDecimal(uint256,uint256,uint256)", "assertNotEqDecimal(uint256,uint256,uint256,string)",
	"assertNotEq(int256,int256)", "assertNotEq(int256,int256,string)", "assertNotEqDecimal(int256,int256,uint256)",
	"assertNotEqDecimal(int256,int256,uint256,string)", "assertNotEq(address,address)",
	"assertNotEq(address,address,string)", "assertNotEq(bytes32,bytes32)", "assertNotEq(bytes32,bytes32,string)",
	"assertNotEq32(bytes32,bytes32)", "assertNotEq32(bytes32,bytes32,string)", "assertNotEq(string,string)",
	"assertNotEq(string,string,string)", "assertNotEq(bytes,bytes)", "assertNotEq(bytes,bytes,string)",
	"assertNotEq(bool[],bool[])", "assertNotEq(bool[],bool[],string)", "assertNotEq(uint256[],uint256[])",
	"assertNotEq(uint256[],uint256[],string)", "assertNotEq(int256[],int256[])",
	"assertNotEq(int256[],int256[],string)", "assertNotEq(address[],address[])",
	"assertNotEq(address[],address[],string)", "assertNotEq(bytes32[],bytes32[])",
	"assertNotEq(bytes32[],bytes32[],string)", "assertNotEq(string[],string[])",
	"assertNotEq(string[],string[],string)", "assertNotEq(bytes[],bytes[])", "assertNotEq(bytes[],bytes[],string)",
	"assertLt(uint256,uint256)", "assertLt(uint256,uint256,string)", "assertLtDecimal(uint256,uint256,uint256)",
	"assertLtDecimal(uint256,uint256,uint256,string)", "assertLt(int256,int256)", "assertLt(int256,int256,string)",
	"assertLtDecimal(int256,int256,uint256)", "assertLtDecimal(int256,int256,uint256,string)",
	"assertGt(uint256,uint256)", "assertGt(uint256,uint256,string)", "assertGtDecimal(uint256,uint256,uint256)",
	"assertGtDecimal(uint256,uint256,uint256,string)", "assertGt(int256,int256)", "assertGt(int256,int256,string)",
	"assertGtDecimal(int256,int256,uint256)", "assertGtDecimal(int256,int256,uint256,string)",
	"assertLe(uint256,uint256)", "assertLe(uint256,uint256,string)", "assertLeDecimal(uint256,uint256,uint256)",
	"assertLeDecimal(uint256,uint256,uint256,string)", "assertLe(int256,int256)", "assertLe(int256,int256,string)",
	"assertLeDecimal(int256,int256,uint256)", "assertLeDecimal(int256,int256,uint256,string)",
	"assertGe(uint256,uint256)", "assertGe(uint256,uint256,string)", "assertGeDecimal(uint256,uint256,uint256)",
	"assertGeDecimal(uint256,uint256,uint256,string)", "assertGe(int256,int256)", "assertGe(int256,int256,string)",
	"assertGeDecimal(int256,int256,uint256)", "assertGeDecimal(int256,int256,uint256,string)",
	"assertApproxEqAbs(uint256,uint256,uint256)", "assertApproxEqAbs(uint256,uint256,uint256,string)",
	"assertApproxEqAbsDecimal(uint256,uint256,uint256,uint256)",
	"assertApproxEqAbsDecimal(uint256,uint256,uint256,uint256,string)", "assertApproxEqAbs(int256,int256,uint256)",
	"assertApproxEqAbs(int256,int256,uint256,string)", "assertApproxEqAbsDecimal(int256,int256,uint256,uint256)",
	"assertApproxEqAbsDecimal(int256,int256,uint256,uint256,string)",
	"assertApproxEqRel(uint256,uint256,uint256)", "assertApproxEqRel(uint256,uint256,uint256,string)",
	"assertApproxEqRelDecimal(uint256,uint256,uint256,uint256)",
	"assertApproxEqRelDecimal(uint256,uint256,uint256,uint256,string)", "assertApproxEqRel(int256,int256,uint256)",
	"assertApproxEqRel(int256,int256,uint256,string)", "assertApproxEqRelDecimal(int256,int256,uint256,uint256)",
	"assertApproxEqRelDecimal(int256,int256,uint256,uint256,string)", "assertEq0(bytes,bytes)",
	"assertEq0(bytes,bytes,string)", "assertNotEq0(bytes,bytes)", "assertNotEq0(bytes,bytes,string)",
	"assertEqCall(address,bytes,bytes)", "assertEqCall(address,bytes,address,bytes)",
	"assertEqCall(address,bytes,bytes,bool)", "assertEqCall(address,bytes,address,bytes,bool)"}

// legacy are the assertions of StdAssertions that Vm has no cheat code of: aliases, and those made of several steps.
var legacy = []string{"fail", "assertEq0", "assertEq32", "assertEqCall", "assertEqUint", "assertNotEq0", "assertNotEq32"}

// claims are what the assertions say of their operands, by name: an overload (another type, a message, the number of
// decimals a failure is printed with) says the same. The libraries name the two sides left and right and take either for the
// expected one; the claim is of the left one, which is what the order of assertGt(a, b), a > b, says. fail compares
// nothing, and assertEqCall compares what two calls return, which no operand is.
var claims = map[string]*c.Claim{
	"assertTrue": c.ClaimOf(model.EffectClaimTrue, 0), "assertFalse": c.ClaimOf(model.EffectClaimFalse, 0),
	"assertEq": c.ClaimWith(model.EffectClaimEqual, 0, 1), "assertEqDecimal": c.ClaimWith(model.EffectClaimEqual, 0, 1),
	"assertEq0": c.ClaimWith(model.EffectClaimEqual, 0, 1), "assertEq32": c.ClaimWith(model.EffectClaimEqual, 0, 1),
	"assertEqUint": c.ClaimWith(model.EffectClaimEqual, 0, 1),
	"assertNotEq":  c.ClaimWith(model.EffectClaimDiffers, 0, 1), "assertNotEqDecimal": c.ClaimWith(model.EffectClaimDiffers, 0, 1),
	"assertNotEq0": c.ClaimWith(model.EffectClaimDiffers, 0, 1), "assertNotEq32": c.ClaimWith(model.EffectClaimDiffers, 0, 1),
	"assertGt": c.ClaimWith(model.EffectClaimAbove, 0, 1), "assertGtDecimal": c.ClaimWith(model.EffectClaimAbove, 0, 1),
	"assertGe": c.ClaimWith(model.EffectClaimAtLeast, 0, 1), "assertGeDecimal": c.ClaimWith(model.EffectClaimAtLeast, 0, 1),
	"assertLt": c.ClaimWith(model.EffectClaimBelow, 0, 1), "assertLtDecimal": c.ClaimWith(model.EffectClaimBelow, 0, 1),
	"assertLe": c.ClaimWith(model.EffectClaimAtMost, 0, 1), "assertLeDecimal": c.ClaimWith(model.EffectClaimAtMost, 0, 1),
	"assertApproxEqAbs":        c.ClaimWithin(0, 1, model.EffectTolerance, 2),
	"assertApproxEqAbsDecimal": c.ClaimWithin(0, 1, model.EffectTolerance, 2),
	"assertApproxEqRel":        c.ClaimWithin(0, 1, model.EffectToleranceShareE18, 2),
	"assertApproxEqRelDecimal": c.ClaimWithin(0, 1, model.EffectToleranceShareE18, 2),
}

// vmExpect are forge-std Vm's expectation cheatcodes (src/Vm.sol at 1.17.0): the call or revert they expect must
// happen, or the test fails.
var vmExpect = []string{"expectCallMinGas(address,uint256,uint64,bytes)", "expectCallMinGas(address,uint256,uint64,bytes,uint64)",
	"expectCall(address,bytes)", "expectCall(address,bytes,uint64)", "expectCall(address,uint256,bytes)",
	"expectCall(address,uint256,bytes,uint64)", "expectCall(address,uint256,uint64,bytes)",
	"expectCall(address,uint256,uint64,bytes,uint64)", "expectEmitAnonymous(bool,bool,bool,bool,bool)",
	"expectEmitAnonymous(bool,bool,bool,bool,bool,address)", "expectEmitAnonymous()", "expectEmitAnonymous(address)",
	"expectEmit(bool,bool,bool,bool)", "expectEmit(bool,bool,bool,bool,address)", "expectEmit()",
	"expectEmit(address)", "expectEmit(bool,bool,bool,bool,uint64)", "expectEmit(bool,bool,bool,bool,address,uint64)",
	"expectEmit(uint64)", "expectEmit(address,uint64)", "expectPartialRevert(bytes4)",
	"expectPartialRevert(bytes4,address)", "expectRevert()", "expectRevert(bytes4)",
	"expectRevert(bytes4,address,uint64)", "expectRevert(bytes,address,uint64)", "expectRevert(bytes)",
	"expectRevert(address)", "expectRevert(bytes4,address)", "expectRevert(bytes,address)", "expectRevert(uint64)",
	"expectRevert(bytes4,uint64)", "expectRevert(bytes,uint64)", "expectRevert(address,uint64)",
	"expectSafeMemory(uint64,uint64)", "expectSafeMemoryCall(uint64,uint64)"}

// vmNamedCode are forge-std's Vm functions that take a compiled contract's creation code by the text naming it
// (src/Vm.sol at 1.17.0, declared by VmSafe): getCode gives the code, deployCode runs it.
var vmNamedCode = []string{"getCode(string)", "deployCode(string)", "deployCode(string,bytes)", "deployCode(string,uint256)",
	"deployCode(string,bytes,uint256)", "deployCode(string,bytes32)", "deployCode(string,bytes,bytes32)",
	"deployCode(string,uint256,bytes32)", "deployCode(string,bytes,uint256,bytes32)"}

// cheatsNamedCode are the same of forge-std's StdCheatsSafe (src/StdCheats.sol at 1.17.0). deployCodeTo is none: it puts
// code at an address of the test's own state, which no transaction does.
var cheatsNamedCode = []string{"deployCode(string)", "deployCode(string,bytes)", "deployCode(string,bytes,uint256)", "deployCode(string,uint256)"}

func entries() []c.Entry {
	a0 := c.Arg(0)
	named := c.Entry{Wiring: []c.Wiring{{Kind: c.WireNamedCode, Path: &a0}}}
	// Contract: a copy of the library in the checkout is called through Vm, an interface only the test runner implements, and
	// its assertions may be overridden
	assert := c.Entry{Labels: []model.LabelKind{model.LabelAssert}, Contract: true}
	var out []c.Entry
	claiming := func(file, contract, k string) {
		e := assert
		name, _, _ := strings.Cut(k, "(")
		if x, ok := claims[name]; ok {
			e.Roles = x.Roles()
		}
		out = append(out, c.Rule(c.M(file, contract, k), e))
	}
	for _, k := range dsTest {
		claiming("ds-test/src/test.sol", "DSTest", k)
	}
	for _, k := range stdAssertions {
		claiming("forge-std/src/StdAssertions.sol", "StdAssertions", k)
		if name, _, _ := strings.Cut(k, "("); !slices.Contains(legacy, name) {
			claiming("forge-std/src/Vm.sol", "VmSafe", k) // the cheat code StdAssertions calls, which a test may call itself
		}
	}
	for _, k := range vmExpect {
		out = append(out, c.Rule(c.M("forge-std/src/Vm.sol", "Vm", k), assert))
	}
	for _, k := range vmNamedCode {
		out = append(out, c.Rule(c.M("forge-std/src/Vm.sol", "VmSafe", k), named))
	}
	for _, k := range cheatsNamedCode {
		out = append(out, c.Rule(c.M("forge-std/src/StdCheats.sol", "StdCheatsSafe", k), named))
	}
	return append(out, variableEntries()...)
}
