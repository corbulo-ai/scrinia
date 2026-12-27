// Declarations of github.com/cosmos/cosmos-sdk/x/gov/types/v1beta1 at v0.53.8 (declarations only, no body).

package v1beta1

import (
	p5 "context"
	p0 "cosmossdk.io/math"
	p8 "fmt"
	p11 "github.com/cosmos/cosmos-sdk/codec"
	p4 "github.com/cosmos/cosmos-sdk/codec/types"
	p2 "github.com/cosmos/cosmos-sdk/types"
	p10 "github.com/cosmos/cosmos-sdk/types/query"
	p9 "github.com/cosmos/gogoproto/grpc"
	p3 "github.com/cosmos/gogoproto/proto"
	p7 "github.com/cosmos/gogoproto/types/any"
	p12 "github.com/grpc-ecosystem/grpc-gateway/runtime"
	p6 "google.golang.org/grpc"
	p1 "time"
)

type Content interface {
	GetDescription() string
	GetTitle() string
	ProposalRoute() string
	ProposalType() string
	String() string
	ValidateBasic() error
}

func ContentFromProposalType(title string, desc string, ty string) (Content, bool)
func DefaultDepositParams() DepositParams
func DefaultGenesisState() *GenesisState

var DefaultMinDepositTokens p0.Int

func DefaultParams() Params

const DefaultPeriod p1.Duration = 172800000000000

var DefaultQuorum p0.LegacyDec

const DefaultStartingProposalID uint64 = 1

func DefaultTallyParams() TallyParams

var DefaultThreshold p0.LegacyDec
var DefaultVetoThreshold p0.LegacyDec

func DefaultVotingParams() VotingParams

type Deposit struct {
	ProposalId uint64   "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id,omitempty\""
	Depositor  string   "protobuf:\"bytes,2,opt,name=depositor,proto3\" json:\"depositor,omitempty\""
	Amount     p2.Coins "protobuf:\"bytes,3,rep,name=amount,proto3,castrepeated=github.com/cosmos/cosmos-sdk/types.Coins\" json:\"amount\""
}

func (Deposit) Empty() bool
func (*Deposit) Reset()
func (*Deposit) String() string
func (*Deposit) ProtoMessage()
func (*Deposit) Descriptor() ([]byte, []int)
func (*Deposit) XXX_Unmarshal(b []byte) error
func (*Deposit) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Deposit) XXX_Merge(src p3.Message)
func (*Deposit) XXX_Size() int
func (*Deposit) XXX_DiscardUnknown()
func (*Deposit) Marshal() (dAtA []byte, err error)
func (*Deposit) MarshalTo(dAtA []byte) (int, error)
func (*Deposit) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Deposit) Size() (n int)
func (*Deposit) Unmarshal(dAtA []byte) error

type DepositParams struct {
	MinDeposit       p2.Coins    "protobuf:\"bytes,1,rep,name=min_deposit,json=minDeposit,proto3,castrepeated=github.com/cosmos/cosmos-sdk/types.Coins\" json:\"min_deposit,omitempty\""
	MaxDepositPeriod p1.Duration "protobuf:\"bytes,2,opt,name=max_deposit_period,json=maxDepositPeriod,proto3,stdduration\" json:\"max_deposit_period,omitempty\""
}

func (*DepositParams) Reset()
func (*DepositParams) String() string
func (*DepositParams) ProtoMessage()
func (*DepositParams) Descriptor() ([]byte, []int)
func (*DepositParams) XXX_Unmarshal(b []byte) error
func (*DepositParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*DepositParams) XXX_Merge(src p3.Message)
func (*DepositParams) XXX_Size() int
func (*DepositParams) XXX_DiscardUnknown()
func (*DepositParams) Marshal() (dAtA []byte, err error)
func (*DepositParams) MarshalTo(dAtA []byte) (int, error)
func (*DepositParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*DepositParams) Size() (n int)
func (*DepositParams) Unmarshal(dAtA []byte) error
func (DepositParams) Equal(dp2 DepositParams) bool

type Deposits []Deposit

func (Deposits) Equal(other Deposits) bool
func (Deposits) String() string
func EmptyTallyResult() TallyResult

var ErrIntOverflowGenesis error
var ErrIntOverflowGov error
var ErrIntOverflowQuery error
var ErrIntOverflowTx error
var ErrInvalidLengthGenesis error
var ErrInvalidLengthGov error
var ErrInvalidLengthQuery error
var ErrInvalidLengthTx error
var ErrUnexpectedEndOfGroupGenesis error
var ErrUnexpectedEndOfGroupGov error
var ErrUnexpectedEndOfGroupQuery error
var ErrUnexpectedEndOfGroupTx error

type GenesisState struct {
	StartingProposalId uint64        "protobuf:\"varint,1,opt,name=starting_proposal_id,json=startingProposalId,proto3\" json:\"starting_proposal_id,omitempty\""
	Deposits           Deposits      "protobuf:\"bytes,2,rep,name=deposits,proto3,castrepeated=Deposits\" json:\"deposits\""
	Votes              Votes         "protobuf:\"bytes,3,rep,name=votes,proto3,castrepeated=Votes\" json:\"votes\""
	Proposals          Proposals     "protobuf:\"bytes,4,rep,name=proposals,proto3,castrepeated=Proposals\" json:\"proposals\""
	DepositParams      DepositParams "protobuf:\"bytes,5,opt,name=deposit_params,json=depositParams,proto3\" json:\"deposit_params\""
	VotingParams       VotingParams  "protobuf:\"bytes,6,opt,name=voting_params,json=votingParams,proto3\" json:\"voting_params\""
	TallyParams        TallyParams   "protobuf:\"bytes,7,opt,name=tally_params,json=tallyParams,proto3\" json:\"tally_params\""
}

func (GenesisState) Equal(other GenesisState) bool
func (GenesisState) Empty() bool
func (GenesisState) UnpackInterfaces(unpacker p4.AnyUnpacker) error
func (*GenesisState) Reset()
func (*GenesisState) String() string
func (*GenesisState) ProtoMessage()
func (*GenesisState) Descriptor() ([]byte, []int)
func (*GenesisState) XXX_Unmarshal(b []byte) error
func (*GenesisState) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*GenesisState) XXX_Merge(src p3.Message)
func (*GenesisState) XXX_Size() int
func (*GenesisState) XXX_DiscardUnknown()
func (*GenesisState) GetStartingProposalId() uint64
func (*GenesisState) GetDeposits() Deposits
func (*GenesisState) GetVotes() Votes
func (*GenesisState) GetProposals() Proposals
func (*GenesisState) GetDepositParams() DepositParams
func (*GenesisState) GetVotingParams() VotingParams
func (*GenesisState) GetTallyParams() TallyParams
func (*GenesisState) Marshal() (dAtA []byte, err error)
func (*GenesisState) MarshalTo(dAtA []byte) (int, error)
func (*GenesisState) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*GenesisState) Size() (n int)
func (*GenesisState) Unmarshal(dAtA []byte) error

