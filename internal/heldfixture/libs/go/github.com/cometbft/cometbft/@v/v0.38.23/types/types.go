// Declarations of github.com/cometbft/cometbft/types at v0.38.23 (declarations only, no body).

package types

import (
	p16 "bytes"
	p9 "context"
	p11 "encoding/json"
	p0 "github.com/cometbft/cometbft/abci/types"
	p12 "github.com/cometbft/cometbft/crypto"
	p1 "github.com/cometbft/cometbft/crypto/merkle"
	p10 "github.com/cometbft/cometbft/libs/bits"
	p2 "github.com/cometbft/cometbft/libs/bytes"
	p8 "github.com/cometbft/cometbft/libs/log"
	p17 "github.com/cometbft/cometbft/libs/math"
	p7 "github.com/cometbft/cometbft/libs/pubsub"
	p6 "github.com/cometbft/cometbft/libs/service"
	p3 "github.com/cometbft/cometbft/libs/sync"
	p4 "github.com/cometbft/cometbft/proto/tendermint/types"
	p13 "github.com/cometbft/cometbft/proto/tendermint/version"
	p15 "io"
	p14 "testing"
	p5 "time"
)

type ABCIParams struct {
	VoteExtensionsEnableHeight int64 "json:\"vote_extensions_enable_height\""
}

func (ABCIParams) VoteExtensionsEnabled(h int64) bool

const ABCIPubKeyTypeEd25519 = "ed25519"
const ABCIPubKeyTypeSecp256k1 = "secp256k1"

var ABCIPubKeyTypesToNames map[string]string

type ABCIResults []*p0.ExecTxResult

func (ABCIResults) Hash() []byte
func (ABCIResults) ProveResult(i int) p1.Proof
func (ABCIResults) toByteSlices() [][]byte

type Address = p2.HexBytes
type Block struct {
	mtx          p3.Mutex
	verifiedHash p2.HexBytes
	Header       "json:\"header\""
	Data         "json:\"data\""
	Evidence     EvidenceData "json:\"evidence\""
	LastCommit   *Commit      "json:\"last_commit\""
}

func (*Block) ValidateBasic() error
func (*Block) fillHeader()
func (*Block) Hash() p2.HexBytes
func (*Block) MakePartSet(partSize uint32) (*PartSet, error)
func (*Block) HashesTo(hash []byte) bool
func (*Block) Size() int
func (*Block) String() string
func (*Block) StringIndented(indent string) string
func (*Block) StringShort() string
func (*Block) ToProto() (*p4.Block, error)

type BlockEventPublisher interface {
	PublishEventNewBlock(block EventDataNewBlock) error
	PublishEventNewBlockEvents(events EventDataNewBlockEvents) error
	PublishEventNewBlockHeader(header EventDataNewBlockHeader) error
	PublishEventNewEvidence(evidence EventDataNewEvidence) error
	PublishEventTx(EventDataTx) error
	PublishEventValidatorSetUpdates(EventDataValidatorSetUpdates) error
}

func BlockFromProto(bp *p4.Block) (*Block, error)

const BlockHeightKey = "block.height"

type BlockID struct {
	Hash          p2.HexBytes   "json:\"hash\""
	PartSetHeader PartSetHeader "json:\"parts\""
}

func (BlockID) Equals(other BlockID) bool
func (BlockID) Key() string
func (BlockID) ValidateBasic() error
func (BlockID) IsZero() bool
func (BlockID) IsComplete() bool
func (BlockID) String() string
func (*BlockID) ToProto() p4.BlockID

type BlockIDFlag byte

const BlockIDFlagAbsent BlockIDFlag = 1
const BlockIDFlagCommit BlockIDFlag = 2
const BlockIDFlagNil BlockIDFlag = 3

func BlockIDFromProto(bID *p4.BlockID) (*BlockID, error)

type BlockMeta struct {
	BlockID   BlockID "json:\"block_id\""
	BlockSize int     "json:\"block_size\""
	Header    Header  "json:\"header\""
	NumTxs    int     "json:\"num_txs\""
}

func (*BlockMeta) ToProto() *p4.BlockMeta
func (*BlockMeta) ValidateBasic() error
func BlockMetaFromProto(pb *p4.BlockMeta) (*BlockMeta, error)
func BlockMetaFromTrustedProto(pb *p4.BlockMeta) (*BlockMeta, error)

type BlockParams struct {
	MaxBytes int64 "json:\"max_bytes\""
	MaxGas   int64 "json:\"max_gas\""
}

const BlockPartSizeBytes uint32 = 65536

func CanonicalTime(t p5.Time) string
func CanonicalizeBlockID(bid p4.BlockID) *p4.CanonicalBlockID
func CanonicalizePartSetHeader(psh p4.PartSetHeader) p4.CanonicalPartSetHeader
func CanonicalizeProposal(chainID string, proposal *p4.Proposal) p4.CanonicalProposal
func CanonicalizeVote(chainID string, vote *p4.Vote) p4.CanonicalVote
func CanonicalizeVoteExtension(chainID string, vote *p4.Vote) p4.CanonicalVoteExtension

type Commit struct {
	Height     int64       "json:\"height\""
	Round      int32       "json:\"round\""
	BlockID    BlockID     "json:\"block_id\""
	Signatures []CommitSig "json:\"signatures\""
	hash       p2.HexBytes
}

func (*Commit) Clone() *Commit
func (*Commit) GetVote(valIdx int32) *Vote
func (*Commit) VoteSignBytes(chainID string, valIdx int32) []byte
func (*Commit) Size() int
func (*Commit) ValidateBasic() error
func (*Commit) Hash() p2.HexBytes
func (*Commit) WrappedExtendedCommit() *ExtendedCommit
func (*Commit) StringIndented(indent string) string
func (*Commit) ToProto() *p4.Commit
func (*Commit) ToVoteSet(chainID string, vals *ValidatorSet) *VoteSet
func CommitFromProto(cp *p4.Commit) (*Commit, error)

