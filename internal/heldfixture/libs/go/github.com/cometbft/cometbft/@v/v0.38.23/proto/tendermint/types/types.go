// Declarations of github.com/cometbft/cometbft/proto/tendermint/types at v0.38.23 (declarations only, no body).

package types

import (
	p3 "github.com/cometbft/cometbft/proto/tendermint/crypto"
	p2 "github.com/cometbft/cometbft/proto/tendermint/version"
	p0 "github.com/cosmos/gogoproto/proto"
	p1 "time"
)

type ABCIParams struct {
	VoteExtensionsEnableHeight int64 "protobuf:\"varint,1,opt,name=vote_extensions_enable_height,json=voteExtensionsEnableHeight,proto3\" json:\"vote_extensions_enable_height,omitempty\""
}

func (*ABCIParams) Reset()
func (*ABCIParams) String() string
func (*ABCIParams) ProtoMessage()
func (*ABCIParams) Descriptor() ([]byte, []int)
func (*ABCIParams) XXX_Unmarshal(b []byte) error
func (*ABCIParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ABCIParams) XXX_Merge(src p0.Message)
func (*ABCIParams) XXX_Size() int
func (*ABCIParams) XXX_DiscardUnknown()
func (*ABCIParams) GetVoteExtensionsEnableHeight() int64
func (*ABCIParams) Equal(that interface{}) bool
func (*ABCIParams) Marshal() (dAtA []byte, err error)
func (*ABCIParams) MarshalTo(dAtA []byte) (int, error)
func (*ABCIParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ABCIParams) Size() (n int)
func (*ABCIParams) Unmarshal(dAtA []byte) error

type Block struct {
	Header     Header       "protobuf:\"bytes,1,opt,name=header,proto3\" json:\"header\""
	Data       Data         "protobuf:\"bytes,2,opt,name=data,proto3\" json:\"data\""
	Evidence   EvidenceList "protobuf:\"bytes,3,opt,name=evidence,proto3\" json:\"evidence\""
	LastCommit *Commit      "protobuf:\"bytes,4,opt,name=last_commit,json=lastCommit,proto3\" json:\"last_commit,omitempty\""
}

func (*Block) Reset()
func (*Block) String() string
func (*Block) ProtoMessage()
func (*Block) Descriptor() ([]byte, []int)
func (*Block) XXX_Unmarshal(b []byte) error
func (*Block) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Block) XXX_Merge(src p0.Message)
func (*Block) XXX_Size() int
func (*Block) XXX_DiscardUnknown()
func (*Block) GetHeader() Header
func (*Block) GetData() Data
func (*Block) GetEvidence() EvidenceList
func (*Block) GetLastCommit() *Commit
func (*Block) Marshal() (dAtA []byte, err error)
func (*Block) MarshalTo(dAtA []byte) (int, error)
func (*Block) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Block) Size() (n int)
func (*Block) Unmarshal(dAtA []byte) error

type BlockID struct {
	Hash          []byte        "protobuf:\"bytes,1,opt,name=hash,proto3\" json:\"hash,omitempty\""
	PartSetHeader PartSetHeader "protobuf:\"bytes,2,opt,name=part_set_header,json=partSetHeader,proto3\" json:\"part_set_header\""
}

func (*BlockID) Reset()
func (*BlockID) String() string
func (*BlockID) ProtoMessage()
func (*BlockID) Descriptor() ([]byte, []int)
func (*BlockID) XXX_Unmarshal(b []byte) error
func (*BlockID) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*BlockID) XXX_Merge(src p0.Message)
func (*BlockID) XXX_Size() int
func (*BlockID) XXX_DiscardUnknown()
func (*BlockID) GetHash() []byte
func (*BlockID) GetPartSetHeader() PartSetHeader
func (*BlockID) Marshal() (dAtA []byte, err error)
func (*BlockID) MarshalTo(dAtA []byte) (int, error)
func (*BlockID) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*BlockID) Size() (n int)
func (*BlockID) Unmarshal(dAtA []byte) error

type BlockIDFlag int32

func (BlockIDFlag) String() string
func (BlockIDFlag) EnumDescriptor() ([]byte, []int)

const BlockIDFlagAbsent BlockIDFlag = 1
const BlockIDFlagCommit BlockIDFlag = 2
const BlockIDFlagNil BlockIDFlag = 3
const BlockIDFlagUnknown BlockIDFlag = 0

var BlockIDFlag_name map[int32]string
var BlockIDFlag_value map[string]int32

type BlockMeta struct {
	BlockID   BlockID "protobuf:\"bytes,1,opt,name=block_id,json=blockId,proto3\" json:\"block_id\""
	BlockSize int64   "protobuf:\"varint,2,opt,name=block_size,json=blockSize,proto3\" json:\"block_size,omitempty\""
	Header    Header  "protobuf:\"bytes,3,opt,name=header,proto3\" json:\"header\""
	NumTxs    int64   "protobuf:\"varint,4,opt,name=num_txs,json=numTxs,proto3\" json:\"num_txs,omitempty\""
}

func (*BlockMeta) Reset()
func (*BlockMeta) String() string
func (*BlockMeta) ProtoMessage()
func (*BlockMeta) Descriptor() ([]byte, []int)
func (*BlockMeta) XXX_Unmarshal(b []byte) error
func (*BlockMeta) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*BlockMeta) XXX_Merge(src p0.Message)
func (*BlockMeta) XXX_Size() int
func (*BlockMeta) XXX_DiscardUnknown()
func (*BlockMeta) GetBlockID() BlockID
func (*BlockMeta) GetBlockSize() int64
func (*BlockMeta) GetHeader() Header
func (*BlockMeta) GetNumTxs() int64
func (*BlockMeta) Marshal() (dAtA []byte, err error)
func (*BlockMeta) MarshalTo(dAtA []byte) (int, error)
func (*BlockMeta) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*BlockMeta) Size() (n int)
func (*BlockMeta) Unmarshal(dAtA []byte) error

type BlockParams struct {
	MaxBytes int64 "protobuf:\"varint,1,opt,name=max_bytes,json=maxBytes,proto3\" json:\"max_bytes,omitempty\""
	MaxGas   int64 "protobuf:\"varint,2,opt,name=max_gas,json=maxGas,proto3\" json:\"max_gas,omitempty\""
}

func (*BlockParams) Reset()
func (*BlockParams) String() string
func (*BlockParams) ProtoMessage()
func (*BlockParams) Descriptor() ([]byte, []int)
func (*BlockParams) XXX_Unmarshal(b []byte) error
func (*BlockParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*BlockParams) XXX_Merge(src p0.Message)
func (*BlockParams) XXX_Size() int
func (*BlockParams) XXX_DiscardUnknown()
func (*BlockParams) GetMaxBytes() int64
func (*BlockParams) GetMaxGas() int64
func (*BlockParams) Equal(that interface{}) bool
func (*BlockParams) Marshal() (dAtA []byte, err error)
func (*BlockParams) MarshalTo(dAtA []byte) (int, error)
func (*BlockParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*BlockParams) Size() (n int)
func (*BlockParams) Unmarshal(dAtA []byte) error

