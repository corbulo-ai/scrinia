package callertest

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// answers checks the trees of contract name against want, by function: the whole tree, or, where it ends in "…", how it begins, for a
// tree whose reason names values as the index does. A tree with a NotRead is not complete, any other here is.
func answers(t *testing.T, name, source string, want map[string]string) {
	t.Helper()
	got := treesOf(t, name, map[string]string{"src/" + name + ".sol": source})
	for fn, tree := range want {
		t.Run(fn, func(t *testing.T) {
			require.Contains(t, got, fn)
			if start, cut := strings.CutSuffix(tree, "…"); cut {
				require.True(t, strings.HasPrefix(got[fn].String(), start), "%s, want %s", got[fn], tree)
			} else {
				require.Equal(t, tree, got[fn].String())
			}
			require.Equal(t, !strings.Contains(tree, "NotRead"), got[fn].Complete())
		})
	}
}

// TestShape_testCallsItself: a function that tests what it returns itself, as a role looked up through its parents does, alone or by
// way of another, ends in a test that is not read. Before, the answer never ended, and took the process with it.
func TestShape_testCallsItself(t *testing.T) {
	got := treesOf(t, "Tree", map[string]string{"src/Tree.sol": `pragma solidity ^0.8.20;
contract Tree {
    struct Role { mapping(address => bool) has; }
    mapping(bytes32 => Role) internal roles;
    mapping(bytes32 => bytes32) internal parent;
    bytes32 internal constant ADMIN = keccak256("ADMIN");
    bytes32 internal constant ROOT = 0;
    uint256 public fee;
    function isIn(bytes32 r, address a) internal view returns (bool) { return roles[r].has[a] || (r != ROOT && isIn(parent[r], a)); }
    function even(uint256 n, address a) internal view returns (bool) { return n == 0 || odd(n - 1, a); }
    function odd(uint256 n, address a) internal view returns (bool) { return roles[ROOT].has[a] && even(n - 1, a); }
    function set(uint256 f) external { require(isIn(ADMIN, msg.sender)); fee = f; }
    function turns(uint256 f) external { require(even(f, msg.sender)); fee = f; }
}
`})
	for _, fn := range []string{"set", "turns"} {
		require.NotNil(t, got[fn], fn)
		require.Contains(t, got[fn].String(), "NotRead(it is tested by a function that calls itself)", fn)
		require.NotContains(t, got[fn].String(), "no test found", fn)
		require.NotContains(t, got[fn].String(), "NoTest", fn)
		require.False(t, got[fn].Complete(), fn)
	}
}

// TestShape_typeNotResolved: a call on a value whose type is not in the index, as in a repository without its npm packages: it may be
// another contract, which is given the caller and may refuse it, or a function a library attaches to the type, which runs here. An
// event that is not in the index tests nothing.
func TestShape_typeNotResolved(t *testing.T) {
	got := treesOf(t, "Far", map[string]string{"src/Far.sol": `pragma solidity ^0.8.20;
import {IAuth} from "@missing/IAuth.sol";
import {LibAuth, AuthData} from "@missing/LibAuth.sol";
import {Changed} from "@missing/Events.sol";
contract Far {
    using LibAuth for AuthData;
    IAuth internal auth;
    AuthData internal data;
    uint256 public fee;
    function asks(uint256 f) external { auth.check(msg.sender); fee = f; }
    function attached(uint256 f) external { data.check(msg.sender); fee = f; }
    function tells(uint256 f) external { fee = f; emit Changed(f); }
}
`})
	for _, fn := range []string{"asks", "attached"} {
		require.NotNil(t, got[fn], fn)
		require.True(t, strings.HasPrefix(got[fn].String(), "NotRead("), "%s: %s", fn, got[fn])
		require.False(t, got[fn].Complete(), fn)
	}
	require.Equal(t, "no test found", got["tells"].String())
	require.True(t, got["tells"].Complete())
}