type CommitSig struct {
	BlockIDFlag      BlockIDFlag "json:\"block_id_flag\""
	ValidatorAddress Address     "json:\"validator_address\""
	Timestamp        p5.Time     "json:\"timestamp\""
	Signature        []byte      "json:\"signature\""
}

func (CommitSig) String() string
func (CommitSig) BlockID(commitBlockID BlockID) BlockID
func (CommitSig) ValidateBasic() error
func (*CommitSig) ToProto() *p4.CommitSig
func (*CommitSig) FromProto(csp p4.CommitSig) error
func ComputeProtoSizeForTxs(txs []Tx) int64

type ConsensusParams struct {
	Block     BlockParams     "json:\"block\""
	Evidence  EvidenceParams  "json:\"evidence\""
	Validator ValidatorParams "json:\"validator\""
	Version   VersionParams   "json:\"version\""
	ABCI      ABCIParams      "json:\"abci\""
}

func (ConsensusParams) ValidateBasic() error
func (ConsensusParams) ValidateUpdate(updated *p4.ConsensusParams, h int64) error
func (ConsensusParams) Hash() []byte
func (ConsensusParams) Update(params2 *p4.ConsensusParams) ConsensusParams
func (*ConsensusParams) ToProto() p4.ConsensusParams
func ConsensusParamsFromProto(pbParams p4.ConsensusParams) ConsensusParams

type Data struct {
	Txs  Txs "json:\"txs\""
	hash p2.HexBytes
}

func (*Data) Hash() p2.HexBytes
func (*Data) StringIndented(indent string) string
func (*Data) ToProto() p4.Data
func DataFromProto(dp *p4.Data) (Data, error)
func DefaultABCIParams() ABCIParams
func DefaultBlockParams() BlockParams
func DefaultConsensusParams() *ConsensusParams
func DefaultEvidenceParams() EvidenceParams
func DefaultValidatorParams() ValidatorParams
func DefaultVersionParams() VersionParams

type DuplicateVoteEvidence struct {
	VoteA            *Vote "json:\"vote_a\""
	VoteB            *Vote "json:\"vote_b\""
	TotalVotingPower int64
	ValidatorPower   int64
	Timestamp        p5.Time
}

func (*DuplicateVoteEvidence) ABCI() []p0.Misbehavior
func (*DuplicateVoteEvidence) Bytes() []byte
func (*DuplicateVoteEvidence) Hash() []byte
func (*DuplicateVoteEvidence) Height() int64
func (*DuplicateVoteEvidence) String() string
func (*DuplicateVoteEvidence) Time() p5.Time
func (*DuplicateVoteEvidence) ValidateBasic() error
func (*DuplicateVoteEvidence) ToProto() *p4.DuplicateVoteEvidence
func DuplicateVoteEvidenceFromProto(pb *p4.DuplicateVoteEvidence) (*DuplicateVoteEvidence, error)

type ErrEvidenceOverflow struct {
	Max int64
	Got int64
}

func (*ErrEvidenceOverflow) Error() string

var ErrInvalidBlockPartHash error
var ErrInvalidBlockPartSignature error

type ErrInvalidCommitHeight struct {
	Expected int64
	Actual   int64
}

func (ErrInvalidCommitHeight) Error() string

type ErrInvalidCommitSignatures struct {
	Expected int
	Actual   int
}

func (ErrInvalidCommitSignatures) Error() string

type ErrInvalidEvidence struct {
	Evidence Evidence
	Reason   error
}

func (*ErrInvalidEvidence) Error() string

type ErrInvalidPart struct{ Reason error }

func (ErrInvalidPart) Error() string
func (ErrInvalidPart) Unwrap() error

var ErrInvalidVoteExtension error

type ErrNotEnoughVotingPowerSigned struct {
	Got    int64
	Needed int64
}

func (ErrNotEnoughVotingPowerSigned) Error() string

var ErrPartInvalidSize error
var ErrPartSetInvalidProof error
var ErrPartSetUnexpectedIndex error
var ErrPartTooBig error
var ErrProposerNotInVals error
var ErrTotalVotingPowerOverflow error

type ErrVoteConflictingVotes struct {
	VoteA *Vote
	VoteB *Vote
}

func (*ErrVoteConflictingVotes) Error() string

var ErrVoteExtensionAbsent error

type ErrVoteExtensionInvalid struct{ ExtSignature []byte }

func (*ErrVoteExtensionInvalid) Error() string

var ErrVoteInvalidBlockHash error
var ErrVoteInvalidSignature error
var ErrVoteInvalidValidatorAddress error
var ErrVoteInvalidValidatorIndex error
var ErrVoteNil error
var ErrVoteNonDeterministicSignature error
var ErrVoteUnexpectedStep error

type ErroringMockPV struct{ MockPV }

func (*ErroringMockPV) SignVote(string, *p4.Vote) error
func (*ErroringMockPV) SignProposal(string, *p4.Proposal) error

var ErroringMockPVErr error

type EventBus struct {
	p6.BaseService
	pubsub *p7.Server
}

