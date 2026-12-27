package solidity

import "math/big"

// slotRecv is the receiver name of the EIP-1967 slot cells (solidity:builtin eip1967.<slot name>).
const slotRecv = "eip1967"

// proxySlotFact is one EIP-1967 storage slot: its name (the cell's) and its word.
type proxySlotFact struct {
	Name string
	Word *big.Int
}

// eip1967Slots are the exact words EIP-1967 ("Standard Proxy Storage Slots") fixes for a proxy's implementation, admin
// and beacon addresses, bytes32(uint256(keccak256('eip1967.proxy.<name>')) - 1) as the EIP lists them (OpenZeppelin's
// ERC1967Utils declares the same three constants).
var eip1967Slots = []struct{ name, hex string }{
	{"implementation", "360894a13ba1a3210667c828492db98dca3e2076cc3735a920a3ca505d382bbc"},
	{"admin", "b53127684a568b3173ae13b9f8a6016e243e63b6e8ee1178d6a717850b5d6103"},
	{"beacon", "a3f0ad74e5423aebfd80d3ef4346578335a9a72aeaee59ff6cb3582b35133d50"},
}

// eip1967SlotOf is the EIP-1967 slot whose word is w; ok false for any other word.
func eip1967SlotOf(w *big.Int) (proxySlotFact, bool) {
	for _, s := range eip1967Slots {
		v, _ := new(big.Int).SetString(s.hex, 16)
		if v.Cmp(w) == 0 {
			return proxySlotFact{Name: s.name, Word: v}, true
		}
	}
	return proxySlotFact{}, false
}
