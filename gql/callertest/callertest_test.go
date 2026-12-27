package callertest

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

const roles = `pragma solidity ^0.8.20;

interface IAuthority { function canCall(address who, bytes4 sig) external view returns (bool); function mustCall(address who) external view; }
interface IToken { function transfer(address to, uint256 n) external returns (bool); }
contract Other { address o; function guarded() external { require(msg.sender == o); } }
library Lib { function only(address o) public view { require(msg.sender == o, "l"); } }

library Off { function off() internal pure { revert("off"); } }
library Clock { function tick() internal { assembly ("memory-safe") { sstore(7, true) } } }
library Err { function raise(bytes4 s) internal pure { assembly ("memory-safe") { mstore(0, s) revert(0, 0x04) } } }
library Halt {
    function done() internal pure { assembly ("memory-safe") { return(0, 0x20) } }
    function forward(address to) internal {
        assembly ("memory-safe") {
            let ok := delegatecall(gas(), to, 0, 0, 0, 0)
            if iszero(ok) { revert(0, 0) }
            return(0, 0)
        }
    }
}

contract Roles {
    struct Role { mapping(address => bool) has; bytes32 admin; }
    mapping(bytes32 => Role) internal roles;
    mapping(address => bool) internal keepers;
    mapping(address => uint256) internal wards;
    mapping(address => uint256) internal level;
    address internal owner;
    address internal guardian;
    address internal blocked;
    address internal immutable boss;
    bool internal open;
    uint256 internal end;
    bytes32 internal constant ADMIN = keccak256("ADMIN");
    bytes32 internal constant LISTED = keccak256("LISTED");
    IAuthority internal authority;
    IToken internal token;
    Other internal other;
    uint256 public fee;

    constructor(address b) { boss = b; }

    modifier onlyOwner() { require(msg.sender == owner, "no"); _; }
    modifier viaCheck() { check(ADMIN, _msgSender()); _; }
    modifier onlyRole(bytes32 r) { check(r, _msgSender()); _; }
    modifier late() { _; require(msg.sender == owner, "no"); }
    modifier maybe() { if (open) { _; } else { require(msg.sender == owner, "no"); _; } }
    modifier ifOwner() { if (msg.sender == owner) { _; } else { Halt.forward(guardian); } }
    modifier onlyPaid() { require(msg.value > 0, "pay"); _; }

    function _msgSender() internal view returns (address) { return msg.sender; }
    function hasRole(bytes32 r, address a) public view returns (bool) { return roles[r].has[a]; }
    function check(bytes32 r, address a) internal view { require(hasRole(r, a), "no"); }
    function isBoss() internal view returns (bool) { return _msgSender() == boss; }
    function twoWays() internal view { if (keepers[msg.sender]) return; require(msg.sender == owner, "no"); }
    function answered() internal view returns (bool) { return msg.sender == owner || keepers[msg.sender]; }
    function bothOf() internal view returns (bool) { return msg.sender == owner && !keepers[msg.sender]; }
    function anyOfThree() internal view returns (bool ok) { ok = msg.sender == owner || (open && keepers[msg.sender]); }
    function chosen() internal view returns (bool) { if (msg.sender == owner) return true; return keepers[msg.sender]; }
    function turn(uint256 n) internal { if (n > 0) turn(n - 1); }

    // the values and their forms
    function free(uint256 f) external { fee = f; }
    function plain(uint256 f) external onlyOwner { fee = f; }
    function role(uint256 f) external onlyRole(LISTED) { fee = f; }
    function called(uint256 f) external viaCheck { fee = f; }
    function bossOnly(uint256 f) external { require(isBoss()); fee = f; }
    function notBlocked(uint256 f) external { require(msg.sender != blocked); fee = f; }
    function warded(uint256 f) external { require(wards[msg.sender] == 1); fee = f; }
    function asked(uint256 f) external { require(authority.canCall(msg.sender, msg.sig)); fee = f; }
    function signed(uint256 f) external { require(tx.origin == owner); fee = f; }
    function anyKey(uint256 f) external { require(msg.sender == tx.origin); fee = f; }
    function paid(uint256 f) external payable onlyPaid { fee = f; }
    function library_(uint256 f) external { Lib.only(owner); fee = f; }
    function elsewhere(uint256 f) external { other.guarded(); token.transfer(owner, f); fee = f; }

    // how tests combine
    function orRequire(uint256 f) external { require(msg.sender == owner || msg.sender == guardian); fee = f; }
    function andRequire(uint256 f) external { require(msg.sender == owner && keepers[msg.sender]); fee = f; }
    function notBoth(uint256 f) external { require(!(msg.sender != owner && !keepers[msg.sender])); fee = f; }
    function andRevert(uint256 f) external { if (msg.sender != owner && !keepers[msg.sender]) revert(); fee = f; }
    function orRevert(uint256 f) external { if (msg.sender != owner || !keepers[msg.sender]) revert(); fee = f; }
    function orTime(uint256 f) external { require(msg.sender == owner || block.timestamp > end); fee = f; }
    function inOrder(uint256 f) external { require(msg.sender == owner); require(keepers[msg.sender]); fee = f; }
    function both(uint256 f) external onlyOwner onlyRole(ADMIN) { require(open); fee = f; }
    function afterIt(uint256 f) external late { fee = f; }
    function viaTwoWays(uint256 f) external { twoWays(); fee = f; }

    // a branch that stops nobody
    function harmless(uint256 f) external onlyOwner { if (f > 10) { fee = 1; } fee = f; }
    function early(uint256 f) external onlyOwner { if (f == fee) return; fee = f; }
    function loops(uint256 f) external onlyOwner { for (uint256 i; i < f; i++) { fee += i; } }

    function offIf(uint256 f) external onlyOwner { if (f > 10) Off.off(); fee = f; }
    function offUnless(uint256 f) external { if (msg.sender != owner) Off.off(); fee = f; }
    function tick(uint256 f) external onlyOwner { Clock.tick(); fee = f; }

    function raiseIf(uint256 f) external onlyOwner { if (f > 10) Err.raise(0x01020304); fee = f; }
    function raiseUnless(uint256 f) external { if (msg.sender != owner) Err.raise(0x01020304); fee = f; }

    // what stops a caller without a test: a subtraction from its entry, another contract that is given it
    function spend(uint256 f) external { wards[msg.sender] -= f; }
    function spendTurned(uint256 f) external { require(f <= wards[msg.sender]); fee = f; }
    function spendFree(uint256 f) external { unchecked { wards[msg.sender] = wards[msg.sender] - f; } }
    function subtract(uint256 f) external { fee = fee - f; }
    function refused(uint256 f) external { authority.mustCall(msg.sender); fee = f; }
    function tried(uint256 f) external { try authority.mustCall(msg.sender) { fee = f; } catch { fee = 2; } }
    function ownerOrAsked(uint256 f) external { require(msg.sender == owner || authority.canCall(msg.sender, msg.sig)); fee = f; }
    function unheeded(uint256 f) external { bool ok = authority.canCall(msg.sender, msg.sig); if (!ok) { fee = 1; } fee = f; }
    function paidOut(uint256 f) external { (bool ok, ) = msg.sender.call{value: f}(""); fee = ok ? 1 : 2; }
    function spendFrom(address from, uint256 f) external {
        if (msg.sender != from) { uint256 allowed = level[msg.sender]; if (allowed != type(uint256).max) level[msg.sender] = allowed - f; }
        fee = f;
    }

    // a value that is a choice of tests
    function viaAnswer(uint256 f) external { require(answered()); fee = f; }
    function viaNotAnswer(uint256 f) external { if (answered()) revert(); fee = f; }
    function viaBoth(uint256 f) external { require(bothOf()); fee = f; }
    function viaThree(uint256 f) external { require(anyOfThree()); fee = f; }
    function sum(uint256 f) external { require(f + fee < end * 2); fee = f; }

    // what is not told
    function skipped(uint256 f) external { if (f > 10) { require(msg.sender == owner); } fee = f; }
    function openOr(uint256 f) external { if (msg.sender != owner) { require(open); } fee = f; }
    function viaChosen(uint256 f) external { require(chosen()); fee = f; }
    function eachTime(uint256 f) external { for (uint256 i; i < f; i++) { require(msg.sender == owner); } }
    function skippedCall(uint256 f) external { if (f > 10) { check(ADMIN, msg.sender); } fee = f; }
    function again(uint256 f) external { turn(f); fee = f; }
    function alternatives(uint256 f) external maybe { fee = f; }

    // values that belong together
    function one(address who, uint256 f) external { check(ADMIN, msg.sender); check(LISTED, who); fee = f; }
    function swapped(address who, uint256 f) external { check(LISTED, msg.sender); check(ADMIN, who); fee = f; }
    function twoRoles(uint256 f) external onlyRole(ADMIN) onlyRole(LISTED) { fee = f; }
    function sameTwice(uint256 f) external onlyRole(ADMIN) { check(ADMIN, msg.sender); fee = f; }

    function neverHere() external pure { assembly ("memory-safe") { mstore(0, 1) revert(0, 0x04) } }
    // what ends the whole call where it stands, whatever is written after it
    function raw(uint256 f) external view returns (uint256) { assembly ("memory-safe") { mstore(0, sload(f)) return(0, 0x20) } }
    function rawOwner(uint256 f) external onlyOwner { assembly ("memory-safe") { sstore(9, f) stop() } }
    function rawLate(uint256 f) external late { assembly ("memory-safe") { sstore(9, f) stop() } }
    function haltLate(uint256 f) external { fee = f; Halt.done(); require(msg.sender == owner); }
    function haltIf(uint256 f) external { if (f > 10) Halt.done(); require(msg.sender == owner); fee = f; }
    function haltAfter(uint256 f) external { require(msg.sender == owner); fee = f; Halt.done(); }
    function killLate() external late { selfdestruct(payable(owner)); }
    function killOwner() external onlyOwner { selfdestruct(payable(owner)); }
    function forwarded() external { Halt.forward(guardian); }
    function upgrade(uint256 f) external ifOwner { fee = f; }
    function never() external pure { revert("off"); }
}
`