func (*EventBus) SetLogger(l p8.Logger)
func (*EventBus) OnStart() error
func (*EventBus) OnStop()
func (*EventBus) NumClients() int
func (*EventBus) NumClientSubscriptions(clientID string) int
func (*EventBus) Subscribe(ctx p9.Context, subscriber string, query p7.Query, outCapacity ...int) (Subscription, error)
func (*EventBus) SubscribeUnbuffered(ctx p9.Context, subscriber string, query p7.Query) (Subscription, error)
func (*EventBus) Unsubscribe(ctx p9.Context, subscriber string, query p7.Query) error
func (*EventBus) UnsubscribeAll(ctx p9.Context, subscriber string) error
func (*EventBus) Publish(eventType string, eventData TMEventData) error
func (*EventBus) validateAndStringifyEvents(events []p0.Event) map[string][]string
func (*EventBus) PublishEventNewBlock(data EventDataNewBlock) error
func (*EventBus) PublishEventNewBlockEvents(data EventDataNewBlockEvents) error
func (*EventBus) PublishEventNewBlockHeader(data EventDataNewBlockHeader) error
func (*EventBus) PublishEventNewEvidence(evidence EventDataNewEvidence) error
func (*EventBus) PublishEventVote(data EventDataVote) error
func (*EventBus) PublishEventValidBlock(data EventDataRoundState) error
func (*EventBus) PublishEventTx(data EventDataTx) error
func (*EventBus) PublishEventNewRoundStep(data EventDataRoundState) error
func (*EventBus) PublishEventTimeoutPropose(data EventDataRoundState) error
func (*EventBus) PublishEventTimeoutWait(data EventDataRoundState) error
func (*EventBus) PublishEventNewRound(data EventDataNewRound) error
func (*EventBus) PublishEventCompleteProposal(data EventDataCompleteProposal) error
func (*EventBus) PublishEventPolka(data EventDataRoundState) error
func (*EventBus) PublishEventUnlock(data EventDataRoundState) error
func (*EventBus) PublishEventRelock(data EventDataRoundState) error
func (*EventBus) PublishEventLock(data EventDataRoundState) error
func (*EventBus) PublishEventValidatorSetUpdates(data EventDataValidatorSetUpdates) error

type EventBusSubscriber interface {
	NumClientSubscriptions(clientID string) int
	NumClients() int
	Subscribe(ctx p9.Context, subscriber string, query p7.Query, outCapacity ...int) (Subscription, error)
	Unsubscribe(ctx p9.Context, subscriber string, query p7.Query) error
	UnsubscribeAll(ctx p9.Context, subscriber string) error
}

const EventCompleteProposal = "CompleteProposal"

type EventDataCompleteProposal struct {
	Height  int64   "json:\"height\""
	Round   int32   "json:\"round\""
	Step    string  "json:\"step\""
	BlockID BlockID "json:\"block_id\""
}
type EventDataNewBlock struct {
	Block               *Block                   "json:\"block\""
	BlockID             BlockID                  "json:\"block_id\""
	ResultFinalizeBlock p0.ResponseFinalizeBlock "json:\"result_finalize_block\""
}
type EventDataNewBlockEvents struct {
	Height int64      "json:\"height\""
	Events []p0.Event "json:\"events\""
	NumTxs int64      "json:\"num_txs,string\""
}
type EventDataNewBlockHeader struct {
	Header Header "json:\"header\""
}
type EventDataNewEvidence struct {
	Height   int64    "json:\"height\""
	Evidence Evidence "json:\"evidence\""
}
type EventDataNewRound struct {
	Height   int64         "json:\"height\""
	Round    int32         "json:\"round\""
	Step     string        "json:\"step\""
	Proposer ValidatorInfo "json:\"proposer\""
}
type EventDataRoundState struct {
	Height int64  "json:\"height\""
	Round  int32  "json:\"round\""
	Step   string "json:\"step\""
}
type EventDataString string
type EventDataTx struct{ p0.TxResult }
type EventDataValidatorSetUpdates struct {
	ValidatorUpdates []*Validator "json:\"validator_updates\""
}
type EventDataVote struct{ Vote *Vote }

const EventLock = "Lock"
const EventNewBlock = "NewBlock"
const EventNewBlockEvents = "NewBlockEvents"
const EventNewBlockHeader = "NewBlockHeader"
const EventNewEvidence = "NewEvidence"
const EventNewRound = "NewRound"
const EventNewRoundStep = "NewRoundStep"
const EventPolka = "Polka"

var EventQueryCompleteProposal p7.Query
var EventQueryLock p7.Query
var EventQueryNewBlock p7.Query
var EventQueryNewBlockEvents p7.Query
var EventQueryNewBlockHeader p7.Query
var EventQueryNewEvidence p7.Query
var EventQueryNewRound p7.Query
var EventQueryNewRoundStep p7.Query
var EventQueryPolka p7.Query
var EventQueryRelock p7.Query
var EventQueryTimeoutPropose p7.Query
var EventQueryTimeoutWait p7.Query
var EventQueryTx p7.Query

func EventQueryTxFor(tx Tx) p7.Query

var EventQueryUnlock p7.Query
var EventQueryValidBlock p7.Query
var EventQueryValidatorSetUpdates p7.Query
var EventQueryVote p7.Query

const EventRelock = "Relock"
const EventTimeoutPropose = "TimeoutPropose"
const EventTimeoutWait = "TimeoutWait"
const EventTx = "Tx"
const EventTypeKey = "tm.event"
const EventUnlock = "Unlock"
const EventValidBlock = "ValidBlock"
const EventValidatorSetUpdates = "ValidatorSetUpdates"
const EventVote = "Vote"

type Evidence interface {
	ABCI() []p0.Misbehavior
	Bytes() []byte
	Hash() []byte
	Height() int64
	String() string
	Time() p5.Time
	ValidateBasic() error
}
type EvidenceData struct {
	Evidence EvidenceList "json:\"evidence\""
	hash     p2.HexBytes
	byteSize int64
}

func (*EvidenceData) Hash() p2.HexBytes
func (*EvidenceData) ByteSize() int64
func (*EvidenceData) StringIndented(indent string) string
func (*EvidenceData) ToProto() (*p4.EvidenceList, error)
func (*EvidenceData) FromProto(eviData *p4.EvidenceList) error
func EvidenceFromProto(evidence *p4.Evidence) (Evidence, error)