type CanonicalBlockID struct {
	Hash          []byte                 "protobuf:\"bytes,1,opt,name=hash,proto3\" json:\"hash,omitempty\""
	PartSetHeader CanonicalPartSetHeader "protobuf:\"bytes,2,opt,name=part_set_header,json=partSetHeader,proto3\" json:\"part_set_header\""
}

func (*CanonicalBlockID) Reset()
func (*CanonicalBlockID) String() string
func (*CanonicalBlockID) ProtoMessage()
func (*CanonicalBlockID) Descriptor() ([]byte, []int)
func (*CanonicalBlockID) XXX_Unmarshal(b []byte) error
func (*CanonicalBlockID) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*CanonicalBlockID) XXX_Merge(src p0.Message)
func (*CanonicalBlockID) XXX_Size() int
func (*CanonicalBlockID) XXX_DiscardUnknown()
func (*CanonicalBlockID) GetHash() []byte
func (*CanonicalBlockID) GetPartSetHeader() CanonicalPartSetHeader
func (*CanonicalBlockID) Marshal() (dAtA []byte, err error)
func (*CanonicalBlockID) MarshalTo(dAtA []byte) (int, error)
func (*CanonicalBlockID) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*CanonicalBlockID) Size() (n int)
func (*CanonicalBlockID) Unmarshal(dAtA []byte) error

type CanonicalPartSetHeader struct {
	Total uint32 "protobuf:\"varint,1,opt,name=total,proto3\" json:\"total,omitempty\""
	Hash  []byte "protobuf:\"bytes,2,opt,name=hash,proto3\" json:\"hash,omitempty\""
}

func (*CanonicalPartSetHeader) Reset()
func (*CanonicalPartSetHeader) String() string
func (*CanonicalPartSetHeader) ProtoMessage()
func (*CanonicalPartSetHeader) Descriptor() ([]byte, []int)
func (*CanonicalPartSetHeader) XXX_Unmarshal(b []byte) error
func (*CanonicalPartSetHeader) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*CanonicalPartSetHeader) XXX_Merge(src p0.Message)
func (*CanonicalPartSetHeader) XXX_Size() int
func (*CanonicalPartSetHeader) XXX_DiscardUnknown()
func (*CanonicalPartSetHeader) GetTotal() uint32
func (*CanonicalPartSetHeader) GetHash() []byte
func (*CanonicalPartSetHeader) Marshal() (dAtA []byte, err error)
func (*CanonicalPartSetHeader) MarshalTo(dAtA []byte) (int, error)
func (*CanonicalPartSetHeader) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*CanonicalPartSetHeader) Size() (n int)
func (*CanonicalPartSetHeader) Unmarshal(dAtA []byte) error

type CanonicalProposal struct {
	Type      SignedMsgType     "protobuf:\"varint,1,opt,name=type,proto3,enum=tendermint.types.SignedMsgType\" json:\"type,omitempty\""
	Height    int64             "protobuf:\"fixed64,2,opt,name=height,proto3\" json:\"height,omitempty\""
	Round     int64             "protobuf:\"fixed64,3,opt,name=round,proto3\" json:\"round,omitempty\""
	POLRound  int64             "protobuf:\"varint,4,opt,name=pol_round,json=polRound,proto3\" json:\"pol_round,omitempty\""
	BlockID   *CanonicalBlockID "protobuf:\"bytes,5,opt,name=block_id,json=blockId,proto3\" json:\"block_id,omitempty\""
	Timestamp p1.Time           "protobuf:\"bytes,6,opt,name=timestamp,proto3,stdtime\" json:\"timestamp\""
	ChainID   string            "protobuf:\"bytes,7,opt,name=chain_id,json=chainId,proto3\" json:\"chain_id,omitempty\""
}

func (*CanonicalProposal) Reset()
func (*CanonicalProposal) String() string
func (*CanonicalProposal) ProtoMessage()
func (*CanonicalProposal) Descriptor() ([]byte, []int)
func (*CanonicalProposal) XXX_Unmarshal(b []byte) error
func (*CanonicalProposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*CanonicalProposal) XXX_Merge(src p0.Message)
func (*CanonicalProposal) XXX_Size() int
func (*CanonicalProposal) XXX_DiscardUnknown()
func (*CanonicalProposal) GetType() SignedMsgType
func (*CanonicalProposal) GetHeight() int64
func (*CanonicalProposal) GetRound() int64
func (*CanonicalProposal) GetPOLRound() int64
func (*CanonicalProposal) GetBlockID() *CanonicalBlockID
func (*CanonicalProposal) GetTimestamp() p1.Time
func (*CanonicalProposal) GetChainID() string
func (*CanonicalProposal) Marshal() (dAtA []byte, err error)
func (*CanonicalProposal) MarshalTo(dAtA []byte) (int, error)
func (*CanonicalProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*CanonicalProposal) Size() (n int)
func (*CanonicalProposal) Unmarshal(dAtA []byte) error

type CanonicalVote struct {
	Type      SignedMsgType     "protobuf:\"varint,1,opt,name=type,proto3,enum=tendermint.types.SignedMsgType\" json:\"type,omitempty\""
	Height    int64             "protobuf:\"fixed64,2,opt,name=height,proto3\" json:\"height,omitempty\""
	Round     int64             "protobuf:\"fixed64,3,opt,name=round,proto3\" json:\"round,omitempty\""
	BlockID   *CanonicalBlockID "protobuf:\"bytes,4,opt,name=block_id,json=blockId,proto3\" json:\"block_id,omitempty\""
	Timestamp p1.Time           "protobuf:\"bytes,5,opt,name=timestamp,proto3,stdtime\" json:\"timestamp\""
	ChainID   string            "protobuf:\"bytes,6,opt,name=chain_id,json=chainId,proto3\" json:\"chain_id,omitempty\""
}

func (*CanonicalVote) Reset()
func (*CanonicalVote) String() string
func (*CanonicalVote) ProtoMessage()
func (*CanonicalVote) Descriptor() ([]byte, []int)
func (*CanonicalVote) XXX_Unmarshal(b []byte) error
func (*CanonicalVote) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*CanonicalVote) XXX_Merge(src p0.Message)
func (*CanonicalVote) XXX_Size() int
func (*CanonicalVote) XXX_DiscardUnknown()
func (*CanonicalVote) GetType() SignedMsgType
func (*CanonicalVote) GetHeight() int64
func (*CanonicalVote) GetRound() int64
func (*CanonicalVote) GetBlockID() *CanonicalBlockID
func (*CanonicalVote) GetTimestamp() p1.Time
func (*CanonicalVote) GetChainID() string
func (*CanonicalVote) Marshal() (dAtA []byte, err error)
func (*CanonicalVote) MarshalTo(dAtA []byte) (int, error)
func (*CanonicalVote) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*CanonicalVote) Size() (n int)
func (*CanonicalVote) Unmarshal(dAtA []byte) error

type CanonicalVoteExtension struct {
	Extension []byte "protobuf:\"bytes,1,opt,name=extension,proto3\" json:\"extension,omitempty\""
	Height    int64  "protobuf:\"fixed64,2,opt,name=height,proto3\" json:\"height,omitempty\""
	Round     int64  "protobuf:\"fixed64,3,opt,name=round,proto3\" json:\"round,omitempty\""
	ChainId   string "protobuf:\"bytes,4,opt,name=chain_id,json=chainId,proto3\" json:\"chain_id,omitempty\""
}