const apart = " (which call gives which value is not told apart)"
const delegated = "NotRead(the code that yul.delegatecall runs is not read, and it sees the same caller)"

// want is each entry's tree, from the source.
var want = map[string]string{
	"free":       "no test found",
	"plain":      "caller Equal owner",
	"role":       "caller Member roles[LISTED].has[caller]",
	"called":     "caller Member roles[ADMIN].has[caller]",
	"bossOnly":   "caller Equal boss",
	"notBlocked": "all but caller Equal blocked",
	"warded":     "caller Member wards[caller] Eq 1",
	"asked":      "caller Asked authority.canCall(caller, msg.sig)",
	"signed":     "signer Equal owner",
	"anyKey":     "caller AnyKey",
	"paid":       "where msg.value Gt 0",
	"library_":   "caller Equal owner",
	"elsewhere":  "no test found",

	"orRequire":  "AnyOf(caller Equal owner, caller Equal guardian)",
	"andRequire": "AllOf(caller Equal owner, caller Member keepers[caller])",
	"notBoth":    "AnyOf(caller Equal owner, caller Member keepers[caller])",
	"andRevert":  "AnyOf(caller Equal owner, caller Member keepers[caller])",
	"orRevert":   "AllOf(caller Equal owner, caller Member keepers[caller])",
	"orTime":     "AnyOf(caller Equal owner, where block.timestamp Gt end)",
	"inOrder":    "AllOf(caller Equal owner, caller Member keepers[caller])",
	"both":       "AllOf(caller Equal owner, caller Member roles[ADMIN].has[caller], where open)",
	"afterIt":    "caller Equal owner",
	"viaTwoWays": "AnyOf(caller Member keepers[caller], AllOf(all but caller Member keepers[caller], caller Equal owner))",

	"harmless": "caller Equal owner",
	"early":    "caller Equal owner",
	"loops":    "caller Equal owner",

	"offIf":       "AllOf(caller Equal owner, where not f Gt 10)",
	"offUnless":   "caller Equal owner",
	"tick":        "caller Equal owner",
	"raiseIf":     "AllOf(caller Equal owner, where not f Gt 10)",
	"raiseUnless": "caller Equal owner",

	"spend":        "caller Member wards[caller] Ge f",
	"spendTurned":  "caller Member wards[caller] Ge f",
	"spendFree":    "no test found",
	"subtract":     "no test found",
	"refused":      "caller Asked authority.mustCall(caller)",
	"tried":        "no test found",
	"ownerOrAsked": "AnyOf(caller Equal owner, caller Asked authority.canCall(caller, msg.sig))",
	"unheeded":     "caller Asked authority.canCall(caller, msg.sig)",
	"paidOut":      "no test found",
	"spendFrom":    "NotRead(a test of the caller may be skipped)",

	"viaAnswer":    "AnyOf(caller Equal owner, caller Member keepers[caller])",
	"viaNotAnswer": "AllOf(all but caller Equal owner, all but caller Member keepers[caller])",
	"viaBoth":      "AllOf(caller Equal owner, all but caller Member keepers[caller])",
	"viaThree":     "AnyOf(caller Equal owner, AllOf(where open, caller Member keepers[caller]))",
	"sum":          "where (f Add fee) Lt (end Mul 2)",

	"skipped":      "NotRead(a test of the caller may be skipped)",
	"openOr":       "NotRead(a test of the caller may be skipped)",
	"viaChosen":    "NotRead(how the caller has a part in chosen() is not told)",
	"eachTime":     "NotRead(a test of the caller may be skipped)",
	"skippedCall":  "NotRead(a call that tests may be skipped)",
	"again":        "NotRead(a call that tests may be skipped)",
	"alternatives": "NotRead(a test of the caller may be skipped)",

	"one":       "caller Member roles[ADMIN | LISTED].has[caller | who]" + apart,
	"swapped":   "caller Member roles[ADMIN | LISTED].has[caller | who]" + apart,
	"twoRoles":  "caller Member roles[ADMIN | LISTED].has[caller]" + apart,
	"sameTwice": "caller Member roles[ADMIN].has[caller]",

	"never":     "never returns",
	"neverHere": "never returns",

	"raw":       "no test found",
	"rawOwner":  "caller Equal owner",
	"rawLate":   "no test found",
	"haltLate":  "no test found",
	"haltIf":    "AnyOf(AllOf(where not f Gt 10, caller Equal owner), where f Gt 10)",
	"haltAfter": "caller Equal owner",
	"killLate":  "no test found",
	"killOwner": "caller Equal owner",
	// the code of guardian runs as this contract's own, with the same caller, and is not read
	"forwarded": "AllOf(" + delegated + ", where not yul.delegatecall Eq 0)",
	"upgrade":   "AnyOf(caller Equal owner, AllOf(all but caller Equal owner, " + delegated + ", where not yul.delegatecall Eq 0))",
}

