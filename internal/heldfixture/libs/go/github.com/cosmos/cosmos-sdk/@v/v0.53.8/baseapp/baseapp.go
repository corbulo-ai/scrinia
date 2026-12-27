// Declarations of github.com/cosmos/cosmos-sdk/baseapp at v0.53.8 (declarations only, no body).

package baseapp

import (
	p11 "context"
	p23 "cosmossdk.io/core/comet"
	p1 "cosmossdk.io/log"
	p18 "cosmossdk.io/store/metrics"
	p24 "cosmossdk.io/store/pruning/types"
	p7 "cosmossdk.io/store/snapshots"
	p17 "cosmossdk.io/store/snapshots/types"
	p3 "cosmossdk.io/store/types"
	p10 "github.com/cometbft/cometbft/abci/types"
	p25 "github.com/cometbft/cometbft/proto/tendermint/crypto"
	p13 "github.com/cometbft/cometbft/proto/tendermint/types"
	p2 "github.com/cosmos/cosmos-db"
	p9 "github.com/cosmos/cosmos-sdk/baseapp/oe"
	p8 "github.com/cosmos/cosmos-sdk/codec"
	p4 "github.com/cosmos/cosmos-sdk/codec/types"
	p19 "github.com/cosmos/cosmos-sdk/server/types"
	p5 "github.com/cosmos/cosmos-sdk/types"
	p6 "github.com/cosmos/cosmos-sdk/types/mempool"
	p15 "github.com/cosmos/gogoproto/grpc"
	p22 "google.golang.org/grpc"
	p21 "google.golang.org/grpc/encoding"
	p14 "google.golang.org/protobuf/proto"
	p20 "google.golang.org/protobuf/runtime/protoiface"
	p16 "io"
	p0 "sync"
	p12 "time"
)

type BaseApp struct {
	mu                      p0.Mutex
	logger                  p1.Logger
	name                    string
	db                      p2.DB
	cms                     p3.CommitMultiStore
	qms                     p3.MultiStore
	storeLoader             StoreLoader
	grpcQueryRouter         *GRPCQueryRouter
	msgServiceRouter        *MsgServiceRouter
	interfaceRegistry       p4.InterfaceRegistry
	txDecoder               p5.TxDecoder
	txEncoder               p5.TxEncoder
	mempool                 p6.Mempool
	anteHandler             p5.AnteHandler
	postHandler             p5.PostHandler
	checkTxHandler          p5.CheckTxHandler
	initChainer             p5.InitChainer
	preBlocker              p5.PreBlocker
	beginBlocker            p5.BeginBlocker
	endBlocker              p5.EndBlocker
	processProposal         p5.ProcessProposalHandler
	prepareProposal         p5.PrepareProposalHandler
	extendVote              p5.ExtendVoteHandler
	verifyVoteExt           p5.VerifyVoteExtensionHandler
	prepareCheckStater      p5.PrepareCheckStater
	precommiter             p5.Precommiter
	addrPeerFilter          p5.PeerFilter
	idPeerFilter            p5.PeerFilter
	fauxMerkleMode          bool
	sigverifyTx             bool
	snapshotManager         *p7.Manager
	checkState              *state
	prepareProposalState    *state
	processProposalState    *state
	finalizeBlockState      *state
	interBlockCache         p3.MultiStorePersistentCache
	paramStore              ParamStore
	queryGasLimit           uint64
	minGasPrices            p5.DecCoins
	initialHeight           int64
	sealed                  bool
	haltHeight              uint64
	haltTime                uint64
	minRetainBlocks         uint64
	version                 string
	appVersion              uint64
	runTxRecoveryMiddleware recoveryMiddleware
	trace                   bool
	indexEvents             map[string]struct{}
	streamingManager        p3.StreamingManager
	chainID                 string
	cdc                     p8.Codec
	optimisticExec          *p9.OptimisticExecution
	disableBlockGasMeter    bool
}

