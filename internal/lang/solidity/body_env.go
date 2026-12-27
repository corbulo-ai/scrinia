package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// BuiltinPackage is the package path of the language's builtin declarations (abi.*, keccak256, msg.sender, …): a
// builtin call names a symbol of it, which link resolves as a library declaration, so the catalogue's rules for it
// (catalog/solidity/builtin) apply at the call. A ':' path: no source unit name takes it.
const BuiltinPackage = "solidity:builtin"

// envRead is a read of the environment (Solidity documentation, "Block and Transaction Properties", "Members of
// Address Types"): msg.sender, tx.origin, block.timestamp, a.balance … are the values the message, the transaction,
// the block and the chain's accounts give the program from outside. Each is a call of the builtin declaration it
// names (recv.name in BuiltinPackage, resolved) with the address an account member reads as its argument; the
// catalogue rule of that declaration states its result is a value from outside, of its source kind. The read
// itself is counted on row.
func (x *bx) envRead(n treesitter.Node, row uint16, recv, name string, t *st, args ...model.ValIx) model.ValIx {
	var ps []*st
	for _, a := range args {
		ps = append(ps, x.typeOf(a))
	}
	ch := chosen{ps: ps, rs: []*st{t}, vals: args, ok: true}
	x.ctxRow(n, row)
	return x.callTo(n, n, ch, translate.SymSpec{Kind: model.SymFunction, Pkg: BuiltinPackage, Recv: recv, Name: name},
		model.FuncRefFunction, model.NoOp, resolved, 0)
}

// envMember is msg.m, tx.m or block.m: its builtin's read; msg.gas (before 0.5) is gasleft() (Solidity
// documentation v0.4.26, "Block and Transaction Properties": msg.gas, remaining gas, deprecated for gasleft()). A
// member no compiler declares is a construct this version does not translate.
func (x *bx) envMember(n treesitter.Node, on, name string) model.ValIx {
	t, ok := envTypes[on+"."+name]
	switch {
	case !ok:
		return x.opaqueWhy(n, model.ReasonUnsupportedConstruct)
	case on == "msg" && name == "gas":
		return x.envRead(n, rEnvironment, "", "gasleft", t)
	}
	return x.envRead(n, rEnvironment, on, name, t)
}
