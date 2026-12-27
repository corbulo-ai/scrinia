// Package openzeppelin is the hand catalogue of OpenZeppelin's contract mechanisms that no value rule states (kinds 2 and 5): the re-entrancy guard's lock over the call it guards, and Initializable's modifiers running
// the function they guard. A rule is keyed by the exact source unit name a stub or a vendored copy of the package
// carries as its identity (the unit OpenZeppelin publishes the contract in, per major line) and the modifier's
// overload key; a contract that only names a modifier alike (a user's own nonReentrant) is never matched.
//
// A modifier invocation is a call of the modifier on the contract's instance whose last argument is the guarded
// function's continuation (lang/solidity): each rule states the modifier
// invokes it.
package openzeppelin

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the OpenZeppelin catalogue package.
var Package = &c.Package{ID: 62, Name: "openzeppelin", Entries: entries()}

// guards are the units declaring OpenZeppelin's re-entrancy guards, by the contract declaring nonReentrant:
// ReentrancyGuard (utils/ in 5.x, security/ in 4.x), ReentrancyGuardTransient (5.x), and the 4.x upgradeable
// package's ReentrancyGuardUpgradeable (5.x's upgradeable package uses ReentrancyGuard itself: its storage is
// namespaced). Read from the 4.9.6 and 5.7.0 releases (lang/solidity/stubs: stubs.list).
var guards = []struct{ unit, contract string }{
	{"@openzeppelin/contracts/utils/ReentrancyGuard.sol", "ReentrancyGuard"},
	{"@openzeppelin/contracts/utils/ReentrancyGuardTransient.sol", "ReentrancyGuardTransient"},
	{"@openzeppelin/contracts/security/ReentrancyGuard.sol", "ReentrancyGuard"},
	{"@openzeppelin/contracts-upgradeable/security/ReentrancyGuardUpgradeable.sol", "ReentrancyGuardUpgradeable"},
}

// initializables are the units declaring OpenZeppelin's Initializable: the contracts package's (4.x and 5.x), and
// the 4.x upgradeable package's own copy (5.x's upgradeable unit re-exports the contracts package's declaration, so a
// call through it names that one). reinitializer's version is a uint8 in 4.x and a uint64 in 5.x.
var initializables = []string{
	"@openzeppelin/contracts/proxy/utils/Initializable.sol",
	"@openzeppelin/contracts-upgradeable/proxy/utils/Initializable.sol",
}

func entries() []c.Entry {
	recv, a0 := c.Recv(), c.Arg(0)
	var out []c.Entry
	// nonReentrant(): _nonReentrantBefore reverts when the guard's status is ENTERED and sets it, `_` runs the
	// function, _nonReentrantAfter sets it back (5.7.0 utils/ReentrancyGuard.sol:69-73, 94-106; 4.9.6
	// security/ReentrancyGuard.sol:50-68): the instance's lock is taken before the guarded call and released after
	// it, as a mutex's Lock and Unlock around it. A re-entrant call reverts (Panics).
	for _, g := range guards {
		out = append(out, c.Rule(c.M(g.unit, g.contract, "nonReentrant()"), c.Entry{
			Events:  []c.Event{{Kind: c.EventLockAcquire, Object: recv}, {Kind: c.EventLockRelease, Object: recv}},
			Labels:  []model.LabelKind{model.LabelLockAcquire, model.LabelLockRelease},
			Summary: &c.Summary{Params: 1, Panics: true, Invokes: []c.Endpoint{a0}},
		}))
	}
	// Initializable's modifiers check the instance's initialization state, revert when it does not allow the call,
	// run `_` once and record the state (5.7.0 proxy/utils/Initializable.sol:104-132, 152-164, 170-173; 4.9.6
	// :84-99, 119-126, 132-135): each runs the guarded function at most once per call, on the instance's storage. That initializer and
	// reinitializer(v) admit a function once per version, and onlyInitializing only while one runs, has no stored form: the guarded function's identity is the call row to the modifier's declaration.
	for _, unit := range initializables {
		for _, m := range []struct {
			name   string
			params uint8 // the written parameters and the continuation, the last
		}{{"initializer()", 1}, {"onlyInitializing()", 1}, {"reinitializer(uint8)", 2}, {"reinitializer(uint64)", 2}} {
			out = append(out, c.Rule(c.M(unit, "Initializable", m.name), c.Entry{
				Summary: &c.Summary{Params: m.params, Panics: true, Invokes: []c.Endpoint{c.Arg(m.params - 1)}},
			}))
		}
	}
	return out
}