func (*BaseApp) InitChain(req *p10.RequestInitChain) (*p10.ResponseInitChain, error)
func (*BaseApp) Info(_ *p10.RequestInfo) (*p10.ResponseInfo, error)
func (*BaseApp) Query(_ p11.Context, req *p10.RequestQuery) (resp *p10.ResponseQuery, err error)
func (*BaseApp) ListSnapshots(req *p10.RequestListSnapshots) (*p10.ResponseListSnapshots, error)
func (*BaseApp) LoadSnapshotChunk(req *p10.RequestLoadSnapshotChunk) (*p10.ResponseLoadSnapshotChunk, error)
func (*BaseApp) OfferSnapshot(req *p10.RequestOfferSnapshot) (*p10.ResponseOfferSnapshot, error)
func (*BaseApp) ApplySnapshotChunk(req *p10.RequestApplySnapshotChunk) (*p10.ResponseApplySnapshotChunk, error)
func (*BaseApp) CheckTx(req *p10.RequestCheckTx) (*p10.ResponseCheckTx, error)
func (*BaseApp) PrepareProposal(req *p10.RequestPrepareProposal) (resp *p10.ResponsePrepareProposal, err error)
func (*BaseApp) ProcessProposal(req *p10.RequestProcessProposal) (resp *p10.ResponseProcessProposal, err error)
func (*BaseApp) ExtendVote(_ p11.Context, req *p10.RequestExtendVote) (resp *p10.ResponseExtendVote, err error)
func (*BaseApp) VerifyVoteExtension(req *p10.RequestVerifyVoteExtension) (resp *p10.ResponseVerifyVoteExtension, err error)
func (*BaseApp) internalFinalizeBlock(ctx p11.Context, req *p10.RequestFinalizeBlock) (*p10.ResponseFinalizeBlock, error)
func (*BaseApp) FinalizeBlock(req *p10.RequestFinalizeBlock) (res *p10.ResponseFinalizeBlock, err error)
func (*BaseApp) checkHalt(height int64, time p12.Time) error
func (*BaseApp) Commit() (*p10.ResponseCommit, error)
func (*BaseApp) workingHash() []byte
func (*BaseApp) FilterPeerByAddrPort(info string) *p10.ResponseQuery
func (*BaseApp) FilterPeerByID(info string) *p10.ResponseQuery
func (*BaseApp) getContextForProposal(ctx p5.Context, height int64) p5.Context
func (*BaseApp) handleQueryGRPC(handler GRPCQueryHandler, req *p10.RequestQuery) *p10.ResponseQuery
func (*BaseApp) CreateQueryContext(height int64, prove bool) (p5.Context, error)
func (*BaseApp) CreateQueryContextWithCheckHeader(height int64, prove bool, checkHeader bool) (p5.Context, error)
func (*BaseApp) GetBlockRetentionHeight(commitHeight int64) int64
func (*BaseApp) Name() string
func (*BaseApp) AppVersion() uint64
func (*BaseApp) Version() string
func (*BaseApp) Logger() p1.Logger
func (*BaseApp) Trace() bool
func (*BaseApp) MsgServiceRouter() *MsgServiceRouter
func (*BaseApp) GRPCQueryRouter() *GRPCQueryRouter
func (*BaseApp) MountStores(keys ...p3.StoreKey)
func (*BaseApp) MountKVStores(keys map[string]*p3.KVStoreKey)
func (*BaseApp) MountTransientStores(keys map[string]*p3.TransientStoreKey)
func (*BaseApp) MountMemoryStores(keys map[string]*p3.MemoryStoreKey)
func (*BaseApp) MountStore(key p3.StoreKey, typ p3.StoreType)
func (*BaseApp) LoadLatestVersion() error
func (*BaseApp) CommitMultiStore() p3.CommitMultiStore
func (*BaseApp) SnapshotManager() *p7.Manager
func (*BaseApp) LoadVersion(version int64) error
func (*BaseApp) LastCommitID() p3.CommitID
func (*BaseApp) LastBlockHeight() int64
func (*BaseApp) ChainID() string
func (*BaseApp) AnteHandler() p5.AnteHandler
func (*BaseApp) Mempool() p6.Mempool
func (*BaseApp) Init() error
func (*BaseApp) setMinGasPrices(gasPrices p5.DecCoins)
func (*BaseApp) setHaltHeight(haltHeight uint64)
func (*BaseApp) setHaltTime(haltTime uint64)
func (*BaseApp) setMinRetainBlocks(minRetainBlocks uint64)
func (*BaseApp) setInterBlockCache(cache p3.MultiStorePersistentCache)
func (*BaseApp) setTrace(trace bool)
func (*BaseApp) setIndexEvents(ie []string)
func (*BaseApp) Seal()
func (*BaseApp) IsSealed() bool
func (*BaseApp) setState(mode execMode, h p13.Header)
func (*BaseApp) SetCircuitBreaker(cb CircuitBreaker)
func (*BaseApp) GetConsensusParams(ctx p5.Context) p13.ConsensusParams
func (*BaseApp) StoreConsensusParams(ctx p5.Context, cp p13.ConsensusParams) error
func (*BaseApp) AddRunTxRecoveryHandler(handlers ...RecoveryHandler)
func (*BaseApp) GetMaximumBlockGas(ctx p5.Context) uint64
func (*BaseApp) validateFinalizeBlockHeight(req *p10.RequestFinalizeBlock) error
func (*BaseApp) getState(mode execMode) *state
func (*BaseApp) getBlockGasMeter(ctx p5.Context) p3.GasMeter
func (*BaseApp) getContextForTx(mode execMode, txBytes []byte) p5.Context
func (*BaseApp) cacheTxContext(ctx p5.Context, txBytes []byte) (p5.Context, p3.CacheMultiStore)
func (*BaseApp) preBlock(req *p10.RequestFinalizeBlock) ([]p10.Event, error)
func (*BaseApp) beginBlock(_ *p10.RequestFinalizeBlock) (p5.BeginBlock, error)
func (*BaseApp) deliverTx(tx []byte) *p10.ExecTxResult
func (*BaseApp) endBlock(_ p11.Context) (p5.EndBlock, error)
func (*BaseApp) runTx(mode execMode, txBytes []byte, tx p5.Tx) (gInfo p5.GasInfo, result *p5.Result, anteEvents []p10.Event, err error)
func (*BaseApp) runMsgs(ctx p5.Context, msgs []p5.Msg, msgsV2 []p14.Message, mode execMode) (*p5.Result, error)
func (*BaseApp) PrepareProposalVerifyTx(tx p5.Tx) ([]byte, error)
func (*BaseApp) ProcessProposalVerifyTx(txBz []byte) (p5.Tx, error)
func (*BaseApp) TxDecode(txBytes []byte) (p5.Tx, error)
func (*BaseApp) TxEncode(tx p5.Tx) ([]byte, error)
func (*BaseApp) StreamingManager() p3.StreamingManager
func (*BaseApp) Close() error
func (*BaseApp) GetBaseApp() *BaseApp
func (*BaseApp) ExecuteGenesisTx(tx []byte) error
func (*BaseApp) RegisterGRPCServer(server p15.Server)
func (*BaseApp) RegisterGRPCServerWithSkipCheckHeader(server p15.Server, skipCheckHeader bool)
func (*BaseApp) SetName(name string)
func (*BaseApp) SetParamStore(ps ParamStore)
func (*BaseApp) SetVersion(v string)
func (*BaseApp) SetProtocolVersion(v uint64)
func (*BaseApp) SetDB(db p2.DB)
func (*BaseApp) SetCMS(cms p3.CommitMultiStore)
func (*BaseApp) SetInitChainer(initChainer p5.InitChainer)
func (*BaseApp) PreBlocker() p5.PreBlocker
func (*BaseApp) SetPreBlocker(preBlocker p5.PreBlocker)
func (*BaseApp) SetBeginBlocker(beginBlocker p5.BeginBlocker)
func (*BaseApp) SetEndBlocker(endBlocker p5.EndBlocker)
func (*BaseApp) SetPrepareCheckStater(prepareCheckStater p5.PrepareCheckStater)
func (*BaseApp) SetPrecommiter(precommiter p5.Precommiter)
func (*BaseApp) SetAnteHandler(ah p5.AnteHandler)
func (*BaseApp) SetPostHandler(ph p5.PostHandler)
func (*BaseApp) SetAddrPeerFilter(pf p5.PeerFilter)
func (*BaseApp) SetIDPeerFilter(pf p5.PeerFilter)
func (*BaseApp) SetFauxMerkleMode()
func (*BaseApp) SetNotSigverifyTx()
func (*BaseApp) SetCommitMultiStoreTracer(w p16.Writer)
func (*BaseApp) SetStoreLoader(loader StoreLoader)
func (*BaseApp) SetSnapshot(snapshotStore *p7.Store, opts p17.SnapshotOptions)
func (*BaseApp) SetInterfaceRegistry(registry p4.InterfaceRegistry)
func (*BaseApp) SetTxDecoder(txDecoder p5.TxDecoder)
func (*BaseApp) SetTxEncoder(txEncoder p5.TxEncoder)
func (*BaseApp) SetQueryMultiStore(ms p3.MultiStore)
func (*BaseApp) SetMempool(mempool p6.Mempool)
func (*BaseApp) SetProcessProposal(handler p5.ProcessProposalHandler)
func (*BaseApp) SetPrepareProposal(handler p5.PrepareProposalHandler)
func (*BaseApp) SetCheckTxHandler(handler p5.CheckTxHandler)
func (*BaseApp) SetExtendVoteHandler(handler p5.ExtendVoteHandler)
func (*BaseApp) SetVerifyVoteExtensionHandler(handler p5.VerifyVoteExtensionHandler)
func (*BaseApp) SetStoreMetrics(gatherer p18.StoreMetrics)
func (*BaseApp) SetStreamingManager(manager p3.StreamingManager)
func (*BaseApp) SetDisableBlockGasMeter(disableBlockGasMeter bool)
func (*BaseApp) SetMsgServiceRouter(msgServiceRouter *MsgServiceRouter)
func (*BaseApp) SetGRPCQueryRouter(grpcQueryRouter *GRPCQueryRouter)
func (*BaseApp) RegisterStreamingServices(appOpts p19.AppOptions, keys map[string]*p3.KVStoreKey) error
func (*BaseApp) registerStreamingPlugin(appOpts p19.AppOptions, keys map[string]*p3.KVStoreKey, streamingPlugin any) error
func (*BaseApp) registerABCIListenerPlugin(appOpts p19.AppOptions, keys map[string]*p3.KVStoreKey, abciListener p3.ABCIListener)
func (*BaseApp) SimCheck(txEncoder p5.TxEncoder, tx p5.Tx) (p5.GasInfo, *p5.Result, error)
func (*BaseApp) Simulate(txBytes []byte) (p5.GasInfo, *p5.Result, error)
func (*BaseApp) SimDeliver(txEncoder p5.TxEncoder, tx p5.Tx) (p5.GasInfo, *p5.Result, error)
func (*BaseApp) SimTxFinalizeBlock(txEncoder p5.TxEncoder, tx p5.Tx) (p5.GasInfo, *p5.Result, error)
func (*BaseApp) SimWriteState()
func (*BaseApp) NewContextLegacy(isCheckTx bool, header p13.Header) p5.Context
func (*BaseApp) NewContext(isCheckTx bool) p5.Context
func (*BaseApp) NewUncachedContext(isCheckTx bool, header p13.Header) p5.Context
func (*BaseApp) GetContextForFinalizeBlock(txBytes []byte) p5.Context
func (*BaseApp) GetContextForCheckTx(txBytes []byte) p5.Context