func (*CanonicalVoteExtension) Reset()
func (*CanonicalVoteExtension) String() string
func (*CanonicalVoteExtension) ProtoMessage()
func (*CanonicalVoteExtension) Descriptor() ([]byte, []int)
func (*CanonicalVoteExtension) XXX_Unmarshal(b []byte) error
func (*CanonicalVoteExtension) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*CanonicalVoteExtension) XXX_Merge(src p0.Message)
func (*CanonicalVoteExtension) XXX_Size() int
func (*CanonicalVoteExtension) XXX_DiscardUnknown()
func (*CanonicalVoteExtension) GetExtension() []byte
func (*CanonicalVoteExtension) GetHeight() int64
func (*CanonicalVoteExtension) GetRound() int64
func (*CanonicalVoteExtension) GetChainId() string
func (*CanonicalVoteExtension) Marshal() (dAtA []byte, err error)
func (*CanonicalVoteExtension) MarshalTo(dAtA []byte) (int, error)
func (*CanonicalVoteExtension) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*CanonicalVoteExtension) Size() (n int)
func (*CanonicalVoteExtension) Unmarshal(dAtA []byte) error

type Commit struct {
	Height     int64       "protobuf:\"varint,1,opt,name=height,proto3\" json:\"height,omitempty\""
	Round      int32       "protobuf:\"varint,2,opt,name=round,proto3\" json:\"round,omitempty\""
	BlockID    BlockID     "protobuf:\"bytes,3,opt,name=block_id,json=blockId,proto3\" json:\"block_id\""
	Signatures []CommitSig "protobuf:\"bytes,4,rep,name=signatures,proto3\" json:\"signatures\""
}

func (*Commit) Reset()
func (*Commit) String() string
func (*Commit) ProtoMessage()
func (*Commit) Descriptor() ([]byte, []int)
func (*Commit) XXX_Unmarshal(b []byte) error
func (*Commit) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Commit) XXX_Merge(src p0.Message)
func (*Commit) XXX_Size() int
func (*Commit) XXX_DiscardUnknown()
func (*Commit) GetHeight() int64
func (*Commit) GetRound() int32
func (*Commit) GetBlockID() BlockID
func (*Commit) GetSignatures() []CommitSig
func (*Commit) Marshal() (dAtA []byte, err error)
func (*Commit) MarshalTo(dAtA []byte) (int, error)
func (*Commit) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Commit) Size() (n int)
func (*Commit) Unmarshal(dAtA []byte) error

type CommitSig struct {
	BlockIdFlag      BlockIDFlag "protobuf:\"varint,1,opt,name=block_id_flag,json=blockIdFlag,proto3,enum=tendermint.types.BlockIDFlag\" json:\"block_id_flag,omitempty\""
	ValidatorAddress []byte      "protobuf:\"bytes,2,opt,name=validator_address,json=validatorAddress,proto3\" json:\"validator_address,omitempty\""
	Timestamp        p1.Time     "protobuf:\"bytes,3,opt,name=timestamp,proto3,stdtime\" json:\"timestamp\""
	Signature        []byte      "protobuf:\"bytes,4,opt,name=signature,proto3\" json:\"signature,omitempty\""
}

func (*CommitSig) Reset()
func (*CommitSig) String() string
func (*CommitSig) ProtoMessage()
func (*CommitSig) Descriptor() ([]byte, []int)
func (*CommitSig) XXX_Unmarshal(b []byte) error
func (*CommitSig) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*CommitSig) XXX_Merge(src p0.Message)
func (*CommitSig) XXX_Size() int
func (*CommitSig) XXX_DiscardUnknown()
func (*CommitSig) GetBlockIdFlag() BlockIDFlag
func (*CommitSig) GetValidatorAddress() []byte
func (*CommitSig) GetTimestamp() p1.Time
func (*CommitSig) GetSignature() []byte
func (*CommitSig) Marshal() (dAtA []byte, err error)
func (*CommitSig) MarshalTo(dAtA []byte) (int, error)
func (*CommitSig) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*CommitSig) Size() (n int)
func (*CommitSig) Unmarshal(dAtA []byte) error

type ConsensusParams struct {
	Block     *BlockParams     "protobuf:\"bytes,1,opt,name=block,proto3\" json:\"block,omitempty\""
	Evidence  *EvidenceParams  "protobuf:\"bytes,2,opt,name=evidence,proto3\" json:\"evidence,omitempty\""
	Validator *ValidatorParams "protobuf:\"bytes,3,opt,name=validator,proto3\" json:\"validator,omitempty\""
	Version   *VersionParams   "protobuf:\"bytes,4,opt,name=version,proto3\" json:\"version,omitempty\""
	Abci      *ABCIParams      "protobuf:\"bytes,5,opt,name=abci,proto3\" json:\"abci,omitempty\""
}

func (*ConsensusParams) Reset()
func (*ConsensusParams) String() string
func (*ConsensusParams) ProtoMessage()
func (*ConsensusParams) Descriptor() ([]byte, []int)
func (*ConsensusParams) XXX_Unmarshal(b []byte) error
func (*ConsensusParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ConsensusParams) XXX_Merge(src p0.Message)
func (*ConsensusParams) XXX_Size() int
func (*ConsensusParams) XXX_DiscardUnknown()
func (*ConsensusParams) GetBlock() *BlockParams
func (*ConsensusParams) GetEvidence() *EvidenceParams
func (*ConsensusParams) GetValidator() *ValidatorParams
func (*ConsensusParams) GetVersion() *VersionParams
func (*ConsensusParams) GetAbci() *ABCIParams
func (*ConsensusParams) Equal(that interface{}) bool
func (*ConsensusParams) Marshal() (dAtA []byte, err error)
func (*ConsensusParams) MarshalTo(dAtA []byte) (int, error)
func (*ConsensusParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ConsensusParams) Size() (n int)
func (*ConsensusParams) Unmarshal(dAtA []byte) error

type Data struct {
	Txs [][]byte "protobuf:\"bytes,1,rep,name=txs,proto3\" json:\"txs,omitempty\""
}

func (*Data) Reset()
func (*Data) String() string
func (*Data) ProtoMessage()
func (*Data) Descriptor() ([]byte, []int)
func (*Data) XXX_Unmarshal(b []byte) error
func (*Data) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Data) XXX_Merge(src p0.Message)
func (*Data) XXX_Size() int
func (*Data) XXX_DiscardUnknown()
func (*Data) GetTxs() [][]byte
func (*Data) Marshal() (dAtA []byte, err error)
func (*Data) MarshalTo(dAtA []byte) (int, error)
func (*Data) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Data) Size() (n int)
func (*Data) Unmarshal(dAtA []byte) error

type DuplicateVoteEvidence struct {
	VoteA            *Vote   "protobuf:\"bytes,1,opt,name=vote_a,json=voteA,proto3\" json:\"vote_a,omitempty\""
	VoteB            *Vote   "protobuf:\"bytes,2,opt,name=vote_b,json=voteB,proto3\" json:\"vote_b,omitempty\""
	TotalVotingPower int64   "protobuf:\"varint,3,opt,name=total_voting_power,json=totalVotingPower,proto3\" json:\"total_voting_power,omitempty\""
	ValidatorPower   int64   "protobuf:\"varint,4,opt,name=validator_power,json=validatorPower,proto3\" json:\"validator_power,omitempty\""
	Timestamp        p1.Time "protobuf:\"bytes,5,opt,name=timestamp,proto3,stdtime\" json:\"timestamp\""
}

