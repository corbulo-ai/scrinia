// Package proxy is the catalogue of how Solidity code forwards calls to other code on its own storage, the mechanism
// every proxy pattern rests on (EIP-1967 transparent and UUPS proxies, beacon proxies, EIP-2535 diamonds, hand-written
// forwarding fallbacks): a delegating call, Solidity's a.delegatecall(d) and inline assembly's delegatecall(g, a, …)
// (and the deprecated callcode, which also runs the code on the caller's storage; Solidity documentation, "Members of
// Addresses", "EVM Dialect"). The language translates each as an opaque call of outside code naming its builtin in
// package solidity:builtin, the address its receiver; each rule states the call's wiring: the code at the receiver's
// address runs on the caller's storage (catalog.WireDelegate). Where the address comes from is the value's trajectory,
// never a guess.
// The EIP-1967 slot cells the language reads an implementation's address from are the language's own recognition
// (lang/solidity proxyslots.go): a language package reads no catalogue package.
package proxy

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/solidity/builtin"
)

// Package is the Solidity proxy catalogue package.
var Package = &c.Package{ID: 61, Name: "solidity-proxy", Entries: entries()}

// delegating are the builtins that run code at an address on the caller's storage, by receiver: Solidity's address
// members and inline assembly's (whose address argument the language makes the call's receiver).
var delegating = []struct{ recv, name string }{
	{"address", "delegatecall"}, {"address", "callcode"}, {"yul", "delegatecall"}, {"yul", "callcode"},
}

func entries() []c.Entry {
	recv := c.Recv()
	out := make([]c.Entry, 0, len(delegating))
	for _, d := range delegating {
		out = append(out, c.Rule(c.M(builtin.Path, d.recv, d.name), c.Entry{Wiring: []c.Wiring{{Kind: c.WireDelegate, Handler: &recv}}}))
	}
	return out
}