// treesOf are the trees of the functions of contract name in files, by function.
func treesOf(t *testing.T, name string, files map[string]string) map[string]*Test {
	t.Helper()
	return treesWith(t, name, files, nil)
}

// treesWith is treesOf where every call LibraryCalls names has the summaries library.
func treesWith(t *testing.T, name string, files map[string]string, library []*query.CallSummary) map[string]*Test {
	t.Helper()
	files["foundry.toml"] = "[profile.default]\nsrc = \"src\"\n"
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed)
	ctx := context.Background()
	fns, err := h.Reader.Run(ctx, query.Written{Text: []byte(`{"name":"fns","ask":"find","start":{"kinds":["callable"],"when":{"callableKind":["Method"]}}}`)})
	require.NoError(t, err)
	out := map[string]*Test{}
	for _, n := range fns.Nodes {
		fn, ok := strings.CutPrefix(n.Name[strings.LastIndex(n.Name, "/")+1:], name+".sol."+name+".")
		if !ok {
			continue
		}
		s, err := h.Reader.Run(ctx, query.Written{Text: []byte(`{"ask":"follow","extends":"` + Query + `"}`), Starts: []string{n.Handle}})
		require.NoError(t, err)
		require.True(t, s.Complete, fn)
		start := ""
		for _, x := range s.Nodes {
			if x.Handle == n.Handle {
				start = x.ID
			}
		}
		at := map[string][]*query.CallSummary{}
		for _, h := range LibraryCalls(s) {
			at[h] = library
		}
		out[fn] = Shape(s, start, at)
	}
	return out
}

