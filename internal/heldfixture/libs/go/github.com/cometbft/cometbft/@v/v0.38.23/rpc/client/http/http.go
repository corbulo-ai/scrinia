// Declarations of github.com/cometbft/cometbft/rpc/client/http at v0.38.23 (declarations only, no body).

package http

import (
	p1 "context"
	p8 "github.com/cometbft/cometbft/libs/bytes"
	p2 "github.com/cometbft/cometbft/libs/log"
	p4 "github.com/cometbft/cometbft/libs/service"
	p5 "github.com/cometbft/cometbft/libs/sync"
	p9 "github.com/cometbft/cometbft/rpc/client"
	p6 "github.com/cometbft/cometbft/rpc/core/types"
	p0 "github.com/cometbft/cometbft/rpc/jsonrpc/client"
	p10 "github.com/cometbft/cometbft/types"
	p3 "net/http"
	p7 "time"
)

type BatchHTTP struct {
	rpcBatch *p0.RequestBatch
	*baseRPCClient
}

func (*BatchHTTP) Send(ctx p1.Context) ([]interface{}, error)
func (*BatchHTTP) Clear() int
func (*BatchHTTP) Count() int

type HTTP struct {
	remote string
	rpc    *p0.Client
	*baseRPCClient
	*WSEvents
}

func (*HTTP) SetLogger(l p2.Logger)
func (*HTTP) Remote() string
func (*HTTP) NewBatch() *BatchHTTP
func New(remote string, wsEndpoint string) (*HTTP, error)
func NewWithClient(remote string, wsEndpoint string, client *p3.Client) (*HTTP, error)
func NewWithTimeout(remote string, wsEndpoint string, timeout uint) (*HTTP, error)

type WSEvents struct {
	p4.BaseService
	remote        string
	endpoint      string
	ws            *p0.WSClient
	mtx           p5.RWMutex
	subscriptions map[string]chan p6.ResultEvent
}

func (*WSEvents) OnStart() error
func (*WSEvents) OnStop()
func (*WSEvents) Subscribe(ctx p1.Context, _ string, query string, outCapacity ...int) (out <-chan p6.ResultEvent, err error)
func (*WSEvents) Unsubscribe(ctx p1.Context, _ string, query string) error
func (*WSEvents) UnsubscribeAll(ctx p1.Context, _ string) error
func (*WSEvents) redoSubscriptionsAfter(d p7.Duration)
func (*WSEvents) eventListener()

type baseRPCClient struct{ caller p0.Caller }

func (*baseRPCClient) Status(ctx p1.Context) (*p6.ResultStatus, error)
func (*baseRPCClient) ABCIInfo(ctx p1.Context) (*p6.ResultABCIInfo, error)
func (*baseRPCClient) ABCIQuery(ctx p1.Context, path string, data p8.HexBytes) (*p6.ResultABCIQuery, error)
func (*baseRPCClient) ABCIQueryWithOptions(ctx p1.Context, path string, data p8.HexBytes, opts p9.ABCIQueryOptions) (*p6.ResultABCIQuery, error)
func (*baseRPCClient) BroadcastTxCommit(ctx p1.Context, tx p10.Tx) (*p6.ResultBroadcastTxCommit, error)
func (*baseRPCClient) BroadcastTxAsync(ctx p1.Context, tx p10.Tx) (*p6.ResultBroadcastTx, error)
func (*baseRPCClient) BroadcastTxSync(ctx p1.Context, tx p10.Tx) (*p6.ResultBroadcastTx, error)
func (*baseRPCClient) broadcastTX(ctx p1.Context, route string, tx p10.Tx) (*p6.ResultBroadcastTx, error)
func (*baseRPCClient) UnconfirmedTxs(ctx p1.Context, limit *int) (*p6.ResultUnconfirmedTxs, error)
func (*baseRPCClient) NumUnconfirmedTxs(ctx p1.Context) (*p6.ResultUnconfirmedTxs, error)
func (*baseRPCClient) CheckTx(ctx p1.Context, tx p10.Tx) (*p6.ResultCheckTx, error)
func (*baseRPCClient) NetInfo(ctx p1.Context) (*p6.ResultNetInfo, error)
func (*baseRPCClient) DumpConsensusState(ctx p1.Context) (*p6.ResultDumpConsensusState, error)
func (*baseRPCClient) ConsensusState(ctx p1.Context) (*p6.ResultConsensusState, error)
func (*baseRPCClient) ConsensusParams(ctx p1.Context, height *int64) (*p6.ResultConsensusParams, error)
func (*baseRPCClient) Health(ctx p1.Context) (*p6.ResultHealth, error)
func (*baseRPCClient) BlockchainInfo(ctx p1.Context, minHeight int64, maxHeight int64) (*p6.ResultBlockchainInfo, error)
func (*baseRPCClient) Genesis(ctx p1.Context) (*p6.ResultGenesis, error)
func (*baseRPCClient) GenesisChunked(ctx p1.Context, id uint) (*p6.ResultGenesisChunk, error)
func (*baseRPCClient) Block(ctx p1.Context, height *int64) (*p6.ResultBlock, error)
func (*baseRPCClient) BlockByHash(ctx p1.Context, hash []byte) (*p6.ResultBlock, error)
func (*baseRPCClient) BlockResults(ctx p1.Context, height *int64) (*p6.ResultBlockResults, error)
func (*baseRPCClient) Header(ctx p1.Context, height *int64) (*p6.ResultHeader, error)
func (*baseRPCClient) HeaderByHash(ctx p1.Context, hash p8.HexBytes) (*p6.ResultHeader, error)
func (*baseRPCClient) Commit(ctx p1.Context, height *int64) (*p6.ResultCommit, error)
func (*baseRPCClient) Tx(ctx p1.Context, hash []byte, prove bool) (*p6.ResultTx, error)
func (*baseRPCClient) TxSearch(ctx p1.Context, query string, prove bool, page *int, perPage *int, orderBy string) (*p6.ResultTxSearch, error)
func (*baseRPCClient) BlockSearch(ctx p1.Context, query string, page *int, perPage *int, orderBy string) (*p6.ResultBlockSearch, error)
func (*baseRPCClient) Validators(ctx p1.Context, height *int64, page *int, perPage *int) (*p6.ResultValidators, error)
func (*baseRPCClient) BroadcastEvidence(ctx p1.Context, ev p10.Evidence) (*p6.ResultBroadcastEvidence, error)