func (*DuplicateVoteEvidence) Reset()
func (*DuplicateVoteEvidence) String() string
func (*DuplicateVoteEvidence) ProtoMessage()
func (*DuplicateVoteEvidence) Descriptor() ([]byte, []int)
func (*DuplicateVoteEvidence) XXX_Unmarshal(b []byte) error
func (*DuplicateVoteEvidence) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*DuplicateVoteEvidence) XXX_Merge(src p0.Message)
func (*DuplicateVoteEvidence) XXX_Size() int
func (*DuplicateVoteEvidence) XXX_DiscardUnknown()
func (*DuplicateVoteEvidence) GetVoteA() *Vote
func (*DuplicateVoteEvidence) GetVoteB() *Vote
func (*DuplicateVoteEvidence) GetTotalVotingPower() int64
func (*DuplicateVoteEvidence) GetValidatorPower() int64
func (*DuplicateVoteEvidence) GetTimestamp() p1.Time
func (*DuplicateVoteEvidence) Marshal() (dAtA []byte, err error)
func (*DuplicateVoteEvidence) MarshalTo(dAtA []byte) (int, error)
func (*DuplicateVoteEvidence) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*DuplicateVoteEvidence) Size() (n int)
func (*DuplicateVoteEvidence) Unmarshal(dAtA []byte) error

var ErrIntOverflowBlock error
var ErrIntOverflowCanonical error
var ErrIntOverflowEvents error
var ErrIntOverflowEvidence error
var ErrIntOverflowParams error
var ErrIntOverflowTypes error
var ErrIntOverflowValidator error
var ErrInvalidLengthBlock error
var ErrInvalidLengthCanonical error
var ErrInvalidLengthEvents error
var ErrInvalidLengthEvidence error
var ErrInvalidLengthParams error
var ErrInvalidLengthTypes error
var ErrInvalidLengthValidator error
var ErrUnexpectedEndOfGroupBlock error
var ErrUnexpectedEndOfGroupCanonical error
var ErrUnexpectedEndOfGroupEvents error
var ErrUnexpectedEndOfGroupEvidence error
var ErrUnexpectedEndOfGroupParams error
var ErrUnexpectedEndOfGroupTypes error
var ErrUnexpectedEndOfGroupValidator error

type EventDataRoundState struct {
	Height int64  "protobuf:\"varint,1,opt,name=height,proto3\" json:\"height,omitempty\""
	Round  int32  "protobuf:\"varint,2,opt,name=round,proto3\" json:\"round,omitempty\""
	Step   string "protobuf:\"bytes,3,opt,name=step,proto3\" json:\"step,omitempty\""
}

func (*EventDataRoundState) Reset()
func (*EventDataRoundState) String() string
func (*EventDataRoundState) ProtoMessage()
func (*EventDataRoundState) Descriptor() ([]byte, []int)
func (*EventDataRoundState) XXX_Unmarshal(b []byte) error
func (*EventDataRoundState) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*EventDataRoundState) XXX_Merge(src p0.Message)
func (*EventDataRoundState) XXX_Size() int
func (*EventDataRoundState) XXX_DiscardUnknown()
func (*EventDataRoundState) GetHeight() int64
func (*EventDataRoundState) GetRound() int32
func (*EventDataRoundState) GetStep() string
func (*EventDataRoundState) Marshal() (dAtA []byte, err error)
func (*EventDataRoundState) MarshalTo(dAtA []byte) (int, error)
func (*EventDataRoundState) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*EventDataRoundState) Size() (n int)
func (*EventDataRoundState) Unmarshal(dAtA []byte) error

type Evidence struct {
	Sum isEvidence_Sum "protobuf_oneof:\"sum\""
}

func (*Evidence) Reset()
func (*Evidence) String() string
func (*Evidence) ProtoMessage()
func (*Evidence) Descriptor() ([]byte, []int)
func (*Evidence) XXX_Unmarshal(b []byte) error
func (*Evidence) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Evidence) XXX_Merge(src p0.Message)
func (*Evidence) XXX_Size() int
func (*Evidence) XXX_DiscardUnknown()
func (*Evidence) GetSum() isEvidence_Sum
func (*Evidence) GetDuplicateVoteEvidence() *DuplicateVoteEvidence
func (*Evidence) GetLightClientAttackEvidence() *LightClientAttackEvidence
func (*Evidence) XXX_OneofWrappers() []interface{}
func (*Evidence) Marshal() (dAtA []byte, err error)
func (*Evidence) MarshalTo(dAtA []byte) (int, error)
func (*Evidence) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Evidence) Size() (n int)
func (*Evidence) Unmarshal(dAtA []byte) error

type EvidenceList struct {
	Evidence []Evidence "protobuf:\"bytes,1,rep,name=evidence,proto3\" json:\"evidence\""
}

func (*EvidenceList) Reset()
func (*EvidenceList) String() string
func (*EvidenceList) ProtoMessage()
func (*EvidenceList) Descriptor() ([]byte, []int)
func (*EvidenceList) XXX_Unmarshal(b []byte) error
func (*EvidenceList) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*EvidenceList) XXX_Merge(src p0.Message)
func (*EvidenceList) XXX_Size() int
func (*EvidenceList) XXX_DiscardUnknown()
func (*EvidenceList) GetEvidence() []Evidence
func (*EvidenceList) Marshal() (dAtA []byte, err error)
func (*EvidenceList) MarshalTo(dAtA []byte) (int, error)
func (*EvidenceList) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*EvidenceList) Size() (n int)
func (*EvidenceList) Unmarshal(dAtA []byte) error

type EvidenceParams struct {
	MaxAgeNumBlocks int64       "protobuf:\"varint,1,opt,name=max_age_num_blocks,json=maxAgeNumBlocks,proto3\" json:\"max_age_num_blocks,omitempty\""
	MaxAgeDuration  p1.Duration "protobuf:\"bytes,2,opt,name=max_age_duration,json=maxAgeDuration,proto3,stdduration\" json:\"max_age_duration\""
	MaxBytes        int64       "protobuf:\"varint,3,opt,name=max_bytes,json=maxBytes,proto3\" json:\"max_bytes,omitempty\""
}

func (*EvidenceParams) Reset()
func (*EvidenceParams) String() string
func (*EvidenceParams) ProtoMessage()
func (*EvidenceParams) Descriptor() ([]byte, []int)
func (*EvidenceParams) XXX_Unmarshal(b []byte) error
func (*EvidenceParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*EvidenceParams) XXX_Merge(src p0.Message)
func (*EvidenceParams) XXX_Size() int
func (*EvidenceParams) XXX_DiscardUnknown()
func (*EvidenceParams) GetMaxAgeNumBlocks() int64
func (*EvidenceParams) GetMaxAgeDuration() p1.Duration
func (*EvidenceParams) GetMaxBytes() int64
func (*EvidenceParams) Equal(that interface{}) bool
func (*EvidenceParams) Marshal() (dAtA []byte, err error)
func (*EvidenceParams) MarshalTo(dAtA []byte) (int, error)
func (*EvidenceParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*EvidenceParams) Size() (n int)
func (*EvidenceParams) Unmarshal(dAtA []byte) error