type CircuitBreaker interface {
	IsAllowed(ctx p11.Context, typeURL string) (bool, error)
}
type DefaultProposalHandler struct {
	mempool          p6.Mempool
	txVerifier       ProposalTxVerifier
	txSelector       TxSelector
	signerExtAdapter p6.SignerExtractionAdapter
}

func (*DefaultProposalHandler) SetTxSelector(ts TxSelector)
func (*DefaultProposalHandler) SetSignerExtractionAdapter(signerExtAdapter p6.SignerExtractionAdapter)
func (*DefaultProposalHandler) PrepareProposalHandler() p5.PrepareProposalHandler
func (*DefaultProposalHandler) ProcessProposalHandler() p5.ProcessProposalHandler
func DefaultStoreLoader(ms p3.CommitMultiStore) error
func DisableBlockGasMeter() func(*BaseApp)

type GRPCQueryHandler = func(ctx p5.Context, req *p10.RequestQuery) (*p10.ResponseQuery, error)
type GRPCQueryRouter struct {
	routes         map[string]GRPCQueryHandler
	hybridHandlers map[string][]func(ctx p11.Context, req p20.MessageV1, resp p20.MessageV1) error
	binaryCodec    p8.BinaryCodec
	cdc            p21.Codec
	serviceData    []serviceData
}

