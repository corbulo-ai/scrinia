// Declarations of github.com/cometbft/cometbft/abci/types at v0.38.23 (declarations only, no body).

package types

import (
	p0 "context"
	p7 "github.com/cometbft/cometbft/proto/tendermint/crypto"
	p3 "github.com/cometbft/cometbft/proto/tendermint/types"
	p5 "github.com/cosmos/gogoproto/grpc"
	p2 "github.com/cosmos/gogoproto/proto"
	p1 "google.golang.org/grpc"
	p6 "io"
	p4 "time"
)

type ABCIClient interface {
	ApplySnapshotChunk(ctx p0.Context, in *RequestApplySnapshotChunk, opts ...p1.CallOption) (*ResponseApplySnapshotChunk, error)
	CheckTx(ctx p0.Context, in *RequestCheckTx, opts ...p1.CallOption) (*ResponseCheckTx, error)
	Commit(ctx p0.Context, in *RequestCommit, opts ...p1.CallOption) (*ResponseCommit, error)
	Echo(ctx p0.Context, in *RequestEcho, opts ...p1.CallOption) (*ResponseEcho, error)
	ExtendVote(ctx p0.Context, in *RequestExtendVote, opts ...p1.CallOption) (*ResponseExtendVote, error)
	FinalizeBlock(ctx p0.Context, in *RequestFinalizeBlock, opts ...p1.CallOption) (*ResponseFinalizeBlock, error)
	Flush(ctx p0.Context, in *RequestFlush, opts ...p1.CallOption) (*ResponseFlush, error)
	Info(ctx p0.Context, in *RequestInfo, opts ...p1.CallOption) (*ResponseInfo, error)
	InitChain(ctx p0.Context, in *RequestInitChain, opts ...p1.CallOption) (*ResponseInitChain, error)
	ListSnapshots(ctx p0.Context, in *RequestListSnapshots, opts ...p1.CallOption) (*ResponseListSnapshots, error)
	LoadSnapshotChunk(ctx p0.Context, in *RequestLoadSnapshotChunk, opts ...p1.CallOption) (*ResponseLoadSnapshotChunk, error)
	OfferSnapshot(ctx p0.Context, in *RequestOfferSnapshot, opts ...p1.CallOption) (*ResponseOfferSnapshot, error)
	PrepareProposal(ctx p0.Context, in *RequestPrepareProposal, opts ...p1.CallOption) (*ResponsePrepareProposal, error)
	ProcessProposal(ctx p0.Context, in *RequestProcessProposal, opts ...p1.CallOption) (*ResponseProcessProposal, error)
	Query(ctx p0.Context, in *RequestQuery, opts ...p1.CallOption) (*ResponseQuery, error)
	VerifyVoteExtension(ctx p0.Context, in *RequestVerifyVoteExtension, opts ...p1.CallOption) (*ResponseVerifyVoteExtension, error)
}
type ABCIServer interface {
	ApplySnapshotChunk(p0.Context, *RequestApplySnapshotChunk) (*ResponseApplySnapshotChunk, error)
	CheckTx(p0.Context, *RequestCheckTx) (*ResponseCheckTx, error)
	Commit(p0.Context, *RequestCommit) (*ResponseCommit, error)
	Echo(p0.Context, *RequestEcho) (*ResponseEcho, error)
	ExtendVote(p0.Context, *RequestExtendVote) (*ResponseExtendVote, error)
	FinalizeBlock(p0.Context, *RequestFinalizeBlock) (*ResponseFinalizeBlock, error)
	Flush(p0.Context, *RequestFlush) (*ResponseFlush, error)
	Info(p0.Context, *RequestInfo) (*ResponseInfo, error)
	InitChain(p0.Context, *RequestInitChain) (*ResponseInitChain, error)
	ListSnapshots(p0.Context, *RequestListSnapshots) (*ResponseListSnapshots, error)
	LoadSnapshotChunk(p0.Context, *RequestLoadSnapshotChunk) (*ResponseLoadSnapshotChunk, error)
	OfferSnapshot(p0.Context, *RequestOfferSnapshot) (*ResponseOfferSnapshot, error)
	PrepareProposal(p0.Context, *RequestPrepareProposal) (*ResponsePrepareProposal, error)
	ProcessProposal(p0.Context, *RequestProcessProposal) (*ResponseProcessProposal, error)
	Query(p0.Context, *RequestQuery) (*ResponseQuery, error)
	VerifyVoteExtension(p0.Context, *RequestVerifyVoteExtension) (*ResponseVerifyVoteExtension, error)
}

var ABCI_serviceDesc p1.ServiceDesc

type Application interface {
	ApplySnapshotChunk(p0.Context, *RequestApplySnapshotChunk) (*ResponseApplySnapshotChunk, error)
	CheckTx(p0.Context, *RequestCheckTx) (*ResponseCheckTx, error)
	Commit(p0.Context, *RequestCommit) (*ResponseCommit, error)
	ExtendVote(p0.Context, *RequestExtendVote) (*ResponseExtendVote, error)
	FinalizeBlock(p0.Context, *RequestFinalizeBlock) (*ResponseFinalizeBlock, error)
	Info(p0.Context, *RequestInfo) (*ResponseInfo, error)
	InitChain(p0.Context, *RequestInitChain) (*ResponseInitChain, error)
	ListSnapshots(p0.Context, *RequestListSnapshots) (*ResponseListSnapshots, error)
	LoadSnapshotChunk(p0.Context, *RequestLoadSnapshotChunk) (*ResponseLoadSnapshotChunk, error)
	OfferSnapshot(p0.Context, *RequestOfferSnapshot) (*ResponseOfferSnapshot, error)
	PrepareProposal(p0.Context, *RequestPrepareProposal) (*ResponsePrepareProposal, error)
	ProcessProposal(p0.Context, *RequestProcessProposal) (*ResponseProcessProposal, error)
	Query(p0.Context, *RequestQuery) (*ResponseQuery, error)
	VerifyVoteExtension(p0.Context, *RequestVerifyVoteExtension) (*ResponseVerifyVoteExtension, error)
}
type BaseApplication struct{}

func (BaseApplication) Info(p0.Context, *RequestInfo) (*ResponseInfo, error)
func (BaseApplication) CheckTx(p0.Context, *RequestCheckTx) (*ResponseCheckTx, error)
func (BaseApplication) Commit(p0.Context, *RequestCommit) (*ResponseCommit, error)
func (BaseApplication) Query(p0.Context, *RequestQuery) (*ResponseQuery, error)
func (BaseApplication) InitChain(p0.Context, *RequestInitChain) (*ResponseInitChain, error)
func (BaseApplication) ListSnapshots(p0.Context, *RequestListSnapshots) (*ResponseListSnapshots, error)
func (BaseApplication) OfferSnapshot(p0.Context, *RequestOfferSnapshot) (*ResponseOfferSnapshot, error)
func (BaseApplication) LoadSnapshotChunk(p0.Context, *RequestLoadSnapshotChunk) (*ResponseLoadSnapshotChunk, error)
func (BaseApplication) ApplySnapshotChunk(p0.Context, *RequestApplySnapshotChunk) (*ResponseApplySnapshotChunk, error)
func (BaseApplication) PrepareProposal(_ p0.Context, req *RequestPrepareProposal) (*ResponsePrepareProposal, error)
func (BaseApplication) ProcessProposal(p0.Context, *RequestProcessProposal) (*ResponseProcessProposal, error)
func (BaseApplication) ExtendVote(p0.Context, *RequestExtendVote) (*ResponseExtendVote, error)
func (BaseApplication) VerifyVoteExtension(p0.Context, *RequestVerifyVoteExtension) (*ResponseVerifyVoteExtension, error)
func (BaseApplication) FinalizeBlock(_ p0.Context, req *RequestFinalizeBlock) (*ResponseFinalizeBlock, error)

type CheckTxType int32

func (CheckTxType) String() string
func (CheckTxType) EnumDescriptor() ([]byte, []int)

const CheckTxType_New CheckTxType = 0
const CheckTxType_Recheck CheckTxType = 1

var CheckTxType_name map[int32]string
var CheckTxType_value map[string]int32

const CodeTypeOK uint32 = 0

type CommitInfo struct {
	Round int32      "protobuf:\"varint,1,opt,name=round,proto3\" json:\"round,omitempty\""
	Votes []VoteInfo "protobuf:\"bytes,2,rep,name=votes,proto3\" json:\"votes\""
}

func (*CommitInfo) Reset()
func (*CommitInfo) String() string
func (*CommitInfo) ProtoMessage()
func (*CommitInfo) Descriptor() ([]byte, []int)
func (*CommitInfo) XXX_Unmarshal(b []byte) error
func (*CommitInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*CommitInfo) XXX_Merge(src p2.Message)
func (*CommitInfo) XXX_Size() int
func (*CommitInfo) XXX_DiscardUnknown()
func (*CommitInfo) GetRound() int32
func (*CommitInfo) GetVotes() []VoteInfo
func (*CommitInfo) Marshal() (dAtA []byte, err error)
func (*CommitInfo) MarshalTo(dAtA []byte) (int, error)
func (*CommitInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*CommitInfo) Size() (n int)
func (*CommitInfo) Unmarshal(dAtA []byte) error
func Ed25519ValidatorUpdate(pk []byte, power int64) ValidatorUpdate

var ErrIntOverflowTypes error
var ErrInvalidLengthTypes error
var ErrUnexpectedEndOfGroupTypes error

type Event struct {
	Type       string           "protobuf:\"bytes,1,opt,name=type,proto3\" json:\"type,omitempty\""
	Attributes []EventAttribute "protobuf:\"bytes,2,rep,name=attributes,proto3\" json:\"attributes,omitempty\""
}

func (*Event) Reset()
func (*Event) String() string
func (*Event) ProtoMessage()
func (*Event) Descriptor() ([]byte, []int)
func (*Event) XXX_Unmarshal(b []byte) error
func (*Event) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Event) XXX_Merge(src p2.Message)
func (*Event) XXX_Size() int
func (*Event) XXX_DiscardUnknown()
func (*Event) GetType() string
func (*Event) GetAttributes() []EventAttribute
func (*Event) Marshal() (dAtA []byte, err error)
func (*Event) MarshalTo(dAtA []byte) (int, error)
func (*Event) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Event) Size() (n int)
func (*Event) Unmarshal(dAtA []byte) error

type EventAttribute struct {
	Key   string "protobuf:\"bytes,1,opt,name=key,proto3\" json:\"key,omitempty\""
	Value string "protobuf:\"bytes,2,opt,name=value,proto3\" json:\"value,omitempty\""
	Index bool   "protobuf:\"varint,3,opt,name=index,proto3\" json:\"index,omitempty\""
}

func (*EventAttribute) MarshalJSON() ([]byte, error)
func (*EventAttribute) UnmarshalJSON(b []byte) error
func (*EventAttribute) Reset()
func (*EventAttribute) String() string
func (*EventAttribute) ProtoMessage()
func (*EventAttribute) Descriptor() ([]byte, []int)
func (*EventAttribute) XXX_Unmarshal(b []byte) error
func (*EventAttribute) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*EventAttribute) XXX_Merge(src p2.Message)
func (*EventAttribute) XXX_Size() int
func (*EventAttribute) XXX_DiscardUnknown()
func (*EventAttribute) GetKey() string
func (*EventAttribute) GetValue() string
func (*EventAttribute) GetIndex() bool
func (*EventAttribute) Marshal() (dAtA []byte, err error)
func (*EventAttribute) MarshalTo(dAtA []byte) (int, error)
func (*EventAttribute) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*EventAttribute) Size() (n int)
func (*EventAttribute) Unmarshal(dAtA []byte) error

type ExecTxResult struct {
	Code      uint32  "protobuf:\"varint,1,opt,name=code,proto3\" json:\"code,omitempty\""
	Data      []byte  "protobuf:\"bytes,2,opt,name=data,proto3\" json:\"data,omitempty\""
	Log       string  "protobuf:\"bytes,3,opt,name=log,proto3\" json:\"log,omitempty\""
	Info      string  "protobuf:\"bytes,4,opt,name=info,proto3\" json:\"info,omitempty\""
	GasWanted int64   "protobuf:\"varint,5,opt,name=gas_wanted,proto3\" json:\"gas_wanted,omitempty\""
	GasUsed   int64   "protobuf:\"varint,6,opt,name=gas_used,proto3\" json:\"gas_used,omitempty\""
	Events    []Event "protobuf:\"bytes,7,rep,name=events,proto3\" json:\"events,omitempty\""
	Codespace string  "protobuf:\"bytes,8,opt,name=codespace,proto3\" json:\"codespace,omitempty\""
}

