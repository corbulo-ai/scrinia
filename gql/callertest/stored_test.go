package callertest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestShape_callerStored: a call that writes the caller to storage, or to transient storage, can test it there: no condition on that
// variable is told, wherever it stands and however the caller got there; nor where a test of the caller decides what is written, or its
// key where. One on another variable is told, and one on a variable that every caller writes alike, as a lock against reentry is; and one
// that is read before the write in the same function.
func TestShape_callerStored(t *testing.T) {
	const desk = `pragma solidity ^0.8.20;
library Slot {
    function put(bytes32 s, address a) internal { assembly ("memory-safe") { tstore(s, a) } }
    function get(bytes32 s) internal view returns (address a) { assembly ("memory-safe") { a := tload(s) } }
}
contract Desk {
    struct Data { address who; uint256 n; }
    bytes32 internal constant AT = keccak256("at");
    address internal holder;
    address internal second;
    address internal owner;
    address[] internal line;
    Data internal data;
    mapping(address => uint256) internal wards;
    mapping(uint256 => Data) internal orders;
    bool internal open;
    uint256 public fee;
    modifier held() { holder = msg.sender; _; holder = address(0); }
    function keep(address a) internal { holder = a; }
    function fill(Data storage d) internal { d.who = msg.sender; }
    function set(uint256 f) external held { require(holder == owner); fee = f; }
    function viaCall(uint256 f) external { keep(msg.sender); require(holder == owner); fee = f; }
    function claim(uint256 f) external { if (owner == address(0)) owner = msg.sender; require(msg.sender == owner); fee = f; }
    function twice(uint256 f) external { holder = msg.sender; second = holder; require(second == owner); fee = f; }
    function viaPointer(uint256 f) external { fill(data); require(data.who == owner); fee = f; }
    function inLine(uint256 f) external { line.push(msg.sender); require(line[0] == owner); fee = f; }
    function inOrder(uint256 f) external { orders[f] = Data({who: msg.sender, n: f}); require(orders[1].who == owner); fee = f; }
    function transient_(uint256 f) external { Slot.put(AT, msg.sender); require(Slot.get(AT) == owner); fee = f; }
    function inAssembly(uint256 f) external { assembly ("memory-safe") { tstore(1, caller()) } require(Slot.get(AT) == owner); fee = f; }
    function other(uint256 f) external held { require(open); fee = f; }
    function none(uint256 f) external held { fee = f; }
    function second_(uint256 f) external { holder = second; require(holder == owner); fee = f; }
    function first(uint256 f) external { require(owner == address(0)); owner = msg.sender; fee = f; }
}
contract Flags is Desk {
    bool internal ok;
    uint256 internal busy;
    modifier lock() { require(busy == 0); busy = 1; _; busy = 0; }
    modifier onlyOwner() { require(msg.sender == owner); _; }
    modifier ifOwner() { if (msg.sender == owner) { _; } }
    function raise() internal { ok = true; }
    function mark() internal ifOwner { ok = true; }
    function locked() internal view { require(busy == 1); }
    // a flag that a test of the caller decides
    function flag(uint256 f) external { if (msg.sender == owner) ok = true; require(ok); fee = f; }
    function notFlag(uint256 f) external { if (msg.sender != owner) { ok = false; } else { ok = true; } require(ok); fee = f; }
    function viaRaise(uint256 f) external { if (msg.sender == owner) raise(); require(ok); fee = f; }
    function viaModifier(uint256 f) external { mark(); require(ok); fee = f; }
    // an entry under the caller's key, read under any
    function keyed(uint256 f) external { wards[msg.sender] = 1; require(wards[owner] == 1); fee = f; }
    function sameKey(uint256 f) external { wards[msg.sender] = 1; require(wards[msg.sender] == 1); fee = f; }
    // the caller has no part in what is written, or the read comes before the write
    function lockedAll(uint256 f) external lock { locked(); fee = f; }
    function lockedOwner(uint256 f) external onlyOwner lock { ok = true; require(ok); fee = f; }
    function otherFlag(uint256 f) external { if (f > 3) ok = true; require(ok); fee = f; }
    function otherKey(uint256 f) external { wards[owner] = 1; require(wards[owner] == 1); fee = f; }
    function spend(uint256 f) external { require(wards[msg.sender] >= f); wards[msg.sender] -= f; fee = f; }
}
`
	flags := treesOf(t, "Flags", map[string]string{"src/Flags.sol": desk})
	for _, fn := range []string{"flag", "notFlag", "viaRaise", "viaModifier", "keyed", "sameKey"} {
		require.NotNil(t, flags[fn], fn)
		require.Contains(t, flags[fn].String(), "NotRead(", fn)
		require.False(t, flags[fn].Complete(), fn)
	}
	for fn, tree := range map[string]string{
		"lockedAll":   "AllOf(where busy Eq 0, where busy Eq 1)",
		"lockedOwner": "AllOf(caller Equal owner, where busy Eq 0, where ok)",
		"otherFlag":   "where ok",
		"otherKey":    "where wards[owner] Eq 1",
	} {
		require.NotNil(t, flags[fn], fn)
		require.Equal(t, tree, flags[fn].String(), fn)
		require.True(t, flags[fn].Complete(), fn)
	}
	require.Contains(t, flags["spend"].String(), "caller Member wards[caller] Ge f")
	require.True(t, flags["spend"].Complete(), flags["spend"].String())
	got := treesOf(t, "Desk", map[string]string{"src/Desk.sol": desk})
	for _, fn := range []string{"set", "viaCall", "claim", "twice", "viaPointer", "inLine", "inOrder", "transient_", "inAssembly"} {
		require.NotNil(t, got[fn], fn)
		require.True(t, strings.Contains(got[fn].String(), "reads what this call may have written the caller to)"), "%s: %s", fn, got[fn])
		require.False(t, got[fn].Complete(), fn)
	}
	for fn, tree := range map[string]string{
		"other":   "where open",
		"none":    "no test found",
		"second_": "where holder Eq owner",
		"first":   "where owner Eq 0",
	} {
		require.NotNil(t, got[fn], fn)
		require.Equal(t, tree, got[fn].String(), fn)
		require.True(t, got[fn].Complete(), fn)
	}
}
