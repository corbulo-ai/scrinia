// Package builtin is the catalogue of the Solidity language's builtin declarations whose value enters from outside
// the program: the message, the transaction, the block and the accounts of the chain (Solidity documentation v0.8.28,
// "Units and Globally Available Variables": "Block and Transaction Properties", "Members of Address Types"). The
// language translates each read of one (msg.sender, block.timestamp, blockhash(n), a.balance) as a call of the
// builtin it names in package Path; each rule states that the call's result is a value from outside the program, of
// its source kind, and nothing else: the form a library call reading the environment has (os.Getenv, time.Now). The
// builtins computing their result from their arguments alone (the Yul word functions, the concatenations and the ABI
// encoders) state that flow.
package builtin

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Path is the package path of the Solidity language's builtin declarations (lang/solidity names its builtins in it):
// a ':' path no Solidity source unit name, Go import path or npm package name takes.
const Path = "solidity:builtin"

// Package is the Solidity builtin catalogue package.
var Package = &c.Package{ID: 60, Name: "solidity-builtin", Entries: entries()}

// input is one builtin read: its receiver ("msg", "tx", "block", "address", or none), its name, the arguments it
// takes and where its value comes from.
type input struct {
	recv, name string
	params     uint8
	source     model.InputSource
}

// inputs are the builtins whose result is a value from outside the program. The source kinds: msg.sender is the
// caller the EVM authenticates (the account or contract that sent this message: a principal, not necessarily a
// signer); tx.origin is the account that signed the transaction; the message's value, data and selector, the
// transaction's gas price and its blob hashes are the payload the sender chose; block.timestamp is the block's
// clock; block.prevrandao (block.difficulty compiles to the same opcode since Paris) is the beacon chain's
// randomness; gasleft() is the gas left to this frame (a limit of the machine running it); the block's number, chain
// id, coinbase, base fees and gas limit, the hashes of earlier blocks, an account's balance, code and code hash are
// the chain's state. A library's this is the address its code runs at: the calling contract's (Solidity
// documentation, "Libraries"). Legacy names (now, msg.gas, this.balance before 0.5) are translated as the same
// declarations.
var inputs = []input{
	{"msg", "sender", 0, model.InputPrincipal},
	{"msg", "value", 0, model.InputMessage},
	{"msg", "data", 0, model.InputMessage},
	{"msg", "sig", 0, model.InputMessage},
	{"tx", "origin", 0, model.InputSigner},
	{"tx", "gasprice", 0, model.InputMessage},
	{"", "blobhash", 1, model.InputMessage},
	{"block", "timestamp", 0, model.InputClock},
	{"block", "prevrandao", 0, model.InputRandom},
	{"block", "difficulty", 0, model.InputRandom},
	{"", "gasleft", 0, model.InputHost},
	{"block", "number", 0, model.InputChain},
	{"block", "chainid", 0, model.InputChain},
	{"block", "coinbase", 0, model.InputChain},
	{"block", "basefee", 0, model.InputChain},
	{"block", "blobbasefee", 0, model.InputChain},
	{"block", "gaslimit", 0, model.InputChain},
	{"", "blockhash", 1, model.InputChain},
	{"address", "balance", 1, model.InputChain},
	{"address", "code", 1, model.InputChain},
	{"address", "codehash", 1, model.InputChain},
	{"", "this", 0, model.InputChain},
}

// yulInputs are the Yul builtins (receiver "yul") whose value comes from outside and has no Solidity name of its own
// (Solidity documentation, "Yul", "EVM Dialect"): the message's data at an offset and its size, an account's code
// size, this contract's code size. The Yul builtins with a Solidity name (caller, callvalue, timestamp, balance, …)
// are translated as that name's declaration.
var yulInputs = []input{
	{"yul", "calldataload", 1, model.InputMessage},
	{"yul", "calldatasize", 0, model.InputMessage},
	{"yul", "extcodesize", 1, model.InputChain},
	{"yul", "codesize", 0, model.InputChain},
}

// yulPure are the Yul word functions the language has no operator for, by their argument counts: each result is
// computed from all its arguments and nothing else ("EVM Dialect": sdiv, smod, slt, sgt and sar read words as two's
// complement; signextend, byte, addmod and mulmod as written there; clz the leading zero bits of its argument, 256
// for zero (EIP-7939, Solidity 0.8.31); none fails).
var yulPure = []struct {
	name   string
	params uint8
}{{"sdiv", 2}, {"smod", 2}, {"slt", 2}, {"sgt", 2}, {"sar", 2}, {"signextend", 2}, {"byte", 2}, {"addmod", 3},
	{"mulmod", 3}, {"clz", 1}}

// halts are the builtins that end the whole message call successfully ("EVM Dialect": return(p, s) "end
// execution, return data mem[p…(p+s))", stop() "stop execution, identical to return(0, 0)", selfdestruct(a) "end
// execution, destroy current contract and send funds to a"): nothing of the frame runs after them, wherever they are
// written (a Yul function, the body of a modified function), and its writes persist. Solidity's own selfdestruct(a), suicide(a)
// before 0.5, is the same opcode. Since Cancun (EIP-6780) it no longer deletes a contract of an earlier transaction, but
// it ends the execution as before.
var halts = []struct {
	recv, name string
	params     uint8
}{{"yul", "return", 2}, {"yul", "stop", 0}, {"yul", "selfdestruct", 1}, {"", "selfdestruct", 1}, {"", "suicide", 1}}

func entries() []c.Entry {
	out := make([]c.Entry, 0, len(inputs)+len(yulInputs)+len(yulPure)+len(halts))
	for _, in := range append(append([]input{}, inputs...), yulInputs...) {
		out = append(out, c.Rule(c.M(Path, in.recv, in.name), c.Entry{Summary: &c.Summary{Params: in.params, NResults: 1,
			Complete: true, Externals: []c.External{{To: c.Res(0), Source: in.source}}}}))
	}
	for _, f := range yulPure {
		s := &c.Summary{Params: f.params, NResults: 1, Complete: true}
		for i := range f.params {
			s.Flows = append(s.Flows, c.Flow{From: c.Arg(i), To: c.Res(0), How: c.HowDerived})
		}
		out = append(out, c.Rule(c.M(Path, "yul", f.name), c.Entry{Summary: s}))
	}
	for _, h := range halts {
		out = append(out, c.Rule(c.M(Path, h.recv, h.name), c.Entry{Exit: model.LeaveProcessExit,
			Summary: &c.Summary{Params: h.params, Complete: true, NoReturn: true}}))
	}
	for _, f := range encoders {
		// every argument, passed one by one, reaches the result: its bytes are the arguments' encodings in order
		s := &c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true,
			Flows: []c.Flow{{From: c.Arg(0), To: c.Res(0), How: c.HowDerived}}}
		out = append(out, c.Rule(c.M(Path, f.recv, f.name), c.Entry{Summary: s}))
	}
	return out
}

// encoders are the builtins whose result is built from all their arguments and nothing else (Solidity documentation
// v0.8.28, "Units and Globally Available Variables": "ABI Encoding and Decoding Functions" abi.encode and
// abi.encodePacked, "Members of bytes" bytes.concat, "Members of string" string.concat): a concatenation or an
// encoding of the arguments; none reverts on its own.
var encoders = []struct{ recv, name string }{{"string", "concat"}, {"bytes", "concat"}, {"abi", "encode"}, {"abi", "encodePacked"}}