func (ExecTxResult) IsOK() bool
func (ExecTxResult) IsErr() bool
func (*ExecTxResult) MarshalJSON() ([]byte, error)
func (*ExecTxResult) UnmarshalJSON(b []byte) error
func (*ExecTxResult) Reset()
func (*ExecTxResult) String() string
func (*ExecTxResult) ProtoMessage()
func (*ExecTxResult) Descriptor() ([]byte, []int)
func (*ExecTxResult) XXX_Unmarshal(b []byte) error
func (*ExecTxResult) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ExecTxResult) XXX_Merge(src p2.Message)
func (*ExecTxResult) XXX_Size() int
func (*ExecTxResult) XXX_DiscardUnknown()
func (*ExecTxResult) GetCode() uint32
func (*ExecTxResult) GetData() []byte
func (*ExecTxResult) GetLog() string
func (*ExecTxResult) GetInfo() string
func (*ExecTxResult) GetGasWanted() int64
func (*ExecTxResult) GetGasUsed() int64
func (*ExecTxResult) GetEvents() []Event
func (*ExecTxResult) GetCodespace() string
func (*ExecTxResult) Marshal() (dAtA []byte, err error)
func (*ExecTxResult) MarshalTo(dAtA []byte) (int, error)
func (*ExecTxResult) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ExecTxResult) Size() (n int)
func (*ExecTxResult) Unmarshal(dAtA []byte) error

type ExtendedCommitInfo struct {
	Round int32              "protobuf:\"varint,1,opt,name=round,proto3\" json:\"round,omitempty\""
	Votes []ExtendedVoteInfo "protobuf:\"bytes,2,rep,name=votes,proto3\" json:\"votes\""
}

func (*ExtendedCommitInfo) Reset()
func (*ExtendedCommitInfo) String() string
func (*ExtendedCommitInfo) ProtoMessage()
func (*ExtendedCommitInfo) Descriptor() ([]byte, []int)
func (*ExtendedCommitInfo) XXX_Unmarshal(b []byte) error
func (*ExtendedCommitInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ExtendedCommitInfo) XXX_Merge(src p2.Message)
func (*ExtendedCommitInfo) XXX_Size() int
func (*ExtendedCommitInfo) XXX_DiscardUnknown()
func (*ExtendedCommitInfo) GetRound() int32
func (*ExtendedCommitInfo) GetVotes() []ExtendedVoteInfo
func (*ExtendedCommitInfo) Marshal() (dAtA []byte, err error)
func (*ExtendedCommitInfo) MarshalTo(dAtA []byte) (int, error)
func (*ExtendedCommitInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ExtendedCommitInfo) Size() (n int)
func (*ExtendedCommitInfo) Unmarshal(dAtA []byte) error

type ExtendedVoteInfo struct {
	Validator          Validator      "protobuf:\"bytes,1,opt,name=validator,proto3\" json:\"validator\""
	VoteExtension      []byte         "protobuf:\"bytes,3,opt,name=vote_extension,json=voteExtension,proto3\" json:\"vote_extension,omitempty\""
	ExtensionSignature []byte         "protobuf:\"bytes,4,opt,name=extension_signature,json=extensionSignature,proto3\" json:\"extension_signature,omitempty\""
	BlockIdFlag        p3.BlockIDFlag "protobuf:\"varint,5,opt,name=block_id_flag,json=blockIdFlag,proto3,enum=tendermint.types.BlockIDFlag\" json:\"block_id_flag,omitempty\""
}

func (*ExtendedVoteInfo) Reset()
func (*ExtendedVoteInfo) String() string
func (*ExtendedVoteInfo) ProtoMessage()
func (*ExtendedVoteInfo) Descriptor() ([]byte, []int)
func (*ExtendedVoteInfo) XXX_Unmarshal(b []byte) error
func (*ExtendedVoteInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ExtendedVoteInfo) XXX_Merge(src p2.Message)
func (*ExtendedVoteInfo) XXX_Size() int
func (*ExtendedVoteInfo) XXX_DiscardUnknown()
func (*ExtendedVoteInfo) GetValidator() Validator
func (*ExtendedVoteInfo) GetVoteExtension() []byte
func (*ExtendedVoteInfo) GetExtensionSignature() []byte
func (*ExtendedVoteInfo) GetBlockIdFlag() p3.BlockIDFlag
func (*ExtendedVoteInfo) Marshal() (dAtA []byte, err error)
func (*ExtendedVoteInfo) MarshalTo(dAtA []byte) (int, error)
func (*ExtendedVoteInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ExtendedVoteInfo) Size() (n int)
func (*ExtendedVoteInfo) Unmarshal(dAtA []byte) error
func MarshalTxResults(r []*ExecTxResult) ([][]byte, error)

type Misbehavior struct {
	Type             MisbehaviorType "protobuf:\"varint,1,opt,name=type,proto3,enum=tendermint.abci.MisbehaviorType\" json:\"type,omitempty\""
	Validator        Validator       "protobuf:\"bytes,2,opt,name=validator,proto3\" json:\"validator\""
	Height           int64           "protobuf:\"varint,3,opt,name=height,proto3\" json:\"height,omitempty\""
	Time             p4.Time         "protobuf:\"bytes,4,opt,name=time,proto3,stdtime\" json:\"time\""
	TotalVotingPower int64           "protobuf:\"varint,5,opt,name=total_voting_power,json=totalVotingPower,proto3\" json:\"total_voting_power,omitempty\""
}

func (*Misbehavior) Reset()
func (*Misbehavior) String() string
func (*Misbehavior) ProtoMessage()
func (*Misbehavior) Descriptor() ([]byte, []int)
func (*Misbehavior) XXX_Unmarshal(b []byte) error
func (*Misbehavior) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Misbehavior) XXX_Merge(src p2.Message)
func (*Misbehavior) XXX_Size() int
func (*Misbehavior) XXX_DiscardUnknown()
func (*Misbehavior) GetType() MisbehaviorType
func (*Misbehavior) GetValidator() Validator
func (*Misbehavior) GetHeight() int64
func (*Misbehavior) GetTime() p4.Time
func (*Misbehavior) GetTotalVotingPower() int64
func (*Misbehavior) Marshal() (dAtA []byte, err error)
func (*Misbehavior) MarshalTo(dAtA []byte) (int, error)
func (*Misbehavior) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Misbehavior) Size() (n int)
func (*Misbehavior) Unmarshal(dAtA []byte) error

type MisbehaviorType int32

func (MisbehaviorType) String() string
func (MisbehaviorType) EnumDescriptor() ([]byte, []int)

const MisbehaviorType_DUPLICATE_VOTE MisbehaviorType = 1
const MisbehaviorType_LIGHT_CLIENT_ATTACK MisbehaviorType = 2
const MisbehaviorType_UNKNOWN MisbehaviorType = 0

var MisbehaviorType_name map[int32]string
var MisbehaviorType_value map[string]int32

func NewABCIClient(cc p5.ClientConn) ABCIClient
func NewBaseApplication() *BaseApplication
func ReadMessage(r p6.Reader, msg p2.Message) error
func RegisterABCIServer(s p5.Server, srv ABCIServer)

type Request struct {
	Value isRequest_Value "protobuf_oneof:\"value\""
}

func (*Request) Reset()
func (*Request) String() string
func (*Request) ProtoMessage()
func (*Request) Descriptor() ([]byte, []int)
func (*Request) XXX_Unmarshal(b []byte) error
func (*Request) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Request) XXX_Merge(src p2.Message)
func (*Request) XXX_Size() int
func (*Request) XXX_DiscardUnknown()
func (*Request) GetValue() isRequest_Value
func (*Request) GetEcho() *RequestEcho
func (*Request) GetFlush() *RequestFlush
func (*Request) GetInfo() *RequestInfo
func (*Request) GetInitChain() *RequestInitChain
func (*Request) GetQuery() *RequestQuery
func (*Request) GetCheckTx() *RequestCheckTx
func (*Request) GetCommit() *RequestCommit
func (*Request) GetListSnapshots() *RequestListSnapshots
func (*Request) GetOfferSnapshot() *RequestOfferSnapshot
func (*Request) GetLoadSnapshotChunk() *RequestLoadSnapshotChunk
func (*Request) GetApplySnapshotChunk() *RequestApplySnapshotChunk
func (*Request) GetPrepareProposal() *RequestPrepareProposal
func (*Request) GetProcessProposal() *RequestProcessProposal
func (*Request) GetExtendVote() *RequestExtendVote
func (*Request) GetVerifyVoteExtension() *RequestVerifyVoteExtension
func (*Request) GetFinalizeBlock() *RequestFinalizeBlock
func (*Request) XXX_OneofWrappers() []interface{}
func (*Request) Marshal() (dAtA []byte, err error)
func (*Request) MarshalTo(dAtA []byte) (int, error)
func (*Request) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request) Size() (n int)
func (*Request) Unmarshal(dAtA []byte) error

type RequestApplySnapshotChunk struct {
	Index  uint32 "protobuf:\"varint,1,opt,name=index,proto3\" json:\"index,omitempty\""
	Chunk  []byte "protobuf:\"bytes,2,opt,name=chunk,proto3\" json:\"chunk,omitempty\""
	Sender string "protobuf:\"bytes,3,opt,name=sender,proto3\" json:\"sender,omitempty\""
}

func (*RequestApplySnapshotChunk) Reset()
func (*RequestApplySnapshotChunk) String() string
func (*RequestApplySnapshotChunk) ProtoMessage()
func (*RequestApplySnapshotChunk) Descriptor() ([]byte, []int)
func (*RequestApplySnapshotChunk) XXX_Unmarshal(b []byte) error
func (*RequestApplySnapshotChunk) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestApplySnapshotChunk) XXX_Merge(src p2.Message)
func (*RequestApplySnapshotChunk) XXX_Size() int
func (*RequestApplySnapshotChunk) XXX_DiscardUnknown()
func (*RequestApplySnapshotChunk) GetIndex() uint32
func (*RequestApplySnapshotChunk) GetChunk() []byte
func (*RequestApplySnapshotChunk) GetSender() string
func (*RequestApplySnapshotChunk) Marshal() (dAtA []byte, err error)
func (*RequestApplySnapshotChunk) MarshalTo(dAtA []byte) (int, error)
func (*RequestApplySnapshotChunk) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestApplySnapshotChunk) Size() (n int)
func (*RequestApplySnapshotChunk) Unmarshal(dAtA []byte) error

type RequestCheckTx struct {
	Tx   []byte      "protobuf:\"bytes,1,opt,name=tx,proto3\" json:\"tx,omitempty\""
	Type CheckTxType "protobuf:\"varint,2,opt,name=type,proto3,enum=tendermint.abci.CheckTxType\" json:\"type,omitempty\""
}

func (*RequestCheckTx) Reset()
func (*RequestCheckTx) String() string
func (*RequestCheckTx) ProtoMessage()
func (*RequestCheckTx) Descriptor() ([]byte, []int)
func (*RequestCheckTx) XXX_Unmarshal(b []byte) error
func (*RequestCheckTx) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestCheckTx) XXX_Merge(src p2.Message)
func (*RequestCheckTx) XXX_Size() int
func (*RequestCheckTx) XXX_DiscardUnknown()
func (*RequestCheckTx) GetTx() []byte
func (*RequestCheckTx) GetType() CheckTxType
func (*RequestCheckTx) Marshal() (dAtA []byte, err error)
func (*RequestCheckTx) MarshalTo(dAtA []byte) (int, error)
func (*RequestCheckTx) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestCheckTx) Size() (n int)
func (*RequestCheckTx) Unmarshal(dAtA []byte) error

type RequestCommit struct{}

func (*RequestCommit) Reset()
func (*RequestCommit) String() string
func (*RequestCommit) ProtoMessage()
func (*RequestCommit) Descriptor() ([]byte, []int)
func (*RequestCommit) XXX_Unmarshal(b []byte) error
func (*RequestCommit) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestCommit) XXX_Merge(src p2.Message)
func (*RequestCommit) XXX_Size() int
func (*RequestCommit) XXX_DiscardUnknown()
func (*RequestCommit) Marshal() (dAtA []byte, err error)
func (*RequestCommit) MarshalTo(dAtA []byte) (int, error)
func (*RequestCommit) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestCommit) Size() (n int)
func (*RequestCommit) Unmarshal(dAtA []byte) error

type RequestEcho struct {
	Message string "protobuf:\"bytes,1,opt,name=message,proto3\" json:\"message,omitempty\""
}

func (*RequestEcho) Reset()
func (*RequestEcho) String() string
func (*RequestEcho) ProtoMessage()
func (*RequestEcho) Descriptor() ([]byte, []int)
func (*RequestEcho) XXX_Unmarshal(b []byte) error
func (*RequestEcho) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestEcho) XXX_Merge(src p2.Message)
func (*RequestEcho) XXX_Size() int
func (*RequestEcho) XXX_DiscardUnknown()
func (*RequestEcho) GetMessage() string
func (*RequestEcho) Marshal() (dAtA []byte, err error)
func (*RequestEcho) MarshalTo(dAtA []byte) (int, error)
func (*RequestEcho) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestEcho) Size() (n int)
func (*RequestEcho) Unmarshal(dAtA []byte) error