type Handler func(ctx p2.Context, content Content) error
type HandlerRoute struct {
	Handler  Handler
	RouteKey string
}

func (HandlerRoute) IsManyPerContainerType()
func IsValidProposalType(ty string) bool

const MaxDescriptionLength int = 10000
const MaxTitleLength int = 140

type MsgClient interface {
	Deposit(ctx p5.Context, in *MsgDeposit, opts ...p6.CallOption) (*MsgDepositResponse, error)
	SubmitProposal(ctx p5.Context, in *MsgSubmitProposal, opts ...p6.CallOption) (*MsgSubmitProposalResponse, error)
	Vote(ctx p5.Context, in *MsgVote, opts ...p6.CallOption) (*MsgVoteResponse, error)
	VoteWeighted(ctx p5.Context, in *MsgVoteWeighted, opts ...p6.CallOption) (*MsgVoteWeightedResponse, error)
}
type MsgDeposit struct {
	ProposalId uint64   "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id\""
	Depositor  string   "protobuf:\"bytes,2,opt,name=depositor,proto3\" json:\"depositor,omitempty\""
	Amount     p2.Coins "protobuf:\"bytes,3,rep,name=amount,proto3,castrepeated=github.com/cosmos/cosmos-sdk/types.Coins\" json:\"amount\""
}

func (*MsgDeposit) Reset()
func (*MsgDeposit) String() string
func (*MsgDeposit) ProtoMessage()
func (*MsgDeposit) Descriptor() ([]byte, []int)
func (*MsgDeposit) XXX_Unmarshal(b []byte) error
func (*MsgDeposit) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgDeposit) XXX_Merge(src p3.Message)
func (*MsgDeposit) XXX_Size() int
func (*MsgDeposit) XXX_DiscardUnknown()
func (*MsgDeposit) Marshal() (dAtA []byte, err error)
func (*MsgDeposit) MarshalTo(dAtA []byte) (int, error)
func (*MsgDeposit) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgDeposit) Size() (n int)
func (*MsgDeposit) Unmarshal(dAtA []byte) error

type MsgDepositResponse struct{}

func (*MsgDepositResponse) Reset()
func (*MsgDepositResponse) String() string
func (*MsgDepositResponse) ProtoMessage()
func (*MsgDepositResponse) Descriptor() ([]byte, []int)
func (*MsgDepositResponse) XXX_Unmarshal(b []byte) error
func (*MsgDepositResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgDepositResponse) XXX_Merge(src p3.Message)
func (*MsgDepositResponse) XXX_Size() int
func (*MsgDepositResponse) XXX_DiscardUnknown()
func (*MsgDepositResponse) Marshal() (dAtA []byte, err error)
func (*MsgDepositResponse) MarshalTo(dAtA []byte) (int, error)
func (*MsgDepositResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgDepositResponse) Size() (n int)
func (*MsgDepositResponse) Unmarshal(dAtA []byte) error

type MsgServer interface {
	Deposit(p5.Context, *MsgDeposit) (*MsgDepositResponse, error)
	SubmitProposal(p5.Context, *MsgSubmitProposal) (*MsgSubmitProposalResponse, error)
	Vote(p5.Context, *MsgVote) (*MsgVoteResponse, error)
	VoteWeighted(p5.Context, *MsgVoteWeighted) (*MsgVoteWeightedResponse, error)
}
type MsgSubmitProposal struct {
	Content        *p7.Any  "protobuf:\"bytes,1,opt,name=content,proto3\" json:\"content,omitempty\""
	InitialDeposit p2.Coins "protobuf:\"bytes,2,rep,name=initial_deposit,json=initialDeposit,proto3,castrepeated=github.com/cosmos/cosmos-sdk/types.Coins\" json:\"initial_deposit\""
	Proposer       string   "protobuf:\"bytes,3,opt,name=proposer,proto3\" json:\"proposer,omitempty\""
}

func (*MsgSubmitProposal) GetInitialDeposit() p2.Coins
func (*MsgSubmitProposal) GetContent() Content
func (*MsgSubmitProposal) SetInitialDeposit(coins p2.Coins)
func (*MsgSubmitProposal) SetProposer(address p8.Stringer)
func (*MsgSubmitProposal) SetContent(content Content) error
func (MsgSubmitProposal) UnpackInterfaces(unpacker p4.AnyUnpacker) error
func (*MsgSubmitProposal) Reset()
func (*MsgSubmitProposal) String() string
func (*MsgSubmitProposal) ProtoMessage()
func (*MsgSubmitProposal) Descriptor() ([]byte, []int)
func (*MsgSubmitProposal) XXX_Unmarshal(b []byte) error
func (*MsgSubmitProposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgSubmitProposal) XXX_Merge(src p3.Message)
func (*MsgSubmitProposal) XXX_Size() int
func (*MsgSubmitProposal) XXX_DiscardUnknown()
func (*MsgSubmitProposal) Marshal() (dAtA []byte, err error)
func (*MsgSubmitProposal) MarshalTo(dAtA []byte) (int, error)
func (*MsgSubmitProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgSubmitProposal) Size() (n int)
func (*MsgSubmitProposal) Unmarshal(dAtA []byte) error

type MsgSubmitProposalResponse struct {
	ProposalId uint64 "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id\""
}

func (*MsgSubmitProposalResponse) Reset()
func (*MsgSubmitProposalResponse) String() string
func (*MsgSubmitProposalResponse) ProtoMessage()
func (*MsgSubmitProposalResponse) Descriptor() ([]byte, []int)
func (*MsgSubmitProposalResponse) XXX_Unmarshal(b []byte) error
func (*MsgSubmitProposalResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgSubmitProposalResponse) XXX_Merge(src p3.Message)
func (*MsgSubmitProposalResponse) XXX_Size() int
func (*MsgSubmitProposalResponse) XXX_DiscardUnknown()
func (*MsgSubmitProposalResponse) GetProposalId() uint64
func (*MsgSubmitProposalResponse) Marshal() (dAtA []byte, err error)
func (*MsgSubmitProposalResponse) MarshalTo(dAtA []byte) (int, error)
func (*MsgSubmitProposalResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgSubmitProposalResponse) Size() (n int)
func (*MsgSubmitProposalResponse) Unmarshal(dAtA []byte) error

type MsgVote struct {
	ProposalId uint64     "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id,omitempty\""
	Voter      string     "protobuf:\"bytes,2,opt,name=voter,proto3\" json:\"voter,omitempty\""
	Option     VoteOption "protobuf:\"varint,3,opt,name=option,proto3,enum=cosmos.gov.v1beta1.VoteOption\" json:\"option,omitempty\""
}