func (*GRPCQueryRouter) Route(path string) GRPCQueryHandler
func (*GRPCQueryRouter) RegisterService(sd *p22.ServiceDesc, handler any)
func (*GRPCQueryRouter) registerABCIQueryHandler(sd *p22.ServiceDesc, method p22.MethodDesc, handler any) error
func (*GRPCQueryRouter) HybridHandlerByRequestName(name string) []func(ctx p11.Context, req p20.MessageV1, resp p20.MessageV1) error
func (*GRPCQueryRouter) registerHybridHandler(sd *p22.ServiceDesc, method p22.MethodDesc, handler any) error
func (*GRPCQueryRouter) SetInterfaceRegistry(interfaceRegistry p4.InterfaceRegistry)

type GasTx interface{ GetGas() uint64 }

func GetConsensusParams(ctx p5.Context, paramStore LegacyParamStore) *p13.ConsensusParams

type LegacyParamStore interface {
	Get(ctx p5.Context, key []byte, ptr any)
	Has(ctx p5.Context, key []byte) bool
}
type MessageRouter interface {
	Handler(msg p5.Msg) MsgServiceHandler
	HandlerByTypeURL(typeURL string) MsgServiceHandler
}

func MigrateParams(ctx p5.Context, lps LegacyParamStore, ps ParamStore) error

