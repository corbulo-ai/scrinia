// Declarations of github.com/cometbft/cometbft/rpc/core/types at v0.38.23 (declarations only, no body).

package coretypes

import (
	p2 "encoding/json"
	p3 "github.com/cometbft/cometbft/abci/types"
	p7 "github.com/cometbft/cometbft/crypto"
	p5 "github.com/cometbft/cometbft/libs/bytes"
	p1 "github.com/cometbft/cometbft/p2p"
	p4 "github.com/cometbft/cometbft/proto/tendermint/types"
	p0 "github.com/cometbft/cometbft/types"
	p6 "time"
)

func NewResultCommit(header *p0.Header, commit *p0.Commit, canonical bool) *ResultCommit

type Peer struct {
	NodeInfo         p1.DefaultNodeInfo  "json:\"node_info\""
	IsOutbound       bool                "json:\"is_outbound\""
	ConnectionStatus p1.ConnectionStatus "json:\"connection_status\""
	RemoteIP         string              "json:\"remote_ip\""
}
type PeerStateInfo struct {
	NodeAddress string        "json:\"node_address\""
	PeerState   p2.RawMessage "json:\"peer_state\""
}
type ResultABCIInfo struct {
	Response p3.ResponseInfo "json:\"response\""
}
type ResultABCIQuery struct {
	Response p3.ResponseQuery "json:\"response\""
}
type ResultBlock struct {
	BlockID p0.BlockID "json:\"block_id\""
	Block   *p0.Block  "json:\"block\""
}
type ResultBlockResults struct {
	Height                int64                "json:\"height\""
	TxsResults            []*p3.ExecTxResult   "json:\"txs_results\""
	FinalizeBlockEvents   []p3.Event           "json:\"finalize_block_events\""
	ValidatorUpdates      []p3.ValidatorUpdate "json:\"validator_updates\""
	ConsensusParamUpdates *p4.ConsensusParams  "json:\"consensus_param_updates\""
	AppHash               []byte               "json:\"app_hash\""
}
type ResultBlockSearch struct {
	Blocks     []*ResultBlock "json:\"blocks\""
	TotalCount int            "json:\"total_count\""
}
type ResultBlockchainInfo struct {
	LastHeight int64           "json:\"last_height\""
	BlockMetas []*p0.BlockMeta "json:\"block_metas\""
}
type ResultBroadcastEvidence struct {
	Hash []byte "json:\"hash\""
}
type ResultBroadcastTx struct {
	Code      uint32      "json:\"code\""
	Data      p5.HexBytes "json:\"data\""
	Log       string      "json:\"log\""
	Codespace string      "json:\"codespace\""
	Hash      p5.HexBytes "json:\"hash\""
}
type ResultBroadcastTxCommit struct {
	CheckTx  p3.ResponseCheckTx "json:\"check_tx\""
	TxResult p3.ExecTxResult    "json:\"tx_result\""
	Hash     p5.HexBytes        "json:\"hash\""
	Height   int64              "json:\"height\""
}
type ResultCheckTx struct{ p3.ResponseCheckTx }
type ResultCommit struct {
	p0.SignedHeader "json:\"signed_header\""
	CanonicalCommit bool "json:\"canonical\""
}
type ResultConsensusParams struct {
	BlockHeight     int64              "json:\"block_height\""
	ConsensusParams p0.ConsensusParams "json:\"consensus_params\""
}
type ResultConsensusState struct {
	RoundState p2.RawMessage "json:\"round_state\""
}
type ResultDialPeers struct {
	Log string "json:\"log\""
}
type ResultDialSeeds struct {
	Log string "json:\"log\""
}
type ResultDumpConsensusState struct {
	RoundState p2.RawMessage   "json:\"round_state\""
	Peers      []PeerStateInfo "json:\"peers\""
}
type ResultEvent struct {
	Query  string              "json:\"query\""
	Data   p0.TMEventData      "json:\"data\""
	Events map[string][]string "json:\"events\""
}
type ResultGenesis struct {
	Genesis *p0.GenesisDoc "json:\"genesis\""
}
type ResultGenesisChunk struct {
	ChunkNumber int    "json:\"chunk\""
	TotalChunks int    "json:\"total\""
	Data        string "json:\"data\""
}
type ResultHeader struct {
	Header *p0.Header "json:\"header\""
}
type ResultHealth struct{}
type ResultNetInfo struct {
	Listening bool     "json:\"listening\""
	Listeners []string "json:\"listeners\""
	NPeers    int      "json:\"n_peers\""
	Peers     []Peer   "json:\"peers\""
}
type ResultStatus struct {
	NodeInfo      p1.DefaultNodeInfo "json:\"node_info\""
	SyncInfo      SyncInfo           "json:\"sync_info\""
	ValidatorInfo ValidatorInfo      "json:\"validator_info\""
}

func (*ResultStatus) TxIndexEnabled() bool

type ResultSubscribe struct{}
type ResultTx struct {
	Hash     p5.HexBytes     "json:\"hash\""
	Height   int64           "json:\"height\""
	Index    uint32          "json:\"index\""
	TxResult p3.ExecTxResult "json:\"tx_result\""
	Tx       p0.Tx           "json:\"tx\""
	Proof    p0.TxProof      "json:\"proof,omitempty\""
}
type ResultTxSearch struct {
	Txs        []*ResultTx "json:\"txs\""
	TotalCount int         "json:\"total_count\""
}
type ResultUnconfirmedTxs struct {
	Count      int     "json:\"n_txs\""
	Total      int     "json:\"total\""
	TotalBytes int64   "json:\"total_bytes\""
	Txs        []p0.Tx "json:\"txs\""
}
type ResultUnsafeFlushMempool struct{}
type ResultUnsafeProfile struct{}
type ResultUnsubscribe struct{}
type ResultValidators struct {
	BlockHeight int64           "json:\"block_height\""
	Validators  []*p0.Validator "json:\"validators\""
	Count       int             "json:\"count\""
	Total       int             "json:\"total\""
}
type SyncInfo struct {
	LatestBlockHash     p5.HexBytes "json:\"latest_block_hash\""
	LatestAppHash       p5.HexBytes "json:\"latest_app_hash\""
	LatestBlockHeight   int64       "json:\"latest_block_height\""
	LatestBlockTime     p6.Time     "json:\"latest_block_time\""
	EarliestBlockHash   p5.HexBytes "json:\"earliest_block_hash\""
	EarliestAppHash     p5.HexBytes "json:\"earliest_app_hash\""
	EarliestBlockHeight int64       "json:\"earliest_block_height\""
	EarliestBlockTime   p6.Time     "json:\"earliest_block_time\""
	CatchingUp          bool        "json:\"catching_up\""
}
type ValidatorInfo struct {
	Address     p5.HexBytes "json:\"address\""
	PubKey      p7.PubKey   "json:\"pub_key\""
	VotingPower int64       "json:\"voting_power\""
}
