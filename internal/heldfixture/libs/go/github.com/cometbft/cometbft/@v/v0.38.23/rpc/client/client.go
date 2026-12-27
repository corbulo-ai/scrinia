// Declarations of github.com/cometbft/cometbft/rpc/client at v0.38.23 (declarations only, no body).

package client

import (
	p0 "context"
	p2 "github.com/cometbft/cometbft/libs/bytes"
	p4 "github.com/cometbft/cometbft/libs/service"
	p1 "github.com/cometbft/cometbft/rpc/core/types"
	p3 "github.com/cometbft/cometbft/types"
	p5 "time"
)

type ABCIClient interface {
	ABCIInfo(p0.Context) (*p1.ResultABCIInfo, error)
	ABCIQuery(ctx p0.Context, path string, data p2.HexBytes) (*p1.ResultABCIQuery, error)
	ABCIQueryWithOptions(ctx p0.Context, path string, data p2.HexBytes, opts ABCIQueryOptions) (*p1.ResultABCIQuery, error)
	BroadcastTxAsync(p0.Context, p3.Tx) (*p1.ResultBroadcastTx, error)
	BroadcastTxCommit(p0.Context, p3.Tx) (*p1.ResultBroadcastTxCommit, error)
	BroadcastTxSync(p0.Context, p3.Tx) (*p1.ResultBroadcastTx, error)
}
type ABCIQueryOptions struct {
	Height int64
	Prove  bool
}
type Client interface {
	p4.Service
	ABCIClient
	EventsClient
	HistoryClient
	NetworkClient
	SignClient
	StatusClient
	EvidenceClient
	MempoolClient
}

var DefaultABCIQueryOptions ABCIQueryOptions

func DefaultWaitStrategy(delta int64) (abort error)

type EventsClient interface {
	Subscribe(ctx p0.Context, subscriber string, query string, outCapacity ...int) (out <-chan p1.ResultEvent, err error)
	Unsubscribe(ctx p0.Context, subscriber string, query string) error
	UnsubscribeAll(ctx p0.Context, subscriber string) error
}
type EvidenceClient interface {
	BroadcastEvidence(p0.Context, p3.Evidence) (*p1.ResultBroadcastEvidence, error)
}
type HistoryClient interface {
	BlockchainInfo(ctx p0.Context, minHeight int64, maxHeight int64) (*p1.ResultBlockchainInfo, error)
	Genesis(p0.Context) (*p1.ResultGenesis, error)
	GenesisChunked(p0.Context, uint) (*p1.ResultGenesisChunk, error)
}
type MempoolClient interface {
	CheckTx(p0.Context, p3.Tx) (*p1.ResultCheckTx, error)
	NumUnconfirmedTxs(p0.Context) (*p1.ResultUnconfirmedTxs, error)
	UnconfirmedTxs(ctx p0.Context, limit *int) (*p1.ResultUnconfirmedTxs, error)
}
type NetworkClient interface {
	ConsensusParams(ctx p0.Context, height *int64) (*p1.ResultConsensusParams, error)
	ConsensusState(p0.Context) (*p1.ResultConsensusState, error)
	DumpConsensusState(p0.Context) (*p1.ResultDumpConsensusState, error)
	Health(p0.Context) (*p1.ResultHealth, error)
	NetInfo(p0.Context) (*p1.ResultNetInfo, error)
}
type RemoteClient interface {
	Remote() string
	Client
}
type SignClient interface {
	Block(ctx p0.Context, height *int64) (*p1.ResultBlock, error)
	BlockByHash(ctx p0.Context, hash []byte) (*p1.ResultBlock, error)
	BlockResults(ctx p0.Context, height *int64) (*p1.ResultBlockResults, error)
	BlockSearch(ctx p0.Context, query string, page *int, perPage *int, orderBy string) (*p1.ResultBlockSearch, error)
	Commit(ctx p0.Context, height *int64) (*p1.ResultCommit, error)
	Header(ctx p0.Context, height *int64) (*p1.ResultHeader, error)
	HeaderByHash(ctx p0.Context, hash p2.HexBytes) (*p1.ResultHeader, error)
	Tx(ctx p0.Context, hash []byte, prove bool) (*p1.ResultTx, error)
	TxSearch(ctx p0.Context, query string, prove bool, page *int, perPage *int, orderBy string) (*p1.ResultTxSearch, error)
	Validators(ctx p0.Context, height *int64, page *int, perPage *int) (*p1.ResultValidators, error)
}
type StatusClient interface {
	Status(p0.Context) (*p1.ResultStatus, error)
}

func WaitForHeight(c StatusClient, h int64, waiter Waiter) error
func WaitForOneEvent(c EventsClient, evtTyp string, timeout p5.Duration) (p3.TMEventData, error)

type Waiter func(delta int64) (abort error)