type Evidence_DuplicateVoteEvidence struct {
	DuplicateVoteEvidence *DuplicateVoteEvidence "protobuf:\"bytes,1,opt,name=duplicate_vote_evidence,json=duplicateVoteEvidence,proto3,oneof\" json:\"duplicate_vote_evidence,omitempty\""
}

func (*Evidence_DuplicateVoteEvidence) isEvidence_Sum()
func (*Evidence_DuplicateVoteEvidence) MarshalTo(dAtA []byte) (int, error)
func (*Evidence_DuplicateVoteEvidence) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Evidence_DuplicateVoteEvidence) Size() (n int)

type Evidence_LightClientAttackEvidence struct {
	LightClientAttackEvidence *LightClientAttackEvidence "protobuf:\"bytes,2,opt,name=light_client_attack_evidence,json=lightClientAttackEvidence,proto3,oneof\" json:\"light_client_attack_evidence,omitempty\""
}

func (*Evidence_LightClientAttackEvidence) isEvidence_Sum()
func (*Evidence_LightClientAttackEvidence) MarshalTo(dAtA []byte) (int, error)
func (*Evidence_LightClientAttackEvidence) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Evidence_LightClientAttackEvidence) Size() (n int)

type ExtendedCommit struct {
	Height             int64               "protobuf:\"varint,1,opt,name=height,proto3\" json:\"height,omitempty\""
	Round              int32               "protobuf:\"varint,2,opt,name=round,proto3\" json:\"round,omitempty\""
	BlockID            BlockID             "protobuf:\"bytes,3,opt,name=block_id,json=blockId,proto3\" json:\"block_id\""
	ExtendedSignatures []ExtendedCommitSig "protobuf:\"bytes,4,rep,name=extended_signatures,json=extendedSignatures,proto3\" json:\"extended_signatures\""
}

func (*ExtendedCommit) Reset()
func (*ExtendedCommit) String() string
func (*ExtendedCommit) ProtoMessage()
func (*ExtendedCommit) Descriptor() ([]byte, []int)
func (*ExtendedCommit) XXX_Unmarshal(b []byte) error
func (*ExtendedCommit) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ExtendedCommit) XXX_Merge(src p0.Message)
func (*ExtendedCommit) XXX_Size() int
func (*ExtendedCommit) XXX_DiscardUnknown()
func (*ExtendedCommit) GetHeight() int64
func (*ExtendedCommit) GetRound() int32
func (*ExtendedCommit) GetBlockID() BlockID
func (*ExtendedCommit) GetExtendedSignatures() []ExtendedCommitSig
func (*ExtendedCommit) Marshal() (dAtA []byte, err error)
func (*ExtendedCommit) MarshalTo(dAtA []byte) (int, error)
func (*ExtendedCommit) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ExtendedCommit) Size() (n int)
func (*ExtendedCommit) Unmarshal(dAtA []byte) error

type ExtendedCommitSig struct {
	BlockIdFlag        BlockIDFlag "protobuf:\"varint,1,opt,name=block_id_flag,json=blockIdFlag,proto3,enum=tendermint.types.BlockIDFlag\" json:\"block_id_flag,omitempty\""
	ValidatorAddress   []byte      "protobuf:\"bytes,2,opt,name=validator_address,json=validatorAddress,proto3\" json:\"validator_address,omitempty\""
	Timestamp          p1.Time     "protobuf:\"bytes,3,opt,name=timestamp,proto3,stdtime\" json:\"timestamp\""
	Signature          []byte      "protobuf:\"bytes,4,opt,name=signature,proto3\" json:\"signature,omitempty\""
	Extension          []byte      "protobuf:\"bytes,5,opt,name=extension,proto3\" json:\"extension,omitempty\""
	ExtensionSignature []byte      "protobuf:\"bytes,6,opt,name=extension_signature,json=extensionSignature,proto3\" json:\"extension_signature,omitempty\""
}

func (*ExtendedCommitSig) Reset()
func (*ExtendedCommitSig) String() string
func (*ExtendedCommitSig) ProtoMessage()
func (*ExtendedCommitSig) Descriptor() ([]byte, []int)
func (*ExtendedCommitSig) XXX_Unmarshal(b []byte) error
func (*ExtendedCommitSig) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ExtendedCommitSig) XXX_Merge(src p0.Message)
func (*ExtendedCommitSig) XXX_Size() int
func (*ExtendedCommitSig) XXX_DiscardUnknown()
func (*ExtendedCommitSig) GetBlockIdFlag() BlockIDFlag
func (*ExtendedCommitSig) GetValidatorAddress() []byte
func (*ExtendedCommitSig) GetTimestamp() p1.Time
func (*ExtendedCommitSig) GetSignature() []byte
func (*ExtendedCommitSig) GetExtension() []byte
func (*ExtendedCommitSig) GetExtensionSignature() []byte
func (*ExtendedCommitSig) Marshal() (dAtA []byte, err error)
func (*ExtendedCommitSig) MarshalTo(dAtA []byte) (int, error)
func (*ExtendedCommitSig) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ExtendedCommitSig) Size() (n int)
func (*ExtendedCommitSig) Unmarshal(dAtA []byte) error

type HashedParams struct {
	BlockMaxBytes int64 "protobuf:\"varint,1,opt,name=block_max_bytes,json=blockMaxBytes,proto3\" json:\"block_max_bytes,omitempty\""
	BlockMaxGas   int64 "protobuf:\"varint,2,opt,name=block_max_gas,json=blockMaxGas,proto3\" json:\"block_max_gas,omitempty\""
}

func (*HashedParams) Reset()
func (*HashedParams) String() string
func (*HashedParams) ProtoMessage()
func (*HashedParams) Descriptor() ([]byte, []int)
func (*HashedParams) XXX_Unmarshal(b []byte) error
func (*HashedParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*HashedParams) XXX_Merge(src p0.Message)
func (*HashedParams) XXX_Size() int
func (*HashedParams) XXX_DiscardUnknown()
func (*HashedParams) GetBlockMaxBytes() int64
func (*HashedParams) GetBlockMaxGas() int64
func (*HashedParams) Equal(that interface{}) bool
func (*HashedParams) Marshal() (dAtA []byte, err error)
func (*HashedParams) MarshalTo(dAtA []byte) (int, error)
func (*HashedParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*HashedParams) Size() (n int)
func (*HashedParams) Unmarshal(dAtA []byte) error