func (*MsgVote) Reset()
func (*MsgVote) String() string
func (*MsgVote) ProtoMessage()
func (*MsgVote) Descriptor() ([]byte, []int)
func (*MsgVote) XXX_Unmarshal(b []byte) error
func (*MsgVote) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgVote) XXX_Merge(src p3.Message)
func (*MsgVote) XXX_Size() int
func (*MsgVote) XXX_DiscardUnknown()
func (*MsgVote) Marshal() (dAtA []byte, err error)
func (*MsgVote) MarshalTo(dAtA []byte) (int, error)
func (*MsgVote) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgVote) Size() (n int)
func (*MsgVote) Unmarshal(dAtA []byte) error

type MsgVoteResponse struct{}

func (*MsgVoteResponse) Reset()
func (*MsgVoteResponse) String() string
func (*MsgVoteResponse) ProtoMessage()
func (*MsgVoteResponse) Descriptor() ([]byte, []int)
func (*MsgVoteResponse) XXX_Unmarshal(b []byte) error
func (*MsgVoteResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgVoteResponse) XXX_Merge(src p3.Message)
func (*MsgVoteResponse) XXX_Size() int
func (*MsgVoteResponse) XXX_DiscardUnknown()
func (*MsgVoteResponse) Marshal() (dAtA []byte, err error)
func (*MsgVoteResponse) MarshalTo(dAtA []byte) (int, error)
func (*MsgVoteResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgVoteResponse) Size() (n int)
func (*MsgVoteResponse) Unmarshal(dAtA []byte) error

type MsgVoteWeighted struct {
	ProposalId uint64               "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id\""
	Voter      string               "protobuf:\"bytes,2,opt,name=voter,proto3\" json:\"voter,omitempty\""
	Options    []WeightedVoteOption "protobuf:\"bytes,3,rep,name=options,proto3\" json:\"options\""
}

func (*MsgVoteWeighted) Reset()
func (*MsgVoteWeighted) String() string
func (*MsgVoteWeighted) ProtoMessage()
func (*MsgVoteWeighted) Descriptor() ([]byte, []int)
func (*MsgVoteWeighted) XXX_Unmarshal(b []byte) error
func (*MsgVoteWeighted) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgVoteWeighted) XXX_Merge(src p3.Message)
func (*MsgVoteWeighted) XXX_Size() int
func (*MsgVoteWeighted) XXX_DiscardUnknown()
func (*MsgVoteWeighted) Marshal() (dAtA []byte, err error)
func (*MsgVoteWeighted) MarshalTo(dAtA []byte) (int, error)
func (*MsgVoteWeighted) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgVoteWeighted) Size() (n int)
func (*MsgVoteWeighted) Unmarshal(dAtA []byte) error

type MsgVoteWeightedResponse struct{}

func (*MsgVoteWeightedResponse) Reset()
func (*MsgVoteWeightedResponse) String() string
func (*MsgVoteWeightedResponse) ProtoMessage()
func (*MsgVoteWeightedResponse) Descriptor() ([]byte, []int)
func (*MsgVoteWeightedResponse) XXX_Unmarshal(b []byte) error
func (*MsgVoteWeightedResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgVoteWeightedResponse) XXX_Merge(src p3.Message)
func (*MsgVoteWeightedResponse) XXX_Size() int
func (*MsgVoteWeightedResponse) XXX_DiscardUnknown()
func (*MsgVoteWeightedResponse) Marshal() (dAtA []byte, err error)
func (*MsgVoteWeightedResponse) MarshalTo(dAtA []byte) (int, error)
func (*MsgVoteWeightedResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgVoteWeightedResponse) Size() (n int)
func (*MsgVoteWeightedResponse) Unmarshal(dAtA []byte) error

var Msg_serviceDesc p6.ServiceDesc

func NewDeposit(proposalID uint64, depositor p2.AccAddress, amount p2.Coins) Deposit
func NewDepositParams(minDeposit p2.Coins, maxDepositPeriod p1.Duration) DepositParams
func NewGenesisState(startingProposalID uint64, dp DepositParams, vp VotingParams, tp TallyParams) *GenesisState
func NewMsgClient(cc p9.ClientConn) MsgClient
func NewMsgDeposit(depositor p2.AccAddress, proposalID uint64, amount p2.Coins) *MsgDeposit
func NewMsgSubmitProposal(content Content, initialDeposit p2.Coins, proposer p2.AccAddress) (*MsgSubmitProposal, error)
func NewMsgVote(voter p2.AccAddress, proposalID uint64, option VoteOption) *MsgVote
func NewMsgVoteWeighted(voter p2.AccAddress, proposalID uint64, options WeightedVoteOptions) *MsgVoteWeighted
func NewNonSplitVoteOption(option VoteOption) WeightedVoteOptions
func NewParams(vp VotingParams, tp TallyParams, dp DepositParams) Params
func NewProposal(content Content, id uint64, submitTime p1.Time, depositEndTime p1.Time) (Proposal, error)
func NewQueryClient(cc p9.ClientConn) QueryClient
func NewQueryDepositParams(proposalID uint64, depositor p2.AccAddress) QueryDepositParams
func NewQueryProposalParams(proposalID uint64) QueryProposalParams
func NewQueryProposalVotesParams(proposalID uint64, page int, limit int) QueryProposalVotesParams
func NewQueryProposalsParams(page int, limit int, status ProposalStatus, voter p2.AccAddress, depositor p2.AccAddress) QueryProposalsParams
func NewQueryVoteParams(proposalID uint64, voter p2.AccAddress) QueryVoteParams
func NewRouter() Router
func NewTallyParams(quorum p0.LegacyDec, threshold p0.LegacyDec, vetoThreshold p0.LegacyDec) TallyParams
func NewTallyResult(yes p0.Int, abstain p0.Int, no p0.Int, noWithVeto p0.Int) TallyResult
func NewTallyResultFromMap(results map[VoteOption]p0.LegacyDec) TallyResult
func NewTextProposal(title string, description string) Content
func NewValidatorGovInfo(address p2.ValAddress, bondedTokens p0.Int, delegatorShares p0.LegacyDec, delegatorDeductions p0.LegacyDec, options WeightedVoteOptions) ValidatorGovInfo
func NewVote(proposalID uint64, voter p2.AccAddress, options WeightedVoteOptions) Vote
func NewVotingParams(votingPeriod p1.Duration) VotingParams

const OptionAbstain VoteOption = 2
const OptionEmpty VoteOption = 0
const OptionNo VoteOption = 3
const OptionNoWithVeto VoteOption = 4
const OptionYes VoteOption = 1
const ParamDeposit = "deposit"
const ParamTallying = "tallying"
const ParamVoting = "voting"

type Params struct {
	VotingParams  VotingParams  "json:\"voting_params\" yaml:\"voting_params\""
	TallyParams   TallyParams   "json:\"tally_params\" yaml:\"tally_params\""
	DepositParams DepositParams "json:\"deposit_params\" yaml:\"deposit_params\""
}

func (Params) String() string