type RequestExtendVote struct {
	Hash               []byte        "protobuf:\"bytes,1,opt,name=hash,proto3\" json:\"hash,omitempty\""
	Height             int64         "protobuf:\"varint,2,opt,name=height,proto3\" json:\"height,omitempty\""
	Time               p4.Time       "protobuf:\"bytes,3,opt,name=time,proto3,stdtime\" json:\"time\""
	Txs                [][]byte      "protobuf:\"bytes,4,rep,name=txs,proto3\" json:\"txs,omitempty\""
	ProposedLastCommit CommitInfo    "protobuf:\"bytes,5,opt,name=proposed_last_commit,json=proposedLastCommit,proto3\" json:\"proposed_last_commit\""
	Misbehavior        []Misbehavior "protobuf:\"bytes,6,rep,name=misbehavior,proto3\" json:\"misbehavior\""
	NextValidatorsHash []byte        "protobuf:\"bytes,7,opt,name=next_validators_hash,json=nextValidatorsHash,proto3\" json:\"next_validators_hash,omitempty\""
	ProposerAddress    []byte        "protobuf:\"bytes,8,opt,name=proposer_address,json=proposerAddress,proto3\" json:\"proposer_address,omitempty\""
}

func (*RequestExtendVote) Reset()
func (*RequestExtendVote) String() string
func (*RequestExtendVote) ProtoMessage()
func (*RequestExtendVote) Descriptor() ([]byte, []int)
func (*RequestExtendVote) XXX_Unmarshal(b []byte) error
func (*RequestExtendVote) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestExtendVote) XXX_Merge(src p2.Message)
func (*RequestExtendVote) XXX_Size() int
func (*RequestExtendVote) XXX_DiscardUnknown()
func (*RequestExtendVote) GetHash() []byte
func (*RequestExtendVote) GetHeight() int64
func (*RequestExtendVote) GetTime() p4.Time
func (*RequestExtendVote) GetTxs() [][]byte
func (*RequestExtendVote) GetProposedLastCommit() CommitInfo
func (*RequestExtendVote) GetMisbehavior() []Misbehavior
func (*RequestExtendVote) GetNextValidatorsHash() []byte
func (*RequestExtendVote) GetProposerAddress() []byte
func (*RequestExtendVote) Marshal() (dAtA []byte, err error)
func (*RequestExtendVote) MarshalTo(dAtA []byte) (int, error)
func (*RequestExtendVote) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestExtendVote) Size() (n int)
func (*RequestExtendVote) Unmarshal(dAtA []byte) error

type RequestFinalizeBlock struct {
	Txs                [][]byte      "protobuf:\"bytes,1,rep,name=txs,proto3\" json:\"txs,omitempty\""
	DecidedLastCommit  CommitInfo    "protobuf:\"bytes,2,opt,name=decided_last_commit,json=decidedLastCommit,proto3\" json:\"decided_last_commit\""
	Misbehavior        []Misbehavior "protobuf:\"bytes,3,rep,name=misbehavior,proto3\" json:\"misbehavior\""
	Hash               []byte        "protobuf:\"bytes,4,opt,name=hash,proto3\" json:\"hash,omitempty\""
	Height             int64         "protobuf:\"varint,5,opt,name=height,proto3\" json:\"height,omitempty\""
	Time               p4.Time       "protobuf:\"bytes,6,opt,name=time,proto3,stdtime\" json:\"time\""
	NextValidatorsHash []byte        "protobuf:\"bytes,7,opt,name=next_validators_hash,json=nextValidatorsHash,proto3\" json:\"next_validators_hash,omitempty\""
	ProposerAddress    []byte        "protobuf:\"bytes,8,opt,name=proposer_address,json=proposerAddress,proto3\" json:\"proposer_address,omitempty\""
}

func (*RequestFinalizeBlock) Reset()
func (*RequestFinalizeBlock) String() string
func (*RequestFinalizeBlock) ProtoMessage()
func (*RequestFinalizeBlock) Descriptor() ([]byte, []int)
func (*RequestFinalizeBlock) XXX_Unmarshal(b []byte) error
func (*RequestFinalizeBlock) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestFinalizeBlock) XXX_Merge(src p2.Message)
func (*RequestFinalizeBlock) XXX_Size() int
func (*RequestFinalizeBlock) XXX_DiscardUnknown()
func (*RequestFinalizeBlock) GetTxs() [][]byte
func (*RequestFinalizeBlock) GetDecidedLastCommit() CommitInfo
func (*RequestFinalizeBlock) GetMisbehavior() []Misbehavior
func (*RequestFinalizeBlock) GetHash() []byte
func (*RequestFinalizeBlock) GetHeight() int64
func (*RequestFinalizeBlock) GetTime() p4.Time
func (*RequestFinalizeBlock) GetNextValidatorsHash() []byte
func (*RequestFinalizeBlock) GetProposerAddress() []byte
func (*RequestFinalizeBlock) Marshal() (dAtA []byte, err error)
func (*RequestFinalizeBlock) MarshalTo(dAtA []byte) (int, error)
func (*RequestFinalizeBlock) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestFinalizeBlock) Size() (n int)
func (*RequestFinalizeBlock) Unmarshal(dAtA []byte) error

type RequestFlush struct{}

func (*RequestFlush) Reset()
func (*RequestFlush) String() string
func (*RequestFlush) ProtoMessage()
func (*RequestFlush) Descriptor() ([]byte, []int)
func (*RequestFlush) XXX_Unmarshal(b []byte) error
func (*RequestFlush) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestFlush) XXX_Merge(src p2.Message)
func (*RequestFlush) XXX_Size() int
func (*RequestFlush) XXX_DiscardUnknown()
func (*RequestFlush) Marshal() (dAtA []byte, err error)
func (*RequestFlush) MarshalTo(dAtA []byte) (int, error)
func (*RequestFlush) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestFlush) Size() (n int)
func (*RequestFlush) Unmarshal(dAtA []byte) error

type RequestInfo struct {
	Version      string "protobuf:\"bytes,1,opt,name=version,proto3\" json:\"version,omitempty\""
	BlockVersion uint64 "protobuf:\"varint,2,opt,name=block_version,json=blockVersion,proto3\" json:\"block_version,omitempty\""
	P2PVersion   uint64 "protobuf:\"varint,3,opt,name=p2p_version,json=p2pVersion,proto3\" json:\"p2p_version,omitempty\""
	AbciVersion  string "protobuf:\"bytes,4,opt,name=abci_version,json=abciVersion,proto3\" json:\"abci_version,omitempty\""
}

func (*RequestInfo) Reset()
func (*RequestInfo) String() string
func (*RequestInfo) ProtoMessage()
func (*RequestInfo) Descriptor() ([]byte, []int)
func (*RequestInfo) XXX_Unmarshal(b []byte) error
func (*RequestInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestInfo) XXX_Merge(src p2.Message)
func (*RequestInfo) XXX_Size() int
func (*RequestInfo) XXX_DiscardUnknown()
func (*RequestInfo) GetVersion() string
func (*RequestInfo) GetBlockVersion() uint64
func (*RequestInfo) GetP2PVersion() uint64
func (*RequestInfo) GetAbciVersion() string
func (*RequestInfo) Marshal() (dAtA []byte, err error)
func (*RequestInfo) MarshalTo(dAtA []byte) (int, error)
func (*RequestInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestInfo) Size() (n int)
func (*RequestInfo) Unmarshal(dAtA []byte) error

type RequestInitChain struct {
	Time            p4.Time             "protobuf:\"bytes,1,opt,name=time,proto3,stdtime\" json:\"time\""
	ChainId         string              "protobuf:\"bytes,2,opt,name=chain_id,json=chainId,proto3\" json:\"chain_id,omitempty\""
	ConsensusParams *p3.ConsensusParams "protobuf:\"bytes,3,opt,name=consensus_params,json=consensusParams,proto3\" json:\"consensus_params,omitempty\""
	Validators      []ValidatorUpdate   "protobuf:\"bytes,4,rep,name=validators,proto3\" json:\"validators\""
	AppStateBytes   []byte              "protobuf:\"bytes,5,opt,name=app_state_bytes,json=appStateBytes,proto3\" json:\"app_state_bytes,omitempty\""
	InitialHeight   int64               "protobuf:\"varint,6,opt,name=initial_height,json=initialHeight,proto3\" json:\"initial_height,omitempty\""
}

func (*RequestInitChain) Reset()
func (*RequestInitChain) String() string
func (*RequestInitChain) ProtoMessage()
func (*RequestInitChain) Descriptor() ([]byte, []int)
func (*RequestInitChain) XXX_Unmarshal(b []byte) error
func (*RequestInitChain) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestInitChain) XXX_Merge(src p2.Message)
func (*RequestInitChain) XXX_Size() int
func (*RequestInitChain) XXX_DiscardUnknown()
func (*RequestInitChain) GetTime() p4.Time
func (*RequestInitChain) GetChainId() string
func (*RequestInitChain) GetConsensusParams() *p3.ConsensusParams
func (*RequestInitChain) GetValidators() []ValidatorUpdate
func (*RequestInitChain) GetAppStateBytes() []byte
func (*RequestInitChain) GetInitialHeight() int64
func (*RequestInitChain) Marshal() (dAtA []byte, err error)
func (*RequestInitChain) MarshalTo(dAtA []byte) (int, error)
func (*RequestInitChain) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestInitChain) Size() (n int)
func (*RequestInitChain) Unmarshal(dAtA []byte) error

type RequestListSnapshots struct{}

func (*RequestListSnapshots) Reset()
func (*RequestListSnapshots) String() string
func (*RequestListSnapshots) ProtoMessage()
func (*RequestListSnapshots) Descriptor() ([]byte, []int)
func (*RequestListSnapshots) XXX_Unmarshal(b []byte) error
func (*RequestListSnapshots) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestListSnapshots) XXX_Merge(src p2.Message)
func (*RequestListSnapshots) XXX_Size() int
func (*RequestListSnapshots) XXX_DiscardUnknown()
func (*RequestListSnapshots) Marshal() (dAtA []byte, err error)
func (*RequestListSnapshots) MarshalTo(dAtA []byte) (int, error)
func (*RequestListSnapshots) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestListSnapshots) Size() (n int)
func (*RequestListSnapshots) Unmarshal(dAtA []byte) error

type RequestLoadSnapshotChunk struct {
	Height uint64 "protobuf:\"varint,1,opt,name=height,proto3\" json:\"height,omitempty\""
	Format uint32 "protobuf:\"varint,2,opt,name=format,proto3\" json:\"format,omitempty\""
	Chunk  uint32 "protobuf:\"varint,3,opt,name=chunk,proto3\" json:\"chunk,omitempty\""
}

func (*RequestLoadSnapshotChunk) Reset()
func (*RequestLoadSnapshotChunk) String() string
func (*RequestLoadSnapshotChunk) ProtoMessage()
func (*RequestLoadSnapshotChunk) Descriptor() ([]byte, []int)
func (*RequestLoadSnapshotChunk) XXX_Unmarshal(b []byte) error
func (*RequestLoadSnapshotChunk) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestLoadSnapshotChunk) XXX_Merge(src p2.Message)
func (*RequestLoadSnapshotChunk) XXX_Size() int
func (*RequestLoadSnapshotChunk) XXX_DiscardUnknown()
func (*RequestLoadSnapshotChunk) GetHeight() uint64
func (*RequestLoadSnapshotChunk) GetFormat() uint32
func (*RequestLoadSnapshotChunk) GetChunk() uint32
func (*RequestLoadSnapshotChunk) Marshal() (dAtA []byte, err error)
func (*RequestLoadSnapshotChunk) MarshalTo(dAtA []byte) (int, error)
func (*RequestLoadSnapshotChunk) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestLoadSnapshotChunk) Size() (n int)
func (*RequestLoadSnapshotChunk) Unmarshal(dAtA []byte) error

type RequestOfferSnapshot struct {
	Snapshot *Snapshot "protobuf:\"bytes,1,opt,name=snapshot,proto3\" json:\"snapshot,omitempty\""
	AppHash  []byte    "protobuf:\"bytes,2,opt,name=app_hash,json=appHash,proto3\" json:\"app_hash,omitempty\""
}

func (*RequestOfferSnapshot) Reset()
func (*RequestOfferSnapshot) String() string
func (*RequestOfferSnapshot) ProtoMessage()
func (*RequestOfferSnapshot) Descriptor() ([]byte, []int)
func (*RequestOfferSnapshot) XXX_Unmarshal(b []byte) error
func (*RequestOfferSnapshot) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestOfferSnapshot) XXX_Merge(src p2.Message)
func (*RequestOfferSnapshot) XXX_Size() int
func (*RequestOfferSnapshot) XXX_DiscardUnknown()
func (*RequestOfferSnapshot) GetSnapshot() *Snapshot
func (*RequestOfferSnapshot) GetAppHash() []byte
func (*RequestOfferSnapshot) Marshal() (dAtA []byte, err error)
func (*RequestOfferSnapshot) MarshalTo(dAtA []byte) (int, error)
func (*RequestOfferSnapshot) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestOfferSnapshot) Size() (n int)
func (*RequestOfferSnapshot) Unmarshal(dAtA []byte) error

