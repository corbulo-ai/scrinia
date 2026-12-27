// Package consensus is the catalogue of the consensus frameworks a chain forks rather than imports: go-ethereum,
// CometBFT and Avalanche's snowman. A fork keeps the framework's interfaces as its own declarations under its own module path, at
// the framework's module-relative packages, and implements them with no assertion (old L5). A
// repository declaring every identity interface of one framework at the paths relative to one root is that
// framework or a fork of it; the methods the framework calls on its declarations' implementers are entries (basis
// Convention: the calls are in the framework's code, which the fork carries but no rule traces).
//
// go-ethereum read at v1.15.11 (the local module cache): core/types.go (Validator, Processor), consensus/consensus.go
// (Engine), core/vm/contracts.go (PrecompiledContract). Kinds by where the framework calls each method:
//   - every validator, on every block it imports: core/blockchain.go insertChain (processor.Process,
//     validator.ValidateState, engine.VerifyHeaders), core/blockchain_insert.go (validator.ValidateBody),
//     core/block_validator.go (engine.VerifyUncles), core/state_processor.go (engine.Finalize), core/headerchain.go and
//     blockchain.go (engine.VerifyHeader(s)), core/vm/contracts.go RunPrecompiledContract (RequiredGas, Run) — BlockHook;
//   - the proposer building its own block: miner/worker.go (engine.Prepare, engine.FinalizeAndAssemble) — Proposer.
//
// Engine's Author, SealHash, CalcDifficulty, APIs and Close are no entries; Seal has no caller in core or miner at
// v1.15.11.
//
// CometBFT read at v0.38.23: abci/types/application.go (Application), state/services.go (EvidencePool). The block
// executor (state/execution.go) and the handshake (consensus/replay.go) call them:
//   - every validator, on every block: ProcessProposal (execution.go:178), CheckEvidence (:218, inside ValidateBlock),
//     FinalizeBlock (:255), EvidencePool.Update (:327), Commit (:435), and VerifyVoteExtension on each vote (:395) —
//     BlockHook;
//   - one validator for its own contribution: PrepareProposal (:141), ExtendVote (:380) — Proposer;
//   - on the chain's initial state: InitChain (replay.go:336) — Genesis.
//
// Application's Info, Query, CheckTx and the snapshot methods answer one node's own clients and peers and are no
// entries here. BlockExecutor.ValidateBlock itself is a method of a struct no interface of the module declares: an
// entry interface cannot name it, so CometBFT's own header and time checks answer to no entry kind.
//
// Avalanche's snowman (github.com/ava-labs/avalanchego) is not in the module cache: no source was read. Its
// identity and methods are an earlier reader's, kept as the
// shape of what is not built: a fork's declarations are Open NotBuilt rows naming no callable (Fork.Unread).
package consensus

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the consensus frameworks' catalogue package.
var Package = &c.Package{ID: 55, Name: "consensus", Interfaces: interfaces()}

var (
	geth = c.Fork{Framework: "go-ethereum", Module: "github.com/ethereum/go-ethereum", Identity: []c.ForkIdentity{
		{Rel: "core", Name: "Processor"}, {Rel: "core", Name: "Validator"}, {Rel: "consensus", Name: "Engine"}}}
	cometbft = c.Fork{Framework: "cometbft", Module: "github.com/cometbft/cometbft", Identity: []c.ForkIdentity{
		{Rel: "abci/types", Name: "Application"}, {Rel: "state", Name: "EvidencePool"}, {Rel: "state", Name: "Store"}}}
	snowman = c.Fork{Framework: "avalanche-snowman", Module: "github.com/ava-labs/avalanchego", Unread: true, Identity: []c.ForkIdentity{
		{Rel: "snow/consensus/snowman", Name: "Block"}, {Rel: "snow/engine/snowman/block", Name: "ChainVM"}}}
)

func hook(names ...string) []c.EntryMethod {
	var out []c.EntryMethod
	for _, n := range names {
		out = append(out, c.EntryMethod{Name: n, Entry: model.EntryBlockHook})
	}
	return out
}

func proposer(names ...string) []c.EntryMethod {
	var out []c.EntryMethod
	for _, n := range names {
		out = append(out, c.EntryMethod{Name: n, Entry: model.EntryProposer})
	}
	return out
}

func interfaces() []c.EntryInterface {
	return []c.EntryInterface{
		c.ForkInterfaceOf(geth, "core", "Processor", hook("Process")...),
		c.ForkInterfaceOf(geth, "core", "Validator", hook("ValidateBody", "ValidateState")...),
		c.ForkInterfaceOf(geth, "consensus", "Engine", append(hook("VerifyHeader", "VerifyHeaders", "VerifyUncles", "Finalize"),
			proposer("Prepare", "FinalizeAndAssemble")...)...),
		c.ForkInterfaceOf(geth, "core/vm", "PrecompiledContract", hook("RequiredGas", "Run")...),
		c.ForkInterfaceOf(cometbft, "abci/types", "Application", append(append(hook("ProcessProposal", "VerifyVoteExtension", "FinalizeBlock", "Commit"),
			proposer("PrepareProposal", "ExtendVote")...), c.EntryMethod{Name: "InitChain", Entry: model.EntryGenesis})...),
		c.ForkInterfaceOf(cometbft, "state", "EvidencePool", hook("CheckEvidence", "Update")...),
		c.ForkInterfaceOf(snowman, "snow/consensus/snowman", "Block", hook("Verify")...),
		c.ForkInterfaceOf(snowman, "snow", "Decidable", hook("Accept", "Reject")...),
		c.ForkInterfaceOf(snowman, "snow/choices", "Decidable", hook("Accept", "Reject")...),
		c.ForkInterfaceOf(snowman, "snow/engine/snowman/block", "Parser", hook("ParseBlock")...),
		c.ForkInterfaceOf(snowman, "snow/engine/snowman/block", "ChainVM", proposer("BuildBlock")...),
	}
}