type EvidenceList []Evidence

func (EvidenceList) Hash() []byte
func (EvidenceList) String() string
func (EvidenceList) Has(evidence Evidence) bool
func (EvidenceList) ToABCI() []p0.Misbehavior

type EvidenceParams struct {
	MaxAgeNumBlocks int64       "json:\"max_age_num_blocks\""
	MaxAgeDuration  p5.Duration "json:\"max_age_duration\""
	MaxBytes        int64       "json:\"max_bytes\""
}

func EvidenceToProto(evidence Evidence) (*p4.Evidence, error)

type ExtendedCommit struct {
	Height             int64
	Round              int32
	BlockID            BlockID
	ExtendedSignatures []ExtendedCommitSig
	bitArray           *p10.BitArray
}

func (*ExtendedCommit) Clone() *ExtendedCommit
func (*ExtendedCommit) ToExtendedVoteSet(chainID string, vals *ValidatorSet) *VoteSet
func (*ExtendedCommit) addSigsToVoteSet(voteSet *VoteSet)
func (*ExtendedCommit) EnsureExtensions(extEnabled bool) error
func (*ExtendedCommit) ToCommit() *Commit
func (*ExtendedCommit) GetExtendedVote(valIndex int32) *Vote
func (*ExtendedCommit) Type() byte
func (*ExtendedCommit) GetHeight() int64
func (*ExtendedCommit) GetRound() int32
func (*ExtendedCommit) Size() int
func (*ExtendedCommit) BitArray() *p10.BitArray
func (*ExtendedCommit) GetByIndex(valIdx int32) *Vote
func (*ExtendedCommit) IsCommit() bool
func (*ExtendedCommit) ValidateBasic() error
func (*ExtendedCommit) ToProto() *p4.ExtendedCommit
func ExtendedCommitFromProto(ecp *p4.ExtendedCommit) (*ExtendedCommit, error)

type ExtendedCommitSig struct {
	CommitSig
	Extension          []byte
	ExtensionSignature []byte
}

func (ExtendedCommitSig) String() string
func (ExtendedCommitSig) ValidateBasic() error
func (ExtendedCommitSig) EnsureExtension(extEnabled bool) error
func (*ExtendedCommitSig) ToProto() *p4.ExtendedCommitSig
func (*ExtendedCommitSig) FromProto(ecsp p4.ExtendedCommitSig) error

type GenesisDoc struct {
	GenesisTime     p5.Time            "json:\"genesis_time\""
	ChainID         string             "json:\"chain_id\""
	InitialHeight   int64              "json:\"initial_height\""
	ConsensusParams *ConsensusParams   "json:\"consensus_params,omitempty\""
	Validators      []GenesisValidator "json:\"validators,omitempty\""
	AppHash         p2.HexBytes        "json:\"app_hash\""
	AppState        p11.RawMessage     "json:\"app_state,omitempty\""
}

func (*GenesisDoc) SaveAs(file string) error
func (*GenesisDoc) ValidatorHash() []byte
func (*GenesisDoc) ValidateAndComplete() error
func GenesisDocFromFile(genDocFile string) (*GenesisDoc, error)
func GenesisDocFromJSON(jsonBlob []byte) (*GenesisDoc, error)

type GenesisValidator struct {
	Address Address    "json:\"address\""
	PubKey  p12.PubKey "json:\"pub_key\""
	Power   int64      "json:\"power\""
	Name    string     "json:\"name\""
}
type Header struct {
	Version            p13.Consensus "json:\"version\""
	ChainID            string        "json:\"chain_id\""
	Height             int64         "json:\"height\""
	Time               p5.Time       "json:\"time\""
	LastBlockID        BlockID       "json:\"last_block_id\""
	LastCommitHash     p2.HexBytes   "json:\"last_commit_hash\""
	DataHash           p2.HexBytes   "json:\"data_hash\""
	ValidatorsHash     p2.HexBytes   "json:\"validators_hash\""
	NextValidatorsHash p2.HexBytes   "json:\"next_validators_hash\""
	ConsensusHash      p2.HexBytes   "json:\"consensus_hash\""
	AppHash            p2.HexBytes   "json:\"app_hash\""
	LastResultsHash    p2.HexBytes   "json:\"last_results_hash\""
	EvidenceHash       p2.HexBytes   "json:\"evidence_hash\""
	ProposerAddress    Address       "json:\"proposer_address\""
}

func (*Header) Populate(version p13.Consensus, chainID string, timestamp p5.Time, lastBlockID BlockID, valHash []byte, nextValHash []byte, consensusHash []byte, appHash []byte, lastResultsHash []byte, proposerAddress Address)
func (Header) ValidateBasic() error
func (*Header) Hash() p2.HexBytes
func (*Header) StringIndented(indent string) string
func (*Header) ToProto() *p4.Header
func HeaderFromProto(ph *p4.Header) (Header, error)
func IsErrNotEnoughVotingPowerSigned(err error) bool
func IsValidPubkeyType(params ValidatorParams, pubkeyType string) bool
func IsVoteTypeValid(t p4.SignedMsgType) bool

type LightBlock struct {
	*SignedHeader "json:\"signed_header\""
	ValidatorSet  *ValidatorSet "json:\"validator_set\""
}

func (LightBlock) ValidateBasic(chainID string) error
func (LightBlock) String() string
func (LightBlock) StringIndented(indent string) string
func (*LightBlock) ToProto() (*p4.LightBlock, error)
func LightBlockFromProto(pb *p4.LightBlock) (*LightBlock, error)

type LightClientAttackEvidence struct {
	ConflictingBlock    *LightBlock
	CommonHeight        int64
	ByzantineValidators []*Validator
	TotalVotingPower    int64
	Timestamp           p5.Time
}