type RequestPrepareProposal struct {
	MaxTxBytes         int64              "protobuf:\"varint,1,opt,name=max_tx_bytes,json=maxTxBytes,proto3\" json:\"max_tx_bytes,omitempty\""
	Txs                [][]byte           "protobuf:\"bytes,2,rep,name=txs,proto3\" json:\"txs,omitempty\""
	LocalLastCommit    ExtendedCommitInfo "protobuf:\"bytes,3,opt,name=local_last_commit,json=localLastCommit,proto3\" json:\"local_last_commit\""
	Misbehavior        []Misbehavior      "protobuf:\"bytes,4,rep,name=misbehavior,proto3\" json:\"misbehavior\""
	Height             int64              "protobuf:\"varint,5,opt,name=height,proto3\" json:\"height,omitempty\""
	Time               p4.Time            "protobuf:\"bytes,6,opt,name=time,proto3,stdtime\" json:\"time\""
	NextValidatorsHash []byte             "protobuf:\"bytes,7,opt,name=next_validators_hash,json=nextValidatorsHash,proto3\" json:\"next_validators_hash,omitempty\""
	ProposerAddress    []byte             "protobuf:\"bytes,8,opt,name=proposer_address,json=proposerAddress,proto3\" json:\"proposer_address,omitempty\""
}

func (*RequestPrepareProposal) Reset()
func (*RequestPrepareProposal) String() string
func (*RequestPrepareProposal) ProtoMessage()
func (*RequestPrepareProposal) Descriptor() ([]byte, []int)
func (*RequestPrepareProposal) XXX_Unmarshal(b []byte) error
func (*RequestPrepareProposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestPrepareProposal) XXX_Merge(src p2.Message)
func (*RequestPrepareProposal) XXX_Size() int
func (*RequestPrepareProposal) XXX_DiscardUnknown()
func (*RequestPrepareProposal) GetMaxTxBytes() int64
func (*RequestPrepareProposal) GetTxs() [][]byte
func (*RequestPrepareProposal) GetLocalLastCommit() ExtendedCommitInfo
func (*RequestPrepareProposal) GetMisbehavior() []Misbehavior
func (*RequestPrepareProposal) GetHeight() int64
func (*RequestPrepareProposal) GetTime() p4.Time
func (*RequestPrepareProposal) GetNextValidatorsHash() []byte
func (*RequestPrepareProposal) GetProposerAddress() []byte
func (*RequestPrepareProposal) Marshal() (dAtA []byte, err error)
func (*RequestPrepareProposal) MarshalTo(dAtA []byte) (int, error)
func (*RequestPrepareProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestPrepareProposal) Size() (n int)
func (*RequestPrepareProposal) Unmarshal(dAtA []byte) error

type RequestProcessProposal struct {
	Txs                [][]byte      "protobuf:\"bytes,1,rep,name=txs,proto3\" json:\"txs,omitempty\""
	ProposedLastCommit CommitInfo    "protobuf:\"bytes,2,opt,name=proposed_last_commit,json=proposedLastCommit,proto3\" json:\"proposed_last_commit\""
	Misbehavior        []Misbehavior "protobuf:\"bytes,3,rep,name=misbehavior,proto3\" json:\"misbehavior\""
	Hash               []byte        "protobuf:\"bytes,4,opt,name=hash,proto3\" json:\"hash,omitempty\""
	Height             int64         "protobuf:\"varint,5,opt,name=height,proto3\" json:\"height,omitempty\""
	Time               p4.Time       "protobuf:\"bytes,6,opt,name=time,proto3,stdtime\" json:\"time\""
	NextValidatorsHash []byte        "protobuf:\"bytes,7,opt,name=next_validators_hash,json=nextValidatorsHash,proto3\" json:\"next_validators_hash,omitempty\""
	ProposerAddress    []byte        "protobuf:\"bytes,8,opt,name=proposer_address,json=proposerAddress,proto3\" json:\"proposer_address,omitempty\""
}

func (*RequestProcessProposal) Reset()
func (*RequestProcessProposal) String() string
func (*RequestProcessProposal) ProtoMessage()
func (*RequestProcessProposal) Descriptor() ([]byte, []int)
func (*RequestProcessProposal) XXX_Unmarshal(b []byte) error
func (*RequestProcessProposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestProcessProposal) XXX_Merge(src p2.Message)
func (*RequestProcessProposal) XXX_Size() int
func (*RequestProcessProposal) XXX_DiscardUnknown()
func (*RequestProcessProposal) GetTxs() [][]byte
func (*RequestProcessProposal) GetProposedLastCommit() CommitInfo
func (*RequestProcessProposal) GetMisbehavior() []Misbehavior
func (*RequestProcessProposal) GetHash() []byte
func (*RequestProcessProposal) GetHeight() int64
func (*RequestProcessProposal) GetTime() p4.Time
func (*RequestProcessProposal) GetNextValidatorsHash() []byte
func (*RequestProcessProposal) GetProposerAddress() []byte
func (*RequestProcessProposal) Marshal() (dAtA []byte, err error)
func (*RequestProcessProposal) MarshalTo(dAtA []byte) (int, error)
func (*RequestProcessProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestProcessProposal) Size() (n int)
func (*RequestProcessProposal) Unmarshal(dAtA []byte) error

type RequestQuery struct {
	Data   []byte "protobuf:\"bytes,1,opt,name=data,proto3\" json:\"data,omitempty\""
	Path   string "protobuf:\"bytes,2,opt,name=path,proto3\" json:\"path,omitempty\""
	Height int64  "protobuf:\"varint,3,opt,name=height,proto3\" json:\"height,omitempty\""
	Prove  bool   "protobuf:\"varint,4,opt,name=prove,proto3\" json:\"prove,omitempty\""
}

func (*RequestQuery) Reset()
func (*RequestQuery) String() string
func (*RequestQuery) ProtoMessage()
func (*RequestQuery) Descriptor() ([]byte, []int)
func (*RequestQuery) XXX_Unmarshal(b []byte) error
func (*RequestQuery) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestQuery) XXX_Merge(src p2.Message)
func (*RequestQuery) XXX_Size() int
func (*RequestQuery) XXX_DiscardUnknown()
func (*RequestQuery) GetData() []byte
func (*RequestQuery) GetPath() string
func (*RequestQuery) GetHeight() int64
func (*RequestQuery) GetProve() bool
func (*RequestQuery) Marshal() (dAtA []byte, err error)
func (*RequestQuery) MarshalTo(dAtA []byte) (int, error)
func (*RequestQuery) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestQuery) Size() (n int)
func (*RequestQuery) Unmarshal(dAtA []byte) error

type RequestVerifyVoteExtension struct {
	Hash             []byte "protobuf:\"bytes,1,opt,name=hash,proto3\" json:\"hash,omitempty\""
	ValidatorAddress []byte "protobuf:\"bytes,2,opt,name=validator_address,json=validatorAddress,proto3\" json:\"validator_address,omitempty\""
	Height           int64  "protobuf:\"varint,3,opt,name=height,proto3\" json:\"height,omitempty\""
	VoteExtension    []byte "protobuf:\"bytes,4,opt,name=vote_extension,json=voteExtension,proto3\" json:\"vote_extension,omitempty\""
}

func (*RequestVerifyVoteExtension) Reset()
func (*RequestVerifyVoteExtension) String() string
func (*RequestVerifyVoteExtension) ProtoMessage()
func (*RequestVerifyVoteExtension) Descriptor() ([]byte, []int)
func (*RequestVerifyVoteExtension) XXX_Unmarshal(b []byte) error
func (*RequestVerifyVoteExtension) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*RequestVerifyVoteExtension) XXX_Merge(src p2.Message)
func (*RequestVerifyVoteExtension) XXX_Size() int
func (*RequestVerifyVoteExtension) XXX_DiscardUnknown()
func (*RequestVerifyVoteExtension) GetHash() []byte
func (*RequestVerifyVoteExtension) GetValidatorAddress() []byte
func (*RequestVerifyVoteExtension) GetHeight() int64
func (*RequestVerifyVoteExtension) GetVoteExtension() []byte
func (*RequestVerifyVoteExtension) Marshal() (dAtA []byte, err error)
func (*RequestVerifyVoteExtension) MarshalTo(dAtA []byte) (int, error)
func (*RequestVerifyVoteExtension) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*RequestVerifyVoteExtension) Size() (n int)
func (*RequestVerifyVoteExtension) Unmarshal(dAtA []byte) error

type Request_ApplySnapshotChunk struct {
	ApplySnapshotChunk *RequestApplySnapshotChunk "protobuf:\"bytes,15,opt,name=apply_snapshot_chunk,json=applySnapshotChunk,proto3,oneof\" json:\"apply_snapshot_chunk,omitempty\""
}

func (*Request_ApplySnapshotChunk) isRequest_Value()
func (*Request_ApplySnapshotChunk) MarshalTo(dAtA []byte) (int, error)
func (*Request_ApplySnapshotChunk) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_ApplySnapshotChunk) Size() (n int)

type Request_CheckTx struct {
	CheckTx *RequestCheckTx "protobuf:\"bytes,8,opt,name=check_tx,json=checkTx,proto3,oneof\" json:\"check_tx,omitempty\""
}

func (*Request_CheckTx) isRequest_Value()
func (*Request_CheckTx) MarshalTo(dAtA []byte) (int, error)
func (*Request_CheckTx) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_CheckTx) Size() (n int)

type Request_Commit struct {
	Commit *RequestCommit "protobuf:\"bytes,11,opt,name=commit,proto3,oneof\" json:\"commit,omitempty\""
}

func (*Request_Commit) isRequest_Value()
func (*Request_Commit) MarshalTo(dAtA []byte) (int, error)
func (*Request_Commit) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_Commit) Size() (n int)

type Request_Echo struct {
	Echo *RequestEcho "protobuf:\"bytes,1,opt,name=echo,proto3,oneof\" json:\"echo,omitempty\""
}

func (*Request_Echo) isRequest_Value()
func (*Request_Echo) MarshalTo(dAtA []byte) (int, error)
func (*Request_Echo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_Echo) Size() (n int)

type Request_ExtendVote struct {
	ExtendVote *RequestExtendVote "protobuf:\"bytes,18,opt,name=extend_vote,json=extendVote,proto3,oneof\" json:\"extend_vote,omitempty\""
}

func (*Request_ExtendVote) isRequest_Value()
func (*Request_ExtendVote) MarshalTo(dAtA []byte) (int, error)
func (*Request_ExtendVote) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_ExtendVote) Size() (n int)

type Request_FinalizeBlock struct {
	FinalizeBlock *RequestFinalizeBlock "protobuf:\"bytes,20,opt,name=finalize_block,json=finalizeBlock,proto3,oneof\" json:\"finalize_block,omitempty\""
}

func (*Request_FinalizeBlock) isRequest_Value()
func (*Request_FinalizeBlock) MarshalTo(dAtA []byte) (int, error)
func (*Request_FinalizeBlock) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_FinalizeBlock) Size() (n int)

type Request_Flush struct {
	Flush *RequestFlush "protobuf:\"bytes,2,opt,name=flush,proto3,oneof\" json:\"flush,omitempty\""
}

func (*Request_Flush) isRequest_Value()
func (*Request_Flush) MarshalTo(dAtA []byte) (int, error)
func (*Request_Flush) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_Flush) Size() (n int)

type Request_Info struct {
	Info *RequestInfo "protobuf:\"bytes,3,opt,name=info,proto3,oneof\" json:\"info,omitempty\""
}

func (*Request_Info) isRequest_Value()
func (*Request_Info) MarshalTo(dAtA []byte) (int, error)
func (*Request_Info) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_Info) Size() (n int)

type Request_InitChain struct {
	InitChain *RequestInitChain "protobuf:\"bytes,5,opt,name=init_chain,json=initChain,proto3,oneof\" json:\"init_chain,omitempty\""
}

func (*Request_InitChain) isRequest_Value()
func (*Request_InitChain) MarshalTo(dAtA []byte) (int, error)
func (*Request_InitChain) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_InitChain) Size() (n int)

type Request_ListSnapshots struct {
	ListSnapshots *RequestListSnapshots "protobuf:\"bytes,12,opt,name=list_snapshots,json=listSnapshots,proto3,oneof\" json:\"list_snapshots,omitempty\""
}

