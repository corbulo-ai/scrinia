package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// vault sends to others in each way, and sets its flag in the assembly of a library after it has.
var vault = map[string]string{"foundry.toml": "[profile.default]\nsrc = \"src\"\nsolc = \"0.8.24\"\n", "src/Vault.sol": `pragma solidity ^0.8.24;

import {Missing} from "gone/Missing.sol";

interface Token {
    function pay(address to) external;
    function balance() external view returns (uint256);
}

library Flag {
    function set() internal {
        assembly ("memory-safe") { tstore(0, 1) }
    }
}

contract Vault {
    uint256 public count;

    function add() internal { count = 1; }

    function own() external { add(); }
    function out(Token t) external { t.pay(msg.sender); Flag.set(); }
    function look(Token t) external returns (uint256) { return t.balance(); }
    function run(address code) external { (bool ok, ) = code.delegatecall(""); require(ok); count = 2; }
    function unknown(Missing m) external { m.go(); }
}
`}

type outCall struct {
	Place, RunsAs    string
	Writes, Assembly struct{ Result string }
}

// TestOps_runsAs: the calls that leave a contract are found by how they run, those of which that is not known are gaps, and what is written
// after them in the assembly of a library is found too.
func TestOps_runsAs(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "solidity", vault)
	var got struct {
		Ops struct {
			gqlRows[outCall]
			Gaps []struct{ Reason, Place string }
		}
	}
	answerOf(t, rd, "contract-calls", &got)
	require.Equal(t, 2, got.Ops.Total)
	require.ElementsMatch(t, []outCall{
		{Place: "src/Vault.sol:22", RunsAs: "Call", Writes: struct{ Result string }{"Refuted"}, Assembly: struct{ Result string }{"Holds"}},
		{Place: "src/Vault.sol:24", RunsAs: "DelegateCall", Writes: struct{ Result string }{"Holds"}, Assembly: struct{ Result string }{"Refuted"}},
	}, got.Ops.Rows)
	require.False(t, got.Ops.Complete)
	var gaps []string
	for _, g := range got.Ops.Gaps {
		if g.Place != "" {
			gaps = append(gaps, g.Place)
		}
	}
	require.Contains(t, gaps, "src/Vault.sol:25")

	var callers struct {
		Functions gqlRows[struct {
			Name     string
			Assembly struct{ Result string }
		}]
	}
	answerOf(t, rd, "contract-callers", &callers)
	assembly := map[string]string{}
	for _, f := range callers.Functions.Rows {
		assembly[f.Name] = f.Assembly.Result
	}
	require.Equal(t, "Holds", assembly["src/Vault.sol.Vault.out"])
	require.Equal(t, "Refuted", assembly["src/Vault.sol.Vault.own"])
}

// TestOps_runsAs_otherLanguage: how a call runs its callee is told in Solidity alone, so an empty list elsewhere is not complete.
func TestOps_runsAs_otherLanguage(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": "package m\n\nfunc A() { B() }\n\nfunc B() {}\n"})
	var got struct {
		Ops struct {
			Total    int
			Complete bool
			Gaps     []struct{ Read string }
		}
	}
	askGQL(t.Context(), t, rd, newSession(t), `{ ops(runsAs: [Call]) { total complete gaps { read } } }`, &got)
	require.Zero(t, got.Ops.Total)
	require.False(t, got.Ops.Complete)
	require.Contains(t, got.Ops.Gaps[0].Read, "this graph has no contract")
}