func (*LightClientAttackEvidence) ABCI() []p0.Misbehavior
func (*LightClientAttackEvidence) Bytes() []byte
func (*LightClientAttackEvidence) GetByzantineValidators(commonVals *ValidatorSet, trusted *SignedHeader) []*Validator
func (*LightClientAttackEvidence) ConflictingHeaderIsInvalid(trustedHeader *Header) bool
func (*LightClientAttackEvidence) Hash() []byte
func (*LightClientAttackEvidence) Height() int64
func (*LightClientAttackEvidence) String() string
func (*LightClientAttackEvidence) Time() p5.Time
func (*LightClientAttackEvidence) ValidateBasic() error
func (*LightClientAttackEvidence) ToProto() (*p4.LightClientAttackEvidence, error)
func LightClientAttackEvidenceFromProto(lpb *p4.LightClientAttackEvidence) (*LightClientAttackEvidence, error)
func MakeBlock(height int64, txs []Tx, lastCommit *Commit, evidence []Evidence) *Block
func MakeExtCommit(blockID BlockID, height int64, round int32, voteSet *VoteSet, validators []PrivValidator, now p5.Time, extEnabled bool) (*ExtendedCommit, error)
func MakeVote(val PrivValidator, chainID string, valIndex int32, height int64, round int32, step p4.SignedMsgType, blockID BlockID, time p5.Time) (*Vote, error)
func MakeVoteNoError(t *p14.T, val PrivValidator, chainID string, valIndex int32, height int64, round int32, step p4.SignedMsgType, blockID BlockID, time p5.Time) *Vote

const MaxBlockPartsCount uint32 = 1601
const MaxBlockSizeBytes = 104857600
const MaxChainIDLen = 50

func MaxCommitBytes(valCount int) int64

const MaxCommitOverheadBytes int64 = 94
const MaxCommitSigBytes int64 = 109

func MaxDataBytes(maxBytes int64, evidenceBytes int64, valsCount int) int64
func MaxDataBytesNoEvidence(maxBytes int64, valsCount int) int64

const MaxHeaderBytes int64 = 626
const MaxOverheadForBlock int64 = 11

var MaxSignatureSize int

const MaxTotalVotingPower int64 = 1152921504606846975
const MaxVoteExtensionSize int = 1048576
const MaxVotesCount = 10000

type MockPV struct {
	PrivKey              p12.PrivKey
	breakProposalSigning bool
	breakVoteSigning     bool
}

func (MockPV) GetPubKey() (p12.PubKey, error)
func (MockPV) SignVote(chainID string, vote *p4.Vote) error
func (MockPV) SignProposal(chainID string, proposal *p4.Proposal) error
func (MockPV) ExtractIntoValidator(votingPower int64) *Validator
func (MockPV) String() string
func (MockPV) DisableChecks()
func NewBlockMeta(block *Block, blockParts *PartSet) *BlockMeta
func NewCommitSigAbsent() CommitSig
func NewConflictingVoteError(vote1 *Vote, vote2 *Vote) *ErrVoteConflictingVotes
func NewDuplicateVoteEvidence(vote1 *Vote, vote2 *Vote, blockTime p5.Time, valSet *ValidatorSet) (*DuplicateVoteEvidence, error)
func NewErrEvidenceOverflow(max int64, got int64) *ErrEvidenceOverflow
func NewErrInvalidCommitHeight(expected int64, actual int64) ErrInvalidCommitHeight
func NewErrInvalidCommitSignatures(expected int, actual int) ErrInvalidCommitSignatures
func NewErrInvalidEvidence(ev Evidence, err error) *ErrInvalidEvidence
func NewErroringMockPV() *ErroringMockPV
func NewEventBus() *EventBus
func NewEventBusWithBufferCapacity(cap int) *EventBus
func NewExtendedCommitSigAbsent() ExtendedCommitSig
func NewExtendedVoteSet(chainID string, height int64, round int32, signedMsgType p4.SignedMsgType, valSet *ValidatorSet) *VoteSet
func NewMockDuplicateVoteEvidence(height int64, time p5.Time, chainID string) (*DuplicateVoteEvidence, error)
func NewMockDuplicateVoteEvidenceWithValidator(height int64, time p5.Time, pv PrivValidator, chainID string) (*DuplicateVoteEvidence, error)
func NewMockPV() MockPV
func NewMockPVWithParams(privKey p12.PrivKey, breakProposalSigning bool, breakVoteSigning bool) MockPV
func NewPartSetFromData(data []byte, partSize uint32) *PartSet
func NewPartSetFromHeader(header PartSetHeader) *PartSet
func NewPartSetReader(parts []*Part) *PartSetReader
func NewProposal(height int64, round int32, polRound int32, blockID BlockID) *Proposal
func NewResults(responses []*p0.ExecTxResult) ABCIResults
func NewValidator(pubKey p12.PubKey, votingPower int64) *Validator
func NewValidatorSet(valz []*Validator) *ValidatorSet
func NewVoteSet(chainID string, height int64, round int32, signedMsgType p4.SignedMsgType, valSet *ValidatorSet) *VoteSet

type NopEventBus struct{}