func (*Request_ListSnapshots) isRequest_Value()
func (*Request_ListSnapshots) MarshalTo(dAtA []byte) (int, error)
func (*Request_ListSnapshots) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_ListSnapshots) Size() (n int)

type Request_LoadSnapshotChunk struct {
	LoadSnapshotChunk *RequestLoadSnapshotChunk "protobuf:\"bytes,14,opt,name=load_snapshot_chunk,json=loadSnapshotChunk,proto3,oneof\" json:\"load_snapshot_chunk,omitempty\""
}

func (*Request_LoadSnapshotChunk) isRequest_Value()
func (*Request_LoadSnapshotChunk) MarshalTo(dAtA []byte) (int, error)
func (*Request_LoadSnapshotChunk) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_LoadSnapshotChunk) Size() (n int)

type Request_OfferSnapshot struct {
	OfferSnapshot *RequestOfferSnapshot "protobuf:\"bytes,13,opt,name=offer_snapshot,json=offerSnapshot,proto3,oneof\" json:\"offer_snapshot,omitempty\""
}

func (*Request_OfferSnapshot) isRequest_Value()
func (*Request_OfferSnapshot) MarshalTo(dAtA []byte) (int, error)
func (*Request_OfferSnapshot) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_OfferSnapshot) Size() (n int)

type Request_PrepareProposal struct {
	PrepareProposal *RequestPrepareProposal "protobuf:\"bytes,16,opt,name=prepare_proposal,json=prepareProposal,proto3,oneof\" json:\"prepare_proposal,omitempty\""
}

func (*Request_PrepareProposal) isRequest_Value()
func (*Request_PrepareProposal) MarshalTo(dAtA []byte) (int, error)
func (*Request_PrepareProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_PrepareProposal) Size() (n int)

type Request_ProcessProposal struct {
	ProcessProposal *RequestProcessProposal "protobuf:\"bytes,17,opt,name=process_proposal,json=processProposal,proto3,oneof\" json:\"process_proposal,omitempty\""
}

func (*Request_ProcessProposal) isRequest_Value()
func (*Request_ProcessProposal) MarshalTo(dAtA []byte) (int, error)
func (*Request_ProcessProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_ProcessProposal) Size() (n int)

type Request_Query struct {
	Query *RequestQuery "protobuf:\"bytes,6,opt,name=query,proto3,oneof\" json:\"query,omitempty\""
}

func (*Request_Query) isRequest_Value()
func (*Request_Query) MarshalTo(dAtA []byte) (int, error)
func (*Request_Query) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_Query) Size() (n int)

type Request_VerifyVoteExtension struct {
	VerifyVoteExtension *RequestVerifyVoteExtension "protobuf:\"bytes,19,opt,name=verify_vote_extension,json=verifyVoteExtension,proto3,oneof\" json:\"verify_vote_extension,omitempty\""
}

func (*Request_VerifyVoteExtension) isRequest_Value()
func (*Request_VerifyVoteExtension) MarshalTo(dAtA []byte) (int, error)
func (*Request_VerifyVoteExtension) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Request_VerifyVoteExtension) Size() (n int)

type Response struct {
	Value isResponse_Value "protobuf_oneof:\"value\""
}

func (*Response) Reset()
func (*Response) String() string
func (*Response) ProtoMessage()
func (*Response) Descriptor() ([]byte, []int)
func (*Response) XXX_Unmarshal(b []byte) error
func (*Response) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Response) XXX_Merge(src p2.Message)
func (*Response) XXX_Size() int
func (*Response) XXX_DiscardUnknown()
func (*Response) GetValue() isResponse_Value
func (*Response) GetException() *ResponseException
func (*Response) GetEcho() *ResponseEcho
func (*Response) GetFlush() *ResponseFlush
func (*Response) GetInfo() *ResponseInfo
func (*Response) GetInitChain() *ResponseInitChain
func (*Response) GetQuery() *ResponseQuery
func (*Response) GetCheckTx() *ResponseCheckTx
func (*Response) GetCommit() *ResponseCommit
func (*Response) GetListSnapshots() *ResponseListSnapshots
func (*Response) GetOfferSnapshot() *ResponseOfferSnapshot
func (*Response) GetLoadSnapshotChunk() *ResponseLoadSnapshotChunk
func (*Response) GetApplySnapshotChunk() *ResponseApplySnapshotChunk
func (*Response) GetPrepareProposal() *ResponsePrepareProposal
func (*Response) GetProcessProposal() *ResponseProcessProposal
func (*Response) GetExtendVote() *ResponseExtendVote
func (*Response) GetVerifyVoteExtension() *ResponseVerifyVoteExtension
func (*Response) GetFinalizeBlock() *ResponseFinalizeBlock
func (*Response) XXX_OneofWrappers() []interface{}
func (*Response) Marshal() (dAtA []byte, err error)
func (*Response) MarshalTo(dAtA []byte) (int, error)
func (*Response) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response) Size() (n int)
func (*Response) Unmarshal(dAtA []byte) error

type ResponseApplySnapshotChunk struct {
	Result        ResponseApplySnapshotChunk_Result "protobuf:\"varint,1,opt,name=result,proto3,enum=tendermint.abci.ResponseApplySnapshotChunk_Result\" json:\"result,omitempty\""
	RefetchChunks []uint32                          "protobuf:\"varint,2,rep,packed,name=refetch_chunks,json=refetchChunks,proto3\" json:\"refetch_chunks,omitempty\""
	RejectSenders []string                          "protobuf:\"bytes,3,rep,name=reject_senders,json=rejectSenders,proto3\" json:\"reject_senders,omitempty\""
}

func (*ResponseApplySnapshotChunk) Reset()
func (*ResponseApplySnapshotChunk) String() string
func (*ResponseApplySnapshotChunk) ProtoMessage()
func (*ResponseApplySnapshotChunk) Descriptor() ([]byte, []int)
func (*ResponseApplySnapshotChunk) XXX_Unmarshal(b []byte) error
func (*ResponseApplySnapshotChunk) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseApplySnapshotChunk) XXX_Merge(src p2.Message)
func (*ResponseApplySnapshotChunk) XXX_Size() int
func (*ResponseApplySnapshotChunk) XXX_DiscardUnknown()
func (*ResponseApplySnapshotChunk) GetResult() ResponseApplySnapshotChunk_Result
func (*ResponseApplySnapshotChunk) GetRefetchChunks() []uint32
func (*ResponseApplySnapshotChunk) GetRejectSenders() []string
func (*ResponseApplySnapshotChunk) Marshal() (dAtA []byte, err error)
func (*ResponseApplySnapshotChunk) MarshalTo(dAtA []byte) (int, error)
func (*ResponseApplySnapshotChunk) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseApplySnapshotChunk) Size() (n int)
func (*ResponseApplySnapshotChunk) Unmarshal(dAtA []byte) error

const ResponseApplySnapshotChunk_ABORT ResponseApplySnapshotChunk_Result = 2
const ResponseApplySnapshotChunk_ACCEPT ResponseApplySnapshotChunk_Result = 1
const ResponseApplySnapshotChunk_REJECT_SNAPSHOT ResponseApplySnapshotChunk_Result = 5
const ResponseApplySnapshotChunk_RETRY ResponseApplySnapshotChunk_Result = 3
const ResponseApplySnapshotChunk_RETRY_SNAPSHOT ResponseApplySnapshotChunk_Result = 4

type ResponseApplySnapshotChunk_Result int32

func (ResponseApplySnapshotChunk_Result) String() string
func (ResponseApplySnapshotChunk_Result) EnumDescriptor() ([]byte, []int)

var ResponseApplySnapshotChunk_Result_name map[int32]string
var ResponseApplySnapshotChunk_Result_value map[string]int32

const ResponseApplySnapshotChunk_UNKNOWN ResponseApplySnapshotChunk_Result = 0

type ResponseCheckTx struct {
	Code      uint32  "protobuf:\"varint,1,opt,name=code,proto3\" json:\"code,omitempty\""
	Data      []byte  "protobuf:\"bytes,2,opt,name=data,proto3\" json:\"data,omitempty\""
	Log       string  "protobuf:\"bytes,3,opt,name=log,proto3\" json:\"log,omitempty\""
	Info      string  "protobuf:\"bytes,4,opt,name=info,proto3\" json:\"info,omitempty\""
	GasWanted int64   "protobuf:\"varint,5,opt,name=gas_wanted,proto3\" json:\"gas_wanted,omitempty\""
	GasUsed   int64   "protobuf:\"varint,6,opt,name=gas_used,proto3\" json:\"gas_used,omitempty\""
	Events    []Event "protobuf:\"bytes,7,rep,name=events,proto3\" json:\"events,omitempty\""
	Codespace string  "protobuf:\"bytes,8,opt,name=codespace,proto3\" json:\"codespace,omitempty\""
}

func (ResponseCheckTx) IsOK() bool
func (ResponseCheckTx) IsErr() bool
func (*ResponseCheckTx) MarshalJSON() ([]byte, error)
func (*ResponseCheckTx) UnmarshalJSON(b []byte) error
func (*ResponseCheckTx) Reset()
func (*ResponseCheckTx) String() string
func (*ResponseCheckTx) ProtoMessage()
func (*ResponseCheckTx) Descriptor() ([]byte, []int)
func (*ResponseCheckTx) XXX_Unmarshal(b []byte) error
func (*ResponseCheckTx) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseCheckTx) XXX_Merge(src p2.Message)
func (*ResponseCheckTx) XXX_Size() int
func (*ResponseCheckTx) XXX_DiscardUnknown()
func (*ResponseCheckTx) GetCode() uint32
func (*ResponseCheckTx) GetData() []byte
func (*ResponseCheckTx) GetLog() string
func (*ResponseCheckTx) GetInfo() string
func (*ResponseCheckTx) GetGasWanted() int64
func (*ResponseCheckTx) GetGasUsed() int64
func (*ResponseCheckTx) GetEvents() []Event
func (*ResponseCheckTx) GetCodespace() string
func (*ResponseCheckTx) Marshal() (dAtA []byte, err error)
func (*ResponseCheckTx) MarshalTo(dAtA []byte) (int, error)
func (*ResponseCheckTx) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseCheckTx) Size() (n int)
func (*ResponseCheckTx) Unmarshal(dAtA []byte) error

type ResponseCommit struct {
	RetainHeight int64 "protobuf:\"varint,3,opt,name=retain_height,json=retainHeight,proto3\" json:\"retain_height,omitempty\""
}

func (*ResponseCommit) MarshalJSON() ([]byte, error)
func (*ResponseCommit) UnmarshalJSON(b []byte) error
func (*ResponseCommit) Reset()
func (*ResponseCommit) String() string
func (*ResponseCommit) ProtoMessage()
func (*ResponseCommit) Descriptor() ([]byte, []int)
func (*ResponseCommit) XXX_Unmarshal(b []byte) error
func (*ResponseCommit) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseCommit) XXX_Merge(src p2.Message)
func (*ResponseCommit) XXX_Size() int
func (*ResponseCommit) XXX_DiscardUnknown()
func (*ResponseCommit) GetRetainHeight() int64
func (*ResponseCommit) Marshal() (dAtA []byte, err error)
func (*ResponseCommit) MarshalTo(dAtA []byte) (int, error)
func (*ResponseCommit) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseCommit) Size() (n int)
func (*ResponseCommit) Unmarshal(dAtA []byte) error

type ResponseEcho struct {
	Message string "protobuf:\"bytes,1,opt,name=message,proto3\" json:\"message,omitempty\""
}

func (*ResponseEcho) Reset()
func (*ResponseEcho) String() string
func (*ResponseEcho) ProtoMessage()
func (*ResponseEcho) Descriptor() ([]byte, []int)
func (*ResponseEcho) XXX_Unmarshal(b []byte) error
func (*ResponseEcho) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseEcho) XXX_Merge(src p2.Message)
func (*ResponseEcho) XXX_Size() int
func (*ResponseEcho) XXX_DiscardUnknown()
func (*ResponseEcho) GetMessage() string
func (*ResponseEcho) Marshal() (dAtA []byte, err error)
func (*ResponseEcho) MarshalTo(dAtA []byte) (int, error)
func (*ResponseEcho) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseEcho) Size() (n int)
func (*ResponseEcho) Unmarshal(dAtA []byte) error

type ResponseException struct {
	Error string "protobuf:\"bytes,1,opt,name=error,proto3\" json:\"error,omitempty\""
}

func (*ResponseException) Reset()
func (*ResponseException) String() string
func (*ResponseException) ProtoMessage()
func (*ResponseException) Descriptor() ([]byte, []int)
func (*ResponseException) XXX_Unmarshal(b []byte) error
func (*ResponseException) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseException) XXX_Merge(src p2.Message)
func (*ResponseException) XXX_Size() int
func (*ResponseException) XXX_DiscardUnknown()
func (*ResponseException) GetError() string
func (*ResponseException) Marshal() (dAtA []byte, err error)
func (*ResponseException) MarshalTo(dAtA []byte) (int, error)
func (*ResponseException) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseException) Size() (n int)
func (*ResponseException) Unmarshal(dAtA []byte) error

