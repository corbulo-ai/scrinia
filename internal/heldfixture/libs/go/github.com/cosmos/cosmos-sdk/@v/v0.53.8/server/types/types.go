// Declarations of github.com/cosmos/cosmos-sdk/server/types at v0.53.8 (declarations only, no body).

package types

import (
	p1 "context"
	p2 "cosmossdk.io/log"
	p10 "cosmossdk.io/store/snapshots"
	p5 "cosmossdk.io/store/types"
	p11 "encoding/json"
	p0 "github.com/cometbft/cometbft/abci/types"
	p13 "github.com/cometbft/cometbft/proto/tendermint/types"
	p12 "github.com/cometbft/cometbft/types"
	p3 "github.com/cosmos/cosmos-db"
	p9 "github.com/cosmos/cosmos-sdk/client"
	p6 "github.com/cosmos/cosmos-sdk/server/api"
	p7 "github.com/cosmos/cosmos-sdk/server/config"
	p8 "github.com/cosmos/gogoproto/grpc"
	p14 "github.com/spf13/cobra"
	p4 "io"
)

type ABCI interface {
	ApplySnapshotChunk(*p0.RequestApplySnapshotChunk) (*p0.ResponseApplySnapshotChunk, error)
	CheckTx(*p0.RequestCheckTx) (*p0.ResponseCheckTx, error)
	Commit() (*p0.ResponseCommit, error)
	ExtendVote(p1.Context, *p0.RequestExtendVote) (*p0.ResponseExtendVote, error)
	FinalizeBlock(*p0.RequestFinalizeBlock) (*p0.ResponseFinalizeBlock, error)
	Info(*p0.RequestInfo) (*p0.ResponseInfo, error)
	InitChain(*p0.RequestInitChain) (*p0.ResponseInitChain, error)
	ListSnapshots(*p0.RequestListSnapshots) (*p0.ResponseListSnapshots, error)
	LoadSnapshotChunk(*p0.RequestLoadSnapshotChunk) (*p0.ResponseLoadSnapshotChunk, error)
	OfferSnapshot(*p0.RequestOfferSnapshot) (*p0.ResponseOfferSnapshot, error)
	PrepareProposal(*p0.RequestPrepareProposal) (*p0.ResponsePrepareProposal, error)
	ProcessProposal(*p0.RequestProcessProposal) (*p0.ResponseProcessProposal, error)
	Query(p1.Context, *p0.RequestQuery) (*p0.ResponseQuery, error)
	VerifyVoteExtension(*p0.RequestVerifyVoteExtension) (*p0.ResponseVerifyVoteExtension, error)
}
type AppCreator func(p2.Logger, p3.DB, p4.Writer, AppOptions) Application
type AppExporter func(logger p2.Logger, db p3.DB, traceWriter p4.Writer, height int64, forZeroHeight bool, jailAllowedAddrs []string, opts AppOptions, modulesToExport []string) (ExportedApp, error)
type AppOptions interface{ Get(string) any }
type Application interface {
	Close() error
	CommitMultiStore() p5.CommitMultiStore
	RegisterAPIRoutes(*p6.Server, p7.APIConfig)
	RegisterGRPCServerWithSkipCheckHeader(p8.Server, bool)
	RegisterNodeService(p9.Context, p7.Config)
	RegisterTendermintService(p9.Context)
	RegisterTxService(p9.Context)
	SnapshotManager() *p10.Manager
	ABCI
}
type ExportedApp struct {
	AppState        p11.RawMessage
	Validators      []p12.GenesisValidator
	Height          int64
	ConsensusParams p13.ConsensusParams
}
type ModuleInitFlags func(startCmd *p14.Command)