// TestShape: the tree of every entry is the one its source says; one that has something it does not tell is not complete.
func TestShape(t *testing.T) {
	got := treesOf(t, "Roles", map[string]string{"src/Roles.sol": roles})
	for fn, tree := range want {
		t.Run(fn, func(t *testing.T) {
			require.Contains(t, got, fn)
			require.Equal(t, tree, got[fn].String())
			require.Equal(t, !strings.Contains(tree, "NotRead") && !strings.Contains(tree, "not told apart"), got[fn].Complete())
		})
	}
}

// TestShape_samePlaces: a test combined in any way gives one tree wherever it is written: as a require, as its opposite with a
// revert, in a modifier, in a function that is called.
func TestShape_samePlaces(t *testing.T) {
	const owner, keeper = "caller Equal owner", "caller Member keepers[caller]"
	shapes := []struct{ name, cond, tree string }{
		{"Or", "msg.sender == owner || keepers[msg.sender]", "AnyOf(" + owner + ", " + keeper + ")"},
		{"And", "msg.sender == owner && keepers[msg.sender]", "AllOf(" + owner + ", " + keeper + ")"},
		{"NotAnd", "!(msg.sender == owner && keepers[msg.sender])", "AnyOf(all but " + owner + ", all but " + keeper + ")"},
		{"NotOr", "!(msg.sender == owner || keepers[msg.sender])", "AllOf(all but " + owner + ", all but " + keeper + ")"},
		{"Ne", "msg.sender != owner", "all but " + owner},
		{"Time", "msg.sender == owner || block.timestamp > end", "AnyOf(" + owner + ", where block.timestamp Gt end)"},
	}
	var b strings.Builder
	b.WriteString("pragma solidity ^0.8.20;\ncontract Places {\n    address internal owner;\n    mapping(address => bool) internal keepers;\n    uint256 internal end;\n    uint256 public fee;\n")
	for _, s := range shapes {
		b.WriteString("    modifier m" + s.name + "() { require(" + s.cond + "); _; }\n")
		b.WriteString("    function c" + s.name + "() internal view { require(" + s.cond + "); }\n")
		b.WriteString("    function require" + s.name + "() external { require(" + s.cond + "); fee = 1; }\n")
		b.WriteString("    function revert" + s.name + "() external { if (!(" + s.cond + ")) revert(); fee = 1; }\n")
		b.WriteString("    function modifier" + s.name + "() external m" + s.name + " { fee = 1; }\n")
		b.WriteString("    function called" + s.name + "() external { c" + s.name + "(); fee = 1; }\n")
	}
	b.WriteString("}\n")
	got := treesOf(t, "Places", map[string]string{"src/Places.sol": b.String()})
	for _, s := range shapes {
		for _, place := range []string{"require", "revert", "modifier", "called"} {
			require.Contains(t, got, place+s.name)
			require.Equal(t, s.tree, got[place+s.name].String(), place+s.name)
		}
	}
}

