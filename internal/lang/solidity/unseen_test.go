package solidity

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestUnseenInherited: what a deployed contract has from bases whose source is not held (Solidity documentation,
// "Inheritance"; OpenZeppelin 5.7.0's Ownable.sol: owner, renounceOwnership and transferOwnership are public, virtual
// and have a body, _checkOwner, _transferOwnership and onlyOwner are internal).
func TestUnseenInherited(t *testing.T) {
	t.Parallel()
	const pinned, head = `{"dependencies": {"@openzeppelin/contracts": "5.7.0"}}`, "pragma solidity ^0.8.28;\n"
	const own = `import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";` + "\n"
	all := []string{"DeclarationWithoutBody Ownable owner()", "DeclarationWithoutBody Ownable renounceOwnership()", "DeclarationWithoutBody Ownable transferOwnership(address)"}
	for _, c := range []struct {
		name string
		mid  string // m/Mid.sol
		heir string // c/Heir.sol, which holds the contract Heir
		want []string
	}{
		{"a stub's contract", "", own + "contract Heir is Ownable { constructor() Ownable(msg.sender) {} }", all},
		{"a stub's contract behind a base of the checkout", own + "abstract contract Mid is Ownable {}",
			"import {Mid} from \"../m/Mid.sol\";\ncontract Heir is Mid { constructor() Ownable(msg.sender) {} }", all},
		{"overridden by the base between", own + "abstract contract Mid is Ownable { function transferOwnership(address) public pure override { revert(); } }",
			"import {Mid} from \"../m/Mid.sol\";\ncontract Heir is Mid { constructor() Ownable(msg.sender) {} }", all[:2]},
		{"an interface", "", `import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";` + "\ncontract Heir is IERC20 {}", nil},
		{"an abstract contract is not deployed", "", own + "abstract contract Heir is Ownable {}", nil},
		{"a base that is nowhere, behind a base of the checkout", "import {Gone} from \"./Gone.sol\";\nabstract contract Mid is Gone {}",
			"import {Mid} from \"../m/Mid.sol\";\ncontract Heir is Mid {}", []string{"MissingDependency Gone ?"}},
		{"bases of the checkout", "abstract contract Mid { function sweep() external {} }", "import {Mid} from \"../m/Mid.sol\";\ncontract Heir is Mid {}", nil},
		{"a library's copy in the checkout", "", "import {Owned} from \"../node_modules/own/Owned.sol\";\ncontract Heir is Owned {}", []string{"OutsideCode Owned sweep()"}},
		{"no base", "", "contract Heir {}", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st, _ := planned(t, map[string]string{"package.json": pinned, "m/Mid.sol": head + c.mid, "c/Heir.sol": head + c.heir,
				"node_modules/own/Owned.sol": head + "abstract contract Owned { function sweep() external {} function hidden() internal {} }"})
			p := st.plan
			heir := p.byPath["c/Heir.sol"]
			var got []string
			for _, u := range p.unseen[ckey{heir, "Heir"}] {
				sig := u.signature
				if u.member == nil {
					sig = "?"
				}
				got = append(got, u.why.String()+" "+u.base+" "+sig)
			}
			require.ElementsMatch(t, c.want, got)
			// the heir's stored declarations state it, so their key holds what the other files make of it
			require.Equal(t, len(c.want) > 0, p.unseenText(heir) != "")
			require.Len(t, p.unseen, min(len(c.want), 1), "no contract but Heir has any")
		})
	}
}