type Proposal struct {
	ProposalId       uint64         "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id,omitempty\""
	Content          *p7.Any        "protobuf:\"bytes,2,opt,name=content,proto3\" json:\"content,omitempty\""
	Status           ProposalStatus "protobuf:\"varint,3,opt,name=status,proto3,enum=cosmos.gov.v1beta1.ProposalStatus\" json:\"status,omitempty\""
	FinalTallyResult TallyResult    "protobuf:\"bytes,4,opt,name=final_tally_result,json=finalTallyResult,proto3\" json:\"final_tally_result\""
	SubmitTime       p1.Time        "protobuf:\"bytes,5,opt,name=submit_time,json=submitTime,proto3,stdtime\" json:\"submit_time\""
	DepositEndTime   p1.Time        "protobuf:\"bytes,6,opt,name=deposit_end_time,json=depositEndTime,proto3,stdtime\" json:\"deposit_end_time\""
	TotalDeposit     p2.Coins       "protobuf:\"bytes,7,rep,name=total_deposit,json=totalDeposit,proto3,castrepeated=github.com/cosmos/cosmos-sdk/types.Coins\" json:\"total_deposit\""
	VotingStartTime  p1.Time        "protobuf:\"bytes,8,opt,name=voting_start_time,json=votingStartTime,proto3,stdtime\" json:\"voting_start_time\""
	VotingEndTime    p1.Time        "protobuf:\"bytes,9,opt,name=voting_end_time,json=votingEndTime,proto3,stdtime\" json:\"voting_end_time\""
}

func (*Proposal) Reset()
func (*Proposal) String() string
func (*Proposal) ProtoMessage()
func (*Proposal) Descriptor() ([]byte, []int)
func (*Proposal) XXX_Unmarshal(b []byte) error
func (*Proposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Proposal) XXX_Merge(src p3.Message)
func (*Proposal) XXX_Size() int
func (*Proposal) XXX_DiscardUnknown()
func (*Proposal) Equal(that interface{}) bool
func (*Proposal) Marshal() (dAtA []byte, err error)
func (*Proposal) MarshalTo(dAtA []byte) (int, error)
func (*Proposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Proposal) Size() (n int)
func (*Proposal) Unmarshal(dAtA []byte) error
func (Proposal) GetContent() Content
func (Proposal) ProposalType() string
func (Proposal) ProposalRoute() string
func (Proposal) GetTitle() string
func (Proposal) UnpackInterfaces(unpacker p4.AnyUnpacker) error
func ProposalHandler(_ p2.Context, c Content) error

type ProposalStatus int32

func (ProposalStatus) String() string
func (ProposalStatus) EnumDescriptor() ([]byte, []int)
func (ProposalStatus) Format(s p8.State, verb rune)
func ProposalStatusFromString(str string) (ProposalStatus, error)

var ProposalStatus_name map[int32]string
var ProposalStatus_value map[string]int32

const ProposalTypeText string = "Text"

type Proposals []Proposal

func (Proposals) Equal(other Proposals) bool
func (Proposals) String() string
func (Proposals) UnpackInterfaces(unpacker p4.AnyUnpacker) error

type QueryClient interface {
	Deposit(ctx p5.Context, in *QueryDepositRequest, opts ...p6.CallOption) (*QueryDepositResponse, error)
	Deposits(ctx p5.Context, in *QueryDepositsRequest, opts ...p6.CallOption) (*QueryDepositsResponse, error)
	Params(ctx p5.Context, in *QueryParamsRequest, opts ...p6.CallOption) (*QueryParamsResponse, error)
	Proposal(ctx p5.Context, in *QueryProposalRequest, opts ...p6.CallOption) (*QueryProposalResponse, error)
	Proposals(ctx p5.Context, in *QueryProposalsRequest, opts ...p6.CallOption) (*QueryProposalsResponse, error)
	TallyResult(ctx p5.Context, in *QueryTallyResultRequest, opts ...p6.CallOption) (*QueryTallyResultResponse, error)
	Vote(ctx p5.Context, in *QueryVoteRequest, opts ...p6.CallOption) (*QueryVoteResponse, error)
	Votes(ctx p5.Context, in *QueryVotesRequest, opts ...p6.CallOption) (*QueryVotesResponse, error)
}

const QueryDeposit = "deposit"

type QueryDepositParams struct {
	ProposalID uint64
	Depositor  p2.AccAddress
}
type QueryDepositRequest struct {
	ProposalId uint64 "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id,omitempty\""
	Depositor  string "protobuf:\"bytes,2,opt,name=depositor,proto3\" json:\"depositor,omitempty\""
}

func (*QueryDepositRequest) Reset()
func (*QueryDepositRequest) String() string
func (*QueryDepositRequest) ProtoMessage()
func (*QueryDepositRequest) Descriptor() ([]byte, []int)
func (*QueryDepositRequest) XXX_Unmarshal(b []byte) error
func (*QueryDepositRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryDepositRequest) XXX_Merge(src p3.Message)
func (*QueryDepositRequest) XXX_Size() int
func (*QueryDepositRequest) XXX_DiscardUnknown()
func (*QueryDepositRequest) Marshal() (dAtA []byte, err error)
func (*QueryDepositRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryDepositRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryDepositRequest) Size() (n int)
func (*QueryDepositRequest) Unmarshal(dAtA []byte) error

type QueryDepositResponse struct {
	Deposit Deposit "protobuf:\"bytes,1,opt,name=deposit,proto3\" json:\"deposit\""
}

func (*QueryDepositResponse) Reset()
func (*QueryDepositResponse) String() string
func (*QueryDepositResponse) ProtoMessage()
func (*QueryDepositResponse) Descriptor() ([]byte, []int)
func (*QueryDepositResponse) XXX_Unmarshal(b []byte) error
func (*QueryDepositResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryDepositResponse) XXX_Merge(src p3.Message)
func (*QueryDepositResponse) XXX_Size() int
func (*QueryDepositResponse) XXX_DiscardUnknown()
func (*QueryDepositResponse) GetDeposit() Deposit
func (*QueryDepositResponse) Marshal() (dAtA []byte, err error)
func (*QueryDepositResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryDepositResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryDepositResponse) Size() (n int)
func (*QueryDepositResponse) Unmarshal(dAtA []byte) error

const QueryDeposits = "deposits"

type QueryDepositsRequest struct {
	ProposalId uint64           "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id,omitempty\""
	Pagination *p10.PageRequest "protobuf:\"bytes,2,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
}

func (*QueryDepositsRequest) Reset()
func (*QueryDepositsRequest) String() string
func (*QueryDepositsRequest) ProtoMessage()
func (*QueryDepositsRequest) Descriptor() ([]byte, []int)
func (*QueryDepositsRequest) XXX_Unmarshal(b []byte) error
func (*QueryDepositsRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryDepositsRequest) XXX_Merge(src p3.Message)
func (*QueryDepositsRequest) XXX_Size() int
func (*QueryDepositsRequest) XXX_DiscardUnknown()
func (*QueryDepositsRequest) GetProposalId() uint64
func (*QueryDepositsRequest) GetPagination() *p10.PageRequest
func (*QueryDepositsRequest) Marshal() (dAtA []byte, err error)
func (*QueryDepositsRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryDepositsRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryDepositsRequest) Size() (n int)
func (*QueryDepositsRequest) Unmarshal(dAtA []byte) error