func (NopEventBus) Subscribe(p9.Context, string, p7.Query, chan<- interface{}) error
func (NopEventBus) Unsubscribe(p9.Context, string, p7.Query) error
func (NopEventBus) UnsubscribeAll(p9.Context, string) error
func (NopEventBus) PublishEventNewBlock(EventDataNewBlock) error
func (NopEventBus) PublishEventNewBlockHeader(EventDataNewBlockHeader) error
func (NopEventBus) PublishEventNewBlockEvents(EventDataNewBlockEvents) error
func (NopEventBus) PublishEventNewEvidence(EventDataNewEvidence) error
func (NopEventBus) PublishEventVote(EventDataVote) error
func (NopEventBus) PublishEventTx(EventDataTx) error
func (NopEventBus) PublishEventNewRoundStep(EventDataRoundState) error
func (NopEventBus) PublishEventTimeoutPropose(EventDataRoundState) error
func (NopEventBus) PublishEventTimeoutWait(EventDataRoundState) error
func (NopEventBus) PublishEventNewRound(EventDataRoundState) error
func (NopEventBus) PublishEventCompleteProposal(EventDataRoundState) error
func (NopEventBus) PublishEventPolka(EventDataRoundState) error
func (NopEventBus) PublishEventUnlock(EventDataRoundState) error
func (NopEventBus) PublishEventRelock(EventDataRoundState) error
func (NopEventBus) PublishEventLock(EventDataRoundState) error
func (NopEventBus) PublishEventValidatorSetUpdates(EventDataValidatorSetUpdates) error

type P2PID string

var PB2TM pb2tm

type Part struct {
	Index uint32      "json:\"index\""
	Bytes p2.HexBytes "json:\"bytes\""
	Proof p1.Proof    "json:\"proof\""
}

func (*Part) ValidateBasic() error
func (*Part) String() string
func (*Part) StringIndented(indent string) string
func (*Part) ToProto() (*p4.Part, error)
func PartFromProto(pb *p4.Part) (*Part, error)

type PartSet struct {
	total         uint32
	hash          []byte
	mtx           p3.Mutex
	parts         []*Part
	partsBitArray *p10.BitArray
	count         uint32
	byteSize      int64
}

func (*PartSet) Header() PartSetHeader
func (*PartSet) HasHeader(header PartSetHeader) bool
func (*PartSet) BitArray() *p10.BitArray
func (*PartSet) Hash() []byte
func (*PartSet) HashesTo(hash []byte) bool
func (*PartSet) Count() uint32
func (*PartSet) ByteSize() int64
func (*PartSet) Total() uint32
func (*PartSet) AddPart(part *Part) (bool, error)
func (*PartSet) GetPart(index int) *Part
func (*PartSet) IsComplete() bool
func (*PartSet) GetReader() p15.Reader
func (*PartSet) StringShort() string
func (*PartSet) MarshalJSON() ([]byte, error)

type PartSetHeader struct {
	Total uint32      "json:\"total\""
	Hash  p2.HexBytes "json:\"hash\""
}

func (PartSetHeader) String() string
func (PartSetHeader) IsZero() bool
func (PartSetHeader) Equals(other PartSetHeader) bool
func (PartSetHeader) ValidateBasic() error
func (*PartSetHeader) ToProto() p4.PartSetHeader
func PartSetHeaderFromProto(ppsh *p4.PartSetHeader) (*PartSetHeader, error)

type PartSetReader struct {
	i      int
	parts  []*Part
	reader *p16.Reader
}

func (*PartSetReader) Read(p []byte) (n int, err error)

var PeerStateKey string

const PriorityWindowSizeFactor = 2

type PrivValidator interface {
	GetPubKey() (p12.PubKey, error)
	SignProposal(chainID string, proposal *p4.Proposal) error
	SignVote(chainID string, vote *p4.Vote) error
}
type PrivValidatorsByAddress []PrivValidator

func (PrivValidatorsByAddress) Len() int
func (PrivValidatorsByAddress) Less(i int, j int) bool
func (PrivValidatorsByAddress) Swap(i int, j int)

type Proposal struct {
	Type      p4.SignedMsgType
	Height    int64   "json:\"height\""
	Round     int32   "json:\"round\""
	POLRound  int32   "json:\"pol_round\""
	BlockID   BlockID "json:\"block_id\""
	Timestamp p5.Time "json:\"timestamp\""
	Signature []byte  "json:\"signature\""
}

func (*Proposal) ValidateBasic() error
func (*Proposal) ValidateBlockSize(maxBlockSizeBytes int64) error
func (*Proposal) String() string
func (*Proposal) ToProto() *p4.Proposal
func ProposalFromProto(pp *p4.Proposal) (*Proposal, error)
func ProposalSignBytes(chainID string, p *p4.Proposal) []byte
func ProtoBlockIDIsNil(bID *p4.BlockID) bool
func ProtoPartSetHeaderIsZero(ppsh *p4.PartSetHeader) bool
func QueryForEvent(eventType string) p7.Query
func RandValidator(randPower bool, minPower int64) (*Validator, PrivValidator)
func RandValidatorSet(numValidators int, votingPower int64) (*ValidatorSet, []PrivValidator)
func SignAndCheckVote(vote *Vote, privVal PrivValidator, chainID string, extensionsEnabled bool) (bool, error)

type Signable interface{ SignBytes(chainID string) []byte }
type SignedHeader struct {
	*Header "json:\"header\""
	Commit  *Commit "json:\"commit\""
}

func (SignedHeader) IsEmpty() bool
func (SignedHeader) ValidateBasic(chainID string) error
func (SignedHeader) String() string
func (SignedHeader) StringIndented(indent string) string
func (*SignedHeader) ToProto() *p4.SignedHeader
func SignedHeaderFromProto(shp *p4.SignedHeader) (*SignedHeader, error)
func SignedMsgTypeToShortString(t p4.SignedMsgType) string

type Subscription interface {
	Canceled() <-chan struct{}
	Err() error
	Out() <-chan p7.Message
}

var TM2PB tm2pb

type TMEventData interface{}

const TimeFormat = "2006-01-02T15:04:05.999999999Z07:00"

func ToTxs(txl [][]byte) Txs

type Tx []byte

func (Tx) Hash() []byte
func (Tx) Key() TxKey
func (Tx) String() string

type TxEventPublisher interface{ PublishEventTx(EventDataTx) error }

const TxHashKey = "tx.hash"
const TxHeightKey = "tx.height"