type Header struct {
	Version            p2.Consensus "protobuf:\"bytes,1,opt,name=version,proto3\" json:\"version\""
	ChainID            string       "protobuf:\"bytes,2,opt,name=chain_id,json=chainId,proto3\" json:\"chain_id,omitempty\""
	Height             int64        "protobuf:\"varint,3,opt,name=height,proto3\" json:\"height,omitempty\""
	Time               p1.Time      "protobuf:\"bytes,4,opt,name=time,proto3,stdtime\" json:\"time\""
	LastBlockId        BlockID      "protobuf:\"bytes,5,opt,name=last_block_id,json=lastBlockId,proto3\" json:\"last_block_id\""
	LastCommitHash     []byte       "protobuf:\"bytes,6,opt,name=last_commit_hash,json=lastCommitHash,proto3\" json:\"last_commit_hash,omitempty\""
	DataHash           []byte       "protobuf:\"bytes,7,opt,name=data_hash,json=dataHash,proto3\" json:\"data_hash,omitempty\""
	ValidatorsHash     []byte       "protobuf:\"bytes,8,opt,name=validators_hash,json=validatorsHash,proto3\" json:\"validators_hash,omitempty\""
	NextValidatorsHash []byte       "protobuf:\"bytes,9,opt,name=next_validators_hash,json=nextValidatorsHash,proto3\" json:\"next_validators_hash,omitempty\""
	ConsensusHash      []byte       "protobuf:\"bytes,10,opt,name=consensus_hash,json=consensusHash,proto3\" json:\"consensus_hash,omitempty\""
	AppHash            []byte       "protobuf:\"bytes,11,opt,name=app_hash,json=appHash,proto3\" json:\"app_hash,omitempty\""
	LastResultsHash    []byte       "protobuf:\"bytes,12,opt,name=last_results_hash,json=lastResultsHash,proto3\" json:\"last_results_hash,omitempty\""
	EvidenceHash       []byte       "protobuf:\"bytes,13,opt,name=evidence_hash,json=evidenceHash,proto3\" json:\"evidence_hash,omitempty\""
	ProposerAddress    []byte       "protobuf:\"bytes,14,opt,name=proposer_address,json=proposerAddress,proto3\" json:\"proposer_address,omitempty\""
}

func (*Header) Reset()
func (*Header) String() string
func (*Header) ProtoMessage()
func (*Header) Descriptor() ([]byte, []int)
func (*Header) XXX_Unmarshal(b []byte) error
func (*Header) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Header) XXX_Merge(src p0.Message)
func (*Header) XXX_Size() int
func (*Header) XXX_DiscardUnknown()
func (*Header) GetVersion() p2.Consensus
func (*Header) GetChainID() string
func (*Header) GetHeight() int64
func (*Header) GetTime() p1.Time
func (*Header) GetLastBlockId() BlockID
func (*Header) GetLastCommitHash() []byte
func (*Header) GetDataHash() []byte
func (*Header) GetValidatorsHash() []byte
func (*Header) GetNextValidatorsHash() []byte
func (*Header) GetConsensusHash() []byte
func (*Header) GetAppHash() []byte
func (*Header) GetLastResultsHash() []byte
func (*Header) GetEvidenceHash() []byte
func (*Header) GetProposerAddress() []byte
func (*Header) Marshal() (dAtA []byte, err error)
func (*Header) MarshalTo(dAtA []byte) (int, error)
func (*Header) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Header) Size() (n int)
func (*Header) Unmarshal(dAtA []byte) error

type LightBlock struct {
	SignedHeader *SignedHeader "protobuf:\"bytes,1,opt,name=signed_header,json=signedHeader,proto3\" json:\"signed_header,omitempty\""
	ValidatorSet *ValidatorSet "protobuf:\"bytes,2,opt,name=validator_set,json=validatorSet,proto3\" json:\"validator_set,omitempty\""
}

func (*LightBlock) Reset()
func (*LightBlock) String() string
func (*LightBlock) ProtoMessage()
func (*LightBlock) Descriptor() ([]byte, []int)
func (*LightBlock) XXX_Unmarshal(b []byte) error
func (*LightBlock) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*LightBlock) XXX_Merge(src p0.Message)
func (*LightBlock) XXX_Size() int
func (*LightBlock) XXX_DiscardUnknown()
func (*LightBlock) GetSignedHeader() *SignedHeader
func (*LightBlock) GetValidatorSet() *ValidatorSet
func (*LightBlock) Marshal() (dAtA []byte, err error)
func (*LightBlock) MarshalTo(dAtA []byte) (int, error)
func (*LightBlock) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*LightBlock) Size() (n int)
func (*LightBlock) Unmarshal(dAtA []byte) error

type LightClientAttackEvidence struct {
	ConflictingBlock    *LightBlock  "protobuf:\"bytes,1,opt,name=conflicting_block,json=conflictingBlock,proto3\" json:\"conflicting_block,omitempty\""
	CommonHeight        int64        "protobuf:\"varint,2,opt,name=common_height,json=commonHeight,proto3\" json:\"common_height,omitempty\""
	ByzantineValidators []*Validator "protobuf:\"bytes,3,rep,name=byzantine_validators,json=byzantineValidators,proto3\" json:\"byzantine_validators,omitempty\""
	TotalVotingPower    int64        "protobuf:\"varint,4,opt,name=total_voting_power,json=totalVotingPower,proto3\" json:\"total_voting_power,omitempty\""
	Timestamp           p1.Time      "protobuf:\"bytes,5,opt,name=timestamp,proto3,stdtime\" json:\"timestamp\""
}

func (*LightClientAttackEvidence) Reset()
func (*LightClientAttackEvidence) String() string
func (*LightClientAttackEvidence) ProtoMessage()
func (*LightClientAttackEvidence) Descriptor() ([]byte, []int)
func (*LightClientAttackEvidence) XXX_Unmarshal(b []byte) error
func (*LightClientAttackEvidence) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*LightClientAttackEvidence) XXX_Merge(src p0.Message)
func (*LightClientAttackEvidence) XXX_Size() int
func (*LightClientAttackEvidence) XXX_DiscardUnknown()
func (*LightClientAttackEvidence) GetConflictingBlock() *LightBlock
func (*LightClientAttackEvidence) GetCommonHeight() int64
func (*LightClientAttackEvidence) GetByzantineValidators() []*Validator
func (*LightClientAttackEvidence) GetTotalVotingPower() int64
func (*LightClientAttackEvidence) GetTimestamp() p1.Time
func (*LightClientAttackEvidence) Marshal() (dAtA []byte, err error)
func (*LightClientAttackEvidence) MarshalTo(dAtA []byte) (int, error)
func (*LightClientAttackEvidence) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*LightClientAttackEvidence) Size() (n int)
func (*LightClientAttackEvidence) Unmarshal(dAtA []byte) error
func NewPopulatedValidatorParams(r randyParams, easy bool) *ValidatorParams
func NewPopulatedVersionParams(r randyParams, easy bool) *VersionParams

type Part struct {
	Index uint32   "protobuf:\"varint,1,opt,name=index,proto3\" json:\"index,omitempty\""
	Bytes []byte   "protobuf:\"bytes,2,opt,name=bytes,proto3\" json:\"bytes,omitempty\""
	Proof p3.Proof "protobuf:\"bytes,3,opt,name=proof,proto3\" json:\"proof\""
}

func (*Part) Reset()
func (*Part) String() string
func (*Part) ProtoMessage()
func (*Part) Descriptor() ([]byte, []int)
func (*Part) XXX_Unmarshal(b []byte) error
func (*Part) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Part) XXX_Merge(src p0.Message)
func (*Part) XXX_Size() int
func (*Part) XXX_DiscardUnknown()
func (*Part) GetIndex() uint32
func (*Part) GetBytes() []byte
func (*Part) GetProof() p3.Proof
func (*Part) Marshal() (dAtA []byte, err error)
func (*Part) MarshalTo(dAtA []byte) (int, error)
func (*Part) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Part) Size() (n int)
func (*Part) Unmarshal(dAtA []byte) error