type QueryDepositsResponse struct {
	Deposits   []Deposit         "protobuf:\"bytes,1,rep,name=deposits,proto3\" json:\"deposits\""
	Pagination *p10.PageResponse "protobuf:\"bytes,2,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
}

func (*QueryDepositsResponse) Reset()
func (*QueryDepositsResponse) String() string
func (*QueryDepositsResponse) ProtoMessage()
func (*QueryDepositsResponse) Descriptor() ([]byte, []int)
func (*QueryDepositsResponse) XXX_Unmarshal(b []byte) error
func (*QueryDepositsResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryDepositsResponse) XXX_Merge(src p3.Message)
func (*QueryDepositsResponse) XXX_Size() int
func (*QueryDepositsResponse) XXX_DiscardUnknown()
func (*QueryDepositsResponse) GetDeposits() []Deposit
func (*QueryDepositsResponse) GetPagination() *p10.PageResponse
func (*QueryDepositsResponse) Marshal() (dAtA []byte, err error)
func (*QueryDepositsResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryDepositsResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryDepositsResponse) Size() (n int)
func (*QueryDepositsResponse) Unmarshal(dAtA []byte) error

const QueryParams = "params"

type QueryParamsRequest struct {
	ParamsType string "protobuf:\"bytes,1,opt,name=params_type,json=paramsType,proto3\" json:\"params_type,omitempty\""
}

func (*QueryParamsRequest) Reset()
func (*QueryParamsRequest) String() string
func (*QueryParamsRequest) ProtoMessage()
func (*QueryParamsRequest) Descriptor() ([]byte, []int)
func (*QueryParamsRequest) XXX_Unmarshal(b []byte) error
func (*QueryParamsRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryParamsRequest) XXX_Merge(src p3.Message)
func (*QueryParamsRequest) XXX_Size() int
func (*QueryParamsRequest) XXX_DiscardUnknown()
func (*QueryParamsRequest) GetParamsType() string
func (*QueryParamsRequest) Marshal() (dAtA []byte, err error)
func (*QueryParamsRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryParamsRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryParamsRequest) Size() (n int)
func (*QueryParamsRequest) Unmarshal(dAtA []byte) error

type QueryParamsResponse struct {
	VotingParams  VotingParams  "protobuf:\"bytes,1,opt,name=voting_params,json=votingParams,proto3\" json:\"voting_params\""
	DepositParams DepositParams "protobuf:\"bytes,2,opt,name=deposit_params,json=depositParams,proto3\" json:\"deposit_params\""
	TallyParams   TallyParams   "protobuf:\"bytes,3,opt,name=tally_params,json=tallyParams,proto3\" json:\"tally_params\""
}

func (*QueryParamsResponse) Reset()
func (*QueryParamsResponse) String() string
func (*QueryParamsResponse) ProtoMessage()
func (*QueryParamsResponse) Descriptor() ([]byte, []int)
func (*QueryParamsResponse) XXX_Unmarshal(b []byte) error
func (*QueryParamsResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryParamsResponse) XXX_Merge(src p3.Message)
func (*QueryParamsResponse) XXX_Size() int
func (*QueryParamsResponse) XXX_DiscardUnknown()
func (*QueryParamsResponse) GetVotingParams() VotingParams
func (*QueryParamsResponse) GetDepositParams() DepositParams
func (*QueryParamsResponse) GetTallyParams() TallyParams
func (*QueryParamsResponse) Marshal() (dAtA []byte, err error)
func (*QueryParamsResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryParamsResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryParamsResponse) Size() (n int)
func (*QueryParamsResponse) Unmarshal(dAtA []byte) error

const QueryProposal = "proposal"

type QueryProposalParams struct{ ProposalID uint64 }
type QueryProposalRequest struct {
	ProposalId uint64 "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id,omitempty\""
}

func (*QueryProposalRequest) Reset()
func (*QueryProposalRequest) String() string
func (*QueryProposalRequest) ProtoMessage()
func (*QueryProposalRequest) Descriptor() ([]byte, []int)
func (*QueryProposalRequest) XXX_Unmarshal(b []byte) error
func (*QueryProposalRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryProposalRequest) XXX_Merge(src p3.Message)
func (*QueryProposalRequest) XXX_Size() int
func (*QueryProposalRequest) XXX_DiscardUnknown()
func (*QueryProposalRequest) GetProposalId() uint64
func (*QueryProposalRequest) Marshal() (dAtA []byte, err error)
func (*QueryProposalRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryProposalRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryProposalRequest) Size() (n int)
func (*QueryProposalRequest) Unmarshal(dAtA []byte) error

type QueryProposalResponse struct {
	Proposal Proposal "protobuf:\"bytes,1,opt,name=proposal,proto3\" json:\"proposal\""
}

func (*QueryProposalResponse) Reset()
func (*QueryProposalResponse) String() string
func (*QueryProposalResponse) ProtoMessage()
func (*QueryProposalResponse) Descriptor() ([]byte, []int)
func (*QueryProposalResponse) XXX_Unmarshal(b []byte) error
func (*QueryProposalResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryProposalResponse) XXX_Merge(src p3.Message)
func (*QueryProposalResponse) XXX_Size() int
func (*QueryProposalResponse) XXX_DiscardUnknown()
func (*QueryProposalResponse) GetProposal() Proposal
func (*QueryProposalResponse) Marshal() (dAtA []byte, err error)
func (*QueryProposalResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryProposalResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryProposalResponse) Size() (n int)
func (*QueryProposalResponse) Unmarshal(dAtA []byte) error

type QueryProposalVotesParams struct {
	ProposalID uint64
	Page       int
	Limit      int
}

const QueryProposals = "proposals"

type QueryProposalsParams struct {
	Page           int
	Limit          int
	Voter          p2.AccAddress
	Depositor      p2.AccAddress
	ProposalStatus ProposalStatus
}
type QueryProposalsRequest struct {
	ProposalStatus ProposalStatus   "protobuf:\"varint,1,opt,name=proposal_status,json=proposalStatus,proto3,enum=cosmos.gov.v1beta1.ProposalStatus\" json:\"proposal_status,omitempty\""
	Voter          string           "protobuf:\"bytes,2,opt,name=voter,proto3\" json:\"voter,omitempty\""
	Depositor      string           "protobuf:\"bytes,3,opt,name=depositor,proto3\" json:\"depositor,omitempty\""
	Pagination     *p10.PageRequest "protobuf:\"bytes,4,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
}