// TestShape_callsNotRead: a call whose function is not told apart from its overrides, or whose source is not there, leaves the
// tree not complete with that call in it, beside what is told. Overrides that ask the same, or nothing of the caller, are read.
func TestShape_callsNotRead(t *testing.T) {
	got := treesOf(t, "Base", map[string]string{"src/Base.sol": `pragma solidity ^0.8.20;
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
abstract contract Base is Ownable {
    address internal boss;
    uint256 public fee;
    function _auth() internal view virtual { require(msg.sender == boss); }
    function _same() internal view virtual { require(msg.sender == boss); }
    function _hook() internal virtual {}
    function _missing() internal virtual;
    function auth(uint256 f) external { _auth(); fee = f; }
    function hook(uint256 f) external { require(msg.sender == boss); _hook(); fee = f; }
    function _through() internal view { _checkOwner(); }
    function _both() internal view { _checkOwner(); require(msg.sender == boss); }
    function maybeTheirs(uint256 f) external { if (f > 1) _through(); fee = f; }
    function maybeBoth(uint256 f) external { if (f > 1) _both(); fee = f; }
    function theirs(uint256 f) external onlyOwner { require(msg.sender == boss); fee = f; }
}
contract Child is Base {
    function _auth() internal view override { require(tx.origin == boss); }
    function _hook() internal override { fee = 2; }
    function _missing() internal override {}
}
contract Plain is Base { function _missing() internal override {} }
`})
	// Base is abstract: as Plain, _auth asks for the caller, as Child, for the signer
	require.Equal(t, "NotRead(_auth has several overrides, which ask for different things)", got["auth"].String())
	require.Equal(t, "caller Equal boss", got["hook"].String())
	require.Equal(t, "AllOf(NotRead(the code of onlyOwner is not in the index), caller Equal boss)", got["theirs"].String())
	require.Equal(t, []string{"@openzeppelin/contracts/access/Ownable.sol"}, got["theirs"].Missing())
	require.Empty(t, got["auth"].Missing())
	// a call that may be skipped: what hides who passes is the library's code alone, or a test as well
	require.Equal(t, "NotRead(the code of _checkOwner is not in the index, and its call may be skipped)", got["maybeTheirs"].String())
	require.Equal(t, "NotRead(a call that tests may be skipped)", got["maybeBoth"].String())
	for _, fn := range []string{"maybeTheirs", "maybeBoth"} {
		require.Equal(t, []string{"@openzeppelin/contracts/access/Ownable.sol"}, got[fn].Missing(), fn)
	}
	for fn, complete := range map[string]bool{"auth": false, "hook": true, "theirs": false} {
		require.Equal(t, complete, got[fn].Complete(), fn)
	}
}