type PartSetHeader struct {
	Total uint32 "protobuf:\"varint,1,opt,name=total,proto3\" json:\"total,omitempty\""
	Hash  []byte "protobuf:\"bytes,2,opt,name=hash,proto3\" json:\"hash,omitempty\""
}

func (*PartSetHeader) Reset()
func (*PartSetHeader) String() string
func (*PartSetHeader) ProtoMessage()
func (*PartSetHeader) Descriptor() ([]byte, []int)
func (*PartSetHeader) XXX_Unmarshal(b []byte) error
func (*PartSetHeader) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*PartSetHeader) XXX_Merge(src p0.Message)
func (*PartSetHeader) XXX_Size() int
func (*PartSetHeader) XXX_DiscardUnknown()
func (*PartSetHeader) GetTotal() uint32
func (*PartSetHeader) GetHash() []byte
func (*PartSetHeader) Marshal() (dAtA []byte, err error)
func (*PartSetHeader) MarshalTo(dAtA []byte) (int, error)
func (*PartSetHeader) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PartSetHeader) Size() (n int)
func (*PartSetHeader) Unmarshal(dAtA []byte) error

const PrecommitType SignedMsgType = 2
const PrevoteType SignedMsgType = 1

type Proposal struct {
	Type      SignedMsgType "protobuf:\"varint,1,opt,name=type,proto3,enum=tendermint.types.SignedMsgType\" json:\"type,omitempty\""
	Height    int64         "protobuf:\"varint,2,opt,name=height,proto3\" json:\"height,omitempty\""
	Round     int32         "protobuf:\"varint,3,opt,name=round,proto3\" json:\"round,omitempty\""
	PolRound  int32         "protobuf:\"varint,4,opt,name=pol_round,json=polRound,proto3\" json:\"pol_round,omitempty\""
	BlockID   BlockID       "protobuf:\"bytes,5,opt,name=block_id,json=blockId,proto3\" json:\"block_id\""
	Timestamp p1.Time       "protobuf:\"bytes,6,opt,name=timestamp,proto3,stdtime\" json:\"timestamp\""
	Signature []byte        "protobuf:\"bytes,7,opt,name=signature,proto3\" json:\"signature,omitempty\""
}

func (*Proposal) Reset()
func (*Proposal) String() string
func (*Proposal) ProtoMessage()
func (*Proposal) Descriptor() ([]byte, []int)
func (*Proposal) XXX_Unmarshal(b []byte) error
func (*Proposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Proposal) XXX_Merge(src p0.Message)
func (*Proposal) XXX_Size() int
func (*Proposal) XXX_DiscardUnknown()
func (*Proposal) GetType() SignedMsgType
func (*Proposal) GetHeight() int64
func (*Proposal) GetRound() int32
func (*Proposal) GetPolRound() int32
func (*Proposal) GetBlockID() BlockID
func (*Proposal) GetTimestamp() p1.Time
func (*Proposal) GetSignature() []byte
func (*Proposal) Marshal() (dAtA []byte, err error)
func (*Proposal) MarshalTo(dAtA []byte) (int, error)
func (*Proposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Proposal) Size() (n int)
func (*Proposal) Unmarshal(dAtA []byte) error

const ProposalType SignedMsgType = 32

type SignedHeader struct {
	Header *Header "protobuf:\"bytes,1,opt,name=header,proto3\" json:\"header,omitempty\""
	Commit *Commit "protobuf:\"bytes,2,opt,name=commit,proto3\" json:\"commit,omitempty\""
}

func (*SignedHeader) Reset()
func (*SignedHeader) String() string
func (*SignedHeader) ProtoMessage()
func (*SignedHeader) Descriptor() ([]byte, []int)
func (*SignedHeader) XXX_Unmarshal(b []byte) error
func (*SignedHeader) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SignedHeader) XXX_Merge(src p0.Message)
func (*SignedHeader) XXX_Size() int
func (*SignedHeader) XXX_DiscardUnknown()
func (*SignedHeader) GetHeader() *Header
func (*SignedHeader) GetCommit() *Commit
func (*SignedHeader) Marshal() (dAtA []byte, err error)
func (*SignedHeader) MarshalTo(dAtA []byte) (int, error)
func (*SignedHeader) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignedHeader) Size() (n int)
func (*SignedHeader) Unmarshal(dAtA []byte) error

type SignedMsgType int32

func (SignedMsgType) String() string
func (SignedMsgType) EnumDescriptor() ([]byte, []int)

var SignedMsgType_name map[int32]string
var SignedMsgType_value map[string]int32

type SimpleValidator struct {
	PubKey      *p3.PublicKey "protobuf:\"bytes,1,opt,name=pub_key,json=pubKey,proto3\" json:\"pub_key,omitempty\""
	VotingPower int64         "protobuf:\"varint,2,opt,name=voting_power,json=votingPower,proto3\" json:\"voting_power,omitempty\""
}

func (*SimpleValidator) Reset()
func (*SimpleValidator) String() string
func (*SimpleValidator) ProtoMessage()
func (*SimpleValidator) Descriptor() ([]byte, []int)
func (*SimpleValidator) XXX_Unmarshal(b []byte) error
func (*SimpleValidator) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SimpleValidator) XXX_Merge(src p0.Message)
func (*SimpleValidator) XXX_Size() int
func (*SimpleValidator) XXX_DiscardUnknown()
func (*SimpleValidator) GetPubKey() *p3.PublicKey
func (*SimpleValidator) GetVotingPower() int64
func (*SimpleValidator) Marshal() (dAtA []byte, err error)
func (*SimpleValidator) MarshalTo(dAtA []byte) (int, error)
func (*SimpleValidator) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SimpleValidator) Size() (n int)
func (*SimpleValidator) Unmarshal(dAtA []byte) error

type TxProof struct {
	RootHash []byte    "protobuf:\"bytes,1,opt,name=root_hash,json=rootHash,proto3\" json:\"root_hash,omitempty\""
	Data     []byte    "protobuf:\"bytes,2,opt,name=data,proto3\" json:\"data,omitempty\""
	Proof    *p3.Proof "protobuf:\"bytes,3,opt,name=proof,proto3\" json:\"proof,omitempty\""
}

func (*TxProof) Reset()
func (*TxProof) String() string
func (*TxProof) ProtoMessage()
func (*TxProof) Descriptor() ([]byte, []int)
func (*TxProof) XXX_Unmarshal(b []byte) error
func (*TxProof) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxProof) XXX_Merge(src p0.Message)
func (*TxProof) XXX_Size() int
func (*TxProof) XXX_DiscardUnknown()
func (*TxProof) GetRootHash() []byte
func (*TxProof) GetData() []byte
func (*TxProof) GetProof() *p3.Proof
func (*TxProof) Marshal() (dAtA []byte, err error)
func (*TxProof) MarshalTo(dAtA []byte) (int, error)
func (*TxProof) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxProof) Size() (n int)
func (*TxProof) Unmarshal(dAtA []byte) error

const UnknownType SignedMsgType = 0

type Validator struct {
	Address          []byte       "protobuf:\"bytes,1,opt,name=address,proto3\" json:\"address,omitempty\""
	PubKey           p3.PublicKey "protobuf:\"bytes,2,opt,name=pub_key,json=pubKey,proto3\" json:\"pub_key\""
	VotingPower      int64        "protobuf:\"varint,3,opt,name=voting_power,json=votingPower,proto3\" json:\"voting_power,omitempty\""
	ProposerPriority int64        "protobuf:\"varint,4,opt,name=proposer_priority,json=proposerPriority,proto3\" json:\"proposer_priority,omitempty\""
}