type ResponseExtendVote struct {
	VoteExtension []byte "protobuf:\"bytes,1,opt,name=vote_extension,json=voteExtension,proto3\" json:\"vote_extension,omitempty\""
}

func (*ResponseExtendVote) Reset()
func (*ResponseExtendVote) String() string
func (*ResponseExtendVote) ProtoMessage()
func (*ResponseExtendVote) Descriptor() ([]byte, []int)
func (*ResponseExtendVote) XXX_Unmarshal(b []byte) error
func (*ResponseExtendVote) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseExtendVote) XXX_Merge(src p2.Message)
func (*ResponseExtendVote) XXX_Size() int
func (*ResponseExtendVote) XXX_DiscardUnknown()
func (*ResponseExtendVote) GetVoteExtension() []byte
func (*ResponseExtendVote) Marshal() (dAtA []byte, err error)
func (*ResponseExtendVote) MarshalTo(dAtA []byte) (int, error)
func (*ResponseExtendVote) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseExtendVote) Size() (n int)
func (*ResponseExtendVote) Unmarshal(dAtA []byte) error

type ResponseFinalizeBlock struct {
	Events                []Event             "protobuf:\"bytes,1,rep,name=events,proto3\" json:\"events,omitempty\""
	TxResults             []*ExecTxResult     "protobuf:\"bytes,2,rep,name=tx_results,json=txResults,proto3\" json:\"tx_results,omitempty\""
	ValidatorUpdates      []ValidatorUpdate   "protobuf:\"bytes,3,rep,name=validator_updates,json=validatorUpdates,proto3\" json:\"validator_updates\""
	ConsensusParamUpdates *p3.ConsensusParams "protobuf:\"bytes,4,opt,name=consensus_param_updates,json=consensusParamUpdates,proto3\" json:\"consensus_param_updates,omitempty\""
	AppHash               []byte              "protobuf:\"bytes,5,opt,name=app_hash,json=appHash,proto3\" json:\"app_hash,omitempty\""
}

func (*ResponseFinalizeBlock) Reset()
func (*ResponseFinalizeBlock) String() string
func (*ResponseFinalizeBlock) ProtoMessage()
func (*ResponseFinalizeBlock) Descriptor() ([]byte, []int)
func (*ResponseFinalizeBlock) XXX_Unmarshal(b []byte) error
func (*ResponseFinalizeBlock) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseFinalizeBlock) XXX_Merge(src p2.Message)
func (*ResponseFinalizeBlock) XXX_Size() int
func (*ResponseFinalizeBlock) XXX_DiscardUnknown()
func (*ResponseFinalizeBlock) GetEvents() []Event
func (*ResponseFinalizeBlock) GetTxResults() []*ExecTxResult
func (*ResponseFinalizeBlock) GetValidatorUpdates() []ValidatorUpdate
func (*ResponseFinalizeBlock) GetConsensusParamUpdates() *p3.ConsensusParams
func (*ResponseFinalizeBlock) GetAppHash() []byte
func (*ResponseFinalizeBlock) Marshal() (dAtA []byte, err error)
func (*ResponseFinalizeBlock) MarshalTo(dAtA []byte) (int, error)
func (*ResponseFinalizeBlock) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseFinalizeBlock) Size() (n int)
func (*ResponseFinalizeBlock) Unmarshal(dAtA []byte) error

type ResponseFlush struct{}

func (*ResponseFlush) Reset()
func (*ResponseFlush) String() string
func (*ResponseFlush) ProtoMessage()
func (*ResponseFlush) Descriptor() ([]byte, []int)
func (*ResponseFlush) XXX_Unmarshal(b []byte) error
func (*ResponseFlush) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseFlush) XXX_Merge(src p2.Message)
func (*ResponseFlush) XXX_Size() int
func (*ResponseFlush) XXX_DiscardUnknown()
func (*ResponseFlush) Marshal() (dAtA []byte, err error)
func (*ResponseFlush) MarshalTo(dAtA []byte) (int, error)
func (*ResponseFlush) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseFlush) Size() (n int)
func (*ResponseFlush) Unmarshal(dAtA []byte) error

type ResponseInfo struct {
	Data             string "protobuf:\"bytes,1,opt,name=data,proto3\" json:\"data,omitempty\""
	Version          string "protobuf:\"bytes,2,opt,name=version,proto3\" json:\"version,omitempty\""
	AppVersion       uint64 "protobuf:\"varint,3,opt,name=app_version,json=appVersion,proto3\" json:\"app_version,omitempty\""
	LastBlockHeight  int64  "protobuf:\"varint,4,opt,name=last_block_height,json=lastBlockHeight,proto3\" json:\"last_block_height,omitempty\""
	LastBlockAppHash []byte "protobuf:\"bytes,5,opt,name=last_block_app_hash,json=lastBlockAppHash,proto3\" json:\"last_block_app_hash,omitempty\""
}

func (*ResponseInfo) Reset()
func (*ResponseInfo) String() string
func (*ResponseInfo) ProtoMessage()
func (*ResponseInfo) Descriptor() ([]byte, []int)
func (*ResponseInfo) XXX_Unmarshal(b []byte) error
func (*ResponseInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseInfo) XXX_Merge(src p2.Message)
func (*ResponseInfo) XXX_Size() int
func (*ResponseInfo) XXX_DiscardUnknown()
func (*ResponseInfo) GetData() string
func (*ResponseInfo) GetVersion() string
func (*ResponseInfo) GetAppVersion() uint64
func (*ResponseInfo) GetLastBlockHeight() int64
func (*ResponseInfo) GetLastBlockAppHash() []byte
func (*ResponseInfo) Marshal() (dAtA []byte, err error)
func (*ResponseInfo) MarshalTo(dAtA []byte) (int, error)
func (*ResponseInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseInfo) Size() (n int)
func (*ResponseInfo) Unmarshal(dAtA []byte) error

type ResponseInitChain struct {
	ConsensusParams *p3.ConsensusParams "protobuf:\"bytes,1,opt,name=consensus_params,json=consensusParams,proto3\" json:\"consensus_params,omitempty\""
	Validators      []ValidatorUpdate   "protobuf:\"bytes,2,rep,name=validators,proto3\" json:\"validators\""
	AppHash         []byte              "protobuf:\"bytes,3,opt,name=app_hash,json=appHash,proto3\" json:\"app_hash,omitempty\""
}

func (*ResponseInitChain) Reset()
func (*ResponseInitChain) String() string
func (*ResponseInitChain) ProtoMessage()
func (*ResponseInitChain) Descriptor() ([]byte, []int)
func (*ResponseInitChain) XXX_Unmarshal(b []byte) error
func (*ResponseInitChain) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseInitChain) XXX_Merge(src p2.Message)
func (*ResponseInitChain) XXX_Size() int
func (*ResponseInitChain) XXX_DiscardUnknown()
func (*ResponseInitChain) GetConsensusParams() *p3.ConsensusParams
func (*ResponseInitChain) GetValidators() []ValidatorUpdate
func (*ResponseInitChain) GetAppHash() []byte
func (*ResponseInitChain) Marshal() (dAtA []byte, err error)
func (*ResponseInitChain) MarshalTo(dAtA []byte) (int, error)
func (*ResponseInitChain) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseInitChain) Size() (n int)
func (*ResponseInitChain) Unmarshal(dAtA []byte) error

type ResponseListSnapshots struct {
	Snapshots []*Snapshot "protobuf:\"bytes,1,rep,name=snapshots,proto3\" json:\"snapshots,omitempty\""
}

func (*ResponseListSnapshots) Reset()
func (*ResponseListSnapshots) String() string
func (*ResponseListSnapshots) ProtoMessage()
func (*ResponseListSnapshots) Descriptor() ([]byte, []int)
func (*ResponseListSnapshots) XXX_Unmarshal(b []byte) error
func (*ResponseListSnapshots) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseListSnapshots) XXX_Merge(src p2.Message)
func (*ResponseListSnapshots) XXX_Size() int
func (*ResponseListSnapshots) XXX_DiscardUnknown()
func (*ResponseListSnapshots) GetSnapshots() []*Snapshot
func (*ResponseListSnapshots) Marshal() (dAtA []byte, err error)
func (*ResponseListSnapshots) MarshalTo(dAtA []byte) (int, error)
func (*ResponseListSnapshots) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseListSnapshots) Size() (n int)
func (*ResponseListSnapshots) Unmarshal(dAtA []byte) error

type ResponseLoadSnapshotChunk struct {
	Chunk []byte "protobuf:\"bytes,1,opt,name=chunk,proto3\" json:\"chunk,omitempty\""
}

func (*ResponseLoadSnapshotChunk) Reset()
func (*ResponseLoadSnapshotChunk) String() string
func (*ResponseLoadSnapshotChunk) ProtoMessage()
func (*ResponseLoadSnapshotChunk) Descriptor() ([]byte, []int)
func (*ResponseLoadSnapshotChunk) XXX_Unmarshal(b []byte) error
func (*ResponseLoadSnapshotChunk) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseLoadSnapshotChunk) XXX_Merge(src p2.Message)
func (*ResponseLoadSnapshotChunk) XXX_Size() int
func (*ResponseLoadSnapshotChunk) XXX_DiscardUnknown()
func (*ResponseLoadSnapshotChunk) GetChunk() []byte
func (*ResponseLoadSnapshotChunk) Marshal() (dAtA []byte, err error)
func (*ResponseLoadSnapshotChunk) MarshalTo(dAtA []byte) (int, error)
func (*ResponseLoadSnapshotChunk) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseLoadSnapshotChunk) Size() (n int)
func (*ResponseLoadSnapshotChunk) Unmarshal(dAtA []byte) error

type ResponseOfferSnapshot struct {
	Result ResponseOfferSnapshot_Result "protobuf:\"varint,1,opt,name=result,proto3,enum=tendermint.abci.ResponseOfferSnapshot_Result\" json:\"result,omitempty\""
}

func (*ResponseOfferSnapshot) Reset()
func (*ResponseOfferSnapshot) String() string
func (*ResponseOfferSnapshot) ProtoMessage()
func (*ResponseOfferSnapshot) Descriptor() ([]byte, []int)
func (*ResponseOfferSnapshot) XXX_Unmarshal(b []byte) error
func (*ResponseOfferSnapshot) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseOfferSnapshot) XXX_Merge(src p2.Message)
func (*ResponseOfferSnapshot) XXX_Size() int
func (*ResponseOfferSnapshot) XXX_DiscardUnknown()
func (*ResponseOfferSnapshot) GetResult() ResponseOfferSnapshot_Result
func (*ResponseOfferSnapshot) Marshal() (dAtA []byte, err error)
func (*ResponseOfferSnapshot) MarshalTo(dAtA []byte) (int, error)
func (*ResponseOfferSnapshot) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseOfferSnapshot) Size() (n int)
func (*ResponseOfferSnapshot) Unmarshal(dAtA []byte) error

const ResponseOfferSnapshot_ABORT ResponseOfferSnapshot_Result = 2
const ResponseOfferSnapshot_ACCEPT ResponseOfferSnapshot_Result = 1
const ResponseOfferSnapshot_REJECT ResponseOfferSnapshot_Result = 3
const ResponseOfferSnapshot_REJECT_FORMAT ResponseOfferSnapshot_Result = 4
const ResponseOfferSnapshot_REJECT_SENDER ResponseOfferSnapshot_Result = 5

type ResponseOfferSnapshot_Result int32

func (ResponseOfferSnapshot_Result) String() string
func (ResponseOfferSnapshot_Result) EnumDescriptor() ([]byte, []int)

var ResponseOfferSnapshot_Result_name map[int32]string
var ResponseOfferSnapshot_Result_value map[string]int32

const ResponseOfferSnapshot_UNKNOWN ResponseOfferSnapshot_Result = 0

type ResponsePrepareProposal struct {
	Txs [][]byte "protobuf:\"bytes,1,rep,name=txs,proto3\" json:\"txs,omitempty\""
}

func (*ResponsePrepareProposal) Reset()
func (*ResponsePrepareProposal) String() string
func (*ResponsePrepareProposal) ProtoMessage()
func (*ResponsePrepareProposal) Descriptor() ([]byte, []int)
func (*ResponsePrepareProposal) XXX_Unmarshal(b []byte) error
func (*ResponsePrepareProposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponsePrepareProposal) XXX_Merge(src p2.Message)
func (*ResponsePrepareProposal) XXX_Size() int
func (*ResponsePrepareProposal) XXX_DiscardUnknown()
func (*ResponsePrepareProposal) GetTxs() [][]byte
func (*ResponsePrepareProposal) Marshal() (dAtA []byte, err error)
func (*ResponsePrepareProposal) MarshalTo(dAtA []byte) (int, error)
func (*ResponsePrepareProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponsePrepareProposal) Size() (n int)
func (*ResponsePrepareProposal) Unmarshal(dAtA []byte) error

