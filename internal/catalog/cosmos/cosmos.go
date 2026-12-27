// Package cosmos is the catalogue of the Cosmos SDK's registrations: the handlers a chain application hands to
// BaseApp (block hooks, the genesis initialiser, the proposal and vote-extension handlers, the ante and post
// handlers), an x/upgrade plan's handler and a legacy x/gov proposal route, and the objects whose methods the SDK
// calls: ante and post decorators, a module manager's modules, an IBC application on a port route.
// Each registered function or method is an entry of the kind the SDK runs it as;
// testdata/wiring_oracles.txt cites, per rule, where the library stores the handler and where it calls it.
//
// Read at github.com/cosmos/cosmos-sdk v0.53.8 (baseapp, types, types/module, x/gov), cosmossdk.io/core v0.11.3
// (appmodule), cosmossdk.io/x/upgrade v0.2.0 and github.com/cosmos/ibc-go/v10 v10.5.0, the versions in the local
// module caches; the import paths of older releases (github.com/cosmos/cosmos-sdk/x/upgrade, before the
// module split) and cosmossdk.io/x/gov were not read and have no rule.
package cosmos

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	sdkModule     = "github.com/cosmos/cosmos-sdk"
	baseappPkg    = sdkModule + "/baseapp"
	govPkg        = sdkModule + "/x/gov/types/v1beta1"
	typesPkg      = sdkModule + "/types"
	modulePkg     = sdkModule + "/types/module"
	appmodulePkg  = "cosmossdk.io/core/appmodule"
	upgradeModule = "cosmossdk.io/x/upgrade"
	upgradePkg    = upgradeModule + "/keeper"
	ibcModule     = "github.com/cosmos/ibc-go/v10"
	ibcPortPkg    = ibcModule + "/modules/core/05-port/types"
)

var (
	sdkVersions     = c.Versions{Min: "v0.53.8", Max: "v0.53.8"}
	upgradeVersions = c.Versions{Min: "v0.2.0", Max: "v0.2.0"}
	ibcVersions     = c.Versions{Min: "v10.5.0", Max: "v10.5.0"}
)

// ibcCallbacks are the methods of ibc-go's IBCModule, the callbacks core IBC runs on the module a port routes to.
var ibcCallbacks = []string{"OnChanOpenInit", "OnChanOpenTry", "OnChanOpenAck", "OnChanOpenConfirm", "OnChanCloseInit",
	"OnChanCloseConfirm", "OnRecvPacket", "OnAcknowledgementPacket", "OnTimeoutPacket"}

// Package is the Cosmos SDK catalogue package.
var Package = &c.Package{ID: 50, Name: "cosmos", Entries: entries(), Names: lifecycleNames(), Interfaces: interfaces()}

// baseappSetters are BaseApp's handler setters and the kind of entry each handler is: a block hook runs on every
// validator in FinalizeBlock or on a proposal another validator made; genesis at InitChain; a proposer handler on one
// validator for its own proposal or vote extension; the ante and post handlers inside each transaction's run.
var baseappSetters = []struct {
	name string
	kind model.EntryKind
}{
	{"SetPreBlocker", model.EntryBlockHook},
	{"SetBeginBlocker", model.EntryBlockHook},
	{"SetEndBlocker", model.EntryBlockHook},
	{"SetProcessProposal", model.EntryBlockHook},
	{"SetVerifyVoteExtensionHandler", model.EntryBlockHook},
	{"SetInitChainer", model.EntryGenesis},
	{"SetPrepareProposal", model.EntryProposer},
	{"SetExtendVoteHandler", model.EntryProposer},
	{"SetAnteHandler", model.EntryModule},
	{"SetPostHandler", model.EntryModule},
}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	var out []c.Entry
	for _, s := range baseappSetters {
		e := c.Rule(c.M(baseappPkg, "BaseApp", s.name), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Handler: &a0, Entry: s.kind}}})
		e.Module, e.Versions = sdkModule, sdkVersions
		out = append(out, e)
	}
	gov := c.Rule(c.M(govPkg, "Router", "AddRoute"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Path: &a0, Handler: &a1,
		Entry: model.EntryGovProposal}}})
	gov.Module, gov.Versions = sdkModule, sdkVersions
	up := c.Rule(c.M(upgradePkg, "Keeper", "SetUpgradeHandler"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Path: &a0,
		Handler: &a1, Entry: model.EntryUpgrade}}})
	up.Module, up.Versions = upgradeModule, upgradeVersions
	out = append(out, gov, up)
	// The objects a chain hands over whose methods the SDK calls: each decorator of an ante or post chain (its
	// AnteHandle / PostHandle runs inside each transaction's run), each module of a module manager (its BeginBlock,
	// EndBlock and PreBlock run in every block: block hooks), and an IBC application on a port route (its channel and
	// packet callbacks).
	named := func(callee c.Callee, handler c.Endpoint, path *c.Endpoint, kind model.EntryKind, calls ...c.Callee) c.Entry {
		return c.Rule(callee, c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Path: path, Handler: &handler, Rest: path == nil,
			Entry: kind, Methods: &c.MethodFilter{Form: c.MethodsNamed, Calls: calls}}}})
	}
	ante := named(c.Fn(typesPkg, "ChainAnteDecorators"), a0, nil, model.EntryModule, c.M(typesPkg, "AnteDecorator", "AnteHandle"))
	post := named(c.Fn(typesPkg, "ChainPostDecorators"), a0, nil, model.EntryModule, c.M(typesPkg, "PostDecorator", "PostHandle"))
	mm := named(c.Fn(modulePkg, "NewManager"), a0, nil, model.EntryBlockHook, c.M(appmodulePkg, "HasPreBlocker", "PreBlock"),
		c.M(appmodulePkg, "HasBeginBlocker", "BeginBlock"), c.M(appmodulePkg, "HasEndBlocker", "EndBlock"))
	for _, e := range []*c.Entry{&ante, &post, &mm} {
		e.Module, e.Versions = sdkModule, sdkVersions
	}
	var calls []c.Callee
	for _, m := range ibcCallbacks {
		calls = append(calls, c.M(ibcPortPkg, "IBCModule", m))
	}
	ibc := named(c.M(ibcPortPkg, "Router", "AddRoute"), a1, &a0, model.EntryModule, calls...)
	ibc.Module, ibc.Versions = ibcModule, ibcVersions
	return append(out, ante, post, mm, ibc)
}