func (*QueryProposalsRequest) Reset()
func (*QueryProposalsRequest) String() string
func (*QueryProposalsRequest) ProtoMessage()
func (*QueryProposalsRequest) Descriptor() ([]byte, []int)
func (*QueryProposalsRequest) XXX_Unmarshal(b []byte) error
func (*QueryProposalsRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryProposalsRequest) XXX_Merge(src p3.Message)
func (*QueryProposalsRequest) XXX_Size() int
func (*QueryProposalsRequest) XXX_DiscardUnknown()
func (*QueryProposalsRequest) Marshal() (dAtA []byte, err error)
func (*QueryProposalsRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryProposalsRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryProposalsRequest) Size() (n int)
func (*QueryProposalsRequest) Unmarshal(dAtA []byte) error

type QueryProposalsResponse struct {
	Proposals  []Proposal        "protobuf:\"bytes,1,rep,name=proposals,proto3\" json:\"proposals\""
	Pagination *p10.PageResponse "protobuf:\"bytes,2,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
}

func (*QueryProposalsResponse) Reset()
func (*QueryProposalsResponse) String() string
func (*QueryProposalsResponse) ProtoMessage()
func (*QueryProposalsResponse) Descriptor() ([]byte, []int)
func (*QueryProposalsResponse) XXX_Unmarshal(b []byte) error
func (*QueryProposalsResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryProposalsResponse) XXX_Merge(src p3.Message)
func (*QueryProposalsResponse) XXX_Size() int
func (*QueryProposalsResponse) XXX_DiscardUnknown()
func (*QueryProposalsResponse) GetProposals() []Proposal
func (*QueryProposalsResponse) GetPagination() *p10.PageResponse
func (*QueryProposalsResponse) Marshal() (dAtA []byte, err error)
func (*QueryProposalsResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryProposalsResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryProposalsResponse) Size() (n int)
func (*QueryProposalsResponse) Unmarshal(dAtA []byte) error

type QueryServer interface {
	Deposit(p5.Context, *QueryDepositRequest) (*QueryDepositResponse, error)
	Deposits(p5.Context, *QueryDepositsRequest) (*QueryDepositsResponse, error)
	Params(p5.Context, *QueryParamsRequest) (*QueryParamsResponse, error)
	Proposal(p5.Context, *QueryProposalRequest) (*QueryProposalResponse, error)
	Proposals(p5.Context, *QueryProposalsRequest) (*QueryProposalsResponse, error)
	TallyResult(p5.Context, *QueryTallyResultRequest) (*QueryTallyResultResponse, error)
	Vote(p5.Context, *QueryVoteRequest) (*QueryVoteResponse, error)
	Votes(p5.Context, *QueryVotesRequest) (*QueryVotesResponse, error)
}

const QueryTally = "tally"

type QueryTallyResultRequest struct {
	ProposalId uint64 "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id,omitempty\""
}

func (*QueryTallyResultRequest) Reset()
func (*QueryTallyResultRequest) String() string
func (*QueryTallyResultRequest) ProtoMessage()
func (*QueryTallyResultRequest) Descriptor() ([]byte, []int)
func (*QueryTallyResultRequest) XXX_Unmarshal(b []byte) error
func (*QueryTallyResultRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryTallyResultRequest) XXX_Merge(src p3.Message)
func (*QueryTallyResultRequest) XXX_Size() int
func (*QueryTallyResultRequest) XXX_DiscardUnknown()
func (*QueryTallyResultRequest) GetProposalId() uint64
func (*QueryTallyResultRequest) Marshal() (dAtA []byte, err error)
func (*QueryTallyResultRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryTallyResultRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryTallyResultRequest) Size() (n int)
func (*QueryTallyResultRequest) Unmarshal(dAtA []byte) error

type QueryTallyResultResponse struct {
	Tally TallyResult "protobuf:\"bytes,1,opt,name=tally,proto3\" json:\"tally\""
}

func (*QueryTallyResultResponse) Reset()
func (*QueryTallyResultResponse) String() string
func (*QueryTallyResultResponse) ProtoMessage()
func (*QueryTallyResultResponse) Descriptor() ([]byte, []int)
func (*QueryTallyResultResponse) XXX_Unmarshal(b []byte) error
func (*QueryTallyResultResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryTallyResultResponse) XXX_Merge(src p3.Message)
func (*QueryTallyResultResponse) XXX_Size() int
func (*QueryTallyResultResponse) XXX_DiscardUnknown()
func (*QueryTallyResultResponse) GetTally() TallyResult
func (*QueryTallyResultResponse) Marshal() (dAtA []byte, err error)
func (*QueryTallyResultResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryTallyResultResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryTallyResultResponse) Size() (n int)
func (*QueryTallyResultResponse) Unmarshal(dAtA []byte) error

const QueryVote = "vote"

type QueryVoteParams struct {
	ProposalID uint64
	Voter      p2.AccAddress
}
type QueryVoteRequest struct {
	ProposalId uint64 "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id,omitempty\""
	Voter      string "protobuf:\"bytes,2,opt,name=voter,proto3\" json:\"voter,omitempty\""
}

func (*QueryVoteRequest) Reset()
func (*QueryVoteRequest) String() string
func (*QueryVoteRequest) ProtoMessage()
func (*QueryVoteRequest) Descriptor() ([]byte, []int)
func (*QueryVoteRequest) XXX_Unmarshal(b []byte) error
func (*QueryVoteRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryVoteRequest) XXX_Merge(src p3.Message)
func (*QueryVoteRequest) XXX_Size() int
func (*QueryVoteRequest) XXX_DiscardUnknown()
func (*QueryVoteRequest) Marshal() (dAtA []byte, err error)
func (*QueryVoteRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryVoteRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryVoteRequest) Size() (n int)
func (*QueryVoteRequest) Unmarshal(dAtA []byte) error

type QueryVoteResponse struct {
	Vote Vote "protobuf:\"bytes,1,opt,name=vote,proto3\" json:\"vote\""
}

func (*QueryVoteResponse) Reset()
func (*QueryVoteResponse) String() string
func (*QueryVoteResponse) ProtoMessage()
func (*QueryVoteResponse) Descriptor() ([]byte, []int)
func (*QueryVoteResponse) XXX_Unmarshal(b []byte) error
func (*QueryVoteResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryVoteResponse) XXX_Merge(src p3.Message)
func (*QueryVoteResponse) XXX_Size() int
func (*QueryVoteResponse) XXX_DiscardUnknown()
func (*QueryVoteResponse) GetVote() Vote
func (*QueryVoteResponse) Marshal() (dAtA []byte, err error)
func (*QueryVoteResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryVoteResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryVoteResponse) Size() (n int)
func (*QueryVoteResponse) Unmarshal(dAtA []byte) error

const QueryVotes = "votes"

type QueryVotesRequest struct {
	ProposalId uint64           "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"proposal_id,omitempty\""
	Pagination *p10.PageRequest "protobuf:\"bytes,2,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
}