type ResponseProcessProposal struct {
	Status ResponseProcessProposal_ProposalStatus "protobuf:\"varint,1,opt,name=status,proto3,enum=tendermint.abci.ResponseProcessProposal_ProposalStatus\" json:\"status,omitempty\""
}

func (ResponseProcessProposal) IsAccepted() bool
func (ResponseProcessProposal) IsStatusUnknown() bool
func (*ResponseProcessProposal) Reset()
func (*ResponseProcessProposal) String() string
func (*ResponseProcessProposal) ProtoMessage()
func (*ResponseProcessProposal) Descriptor() ([]byte, []int)
func (*ResponseProcessProposal) XXX_Unmarshal(b []byte) error
func (*ResponseProcessProposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseProcessProposal) XXX_Merge(src p2.Message)
func (*ResponseProcessProposal) XXX_Size() int
func (*ResponseProcessProposal) XXX_DiscardUnknown()
func (*ResponseProcessProposal) GetStatus() ResponseProcessProposal_ProposalStatus
func (*ResponseProcessProposal) Marshal() (dAtA []byte, err error)
func (*ResponseProcessProposal) MarshalTo(dAtA []byte) (int, error)
func (*ResponseProcessProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseProcessProposal) Size() (n int)
func (*ResponseProcessProposal) Unmarshal(dAtA []byte) error

const ResponseProcessProposal_ACCEPT ResponseProcessProposal_ProposalStatus = 1

type ResponseProcessProposal_ProposalStatus int32

func (ResponseProcessProposal_ProposalStatus) String() string
func (ResponseProcessProposal_ProposalStatus) EnumDescriptor() ([]byte, []int)

var ResponseProcessProposal_ProposalStatus_name map[int32]string
var ResponseProcessProposal_ProposalStatus_value map[string]int32

const ResponseProcessProposal_REJECT ResponseProcessProposal_ProposalStatus = 2
const ResponseProcessProposal_UNKNOWN ResponseProcessProposal_ProposalStatus = 0

type ResponseQuery struct {
	Code      uint32       "protobuf:\"varint,1,opt,name=code,proto3\" json:\"code,omitempty\""
	Log       string       "protobuf:\"bytes,3,opt,name=log,proto3\" json:\"log,omitempty\""
	Info      string       "protobuf:\"bytes,4,opt,name=info,proto3\" json:\"info,omitempty\""
	Index     int64        "protobuf:\"varint,5,opt,name=index,proto3\" json:\"index,omitempty\""
	Key       []byte       "protobuf:\"bytes,6,opt,name=key,proto3\" json:\"key,omitempty\""
	Value     []byte       "protobuf:\"bytes,7,opt,name=value,proto3\" json:\"value,omitempty\""
	ProofOps  *p7.ProofOps "protobuf:\"bytes,8,opt,name=proof_ops,json=proofOps,proto3\" json:\"proof_ops,omitempty\""
	Height    int64        "protobuf:\"varint,9,opt,name=height,proto3\" json:\"height,omitempty\""
	Codespace string       "protobuf:\"bytes,10,opt,name=codespace,proto3\" json:\"codespace,omitempty\""
}

func (ResponseQuery) IsOK() bool
func (ResponseQuery) IsErr() bool
func (*ResponseQuery) MarshalJSON() ([]byte, error)
func (*ResponseQuery) UnmarshalJSON(b []byte) error
func (*ResponseQuery) Reset()
func (*ResponseQuery) String() string
func (*ResponseQuery) ProtoMessage()
func (*ResponseQuery) Descriptor() ([]byte, []int)
func (*ResponseQuery) XXX_Unmarshal(b []byte) error
func (*ResponseQuery) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseQuery) XXX_Merge(src p2.Message)
func (*ResponseQuery) XXX_Size() int
func (*ResponseQuery) XXX_DiscardUnknown()
func (*ResponseQuery) GetCode() uint32
func (*ResponseQuery) GetLog() string
func (*ResponseQuery) GetInfo() string
func (*ResponseQuery) GetIndex() int64
func (*ResponseQuery) GetKey() []byte
func (*ResponseQuery) GetValue() []byte
func (*ResponseQuery) GetProofOps() *p7.ProofOps
func (*ResponseQuery) GetHeight() int64
func (*ResponseQuery) GetCodespace() string
func (*ResponseQuery) Marshal() (dAtA []byte, err error)
func (*ResponseQuery) MarshalTo(dAtA []byte) (int, error)
func (*ResponseQuery) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseQuery) Size() (n int)
func (*ResponseQuery) Unmarshal(dAtA []byte) error

type ResponseVerifyVoteExtension struct {
	Status ResponseVerifyVoteExtension_VerifyStatus "protobuf:\"varint,1,opt,name=status,proto3,enum=tendermint.abci.ResponseVerifyVoteExtension_VerifyStatus\" json:\"status,omitempty\""
}

func (ResponseVerifyVoteExtension) IsAccepted() bool
func (ResponseVerifyVoteExtension) IsStatusUnknown() bool
func (*ResponseVerifyVoteExtension) Reset()
func (*ResponseVerifyVoteExtension) String() string
func (*ResponseVerifyVoteExtension) ProtoMessage()
func (*ResponseVerifyVoteExtension) Descriptor() ([]byte, []int)
func (*ResponseVerifyVoteExtension) XXX_Unmarshal(b []byte) error
func (*ResponseVerifyVoteExtension) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ResponseVerifyVoteExtension) XXX_Merge(src p2.Message)
func (*ResponseVerifyVoteExtension) XXX_Size() int
func (*ResponseVerifyVoteExtension) XXX_DiscardUnknown()
func (*ResponseVerifyVoteExtension) GetStatus() ResponseVerifyVoteExtension_VerifyStatus
func (*ResponseVerifyVoteExtension) Marshal() (dAtA []byte, err error)
func (*ResponseVerifyVoteExtension) MarshalTo(dAtA []byte) (int, error)
func (*ResponseVerifyVoteExtension) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ResponseVerifyVoteExtension) Size() (n int)
func (*ResponseVerifyVoteExtension) Unmarshal(dAtA []byte) error

const ResponseVerifyVoteExtension_ACCEPT ResponseVerifyVoteExtension_VerifyStatus = 1
const ResponseVerifyVoteExtension_REJECT ResponseVerifyVoteExtension_VerifyStatus = 2
const ResponseVerifyVoteExtension_UNKNOWN ResponseVerifyVoteExtension_VerifyStatus = 0

type ResponseVerifyVoteExtension_VerifyStatus int32

func (ResponseVerifyVoteExtension_VerifyStatus) String() string
func (ResponseVerifyVoteExtension_VerifyStatus) EnumDescriptor() ([]byte, []int)

var ResponseVerifyVoteExtension_VerifyStatus_name map[int32]string
var ResponseVerifyVoteExtension_VerifyStatus_value map[string]int32

type Response_ApplySnapshotChunk struct {
	ApplySnapshotChunk *ResponseApplySnapshotChunk "protobuf:\"bytes,16,opt,name=apply_snapshot_chunk,json=applySnapshotChunk,proto3,oneof\" json:\"apply_snapshot_chunk,omitempty\""
}

func (*Response_ApplySnapshotChunk) isResponse_Value()
func (*Response_ApplySnapshotChunk) MarshalTo(dAtA []byte) (int, error)
func (*Response_ApplySnapshotChunk) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_ApplySnapshotChunk) Size() (n int)

type Response_CheckTx struct {
	CheckTx *ResponseCheckTx "protobuf:\"bytes,9,opt,name=check_tx,json=checkTx,proto3,oneof\" json:\"check_tx,omitempty\""
}

func (*Response_CheckTx) isResponse_Value()
func (*Response_CheckTx) MarshalTo(dAtA []byte) (int, error)
func (*Response_CheckTx) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_CheckTx) Size() (n int)

type Response_Commit struct {
	Commit *ResponseCommit "protobuf:\"bytes,12,opt,name=commit,proto3,oneof\" json:\"commit,omitempty\""
}

func (*Response_Commit) isResponse_Value()
func (*Response_Commit) MarshalTo(dAtA []byte) (int, error)
func (*Response_Commit) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_Commit) Size() (n int)

type Response_Echo struct {
	Echo *ResponseEcho "protobuf:\"bytes,2,opt,name=echo,proto3,oneof\" json:\"echo,omitempty\""
}

func (*Response_Echo) isResponse_Value()
func (*Response_Echo) MarshalTo(dAtA []byte) (int, error)
func (*Response_Echo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_Echo) Size() (n int)

type Response_Exception struct {
	Exception *ResponseException "protobuf:\"bytes,1,opt,name=exception,proto3,oneof\" json:\"exception,omitempty\""
}

func (*Response_Exception) isResponse_Value()
func (*Response_Exception) MarshalTo(dAtA []byte) (int, error)
func (*Response_Exception) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_Exception) Size() (n int)

type Response_ExtendVote struct {
	ExtendVote *ResponseExtendVote "protobuf:\"bytes,19,opt,name=extend_vote,json=extendVote,proto3,oneof\" json:\"extend_vote,omitempty\""
}

func (*Response_ExtendVote) isResponse_Value()
func (*Response_ExtendVote) MarshalTo(dAtA []byte) (int, error)
func (*Response_ExtendVote) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_ExtendVote) Size() (n int)

type Response_FinalizeBlock struct {
	FinalizeBlock *ResponseFinalizeBlock "protobuf:\"bytes,21,opt,name=finalize_block,json=finalizeBlock,proto3,oneof\" json:\"finalize_block,omitempty\""
}

func (*Response_FinalizeBlock) isResponse_Value()
func (*Response_FinalizeBlock) MarshalTo(dAtA []byte) (int, error)
func (*Response_FinalizeBlock) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_FinalizeBlock) Size() (n int)

type Response_Flush struct {
	Flush *ResponseFlush "protobuf:\"bytes,3,opt,name=flush,proto3,oneof\" json:\"flush,omitempty\""
}

func (*Response_Flush) isResponse_Value()
func (*Response_Flush) MarshalTo(dAtA []byte) (int, error)
func (*Response_Flush) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_Flush) Size() (n int)

type Response_Info struct {
	Info *ResponseInfo "protobuf:\"bytes,4,opt,name=info,proto3,oneof\" json:\"info,omitempty\""
}

func (*Response_Info) isResponse_Value()
func (*Response_Info) MarshalTo(dAtA []byte) (int, error)
func (*Response_Info) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_Info) Size() (n int)

type Response_InitChain struct {
	InitChain *ResponseInitChain "protobuf:\"bytes,6,opt,name=init_chain,json=initChain,proto3,oneof\" json:\"init_chain,omitempty\""
}

func (*Response_InitChain) isResponse_Value()
func (*Response_InitChain) MarshalTo(dAtA []byte) (int, error)
func (*Response_InitChain) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_InitChain) Size() (n int)

type Response_ListSnapshots struct {
	ListSnapshots *ResponseListSnapshots "protobuf:\"bytes,13,opt,name=list_snapshots,json=listSnapshots,proto3,oneof\" json:\"list_snapshots,omitempty\""
}

func (*Response_ListSnapshots) isResponse_Value()
func (*Response_ListSnapshots) MarshalTo(dAtA []byte) (int, error)
func (*Response_ListSnapshots) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_ListSnapshots) Size() (n int)

type Response_LoadSnapshotChunk struct {
	LoadSnapshotChunk *ResponseLoadSnapshotChunk "protobuf:\"bytes,15,opt,name=load_snapshot_chunk,json=loadSnapshotChunk,proto3,oneof\" json:\"load_snapshot_chunk,omitempty\""
}

func (*Response_LoadSnapshotChunk) isResponse_Value()
func (*Response_LoadSnapshotChunk) MarshalTo(dAtA []byte) (int, error)
func (*Response_LoadSnapshotChunk) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_LoadSnapshotChunk) Size() (n int)

type Response_OfferSnapshot struct {
	OfferSnapshot *ResponseOfferSnapshot "protobuf:\"bytes,14,opt,name=offer_snapshot,json=offerSnapshot,proto3,oneof\" json:\"offer_snapshot,omitempty\""
}

func (*Response_OfferSnapshot) isResponse_Value()
func (*Response_OfferSnapshot) MarshalTo(dAtA []byte) (int, error)
func (*Response_OfferSnapshot) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_OfferSnapshot) Size() (n int)

type Response_PrepareProposal struct {
	PrepareProposal *ResponsePrepareProposal "protobuf:\"bytes,17,opt,name=prepare_proposal,json=prepareProposal,proto3,oneof\" json:\"prepare_proposal,omitempty\""
}

func (*Response_PrepareProposal) isResponse_Value()
func (*Response_PrepareProposal) MarshalTo(dAtA []byte) (int, error)
func (*Response_PrepareProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_PrepareProposal) Size() (n int)

