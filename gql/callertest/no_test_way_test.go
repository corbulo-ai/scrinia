package callertest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

const besideSource = `pragma solidity ^0.8.20;
import {Far} from "@far/Far.sol";
library Ends { function done() internal pure { assembly ("memory-safe") { return(0, 0) } } }
interface IAsk { function ask(address who) external; }
contract Beside {
    address internal owner;
    IAsk internal other;
    uint256 public fee;
    bool internal open;
    modifier late() { _; require(msg.sender == owner); }
    modifier lateOpen() { _; require(open); }
    modifier off() { revert(); _; }
    function mayEnd() external late { try other.ask(owner) { Ends.done(); } catch { } fee = 1; }
    function mayEndOpen() external lateOpen { try other.ask(owner) { Ends.done(); } catch { } fee = 1; }
    function openMayEnd() external late { require(open); try other.ask(owner) { Ends.done(); } catch { } fee = 1; }
    function mayReturn(uint256 f) external { try other.ask(owner) { return; } catch { } require(msg.sender == owner); fee = f; }
    function nothing(uint256 f) external { try other.ask(owner) { return; } catch { } fee = f; }
    function mayBreak(uint256 f) external { while (true) { if (open) { break; } if (f > 10) { break; } require(msg.sender == owner); fee = f; return; } fee = 2; }
    function goesOn(uint256 f) external { if (open) { if (f > 10) return; } fee = f; }
    function goesOnAsked(uint256 f) external { require(msg.sender == owner); if (open) { if (f > 10) return; } fee = f; }
    function onlyEnds(uint256 f) external { fee = f; Ends.done(); }
    function onlyEndsAsked(uint256 f) external { require(msg.sender == owner); fee = f; selfdestruct(payable(owner)); }
    function never(uint256 f) external off { fee = f; }
    function farThenNever() external { Far.go(); revert(); }
    function farThenOff() external off { Far.go(); }
    function far() external { Far.go(); fee = 1; }
}
`

// TestAnyOf_noTest: a way on which no test was found stays beside the test of another, and is nothing where every way has the same.
func TestAnyOf_noTest(t *testing.T) {
	yes := true
	owner := &Test{Kind: CallerTest, Whose: Caller, Form: Equal, Place: "owner", Lets: true, TellsApart: true, Node: "1", Side: &yes}
	open := &Test{Kind: Condition, Place: "open", Node: "2", Side: &yes}
	free := &Test{Kind: noTest}
	for want, got := range map[string]*Test{
		"AnyOf(caller Equal owner, NoTest)":                    anyOf(free, owner),
		"AnyOf(where open, NoTest)":                            anyOf(open, free),
		"AnyOf(caller Equal owner, where open, NoTest)":        anyOf(owner, anyOf(free, open)),
		"AllOf(where open, AnyOf(caller Equal owner, NoTest))": ways([]*Test{all(open, owner), open}),
		"caller Equal owner":                                   ways([]*Test{all(owner, open.goingOn()), owner}),
		"no test found":                                        anyOf(free, open.goingOn(), &Test{Kind: noReturn}),
	} {
		assert.Equal(t, want, got.String())
		assert.True(t, got.Complete(), want)
	}
	assert.Equal(t, "caller Equal owner", all(free, owner).String())
	assert.Equal(t, "never returns", all(owner, &Test{Kind: noReturn}).String())
}

// TestShape_wayWithoutTest: by hand from besideSource. A run of mayEnd that ends in its body is asked nothing, one that returns must be the
// owner's: both are told, as the test alone would read as if every way had it. goesOn has an if whose sides both go on: no test. A call that
// ends well by assembly's return or selfdestruct keeps what it did: of onlyEnds that is told, and never's calls all revert. Whether farThenNever
// ends well, the code of Far says, which is not in the index; no run of farThenOff comes to it.
func TestShape_wayWithoutTest(t *testing.T) {
	const ends = "NotRead(what leads to the revert is not told)" // which way a try takes is no condition of the code's: the end below it is not told
	yes, no := true, false
	got := treesOf(t, "Beside", map[string]string{"src/Beside.sol": besideSource})
	for fn, want := range map[string]struct {
		text  string
		never *bool
	}{
		"mayEnd":        {"AnyOf(AllOf(" + ends + ", caller Equal owner), NoTest)", &no},
		"mayEndOpen":    {"AnyOf(AllOf(" + ends + ", where open), NoTest)", &no},
		"openMayEnd":    {"AllOf(where open, AnyOf(AllOf(" + ends + ", caller Equal owner), NoTest))", &no},
		"mayReturn":     {"AnyOf(NotRead(a test of the caller may be skipped), caller Equal owner)", &no},
		"mayBreak":      {"AnyOf(NotRead(a test of the caller may be skipped), AllOf(where true, where not open, where not f Gt 10, caller Equal owner))", &no},
		"nothing":       {"no test found", &no},
		"goesOn":        {"no test found", &no},
		"goesOnAsked":   {"caller Equal owner", &no},
		"onlyEnds":      {"no test found", &no},
		"onlyEndsAsked": {"caller Equal owner", &no},
		"never":         {"never returns", &yes},
		"farThenNever":  {"NotRead(the code of go() is not in the index)", nil},
		"farThenOff":    {"never returns", &yes},
		"far":           {"NotRead(the code of go() is not in the index)", nil},
	} {
		if assert.Contains(t, got, fn) {
			assert.Equal(t, want.text, got[fn].String(), fn)
			assert.Equal(t, !strings.Contains(want.text, "NotRead"), got[fn].Complete(), fn)
			assert.Equal(t, want.never, got[fn].NeverReturns(), fn)
		}
	}
}