func (*QueryVotesRequest) Reset()
func (*QueryVotesRequest) String() string
func (*QueryVotesRequest) ProtoMessage()
func (*QueryVotesRequest) Descriptor() ([]byte, []int)
func (*QueryVotesRequest) XXX_Unmarshal(b []byte) error
func (*QueryVotesRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryVotesRequest) XXX_Merge(src p3.Message)
func (*QueryVotesRequest) XXX_Size() int
func (*QueryVotesRequest) XXX_DiscardUnknown()
func (*QueryVotesRequest) GetProposalId() uint64
func (*QueryVotesRequest) GetPagination() *p10.PageRequest
func (*QueryVotesRequest) Marshal() (dAtA []byte, err error)
func (*QueryVotesRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryVotesRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryVotesRequest) Size() (n int)
func (*QueryVotesRequest) Unmarshal(dAtA []byte) error

type QueryVotesResponse struct {
	Votes      []Vote            "protobuf:\"bytes,1,rep,name=votes,proto3\" json:\"votes\""
	Pagination *p10.PageResponse "protobuf:\"bytes,2,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
}

func (*QueryVotesResponse) Reset()
func (*QueryVotesResponse) String() string
func (*QueryVotesResponse) ProtoMessage()
func (*QueryVotesResponse) Descriptor() ([]byte, []int)
func (*QueryVotesResponse) XXX_Unmarshal(b []byte) error
func (*QueryVotesResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryVotesResponse) XXX_Merge(src p3.Message)
func (*QueryVotesResponse) XXX_Size() int
func (*QueryVotesResponse) XXX_DiscardUnknown()
func (*QueryVotesResponse) GetVotes() []Vote
func (*QueryVotesResponse) GetPagination() *p10.PageResponse
func (*QueryVotesResponse) Marshal() (dAtA []byte, err error)
func (*QueryVotesResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryVotesResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryVotesResponse) Size() (n int)
func (*QueryVotesResponse) Unmarshal(dAtA []byte) error

var Query_serviceDesc p6.ServiceDesc

func RegisterInterfaces(registry p4.InterfaceRegistry)
func RegisterLegacyAminoCodec(cdc *p11.LegacyAmino)
func RegisterMsgServer(s p9.Server, srv MsgServer)
func RegisterProposalType(ty string)
func RegisterQueryHandler(ctx p5.Context, mux *p12.ServeMux, conn *p6.ClientConn) error
func RegisterQueryHandlerClient(ctx p5.Context, mux *p12.ServeMux, client QueryClient) error
func RegisterQueryHandlerFromEndpoint(ctx p5.Context, mux *p12.ServeMux, endpoint string, opts []p6.DialOption) (err error)
func RegisterQueryHandlerServer(ctx p5.Context, mux *p12.ServeMux, server QueryServer) error
func RegisterQueryServer(s p9.Server, srv QueryServer)

type Router interface {
	AddRoute(r string, h Handler) (rtr Router)
	GetRoute(path string) (h Handler)
	HasRoute(r string) bool
	Seal()
}

const StatusDepositPeriod ProposalStatus = 1
const StatusFailed ProposalStatus = 5
const StatusNil ProposalStatus = 0
const StatusPassed ProposalStatus = 3
const StatusRejected ProposalStatus = 4
const StatusVotingPeriod ProposalStatus = 2

type TallyParams struct {
	Quorum        p0.LegacyDec "protobuf:\"bytes,1,opt,name=quorum,proto3,customtype=cosmossdk.io/math.LegacyDec\" json:\"quorum,omitempty\""
	Threshold     p0.LegacyDec "protobuf:\"bytes,2,opt,name=threshold,proto3,customtype=cosmossdk.io/math.LegacyDec\" json:\"threshold,omitempty\""
	VetoThreshold p0.LegacyDec "protobuf:\"bytes,3,opt,name=veto_threshold,json=vetoThreshold,proto3,customtype=cosmossdk.io/math.LegacyDec\" json:\"veto_threshold,omitempty\""
}

func (*TallyParams) Reset()
func (*TallyParams) String() string
func (*TallyParams) ProtoMessage()
func (*TallyParams) Descriptor() ([]byte, []int)
func (*TallyParams) XXX_Unmarshal(b []byte) error
func (*TallyParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TallyParams) XXX_Merge(src p3.Message)
func (*TallyParams) XXX_Size() int
func (*TallyParams) XXX_DiscardUnknown()
func (*TallyParams) Marshal() (dAtA []byte, err error)
func (*TallyParams) MarshalTo(dAtA []byte) (int, error)
func (*TallyParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TallyParams) Size() (n int)
func (*TallyParams) Unmarshal(dAtA []byte) error
func (TallyParams) Equal(other TallyParams) bool

type TallyResult struct {
	Yes        p0.Int "protobuf:\"bytes,1,opt,name=yes,proto3,customtype=cosmossdk.io/math.Int\" json:\"yes\""
	Abstain    p0.Int "protobuf:\"bytes,2,opt,name=abstain,proto3,customtype=cosmossdk.io/math.Int\" json:\"abstain\""
	No         p0.Int "protobuf:\"bytes,3,opt,name=no,proto3,customtype=cosmossdk.io/math.Int\" json:\"no\""
	NoWithVeto p0.Int "protobuf:\"bytes,4,opt,name=no_with_veto,json=noWithVeto,proto3,customtype=cosmossdk.io/math.Int\" json:\"no_with_veto\""
}

func (*TallyResult) Reset()
func (*TallyResult) String() string
func (*TallyResult) ProtoMessage()
func (*TallyResult) Descriptor() ([]byte, []int)
func (*TallyResult) XXX_Unmarshal(b []byte) error
func (*TallyResult) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TallyResult) XXX_Merge(src p3.Message)
func (*TallyResult) XXX_Size() int
func (*TallyResult) XXX_DiscardUnknown()
func (*TallyResult) Equal(that interface{}) bool
func (*TallyResult) Marshal() (dAtA []byte, err error)
func (*TallyResult) MarshalTo(dAtA []byte) (int, error)
func (*TallyResult) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TallyResult) Size() (n int)
func (*TallyResult) Unmarshal(dAtA []byte) error
func (TallyResult) Equals(comp TallyResult) bool

type TextProposal struct {
	Title       string "protobuf:\"bytes,1,opt,name=title,proto3\" json:\"title,omitempty\""
	Description string "protobuf:\"bytes,2,opt,name=description,proto3\" json:\"description,omitempty\""
}

func (*TextProposal) Reset()
func (*TextProposal) String() string
func (*TextProposal) ProtoMessage()
func (*TextProposal) Descriptor() ([]byte, []int)
func (*TextProposal) XXX_Unmarshal(b []byte) error
func (*TextProposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TextProposal) XXX_Merge(src p3.Message)
func (*TextProposal) XXX_Size() int
func (*TextProposal) XXX_DiscardUnknown()
func (*TextProposal) Equal(that interface{}) bool
func (*TextProposal) Marshal() (dAtA []byte, err error)
func (*TextProposal) MarshalTo(dAtA []byte) (int, error)
func (*TextProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TextProposal) Size() (n int)
func (*TextProposal) Unmarshal(dAtA []byte) error
func (*TextProposal) GetTitle() string
func (*TextProposal) GetDescription() string
func (*TextProposal) ProposalRoute() string
func (*TextProposal) ProposalType() string
func (*TextProposal) ValidateBasic() error