type TxKey [32]byte

const TxKeySize = 32

type TxProof struct {
	RootHash p2.HexBytes "json:\"root_hash\""
	Data     Tx          "json:\"data\""
	Proof    p1.Proof    "json:\"proof\""
}

func (TxProof) Leaf() []byte
func (TxProof) Validate(dataHash []byte) error
func (TxProof) ToProto() p4.TxProof
func TxProofFromProto(pb p4.TxProof) (TxProof, error)

type Txs []Tx

func (Txs) Hash() []byte
func (Txs) Index(tx Tx) int
func (Txs) IndexByHash(hash []byte) int
func (Txs) Proof(i int) TxProof
func (Txs) hashList() [][]byte
func (Txs) Len() int
func (Txs) Swap(i int, j int)
func (Txs) Less(i int, j int) bool
func (Txs) Validate(maxSizeBytes int64) error
func (Txs) ToSliceOfBytes() [][]byte
func ValidateHash(h []byte) error

type Validator struct {
	Address          Address    "json:\"address\""
	PubKey           p12.PubKey "json:\"pub_key\""
	VotingPower      int64      "json:\"voting_power\""
	ProposerPriority int64      "json:\"proposer_priority\""
}

func (*Validator) ValidateBasic() error
func (*Validator) Copy() *Validator
func (*Validator) CompareProposerPriority(other *Validator) *Validator
func (*Validator) String() string
func (*Validator) Bytes() []byte
func (*Validator) ToProto() (*p4.Validator, error)
func ValidatorFromProto(vp *p4.Validator) (*Validator, error)

type ValidatorInfo struct {
	Address Address "json:\"address\""
	Index   int32   "json:\"index\""
}

func ValidatorListString(vals []*Validator) string

type ValidatorParams struct {
	PubKeyTypes []string "json:\"pub_key_types\""
}
type ValidatorSet struct {
	Validators          []*Validator "json:\"validators\""
	Proposer            *Validator   "json:\"proposer\""
	totalVotingPower    int64
	allKeysHaveSameType bool
}

func (*ValidatorSet) ValidateBasic() error
func (*ValidatorSet) IsNilOrEmpty() bool
func (*ValidatorSet) CopyIncrementProposerPriority(times int32) *ValidatorSet
func (*ValidatorSet) IncrementProposerPriority(times int32)
func (*ValidatorSet) RescalePriorities(diffMax int64)
func (*ValidatorSet) incrementProposerPriority() *Validator
func (*ValidatorSet) computeAvgProposerPriority() int64
func (*ValidatorSet) getValWithMostPriority() *Validator
func (*ValidatorSet) shiftByAvgProposerPriority()
func (*ValidatorSet) Copy() *ValidatorSet
func (*ValidatorSet) HasAddress(address []byte) bool
func (*ValidatorSet) GetByAddress(address []byte) (index int32, val *Validator)
func (*ValidatorSet) GetByIndex(index int32) (address []byte, val *Validator)
func (*ValidatorSet) Size() int
func (*ValidatorSet) updateTotalVotingPower() error
func (*ValidatorSet) TotalVotingPowerSafe() (int64, error)
func (*ValidatorSet) TotalVotingPower() int64
func (*ValidatorSet) GetProposer() (proposer *Validator)
func (*ValidatorSet) findProposer() *Validator
func (*ValidatorSet) Hash() []byte
func (*ValidatorSet) ProposerPriorityHash() []byte
func (*ValidatorSet) Iterate(fn func(index int, val *Validator) bool)
func (*ValidatorSet) applyUpdates(updates []*Validator)
func (*ValidatorSet) applyRemovals(deletes []*Validator)
func (*ValidatorSet) updateWithChangeSet(changes []*Validator, allowDeletes bool) error
func (*ValidatorSet) UpdateWithChangeSet(changes []*Validator) error
func (*ValidatorSet) VerifyCommit(chainID string, blockID BlockID, height int64, commit *Commit) error
func (*ValidatorSet) VerifyCommitLight(chainID string, blockID BlockID, height int64, commit *Commit) error
func (*ValidatorSet) VerifyCommitLightAllSignatures(chainID string, blockID BlockID, height int64, commit *Commit) error
func (*ValidatorSet) VerifyCommitLightTrusting(chainID string, commit *Commit, trustLevel p17.Fraction) error
func (*ValidatorSet) VerifyCommitLightTrustingAllSignatures(chainID string, commit *Commit, trustLevel p17.Fraction) error
func (*ValidatorSet) findPreviousProposer() *Validator
func (*ValidatorSet) checkAllKeysHaveSameType()
func (*ValidatorSet) AllKeysHaveSameType() bool
func (*ValidatorSet) String() string
func (*ValidatorSet) StringIndented(indent string) string
func (*ValidatorSet) ToProto() (*p4.ValidatorSet, error)
func ValidatorSetFromExistingValidators(valz []*Validator) (*ValidatorSet, error)
func ValidatorSetFromProto(vp *p4.ValidatorSet) (*ValidatorSet, error)

type ValidatorsByAddress []*Validator

func (ValidatorsByAddress) Len() int
func (ValidatorsByAddress) Less(i int, j int) bool
func (ValidatorsByAddress) Swap(i int, j int)

type ValidatorsByVotingPower []*Validator

func (ValidatorsByVotingPower) Len() int
func (ValidatorsByVotingPower) Less(i int, j int) bool
func (ValidatorsByVotingPower) Swap(i int, j int)
func VerifyCommit(chainID string, vals *ValidatorSet, blockID BlockID, height int64, commit *Commit) error
func VerifyCommitLight(chainID string, vals *ValidatorSet, blockID BlockID, height int64, commit *Commit) error
func VerifyCommitLightAllSignatures(chainID string, vals *ValidatorSet, blockID BlockID, height int64, commit *Commit) error
func VerifyCommitLightTrusting(chainID string, vals *ValidatorSet, commit *Commit, trustLevel p17.Fraction) error
func VerifyCommitLightTrustingAllSignatures(chainID string, vals *ValidatorSet, commit *Commit, trustLevel p17.Fraction) error