// sdkImports qualify a part for the lifecycle names and the Msg and Query service interfaces: the SDK module and its
// cosmossdk.io modules (appmodule's HasBeginBlocker, x/upgrade).
var sdkImports = []string{sdkModule, "cosmossdk.io"}

// lifecycleNames are the names the SDK's wiring calls an application's and a module's lifecycle functions by (the
// old code's lifecycle list, owner O21-1: kept as name guesses): BaseApp's setters' conventional targets, appmodule's
// HasPreBlocker/HasBeginBlocker/HasEndBlocker methods, the ABCI methods an application wrapping BaseApp implements,
// and the module genesis methods. Kinds as the registration rules above give them: PrepareProposal and ExtendVote
// run by one validator for its own contribution (Proposer); ProcessProposal, VerifyVoteExtension and FinalizeBlock run
// by every validator (BlockHook).
func lifecycleNames() []c.NameRule {
	var out []c.NameRule
	for _, n := range []string{"PreBlocker", "BeginBlocker", "EndBlocker", "PreBlock", "BeginBlock", "EndBlock", "ProcessProposal",
		"VerifyVoteExtension", "FinalizeBlock"} {
		out = append(out, c.NameOf(n, model.EntryBlockHook, sdkImports...))
	}
	for _, n := range []string{"PrepareProposal", "ExtendVote"} {
		out = append(out, c.NameOf(n, model.EntryProposer, sdkImports...))
	}
	for _, n := range []string{"InitChainer", "InitGenesis", "ExportGenesis"} {
		out = append(out, c.NameOf(n, model.EntryGenesis, sdkImports...))
	}
	return out
}

// interfaces are the entries by implementation (the old code's service and module entries; owners O21-2,
// O21-4: kept, labelled convention): the Msg and Query services protoc-gen-gogo (and protoc-gen-go-grpc) generate a
// server interface for, which the module's RegisterServices hands to the message router (declared in a part that
// imports the SDK: the names alone are any gRPC service's), and the interfaces of
// the objects a chain hands to the SDK or to core IBC — an ante or post decorator (types/handler.go), an authz
// authorization (x/authz/authorizations.go), an IBC application or middleware (ibc-go v10
// modules/core/05-port/types/module.go). An assertion of a type to one of them names the type as meant for it; an
// assertion to the same interface at another major version of ibc-go (not read) is one Open NotBuilt row.
func interfaces() []c.EntryInterface {
	return []c.EntryInterface{
		c.ConventionInterface("MsgServer", model.EntryMessage, sdkImports...),
		c.ConventionInterface("QueryServer", model.EntryQuery, sdkImports...),
		c.InterfaceOf(typesPkg, "AnteDecorator", model.EntryModule),
		c.InterfaceOf(typesPkg, "PostDecorator", model.EntryModule),
		c.InterfaceOf(sdkModule+"/x/authz", "Authorization", model.EntryModule),
		c.InterfaceOf(ibcPortPkg, "IBCModule", model.EntryModule),
		c.InterfaceOf(ibcPortPkg, "Middleware", model.EntryModule),
		// x/gov's legacy proposal handler (types/v1beta1/content.go: type Handler func(ctx, content) error): the
		// keeper runs the handler a proposal's route names (keeper/msg_server.go ExecLegacyContent:
		// legacyRouter.GetRoute(...) then handler(ctx, content)); a module's handler factory returns one (the SDK's own
		// x/params/proposal_handler.go NewParamChangeProposalHandler), which the application routes at wiring
		// outside the module.
		c.HandlerTypeOf(govPkg, "Handler", model.EntryGovProposal),
	}
}