const TypeMsgDeposit = "deposit"
const TypeMsgSubmitProposal = "submit_proposal"
const TypeMsgVote = "vote"
const TypeMsgVoteWeighted = "weighted_vote"

type UnimplementedMsgServer struct{}

func (*UnimplementedMsgServer) SubmitProposal(ctx p5.Context, req *MsgSubmitProposal) (*MsgSubmitProposalResponse, error)
func (*UnimplementedMsgServer) Vote(ctx p5.Context, req *MsgVote) (*MsgVoteResponse, error)
func (*UnimplementedMsgServer) VoteWeighted(ctx p5.Context, req *MsgVoteWeighted) (*MsgVoteWeightedResponse, error)
func (*UnimplementedMsgServer) Deposit(ctx p5.Context, req *MsgDeposit) (*MsgDepositResponse, error)

type UnimplementedQueryServer struct{}

func (*UnimplementedQueryServer) Proposal(ctx p5.Context, req *QueryProposalRequest) (*QueryProposalResponse, error)
func (*UnimplementedQueryServer) Proposals(ctx p5.Context, req *QueryProposalsRequest) (*QueryProposalsResponse, error)
func (*UnimplementedQueryServer) Vote(ctx p5.Context, req *QueryVoteRequest) (*QueryVoteResponse, error)
func (*UnimplementedQueryServer) Votes(ctx p5.Context, req *QueryVotesRequest) (*QueryVotesResponse, error)
func (*UnimplementedQueryServer) Params(ctx p5.Context, req *QueryParamsRequest) (*QueryParamsResponse, error)
func (*UnimplementedQueryServer) Deposit(ctx p5.Context, req *QueryDepositRequest) (*QueryDepositResponse, error)
func (*UnimplementedQueryServer) Deposits(ctx p5.Context, req *QueryDepositsRequest) (*QueryDepositsResponse, error)
func (*UnimplementedQueryServer) TallyResult(ctx p5.Context, req *QueryTallyResultRequest) (*QueryTallyResultResponse, error)
func ValidProposalStatus(status ProposalStatus) bool
func ValidVoteOption(option VoteOption) bool
func ValidWeightedVoteOption(option WeightedVoteOption) bool
func ValidateAbstract(c Content) error
func ValidateGenesis(data *GenesisState) error

type ValidatorGovInfo struct {
	Address             p2.ValAddress
	BondedTokens        p0.Int
	DelegatorShares     p0.LegacyDec
	DelegatorDeductions p0.LegacyDec
	Vote                WeightedVoteOptions
}
type Vote struct {
	ProposalId uint64               "protobuf:\"varint,1,opt,name=proposal_id,json=proposalId,proto3\" json:\"id\""
	Voter      string               "protobuf:\"bytes,2,opt,name=voter,proto3\" json:\"voter,omitempty\""
	Option     VoteOption           "protobuf:\"varint,3,opt,name=option,proto3,enum=cosmos.gov.v1beta1.VoteOption\" json:\"option,omitempty\""
	Options    []WeightedVoteOption "protobuf:\"bytes,4,rep,name=options,proto3\" json:\"options\""
}

func (*Vote) Reset()
func (*Vote) String() string
func (*Vote) ProtoMessage()
func (*Vote) Descriptor() ([]byte, []int)
func (*Vote) XXX_Unmarshal(b []byte) error
func (*Vote) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Vote) XXX_Merge(src p3.Message)
func (*Vote) XXX_Size() int
func (*Vote) XXX_DiscardUnknown()
func (*Vote) Marshal() (dAtA []byte, err error)
func (*Vote) MarshalTo(dAtA []byte) (int, error)
func (*Vote) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Vote) Size() (n int)
func (*Vote) Unmarshal(dAtA []byte) error
func (Vote) Empty() bool

type VoteOption int32

func (VoteOption) String() string
func (VoteOption) EnumDescriptor() ([]byte, []int)
func (VoteOption) Format(s p8.State, verb rune)
func VoteOptionFromString(str string) (VoteOption, error)

var VoteOption_name map[int32]string
var VoteOption_value map[string]int32

type Votes []Vote

func (Votes) Equal(other Votes) bool
func (Votes) String() string

type VotingParams struct {
	VotingPeriod p1.Duration "protobuf:\"bytes,1,opt,name=voting_period,json=votingPeriod,proto3,stdduration\" json:\"voting_period,omitempty\""
}

func (*VotingParams) Reset()
func (*VotingParams) String() string
func (*VotingParams) ProtoMessage()
func (*VotingParams) Descriptor() ([]byte, []int)
func (*VotingParams) XXX_Unmarshal(b []byte) error
func (*VotingParams) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*VotingParams) XXX_Merge(src p3.Message)
func (*VotingParams) XXX_Size() int
func (*VotingParams) XXX_DiscardUnknown()
func (*VotingParams) Marshal() (dAtA []byte, err error)
func (*VotingParams) MarshalTo(dAtA []byte) (int, error)
func (*VotingParams) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*VotingParams) Size() (n int)
func (*VotingParams) Unmarshal(dAtA []byte) error
func (VotingParams) Equal(other VotingParams) bool

type WeightedVoteOption struct {
	Option VoteOption   "protobuf:\"varint,1,opt,name=option,proto3,enum=cosmos.gov.v1beta1.VoteOption\" json:\"option,omitempty\""
	Weight p0.LegacyDec "protobuf:\"bytes,2,opt,name=weight,proto3,customtype=cosmossdk.io/math.LegacyDec\" json:\"weight\""
}

func (*WeightedVoteOption) Reset()
func (*WeightedVoteOption) String() string
func (*WeightedVoteOption) ProtoMessage()
func (*WeightedVoteOption) Descriptor() ([]byte, []int)
func (*WeightedVoteOption) XXX_Unmarshal(b []byte) error
func (*WeightedVoteOption) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*WeightedVoteOption) XXX_Merge(src p3.Message)
func (*WeightedVoteOption) XXX_Size() int
func (*WeightedVoteOption) XXX_DiscardUnknown()
func (*WeightedVoteOption) Marshal() (dAtA []byte, err error)
func (*WeightedVoteOption) MarshalTo(dAtA []byte) (int, error)
func (*WeightedVoteOption) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*WeightedVoteOption) Size() (n int)
func (*WeightedVoteOption) Unmarshal(dAtA []byte) error

type WeightedVoteOptions []WeightedVoteOption

func (WeightedVoteOptions) String() (out string)
func WeightedVoteOptionsFromString(str string) (WeightedVoteOptions, error)