type MsgServiceHandler = func(ctx p5.Context, req p5.Msg) (*p5.Result, error)
type MsgServiceRouter struct {
	interfaceRegistry p4.InterfaceRegistry
	routes            map[string]MsgServiceHandler
	hybridHandlers    map[string]func(ctx p11.Context, req p20.MessageV1, resp p20.MessageV1) error
	circuitBreaker    CircuitBreaker
}

func (*MsgServiceRouter) SetCircuit(cb CircuitBreaker)
func (*MsgServiceRouter) Handler(msg p5.Msg) MsgServiceHandler
func (*MsgServiceRouter) HandlerByTypeURL(typeURL string) MsgServiceHandler
func (*MsgServiceRouter) RegisterService(sd *p22.ServiceDesc, handler any)
func (*MsgServiceRouter) HybridHandlerByMsgName(msgName string) func(ctx p11.Context, req p20.MessageV1, resp p20.MessageV1) error
func (*MsgServiceRouter) registerHybridHandler(sd *p22.ServiceDesc, method p22.MethodDesc, handler any) error
func (*MsgServiceRouter) registerMsgServiceHandler(sd *p22.ServiceDesc, method p22.MethodDesc, handler any) error
func (*MsgServiceRouter) SetInterfaceRegistry(interfaceRegistry p4.InterfaceRegistry)
func NewBaseApp(name string, logger p1.Logger, db p2.DB, txDecoder p5.TxDecoder, options ...func(*BaseApp)) *BaseApp
func NewBlockInfo(misbehavior []p10.Misbehavior, validatorsHash []byte, proposerAddress []byte, lastCommit p10.CommitInfo) p23.BlockInfo
func NewDefaultProposalHandler(mp p6.Mempool, txVerifier ProposalTxVerifier) *DefaultProposalHandler
func NewDefaultTxSelector() TxSelector
func NewGRPCQueryRouter() *GRPCQueryRouter
func NewMsgServiceRouter() *MsgServiceRouter
func NewQueryServerTestHelper(ctx p5.Context, interfaceRegistry p4.InterfaceRegistry) *QueryServiceTestHelper
func NoOpExtendVote() p5.ExtendVoteHandler
func NoOpPrepareProposal() p5.PrepareProposalHandler
func NoOpProcessProposal() p5.ProcessProposalHandler
func NoOpVerifyVoteExtensionHandler() p5.VerifyVoteExtensionHandler

type ParamStore interface {
	Get(ctx p11.Context) (p13.ConsensusParams, error)
	Has(ctx p11.Context) (bool, error)
	Set(ctx p11.Context, cp p13.ConsensusParams) error
}