// TestShape_growth: wrappers in depth, each calling the next twice, and roles in breadth cost what the source grows by: the tree
// of a wrapper is made once, and a test met twice is one.
func TestShape_growth(t *testing.T) {
	size := func(depth, breadth int) int {
		var b strings.Builder
		b.WriteString("pragma solidity ^0.8.20;\ncontract Deep {\n    address internal owner;\n    mapping(uint256 => mapping(address => bool)) internal has;\n    uint256 public fee;\n    function w0() internal view { require(msg.sender == owner); }\n")
		for i := 1; i <= depth; i++ {
			b.WriteString("    function w" + strconv.Itoa(i) + "() internal view { w" + strconv.Itoa(i-1) + "(); w" + strconv.Itoa(i-1) + "(); }\n")
		}
		b.WriteString("    function entry() external { w" + strconv.Itoa(depth) + "();")
		for i := range breadth {
			b.WriteString(" require(has[" + strconv.Itoa(i) + "][msg.sender]);")
		}
		b.WriteString(" fee = 1; }\n}\n")
		tree := treesOf(t, "Deep", map[string]string{"src/Deep.sol": b.String()})["entry"]
		require.True(t, tree.Complete())
		return len(tree.Tests)
	}
	require.Equal(t, 1+4, size(10, 4))
	require.Equal(t, 1+8, size(40, 8), "two to the fortieth ways of calls, one test")
}

// TestShape_librarySummary: what a library's function asks, by its summary. One without a condition is a summary that does not
// tell it, as Go's are: the tree has a test that is not read, and never reads as "no test"; one that asks nothing is no test. Two that
// ask for different things, of a call that several contracts run, are not read.
func TestShape_librarySummary(t *testing.T) {
	src := func() map[string]string {
		return map[string]string{"src/V.sol": `pragma solidity ^0.8.20;
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
abstract contract V is Ownable {
    uint256 public fee;
    function plain(uint256 f) external { _checkOwner(); fee = f; }
    function guarded(uint256 f) external onlyOwner { fee = f; }
}
`}
	}
	const callee = "@openzeppelin/contracts/access/Ownable.sol.Ownable.f()"
	owner := &query.LibraryCondition{Kind: query.LibraryTest, Op: "Eq", Side: true,
		Left:  &query.LibraryValue{Kind: query.LibraryField, Name: "_owner", Of: []*query.LibraryValue{{Kind: query.LibraryInput, Input: query.InputReceiver}}},
		Right: &query.LibraryValue{Kind: query.LibraryResult, Pkg: "solidity:builtin", Recv: "msg", Name: "sender"}}
	told := func(c *query.LibraryCondition) *query.CallSummary {
		return &query.CallSummary{Callee: callee, Returns: c}
	}
	for _, c := range []struct {
		name     string
		library  []*query.CallSummary
		text     string
		complete bool
	}{
		{"not told", []*query.CallSummary{told(nil)}, "NotRead(what f asks is not told: its library's summary states no condition)", false},
		{"asks nothing", []*query.CallSummary{told(&query.LibraryCondition{Kind: query.LibraryAllOf})}, "no test found", true},
		{"the owner", []*query.CallSummary{told(owner)}, "caller Equal _owner", true},
		{"alike", []*query.CallSummary{told(owner), told(owner)}, "caller Equal _owner", true},
		{"one not told", []*query.CallSummary{told(owner), told(nil)}, "has several overrides, which ask for different things)", false},
		{"one asks nothing", []*query.CallSummary{told(owner), told(&query.LibraryCondition{Kind: query.LibraryAllOf})}, "has several overrides, which ask for different things)", false},
	} {
		trees := treesWith(t, "V", src(), c.library)
		for _, fn := range []string{"plain", "guarded"} {
			tree := trees[fn]
			require.NotNil(t, tree, fn)
			require.Contains(t, tree.String(), c.text, "%s: %s", c.name, fn)
			require.Equal(t, c.complete, tree.Complete(), "%s: %s", c.name, fn)
		}
	}
}