type Response_ProcessProposal struct {
	ProcessProposal *ResponseProcessProposal "protobuf:\"bytes,18,opt,name=process_proposal,json=processProposal,proto3,oneof\" json:\"process_proposal,omitempty\""
}

func (*Response_ProcessProposal) isResponse_Value()
func (*Response_ProcessProposal) MarshalTo(dAtA []byte) (int, error)
func (*Response_ProcessProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_ProcessProposal) Size() (n int)

type Response_Query struct {
	Query *ResponseQuery "protobuf:\"bytes,7,opt,name=query,proto3,oneof\" json:\"query,omitempty\""
}

func (*Response_Query) isResponse_Value()
func (*Response_Query) MarshalTo(dAtA []byte) (int, error)
func (*Response_Query) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_Query) Size() (n int)

type Response_VerifyVoteExtension struct {
	VerifyVoteExtension *ResponseVerifyVoteExtension "protobuf:\"bytes,20,opt,name=verify_vote_extension,json=verifyVoteExtension,proto3,oneof\" json:\"verify_vote_extension,omitempty\""
}

func (*Response_VerifyVoteExtension) isResponse_Value()
func (*Response_VerifyVoteExtension) MarshalTo(dAtA []byte) (int, error)
func (*Response_VerifyVoteExtension) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Response_VerifyVoteExtension) Size() (n int)

type Snapshot struct {
	Height   uint64 "protobuf:\"varint,1,opt,name=height,proto3\" json:\"height,omitempty\""
	Format   uint32 "protobuf:\"varint,2,opt,name=format,proto3\" json:\"format,omitempty\""
	Chunks   uint32 "protobuf:\"varint,3,opt,name=chunks,proto3\" json:\"chunks,omitempty\""
	Hash     []byte "protobuf:\"bytes,4,opt,name=hash,proto3\" json:\"hash,omitempty\""
	Metadata []byte "protobuf:\"bytes,5,opt,name=metadata,proto3\" json:\"metadata,omitempty\""
}

func (*Snapshot) Reset()
func (*Snapshot) String() string
func (*Snapshot) ProtoMessage()
func (*Snapshot) Descriptor() ([]byte, []int)
func (*Snapshot) XXX_Unmarshal(b []byte) error
func (*Snapshot) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Snapshot) XXX_Merge(src p2.Message)
func (*Snapshot) XXX_Size() int
func (*Snapshot) XXX_DiscardUnknown()
func (*Snapshot) GetHeight() uint64
func (*Snapshot) GetFormat() uint32
func (*Snapshot) GetChunks() uint32
func (*Snapshot) GetHash() []byte
func (*Snapshot) GetMetadata() []byte
func (*Snapshot) Marshal() (dAtA []byte, err error)
func (*Snapshot) MarshalTo(dAtA []byte) (int, error)
func (*Snapshot) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Snapshot) Size() (n int)
func (*Snapshot) Unmarshal(dAtA []byte) error
func ToRequestApplySnapshotChunk(req *RequestApplySnapshotChunk) *Request
func ToRequestCheckTx(req *RequestCheckTx) *Request
func ToRequestCommit() *Request
func ToRequestEcho(message string) *Request
func ToRequestExtendVote(req *RequestExtendVote) *Request
func ToRequestFinalizeBlock(req *RequestFinalizeBlock) *Request
func ToRequestFlush() *Request
func ToRequestInfo(req *RequestInfo) *Request
func ToRequestInitChain(req *RequestInitChain) *Request
func ToRequestListSnapshots(req *RequestListSnapshots) *Request
func ToRequestLoadSnapshotChunk(req *RequestLoadSnapshotChunk) *Request
func ToRequestOfferSnapshot(req *RequestOfferSnapshot) *Request
func ToRequestPrepareProposal(req *RequestPrepareProposal) *Request
func ToRequestProcessProposal(req *RequestProcessProposal) *Request
func ToRequestQuery(req *RequestQuery) *Request
func ToRequestVerifyVoteExtension(req *RequestVerifyVoteExtension) *Request
func ToResponseApplySnapshotChunk(res *ResponseApplySnapshotChunk) *Response
func ToResponseCheckTx(res *ResponseCheckTx) *Response
func ToResponseCommit(res *ResponseCommit) *Response
func ToResponseEcho(message string) *Response
func ToResponseException(errStr string) *Response
func ToResponseExtendVote(res *ResponseExtendVote) *Response
func ToResponseFinalizeBlock(res *ResponseFinalizeBlock) *Response
func ToResponseFlush() *Response
func ToResponseInfo(res *ResponseInfo) *Response
func ToResponseInitChain(res *ResponseInitChain) *Response
func ToResponseListSnapshots(res *ResponseListSnapshots) *Response
func ToResponseLoadSnapshotChunk(res *ResponseLoadSnapshotChunk) *Response
func ToResponseOfferSnapshot(res *ResponseOfferSnapshot) *Response
func ToResponsePrepareProposal(res *ResponsePrepareProposal) *Response
func ToResponseProcessProposal(res *ResponseProcessProposal) *Response
func ToResponseQuery(res *ResponseQuery) *Response
func ToResponseVerifyVoteExtension(res *ResponseVerifyVoteExtension) *Response

type TxResult struct {
	Height int64        "protobuf:\"varint,1,opt,name=height,proto3\" json:\"height,omitempty\""
	Index  uint32       "protobuf:\"varint,2,opt,name=index,proto3\" json:\"index,omitempty\""
	Tx     []byte       "protobuf:\"bytes,3,opt,name=tx,proto3\" json:\"tx,omitempty\""
	Result ExecTxResult "protobuf:\"bytes,4,opt,name=result,proto3\" json:\"result\""
}

func (*TxResult) Reset()
func (*TxResult) String() string
func (*TxResult) ProtoMessage()
func (*TxResult) Descriptor() ([]byte, []int)
func (*TxResult) XXX_Unmarshal(b []byte) error
func (*TxResult) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxResult) XXX_Merge(src p2.Message)
func (*TxResult) XXX_Size() int
func (*TxResult) XXX_DiscardUnknown()
func (*TxResult) GetHeight() int64
func (*TxResult) GetIndex() uint32
func (*TxResult) GetTx() []byte
func (*TxResult) GetResult() ExecTxResult
func (*TxResult) Marshal() (dAtA []byte, err error)
func (*TxResult) MarshalTo(dAtA []byte) (int, error)
func (*TxResult) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxResult) Size() (n int)
func (*TxResult) Unmarshal(dAtA []byte) error

type UnimplementedABCIServer struct{}

func (*UnimplementedABCIServer) Echo(ctx p0.Context, req *RequestEcho) (*ResponseEcho, error)
func (*UnimplementedABCIServer) Flush(ctx p0.Context, req *RequestFlush) (*ResponseFlush, error)
func (*UnimplementedABCIServer) Info(ctx p0.Context, req *RequestInfo) (*ResponseInfo, error)
func (*UnimplementedABCIServer) CheckTx(ctx p0.Context, req *RequestCheckTx) (*ResponseCheckTx, error)
func (*UnimplementedABCIServer) Query(ctx p0.Context, req *RequestQuery) (*ResponseQuery, error)
func (*UnimplementedABCIServer) Commit(ctx p0.Context, req *RequestCommit) (*ResponseCommit, error)
func (*UnimplementedABCIServer) InitChain(ctx p0.Context, req *RequestInitChain) (*ResponseInitChain, error)
func (*UnimplementedABCIServer) ListSnapshots(ctx p0.Context, req *RequestListSnapshots) (*ResponseListSnapshots, error)
func (*UnimplementedABCIServer) OfferSnapshot(ctx p0.Context, req *RequestOfferSnapshot) (*ResponseOfferSnapshot, error)
func (*UnimplementedABCIServer) LoadSnapshotChunk(ctx p0.Context, req *RequestLoadSnapshotChunk) (*ResponseLoadSnapshotChunk, error)
func (*UnimplementedABCIServer) ApplySnapshotChunk(ctx p0.Context, req *RequestApplySnapshotChunk) (*ResponseApplySnapshotChunk, error)
func (*UnimplementedABCIServer) PrepareProposal(ctx p0.Context, req *RequestPrepareProposal) (*ResponsePrepareProposal, error)
func (*UnimplementedABCIServer) ProcessProposal(ctx p0.Context, req *RequestProcessProposal) (*ResponseProcessProposal, error)
func (*UnimplementedABCIServer) ExtendVote(ctx p0.Context, req *RequestExtendVote) (*ResponseExtendVote, error)
func (*UnimplementedABCIServer) VerifyVoteExtension(ctx p0.Context, req *RequestVerifyVoteExtension) (*ResponseVerifyVoteExtension, error)
func (*UnimplementedABCIServer) FinalizeBlock(ctx p0.Context, req *RequestFinalizeBlock) (*ResponseFinalizeBlock, error)
func UpdateValidator(pk []byte, power int64, keyType string) ValidatorUpdate

type Validator struct {
	Address []byte "protobuf:\"bytes,1,opt,name=address,proto3\" json:\"address,omitempty\""
	Power   int64  "protobuf:\"varint,3,opt,name=power,proto3\" json:\"power,omitempty\""
}

func (*Validator) Reset()
func (*Validator) String() string
func (*Validator) ProtoMessage()
func (*Validator) Descriptor() ([]byte, []int)
func (*Validator) XXX_Unmarshal(b []byte) error
func (*Validator) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Validator) XXX_Merge(src p2.Message)
func (*Validator) XXX_Size() int
func (*Validator) XXX_DiscardUnknown()
func (*Validator) GetAddress() []byte
func (*Validator) GetPower() int64
func (*Validator) Marshal() (dAtA []byte, err error)
func (*Validator) MarshalTo(dAtA []byte) (int, error)
func (*Validator) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Validator) Size() (n int)
func (*Validator) Unmarshal(dAtA []byte) error

type ValidatorUpdate struct {
	PubKey p7.PublicKey "protobuf:\"bytes,1,opt,name=pub_key,json=pubKey,proto3\" json:\"pub_key\""
	Power  int64        "protobuf:\"varint,2,opt,name=power,proto3\" json:\"power,omitempty\""
}

func (*ValidatorUpdate) Reset()
func (*ValidatorUpdate) String() string
func (*ValidatorUpdate) ProtoMessage()
func (*ValidatorUpdate) Descriptor() ([]byte, []int)
func (*ValidatorUpdate) XXX_Unmarshal(b []byte) error
func (*ValidatorUpdate) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ValidatorUpdate) XXX_Merge(src p2.Message)
func (*ValidatorUpdate) XXX_Size() int
func (*ValidatorUpdate) XXX_DiscardUnknown()
func (*ValidatorUpdate) GetPubKey() p7.PublicKey
func (*ValidatorUpdate) GetPower() int64
func (*ValidatorUpdate) Marshal() (dAtA []byte, err error)
func (*ValidatorUpdate) MarshalTo(dAtA []byte) (int, error)
func (*ValidatorUpdate) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ValidatorUpdate) Size() (n int)
func (*ValidatorUpdate) Unmarshal(dAtA []byte) error

type ValidatorUpdates []ValidatorUpdate

func (ValidatorUpdates) Len() int
func (ValidatorUpdates) Less(i int, j int) bool
func (ValidatorUpdates) Swap(i int, j int)

type VoteInfo struct {
	Validator   Validator      "protobuf:\"bytes,1,opt,name=validator,proto3\" json:\"validator\""
	BlockIdFlag p3.BlockIDFlag "protobuf:\"varint,3,opt,name=block_id_flag,json=blockIdFlag,proto3,enum=tendermint.types.BlockIDFlag\" json:\"block_id_flag,omitempty\""
}

func (*VoteInfo) Reset()
func (*VoteInfo) String() string
func (*VoteInfo) ProtoMessage()
func (*VoteInfo) Descriptor() ([]byte, []int)
func (*VoteInfo) XXX_Unmarshal(b []byte) error
func (*VoteInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*VoteInfo) XXX_Merge(src p2.Message)
func (*VoteInfo) XXX_Size() int
func (*VoteInfo) XXX_DiscardUnknown()
func (*VoteInfo) GetValidator() Validator
func (*VoteInfo) GetBlockIdFlag() p3.BlockIDFlag
func (*VoteInfo) Marshal() (dAtA []byte, err error)
func (*VoteInfo) MarshalTo(dAtA []byte) (int, error)
func (*VoteInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*VoteInfo) Size() (n int)
func (*VoteInfo) Unmarshal(dAtA []byte) error
func WriteMessage(msg p2.Message, w p6.Writer) error

type isRequest_Value interface {
	MarshalTo([]byte) (int, error)
	Size() int
	isRequest_Value()
}
type isResponse_Value interface {
	MarshalTo([]byte) (int, error)
	Size() int
	isResponse_Value()
}