var ParamStoreKeyBlockParams []byte
var ParamStoreKeyEvidenceParams []byte
var ParamStoreKeyValidatorParams []byte

const Paramspace = "baseapp"

type ProposalTxVerifier interface {
	PrepareProposalVerifyTx(tx p5.Tx) ([]byte, error)
	ProcessProposalVerifyTx(txBz []byte) (p5.Tx, error)
	TxDecode(txBz []byte) (p5.Tx, error)
	TxEncode(tx p5.Tx) ([]byte, error)
}

const QueryPathApp = "app"
const QueryPathBroadcastTx = "/cosmos.tx.v1beta1.Service/BroadcastTx"
const QueryPathCustom = "custom"
const QueryPathP2P = "p2p"
const QueryPathStore = "store"

type QueryServiceTestHelper struct {
	*GRPCQueryRouter
	Ctx p5.Context
}

func (*QueryServiceTestHelper) Invoke(_ p11.Context, method string, args any, reply any, _ ...p22.CallOption) error
func (*QueryServiceTestHelper) NewStream(p11.Context, *p22.StreamDesc, string, ...p22.CallOption) (p22.ClientStream, error)

type RecoveryHandler func(recoveryObj any) error

func SetChainID(chainID string) func(*BaseApp)
func SetHaltHeight(blockHeight uint64) func(*BaseApp)
func SetHaltTime(haltTime uint64) func(*BaseApp)
func SetIAVLCacheSize(size int) func(*BaseApp)
func SetIAVLDisableFastNode(disable bool) func(*BaseApp)
func SetIAVLSyncPruning(syncPruning bool) func(*BaseApp)
func SetIndexEvents(ie []string) func(*BaseApp)
func SetInterBlockCache(cache p3.MultiStorePersistentCache) func(*BaseApp)
func SetMempool(mempool p6.Mempool) func(*BaseApp)
func SetMinGasPrices(gasPricesStr string) func(*BaseApp)
func SetMinRetainBlocks(minRetainBlocks uint64) func(*BaseApp)
func SetOptimisticExecution(opts ...func(*p9.OptimisticExecution)) func(*BaseApp)
func SetPruning(opts p24.PruningOptions) func(*BaseApp)
func SetQueryGasLimit(queryGasLimit uint64) func(*BaseApp)
func SetSnapshot(snapshotStore *p7.Store, opts p17.SnapshotOptions) func(*BaseApp)
func SetStoreLoader(loader StoreLoader) func(*BaseApp)
func SetTrace(trace bool) func(*BaseApp)
func SplitABCIQueryPath(requestPath string) (path []string)

type StoreLoader func(ms p3.CommitMultiStore) error

const StreamingABCIKeysTomlKey = "keys"
const StreamingABCIPluginTomlKey = "plugin"
const StreamingABCIStopNodeOnErrTomlKey = "stop-node-on-err"
const StreamingABCITomlKey = "abci"
const StreamingTomlKey = "streaming"

type TxSelector interface {
	Clear()
	SelectTxForProposal(ctx p11.Context, maxTxBytes uint64, maxBlockGas uint64, memTx p5.Tx, txBz []byte) bool
	SelectedTxs(ctx p11.Context) [][]byte
}

func ValidateBlockParams(i any) error
func ValidateEvidenceParams(i any) error
func ValidateValidatorParams(i any) error
func ValidateVoteExtensions(ctx p5.Context, valStore ValidatorStore, _ int64, _ string, extCommit p10.ExtendedCommitInfo) error

type ValidatorStore interface {
	GetPubKeyByConsAddr(p11.Context, p5.ConsAddress) (p25.PublicKey, error)
}
type execMode uint8
type recoveryMiddleware func(recoveryObj any) (recoveryMiddleware, error)
type serviceData struct {
	serviceDesc *p22.ServiceDesc
	handler     any
}
type state struct {
	ms  p3.CacheMultiStore
	mtx p0.RWMutex
	ctx p5.Context
}

func (*state) CacheMultiStore() p3.CacheMultiStore
func (*state) SetContext(ctx p5.Context)
func (*state) Context() p5.Context