// TestShape_chosenByTheCaller: a truth value that is set or returned on one side of a test of the caller carries it, whatever stands
// in between: such a condition is not one of something else. One chosen by something else is.
func TestShape_chosenByTheCaller(t *testing.T) {
	const part = "NotRead(how the caller has a part in …"
	answers(t, "Flags", `pragma solidity ^0.8.20;
contract Flags {
    address internal owner;
    address[] internal owners;
    bool internal open;
    uint256 public fee;
    modifier whenOpen() { require(open); _; }
    function returned() internal view returns (bool) { if (msg.sender == owner) return true; return false; }
    function looped() internal view returns (bool ok) { for (uint256 i; i < owners.length; i++) { if (msg.sender == owners[i]) ok = true; } }
    function chosen() internal view returns (bool) { return msg.sender == owner ? true : false; }
    function under() internal view whenOpen returns (bool) { return msg.sender == owner; }
    function isOpen() internal view returns (bool) { if (open) return true; return false; }
    function viaReturned(uint256 f) external { require(returned()); fee = f; }
    function viaLooped(uint256 f) external { require(looped()); fee = f; }
    function viaChosen(uint256 f) external { require(chosen()); fee = f; }
    function viaFlag(uint256 f) external { bool ok = false; if (msg.sender == owner) { ok = true; } require(ok); fee = f; }
    function viaUnder(uint256 f) external { require(under()); fee = f; }
    function viaOpen(uint256 f) external { require(isOpen()); fee = f; }
}
`, map[string]string{
		"viaReturned": part,
		"viaLooped":   part,
		"viaChosen":   part,
		"viaFlag":     part,
		"viaUnder":    "AllOf(where open, NotRead(what the body under a modifier returns to …",
		"viaOpen":     "where isOpen()",
	})
}

// TestShape_testThatStopsNobody: a test of the caller that skips the work, and does not revert, stops nobody, but it decides what the
// call does: it stands with its opposite. Beside a test that stops a caller it is not told, as before.
func TestShape_testThatStopsNobody(t *testing.T) {
	const split = "AnyOf(caller Equal owner, all but caller Equal owner)"
	answers(t, "Skips", `pragma solidity ^0.8.20;
contract Skips {
    address internal owner;
    address internal blocked;
    address[] internal owners;
    uint256 public fee;
    modifier onlyOwner() { if (msg.sender == owner) _; }
    function inner(uint256 f) internal { if (msg.sender != owner) return; fee = f; }
    function guarded(uint256 f) external onlyOwner { fee = f; }
    function early(uint256 f) external { if (msg.sender != owner) return; fee = f; }
    function eitherWay(uint256 f) external { if (msg.sender == owner) { fee = 0; } else { fee = f; } }
    function called(uint256 f) external { inner(f); inner(f + 1); }
    function eachOwner(uint256 f) external { for (uint256 i; i < owners.length; i++) { if (msg.sender == owners[i]) { fee = f; } } }
    function notOfCaller(uint256 f) external { if (f > 10) { fee = 1; } }
    function beside(uint256 f) external { require(msg.sender != blocked); if (msg.sender == owner) { fee = f; } }
}
`, map[string]string{
		"guarded":     split,
		"early":       split,
		"eitherWay":   split,
		"called":      split,
		"eachOwner":   "NotRead(a loop tests the caller)",
		"notOfCaller": "no test found",
		"beside":      "all but caller Equal blocked",
	})
}

// TestShape_messageToItself: in f of this.f() the caller is the contract, so f's test of msg.sender is none of who calls from outside,
// and its revert may be caught; what it answers when it is given the caller is asked as of any contract.
func TestShape_messageToItself(t *testing.T) {
	answers(t, "Itself", `pragma solidity ^0.8.20;
contract Itself {
    address internal owner;
    bool internal open;
    mapping(address => bool) internal keepers;
    uint256 public fee;
    function only() public view { require(msg.sender == owner); }
    function whenOpen() public view { require(open); }
    function isKeeper(address a) public view returns (bool) { return keepers[a]; }
    function inside(uint256 f) external { only(); fee = f; }
    function message(uint256 f) external { this.only(); fee = f; }
    function caught(uint256 f) external { try this.only() { fee = f; } catch { fee = 1; } }
    function opened(uint256 f) external { this.whenOpen(); fee = f; }
    function asked(uint256 f) external { require(this.isKeeper(msg.sender)); fee = f; }
}
`, map[string]string{
		"inside":  "caller Equal owner",
		"message": "NotRead(this.only() tests a caller that is this contract there)",
		"caught":  "no test found",
		"opened":  "where open",
		"asked":   "caller Asked this.isKeeper(caller)",
	})
}

// TestShape_delegatecall: what a delegatecall runs, runs as this contract with the same caller, and is not read: a proxy's functions are
// those of its implementation, and neither anyone's nor under a condition alone.
func TestShape_delegatecall(t *testing.T) {
	got := treesOf(t, "Proxy", map[string]string{"src/Proxy.sol": `pragma solidity ^0.8.20;
contract Proxy {
    address internal impl;
    function inAssembly() external {
        address to = impl;
        assembly ("memory-safe") {
            calldatacopy(0, 0, calldatasize())
            let ok := delegatecall(gas(), to, 0, calldatasize(), 0, 0)
            returndatacopy(0, 0, returndatasize())
            switch ok
            case 0 { revert(0, returndatasize()) }
            default { return(0, returndatasize()) }
        }
    }
    function inSolidity(bytes calldata data) external { (bool ok, ) = impl.delegatecall(data); require(ok); }
    function called(bytes calldata data) external { (bool ok, ) = impl.call(data); require(ok); }
}
`})
	require.Contains(t, got["inAssembly"].String(), delegated)
	require.Contains(t, got["inSolidity"].String(), "delegatecall runs is not read, and it sees the same caller)")
	require.NotContains(t, got["called"].String(), "NotRead", "another contract's code, where the caller is this one")
	for fn, complete := range map[string]bool{"inAssembly": false, "inSolidity": false, "called": true} {
		require.Equal(t, complete, got[fn].Complete(), fn)
	}
}