func (*Validator) Reset()
func (*Validator) String() string
func (*Validator) ProtoMessage()
func (*Validator) Descriptor() ([]byte, []int)
func (*Validator) XXX_Unmarshal(b []byte) error
func (*Validator) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Validator) XXX_Merge(src p0.Message)
func (*Validator) XXX_Size() int
func (*Validator) XXX_DiscardUnknown()
func (*Validator) GetAddress() []byte
func (*Validator) GetPubKey() p3.PublicKey
func (*Validator) GetVotingPower() int64
func (*Validator) GetProposerPriority() int64
func (*Validator) Marshal() (dAtA []byte, err error)
func (*Validator) MarshalTo(dAtA []byte) (int, error)
func (*Validator) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Validator) Size() (n int)
func (*Validator) Unmarshal(dAtA []byte) error

type ValidatorParams struct {
	PubKeyTypes []string "protobuf:\"bytes,1,rep,name=pub_key_types,json=pubKeyTypes,proto3\" json:\"pub_key_types,omitempty\""
}

func (*ValidatorParams) Reset()
func (*ValidatorParams) String() string
func (*ValidatorParams) ProtoMessage()
func (*ValidatorParams) Descriptor() ([]byte, []int)
func (*ValidatorParams) XXX_Unmarshal(b []byte) error
func (*ValidatorParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ValidatorParams) XXX_Merge(src p0.Message)
func (*ValidatorParams) XXX_Size() int
func (*ValidatorParams) XXX_DiscardUnknown()
func (*ValidatorParams) GetPubKeyTypes() []string
func (*ValidatorParams) Equal(that interface{}) bool
func (*ValidatorParams) Marshal() (dAtA []byte, err error)
func (*ValidatorParams) MarshalTo(dAtA []byte) (int, error)
func (*ValidatorParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ValidatorParams) Size() (n int)
func (*ValidatorParams) Unmarshal(dAtA []byte) error

type ValidatorSet struct {
	Validators       []*Validator "protobuf:\"bytes,1,rep,name=validators,proto3\" json:\"validators,omitempty\""
	Proposer         *Validator   "protobuf:\"bytes,2,opt,name=proposer,proto3\" json:\"proposer,omitempty\""
	TotalVotingPower int64        "protobuf:\"varint,3,opt,name=total_voting_power,json=totalVotingPower,proto3\" json:\"total_voting_power,omitempty\""
}

func (*ValidatorSet) Reset()
func (*ValidatorSet) String() string
func (*ValidatorSet) ProtoMessage()
func (*ValidatorSet) Descriptor() ([]byte, []int)
func (*ValidatorSet) XXX_Unmarshal(b []byte) error
func (*ValidatorSet) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ValidatorSet) XXX_Merge(src p0.Message)
func (*ValidatorSet) XXX_Size() int
func (*ValidatorSet) XXX_DiscardUnknown()
func (*ValidatorSet) GetValidators() []*Validator
func (*ValidatorSet) GetProposer() *Validator
func (*ValidatorSet) GetTotalVotingPower() int64
func (*ValidatorSet) Marshal() (dAtA []byte, err error)
func (*ValidatorSet) MarshalTo(dAtA []byte) (int, error)
func (*ValidatorSet) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ValidatorSet) Size() (n int)
func (*ValidatorSet) Unmarshal(dAtA []byte) error

type VersionParams struct {
	App uint64 "protobuf:\"varint,1,opt,name=app,proto3\" json:\"app,omitempty\""
}

func (*VersionParams) Reset()
func (*VersionParams) String() string
func (*VersionParams) ProtoMessage()
func (*VersionParams) Descriptor() ([]byte, []int)
func (*VersionParams) XXX_Unmarshal(b []byte) error
func (*VersionParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*VersionParams) XXX_Merge(src p0.Message)
func (*VersionParams) XXX_Size() int
func (*VersionParams) XXX_DiscardUnknown()
func (*VersionParams) GetApp() uint64
func (*VersionParams) Equal(that interface{}) bool
func (*VersionParams) Marshal() (dAtA []byte, err error)
func (*VersionParams) MarshalTo(dAtA []byte) (int, error)
func (*VersionParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*VersionParams) Size() (n int)
func (*VersionParams) Unmarshal(dAtA []byte) error

type Vote struct {
	Type               SignedMsgType "protobuf:\"varint,1,opt,name=type,proto3,enum=tendermint.types.SignedMsgType\" json:\"type,omitempty\""
	Height             int64         "protobuf:\"varint,2,opt,name=height,proto3\" json:\"height,omitempty\""
	Round              int32         "protobuf:\"varint,3,opt,name=round,proto3\" json:\"round,omitempty\""
	BlockID            BlockID       "protobuf:\"bytes,4,opt,name=block_id,json=blockId,proto3\" json:\"block_id\""
	Timestamp          p1.Time       "protobuf:\"bytes,5,opt,name=timestamp,proto3,stdtime\" json:\"timestamp\""
	ValidatorAddress   []byte        "protobuf:\"bytes,6,opt,name=validator_address,json=validatorAddress,proto3\" json:\"validator_address,omitempty\""
	ValidatorIndex     int32         "protobuf:\"varint,7,opt,name=validator_index,json=validatorIndex,proto3\" json:\"validator_index,omitempty\""
	Signature          []byte        "protobuf:\"bytes,8,opt,name=signature,proto3\" json:\"signature,omitempty\""
	Extension          []byte        "protobuf:\"bytes,9,opt,name=extension,proto3\" json:\"extension,omitempty\""
	ExtensionSignature []byte        "protobuf:\"bytes,10,opt,name=extension_signature,json=extensionSignature,proto3\" json:\"extension_signature,omitempty\""
}

func (*Vote) Reset()
func (*Vote) String() string
func (*Vote) ProtoMessage()
func (*Vote) Descriptor() ([]byte, []int)
func (*Vote) XXX_Unmarshal(b []byte) error
func (*Vote) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Vote) XXX_Merge(src p0.Message)
func (*Vote) XXX_Size() int
func (*Vote) XXX_DiscardUnknown()
func (*Vote) GetType() SignedMsgType
func (*Vote) GetHeight() int64
func (*Vote) GetRound() int32
func (*Vote) GetBlockID() BlockID
func (*Vote) GetTimestamp() p1.Time
func (*Vote) GetValidatorAddress() []byte
func (*Vote) GetValidatorIndex() int32
func (*Vote) GetSignature() []byte
func (*Vote) GetExtension() []byte
func (*Vote) GetExtensionSignature() []byte
func (*Vote) Marshal() (dAtA []byte, err error)
func (*Vote) MarshalTo(dAtA []byte) (int, error)
func (*Vote) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Vote) Size() (n int)
func (*Vote) Unmarshal(dAtA []byte) error

type isEvidence_Sum interface {
	MarshalTo([]byte) (int, error)
	Size() int
	isEvidence_Sum()
}
type randyParams interface {
	Float32() float32
	Float64() float64
	Int31() int32
	Int63() int64
	Intn(n int) int
	Uint32() uint32
}
