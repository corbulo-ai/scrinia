package builtin

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Each builtin read is a complete rule whose one result is a value from outside, of the source kind its Solidity
// documentation entry states ("Block and Transaction Properties", "Members of Address Types"): the caller is a
// principal and the transaction's origin a signer, never one kind; the payload is the message's; the timestamp the
// clock; prevrandao (and difficulty, the same opcode since Paris) randomness; the rest the chain's state.
func TestInputSources(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	want := map[string]model.InputSource{
		"msg.sender": model.InputPrincipal, "tx.origin": model.InputSigner, "msg.value": model.InputMessage,
		"msg.data": model.InputMessage, "msg.sig": model.InputMessage, "tx.gasprice": model.InputMessage,
		".blobhash": model.InputMessage, "block.timestamp": model.InputClock, "block.prevrandao": model.InputRandom,
		"block.difficulty": model.InputRandom, ".gasleft": model.InputHost, "block.number": model.InputChain,
		"block.chainid": model.InputChain, "block.coinbase": model.InputChain, "block.basefee": model.InputChain,
		"block.blobbasefee": model.InputChain, "block.gaslimit": model.InputChain, ".blockhash": model.InputChain,
		"address.balance": model.InputChain, "address.code": model.InputChain, "address.codehash": model.InputChain,
		".this": model.InputChain,
	}
	require.Len(t, inputs, len(want))
	for _, in := range inputs {
		es := cat.Lookup(c.M(Path, in.recv, in.name))
		require.Len(t, es, 1, "%s.%s", in.recv, in.name)
		s := es[0].Summary
		require.True(t, s.Complete)
		require.Equal(t, []c.External{{To: c.Res(0), Source: want[in.recv+"."+in.name]}}, s.Externals, "%s.%s", in.recv, in.name)
		require.Equal(t, uint8(1), s.NResults)
		require.Empty(t, s.Flows)
	}
}

// The Yul builtins: calldataload and calldatasize are the message's, extcodesize and codesize the chain's; the word
// functions with no operator are complete derived flows from every argument; return, stop and selfdestruct never
// return (the message call ends: nothing of the frame runs after them).
func TestYulRules(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for name, src := range map[string]model.InputSource{"calldataload": model.InputMessage, "calldatasize": model.InputMessage,
		"extcodesize": model.InputChain, "codesize": model.InputChain} {
		es := cat.Lookup(c.M(Path, "yul", name))
		require.Len(t, es, 1, name)
		require.Equal(t, src, es[0].Summary.Externals[0].Source, name)
	}
	for _, f := range yulPure {
		es := cat.Lookup(c.M(Path, "yul", f.name))
		require.Len(t, es, 1, f.name)
		require.True(t, es[0].Summary.Complete)
		require.Len(t, es[0].Summary.Flows, int(f.params), f.name)
	}
	noReturn := cat.NoReturns()
	for _, name := range []string{"return", "stop", "selfdestruct"} {
		require.Equal(t, model.LeaveProcessExit, noReturn[c.M(Path, "yul", name)], name)
	}
	for _, name := range []string{"selfdestruct", "suicide"} {
		require.Equal(t, model.LeaveProcessExit, noReturn[c.M(Path, "", name)], name)
	}
	require.NotContains(t, noReturn, c.M(Path, "yul", "revert"), "revert is the exceptional exit, not a call")
}