// TestShape_callerInMemory: the caller written into a struct, encoded data or assembly's memory and tested from there has a part in the
// test, as has one handed to another contract that way. A test of another member is none of it.
func TestShape_callerInMemory(t *testing.T) {
	const part = "NotRead(how the caller has a part in …"
	answers(t, "Memory", `pragma solidity ^0.8.20;
struct Ctx { address who; uint256 n; }
interface ITake { function take(Ctx calldata c) external; }
contract Memory {
    address internal owner;
    bytes32 internal root;
    ITake internal other;
    uint256 public fee;
    function empty() internal pure returns (Ctx memory c) { c.n = 1; }
    function made(uint256 f) external { Ctx memory c = Ctx({who: msg.sender, n: f}); require(c.who == owner); fee = f; }
    function set(uint256 f) external { Ctx memory c; c.who = msg.sender; require(c.who == owner); fee = f; }
    function setLater(uint256 f) external { Ctx memory c = empty(); c.who = msg.sender; require(c.who == owner); fee = f; }
    function otherMember(uint256 f) external { Ctx memory c = Ctx({who: msg.sender, n: f}); require(c.n > 3); fee = c.n; }
    function encoded(uint256 f) external { require(keccak256(abi.encode(msg.sender)) == root); fee = f; }
    function inAssembly(uint256 f) external {
        assembly ("memory-safe") {
            mstore(0, caller())
            mstore(0x20, 7)
            if iszero(sload(keccak256(0, 0x40))) { revert(0, 0) }
        }
        fee = f;
    }
    function fill(Ctx memory c) internal view { c.who = msg.sender; }
    function byValue(uint256 f) external { Ctx memory c; function(Ctx memory) internal view g = fill; g(c); require(c.who == owner); fee = f; }
    function byCall(uint256 f) external { Ctx memory c; fill(c); require(c.who == owner); fee = f; }
    function handed(uint256 f) external { other.take(Ctx({who: msg.sender, n: f})); fee = f; }
}
`, map[string]string{
		"made":        part,
		"set":         part,
		"setLater":    part,
		"otherMember": "where …",
		"encoded":     part,
		"inAssembly":  part,
		"byValue":     "AllOf(NotRead(…",
		"byCall":      part,
		"handed":      "NotRead(whether take refuses the caller, which it is given inside other data, is not told)",
	})
}

// TestShape_callersOwnArgument: an address the caller passes itself is no stored owner: anyone passes who names itself.
func TestShape_callersOwnArgument(t *testing.T) {
	answers(t, "Selves", `pragma solidity ^0.8.20;
struct Order { address maker; uint256 n; }
contract Selves {
    address internal owner;
    uint256 public fee;
    function same(address a) internal view { require(msg.sender == a); }
    function forSelf(address to) external { require(msg.sender == to); fee = 1; }
    function forMaker(Order calldata o) external { require(o.maker == msg.sender); fee = o.n; }
    function forOwner() external { same(owner); fee = 1; }
}
`, map[string]string{
		"forSelf":  "caller Equal argument to",
		"forMaker": "caller Equal argument o.maker",
		"forOwner": "caller Equal owner",
	})
}

// TestShape_textGrowth: a value computed from itself step after step is written in full once: the text grows with the steps. Before, it
// doubled with each.
func TestShape_textGrowth(t *testing.T) {
	size := func(steps int) int {
		body := strings.Repeat(" x = (x + n / x) / 2;", steps)
		tree := treesOf(t, "Root", map[string]string{"src/Root.sol": "pragma solidity ^0.8.20;\ncontract Root {\n    uint256 public fee;\n" +
			"    function set(uint256 n) external { uint256 x = n;" + body + " require(x > 3); fee = x; }\n}\n"})["set"]
		require.True(t, tree.Complete(), strconv.Itoa(steps))
		return len(tree.String())
	}
	few, many := size(8), size(16)
	require.Less(t, many, 3*few, "%d characters for 8 steps, %d for 16", few, many)
}