type VersionParams struct {
	App uint64 "json:\"app\""
}
type Vote struct {
	Type               p4.SignedMsgType "json:\"type\""
	Height             int64            "json:\"height\""
	Round              int32            "json:\"round\""
	BlockID            BlockID          "json:\"block_id\""
	Timestamp          p5.Time          "json:\"timestamp\""
	ValidatorAddress   Address          "json:\"validator_address\""
	ValidatorIndex     int32            "json:\"validator_index\""
	Signature          []byte           "json:\"signature\""
	Extension          []byte           "json:\"extension\""
	ExtensionSignature []byte           "json:\"extension_signature\""
}

func (*Vote) CommitSig() CommitSig
func (*Vote) ExtendedCommitSig() ExtendedCommitSig
func (*Vote) Copy() *Vote
func (*Vote) String() string
func (*Vote) verifyAndReturnProto(chainID string, pubKey p12.PubKey) (*p4.Vote, error)
func (*Vote) Verify(chainID string, pubKey p12.PubKey) error
func (*Vote) VerifyVoteAndExtension(chainID string, pubKey p12.PubKey) error
func (*Vote) VerifyExtension(chainID string, pubKey p12.PubKey) error
func (*Vote) ValidateBasic() error
func (*Vote) EnsureExtension() error
func (*Vote) ToProto() *p4.Vote
func VoteExtensionSignBytes(chainID string, vote *p4.Vote) []byte
func VoteFromProto(pv *p4.Vote) (*Vote, error)

type VoteSet struct {
	chainID           string
	height            int64
	round             int32
	signedMsgType     p4.SignedMsgType
	valSet            *ValidatorSet
	extensionsEnabled bool
	mtx               p3.Mutex
	votesBitArray     *p10.BitArray
	votes             []*Vote
	sum               int64
	maj23             *BlockID
	votesByBlock      map[string]*blockVotes
	peerMaj23s        map[P2PID]BlockID
}

func (*VoteSet) ChainID() string
func (*VoteSet) GetHeight() int64
func (*VoteSet) GetRound() int32
func (*VoteSet) Type() byte
func (*VoteSet) Size() int
func (*VoteSet) AddVote(vote *Vote) (added bool, err error)
func (*VoteSet) addVote(vote *Vote) (added bool, err error)
func (*VoteSet) getVote(valIndex int32, blockKey string) (vote *Vote, ok bool)
func (*VoteSet) addVerifiedVote(vote *Vote, blockKey string, votingPower int64) (added bool, conflicting *Vote)
func (*VoteSet) SetPeerMaj23(peerID P2PID, blockID BlockID) error
func (*VoteSet) BitArray() *p10.BitArray
func (*VoteSet) BitArrayByBlockID(blockID BlockID) *p10.BitArray
func (*VoteSet) GetByIndex(valIndex int32) *Vote
func (*VoteSet) List() []Vote
func (*VoteSet) GetByAddress(address []byte) *Vote
func (*VoteSet) HasTwoThirdsMajority() bool
func (*VoteSet) IsCommit() bool
func (*VoteSet) HasTwoThirdsAny() bool
func (*VoteSet) HasAll() bool
func (*VoteSet) TwoThirdsMajority() (blockID BlockID, ok bool)
func (*VoteSet) String() string
func (*VoteSet) StringIndented(indent string) string
func (*VoteSet) MarshalJSON() ([]byte, error)
func (*VoteSet) BitArrayString() string
func (*VoteSet) bitArrayString() string
func (*VoteSet) VoteStrings() []string
func (*VoteSet) voteStrings() []string
func (*VoteSet) StringShort() string
func (*VoteSet) LogString() string
func (*VoteSet) sumTotalFrac() (int64, int64, float64)
func (*VoteSet) MakeExtendedCommit(ap ABCIParams) *ExtendedCommit

type VoteSetJSON struct {
	Votes         []string          "json:\"votes\""
	VotesBitArray string            "json:\"votes_bit_array\""
	PeerMaj23s    map[P2PID]BlockID "json:\"peer_maj_23s\""
}
type VoteSetReader interface {
	BitArray() *p10.BitArray
	GetByIndex(int32) *Vote
	GetHeight() int64
	GetRound() int32
	IsCommit() bool
	Size() int
	Type() byte
}

func VoteSignBytes(chainID string, vote *p4.Vote) []byte
func VotesToProto(votes []*Vote) []*p4.Vote

type blockVotes struct {
	peerMaj23 bool
	bitArray  *p10.BitArray
	votes     []*Vote
	sum       int64
}

func (*blockVotes) addVerifiedVote(vote *Vote, votingPower int64)
func (*blockVotes) getByIndex(index int32) *Vote

type pb2tm struct{}

func (pb2tm) ValidatorUpdates(vals []p0.ValidatorUpdate) ([]*Validator, error)

type tm2pb struct{}

func (tm2pb) Header(header *Header) p4.Header
func (tm2pb) Validator(val *Validator) p0.Validator
func (tm2pb) BlockID(blockID BlockID) p4.BlockID
func (tm2pb) PartSetHeader(header PartSetHeader) p4.PartSetHeader
func (tm2pb) ValidatorUpdate(val *Validator) p0.ValidatorUpdate
func (tm2pb) ValidatorUpdates(vals *ValidatorSet) []p0.ValidatorUpdate
func (tm2pb) NewValidatorUpdate(pubkey p12.PubKey, power int64) p0.ValidatorUpdate
