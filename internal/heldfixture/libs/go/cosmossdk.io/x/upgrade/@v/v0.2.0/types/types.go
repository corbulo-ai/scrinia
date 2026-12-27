// Declarations of cosmossdk.io/x/upgrade/types at v0.2.0 (declarations only, no body).

package types

import (
	p2 "context"
	p1 "cosmossdk.io/errors"
	p12 "cosmossdk.io/store/types"
	p13 "github.com/cosmos/cosmos-sdk/baseapp"
	p9 "github.com/cosmos/cosmos-sdk/codec"
	p8 "github.com/cosmos/cosmos-sdk/codec/types"
	p11 "github.com/cosmos/cosmos-sdk/types/module"
	p4 "github.com/cosmos/cosmos-sdk/x/gov/types/v1beta1"
	p5 "github.com/cosmos/gogoproto/grpc"
	p0 "github.com/cosmos/gogoproto/proto"
	p7 "github.com/cosmos/gogoproto/types/any"
	p10 "github.com/grpc-ecosystem/grpc-gateway/runtime"
	p3 "google.golang.org/grpc"
	p6 "time"
)

type CancelSoftwareUpgradeProposal struct {
	Title       string "protobuf:\"bytes,1,opt,name=title,proto3\" json:\"title,omitempty\""
	Description string "protobuf:\"bytes,2,opt,name=description,proto3\" json:\"description,omitempty\""
}

func (*CancelSoftwareUpgradeProposal) GetTitle() string
func (*CancelSoftwareUpgradeProposal) GetDescription() string
func (*CancelSoftwareUpgradeProposal) ProposalRoute() string
func (*CancelSoftwareUpgradeProposal) ProposalType() string
func (*CancelSoftwareUpgradeProposal) ValidateBasic() error
func (*CancelSoftwareUpgradeProposal) Reset()
func (*CancelSoftwareUpgradeProposal) String() string
func (*CancelSoftwareUpgradeProposal) ProtoMessage()
func (*CancelSoftwareUpgradeProposal) Descriptor() ([]byte, []int)
func (*CancelSoftwareUpgradeProposal) XXX_Unmarshal(b []byte) error
func (*CancelSoftwareUpgradeProposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*CancelSoftwareUpgradeProposal) XXX_Merge(src p0.Message)
func (*CancelSoftwareUpgradeProposal) XXX_Size() int
func (*CancelSoftwareUpgradeProposal) XXX_DiscardUnknown()
func (*CancelSoftwareUpgradeProposal) Equal(that interface{}) bool
func (*CancelSoftwareUpgradeProposal) Marshal() (dAtA []byte, err error)
func (*CancelSoftwareUpgradeProposal) MarshalTo(dAtA []byte) (int, error)
func (*CancelSoftwareUpgradeProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*CancelSoftwareUpgradeProposal) Size() (n int)
func (*CancelSoftwareUpgradeProposal) Unmarshal(dAtA []byte) error

const DoneByte = 1

var ErrIntOverflowQuery error
var ErrIntOverflowTx error
var ErrIntOverflowUpgrade error
var ErrInvalidLengthQuery error
var ErrInvalidLengthTx error
var ErrInvalidLengthUpgrade error
var ErrInvalidSigner *p1.Error
var ErrNoModuleVersionFound *p1.Error
var ErrNoUpgradePlanFound *p1.Error
var ErrNoUpgradedClientFound *p1.Error
var ErrNoUpgradedConsensusStateFound *p1.Error
var ErrUnexpectedEndOfGroupQuery error
var ErrUnexpectedEndOfGroupTx error
var ErrUnexpectedEndOfGroupUpgrade error

const KeyUpgradedClient = "upgradedClient"
const KeyUpgradedConsState = "upgradedConsState"
const KeyUpgradedIBCState = "upgradedIBCState"
const ModuleName = "upgrade"

type ModuleVersion struct {
	Name    string "protobuf:\"bytes,1,opt,name=name,proto3\" json:\"name,omitempty\""
	Version uint64 "protobuf:\"varint,2,opt,name=version,proto3\" json:\"version,omitempty\""
}

func (*ModuleVersion) Reset()
func (*ModuleVersion) String() string
func (*ModuleVersion) ProtoMessage()
func (*ModuleVersion) Descriptor() ([]byte, []int)
func (*ModuleVersion) XXX_Unmarshal(b []byte) error
func (*ModuleVersion) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ModuleVersion) XXX_Merge(src p0.Message)
func (*ModuleVersion) XXX_Size() int
func (*ModuleVersion) XXX_DiscardUnknown()
func (*ModuleVersion) Equal(that interface{}) bool
func (*ModuleVersion) Marshal() (dAtA []byte, err error)
func (*ModuleVersion) MarshalTo(dAtA []byte) (int, error)
func (*ModuleVersion) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ModuleVersion) Size() (n int)
func (*ModuleVersion) Unmarshal(dAtA []byte) error

type MsgCancelUpgrade struct {
	Authority string "protobuf:\"bytes,1,opt,name=authority,proto3\" json:\"authority,omitempty\""
}

func (*MsgCancelUpgrade) Reset()
func (*MsgCancelUpgrade) String() string
func (*MsgCancelUpgrade) ProtoMessage()
func (*MsgCancelUpgrade) Descriptor() ([]byte, []int)
func (*MsgCancelUpgrade) XXX_Unmarshal(b []byte) error
func (*MsgCancelUpgrade) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgCancelUpgrade) XXX_Merge(src p0.Message)
func (*MsgCancelUpgrade) XXX_Size() int
func (*MsgCancelUpgrade) XXX_DiscardUnknown()
func (*MsgCancelUpgrade) GetAuthority() string
func (*MsgCancelUpgrade) Marshal() (dAtA []byte, err error)
func (*MsgCancelUpgrade) MarshalTo(dAtA []byte) (int, error)
func (*MsgCancelUpgrade) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgCancelUpgrade) Size() (n int)
func (*MsgCancelUpgrade) Unmarshal(dAtA []byte) error

type MsgCancelUpgradeResponse struct{}

func (*MsgCancelUpgradeResponse) Reset()
func (*MsgCancelUpgradeResponse) String() string
func (*MsgCancelUpgradeResponse) ProtoMessage()
func (*MsgCancelUpgradeResponse) Descriptor() ([]byte, []int)
func (*MsgCancelUpgradeResponse) XXX_Unmarshal(b []byte) error
func (*MsgCancelUpgradeResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgCancelUpgradeResponse) XXX_Merge(src p0.Message)
func (*MsgCancelUpgradeResponse) XXX_Size() int
func (*MsgCancelUpgradeResponse) XXX_DiscardUnknown()
func (*MsgCancelUpgradeResponse) Marshal() (dAtA []byte, err error)
func (*MsgCancelUpgradeResponse) MarshalTo(dAtA []byte) (int, error)
func (*MsgCancelUpgradeResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgCancelUpgradeResponse) Size() (n int)
func (*MsgCancelUpgradeResponse) Unmarshal(dAtA []byte) error

type MsgClient interface {
	CancelUpgrade(ctx p2.Context, in *MsgCancelUpgrade, opts ...p3.CallOption) (*MsgCancelUpgradeResponse, error)
	SoftwareUpgrade(ctx p2.Context, in *MsgSoftwareUpgrade, opts ...p3.CallOption) (*MsgSoftwareUpgradeResponse, error)
}
type MsgServer interface {
	CancelUpgrade(p2.Context, *MsgCancelUpgrade) (*MsgCancelUpgradeResponse, error)
	SoftwareUpgrade(p2.Context, *MsgSoftwareUpgrade) (*MsgSoftwareUpgradeResponse, error)
}
type MsgSoftwareUpgrade struct {
	Authority string "protobuf:\"bytes,1,opt,name=authority,proto3\" json:\"authority,omitempty\""
	Plan      Plan   "protobuf:\"bytes,2,opt,name=plan,proto3\" json:\"plan\""
}

func (*MsgSoftwareUpgrade) Reset()
func (*MsgSoftwareUpgrade) String() string
func (*MsgSoftwareUpgrade) ProtoMessage()
func (*MsgSoftwareUpgrade) Descriptor() ([]byte, []int)
func (*MsgSoftwareUpgrade) XXX_Unmarshal(b []byte) error
func (*MsgSoftwareUpgrade) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgSoftwareUpgrade) XXX_Merge(src p0.Message)
func (*MsgSoftwareUpgrade) XXX_Size() int
func (*MsgSoftwareUpgrade) XXX_DiscardUnknown()
func (*MsgSoftwareUpgrade) GetAuthority() string
func (*MsgSoftwareUpgrade) GetPlan() Plan
func (*MsgSoftwareUpgrade) Marshal() (dAtA []byte, err error)
func (*MsgSoftwareUpgrade) MarshalTo(dAtA []byte) (int, error)
func (*MsgSoftwareUpgrade) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgSoftwareUpgrade) Size() (n int)
func (*MsgSoftwareUpgrade) Unmarshal(dAtA []byte) error

type MsgSoftwareUpgradeResponse struct{}

func (*MsgSoftwareUpgradeResponse) Reset()
func (*MsgSoftwareUpgradeResponse) String() string
func (*MsgSoftwareUpgradeResponse) ProtoMessage()
func (*MsgSoftwareUpgradeResponse) Descriptor() ([]byte, []int)
func (*MsgSoftwareUpgradeResponse) XXX_Unmarshal(b []byte) error
func (*MsgSoftwareUpgradeResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgSoftwareUpgradeResponse) XXX_Merge(src p0.Message)
func (*MsgSoftwareUpgradeResponse) XXX_Size() int
func (*MsgSoftwareUpgradeResponse) XXX_DiscardUnknown()
func (*MsgSoftwareUpgradeResponse) Marshal() (dAtA []byte, err error)
func (*MsgSoftwareUpgradeResponse) MarshalTo(dAtA []byte) (int, error)
func (*MsgSoftwareUpgradeResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgSoftwareUpgradeResponse) Size() (n int)
func (*MsgSoftwareUpgradeResponse) Unmarshal(dAtA []byte) error

var Msg_serviceDesc p3.ServiceDesc

func NewCancelSoftwareUpgradeProposal(title string, description string) p4.Content
func NewMsgClient(cc p5.ClientConn) MsgClient
func NewQueryClient(cc p5.ClientConn) QueryClient
func NewSoftwareUpgradeProposal(title string, description string, plan Plan) p4.Content

type Plan struct {
	Name                string  "protobuf:\"bytes,1,opt,name=name,proto3\" json:\"name,omitempty\""
	Time                p6.Time "protobuf:\"bytes,2,opt,name=time,proto3,stdtime\" json:\"time\""
	Height              int64   "protobuf:\"varint,3,opt,name=height,proto3\" json:\"height,omitempty\""
	Info                string  "protobuf:\"bytes,4,opt,name=info,proto3\" json:\"info,omitempty\""
	UpgradedClientState *p7.Any "protobuf:\"bytes,5,opt,name=upgraded_client_state,json=upgradedClientState,proto3\" json:\"upgraded_client_state,omitempty\""
}

func (Plan) ValidateBasic() error
func (Plan) ShouldExecute(blockHeight int64) bool
func (Plan) DueAt() string
func (*Plan) Reset()
func (*Plan) String() string
func (*Plan) ProtoMessage()
func (*Plan) Descriptor() ([]byte, []int)
func (*Plan) XXX_Unmarshal(b []byte) error
func (*Plan) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Plan) XXX_Merge(src p0.Message)
func (*Plan) XXX_Size() int
func (*Plan) XXX_DiscardUnknown()
func (*Plan) Equal(that interface{}) bool
func (*Plan) Marshal() (dAtA []byte, err error)
func (*Plan) MarshalTo(dAtA []byte) (int, error)
func (*Plan) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Plan) Size() (n int)
func (*Plan) Unmarshal(dAtA []byte) error

const PlanByte = 0

func PlanKey() []byte

const ProposalTypeCancelSoftwareUpgrade string = "CancelSoftwareUpgrade"
const ProposalTypeSoftwareUpgrade string = "SoftwareUpgrade"
const ProtocolVersionByte = 3
const QueryApplied = "applied"

type QueryAppliedPlanRequest struct {
	Name string "protobuf:\"bytes,1,opt,name=name,proto3\" json:\"name,omitempty\""
}

func (*QueryAppliedPlanRequest) Reset()
func (*QueryAppliedPlanRequest) String() string
func (*QueryAppliedPlanRequest) ProtoMessage()
func (*QueryAppliedPlanRequest) Descriptor() ([]byte, []int)
func (*QueryAppliedPlanRequest) XXX_Unmarshal(b []byte) error
func (*QueryAppliedPlanRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryAppliedPlanRequest) XXX_Merge(src p0.Message)
func (*QueryAppliedPlanRequest) XXX_Size() int
func (*QueryAppliedPlanRequest) XXX_DiscardUnknown()
func (*QueryAppliedPlanRequest) GetName() string
func (*QueryAppliedPlanRequest) Marshal() (dAtA []byte, err error)
func (*QueryAppliedPlanRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryAppliedPlanRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryAppliedPlanRequest) Size() (n int)
func (*QueryAppliedPlanRequest) Unmarshal(dAtA []byte) error

type QueryAppliedPlanResponse struct {
	Height int64 "protobuf:\"varint,1,opt,name=height,proto3\" json:\"height,omitempty\""
}

func (*QueryAppliedPlanResponse) Reset()
func (*QueryAppliedPlanResponse) String() string
func (*QueryAppliedPlanResponse) ProtoMessage()
func (*QueryAppliedPlanResponse) Descriptor() ([]byte, []int)
func (*QueryAppliedPlanResponse) XXX_Unmarshal(b []byte) error
func (*QueryAppliedPlanResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryAppliedPlanResponse) XXX_Merge(src p0.Message)
func (*QueryAppliedPlanResponse) XXX_Size() int
func (*QueryAppliedPlanResponse) XXX_DiscardUnknown()
func (*QueryAppliedPlanResponse) GetHeight() int64
func (*QueryAppliedPlanResponse) Marshal() (dAtA []byte, err error)
func (*QueryAppliedPlanResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryAppliedPlanResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryAppliedPlanResponse) Size() (n int)
func (*QueryAppliedPlanResponse) Unmarshal(dAtA []byte) error

type QueryAuthorityRequest struct{}

func (*QueryAuthorityRequest) Reset()
func (*QueryAuthorityRequest) String() string
func (*QueryAuthorityRequest) ProtoMessage()
func (*QueryAuthorityRequest) Descriptor() ([]byte, []int)
func (*QueryAuthorityRequest) XXX_Unmarshal(b []byte) error
func (*QueryAuthorityRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryAuthorityRequest) XXX_Merge(src p0.Message)
func (*QueryAuthorityRequest) XXX_Size() int
func (*QueryAuthorityRequest) XXX_DiscardUnknown()
func (*QueryAuthorityRequest) Marshal() (dAtA []byte, err error)
func (*QueryAuthorityRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryAuthorityRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryAuthorityRequest) Size() (n int)
func (*QueryAuthorityRequest) Unmarshal(dAtA []byte) error

type QueryAuthorityResponse struct {
	Address string "protobuf:\"bytes,1,opt,name=address,proto3\" json:\"address,omitempty\""
}

func (*QueryAuthorityResponse) Reset()
func (*QueryAuthorityResponse) String() string
func (*QueryAuthorityResponse) ProtoMessage()
func (*QueryAuthorityResponse) Descriptor() ([]byte, []int)
func (*QueryAuthorityResponse) XXX_Unmarshal(b []byte) error
func (*QueryAuthorityResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryAuthorityResponse) XXX_Merge(src p0.Message)
func (*QueryAuthorityResponse) XXX_Size() int
func (*QueryAuthorityResponse) XXX_DiscardUnknown()
func (*QueryAuthorityResponse) GetAddress() string
func (*QueryAuthorityResponse) Marshal() (dAtA []byte, err error)
func (*QueryAuthorityResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryAuthorityResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryAuthorityResponse) Size() (n int)
func (*QueryAuthorityResponse) Unmarshal(dAtA []byte) error

type QueryClient interface {
	AppliedPlan(ctx p2.Context, in *QueryAppliedPlanRequest, opts ...p3.CallOption) (*QueryAppliedPlanResponse, error)
	Authority(ctx p2.Context, in *QueryAuthorityRequest, opts ...p3.CallOption) (*QueryAuthorityResponse, error)
	CurrentPlan(ctx p2.Context, in *QueryCurrentPlanRequest, opts ...p3.CallOption) (*QueryCurrentPlanResponse, error)
	ModuleVersions(ctx p2.Context, in *QueryModuleVersionsRequest, opts ...p3.CallOption) (*QueryModuleVersionsResponse, error)
	UpgradedConsensusState(ctx p2.Context, in *QueryUpgradedConsensusStateRequest, opts ...p3.CallOption) (*QueryUpgradedConsensusStateResponse, error)
}

const QueryCurrent = "current"

type QueryCurrentPlanRequest struct{}

func (*QueryCurrentPlanRequest) Reset()
func (*QueryCurrentPlanRequest) String() string
func (*QueryCurrentPlanRequest) ProtoMessage()
func (*QueryCurrentPlanRequest) Descriptor() ([]byte, []int)
func (*QueryCurrentPlanRequest) XXX_Unmarshal(b []byte) error
func (*QueryCurrentPlanRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryCurrentPlanRequest) XXX_Merge(src p0.Message)
func (*QueryCurrentPlanRequest) XXX_Size() int
func (*QueryCurrentPlanRequest) XXX_DiscardUnknown()
func (*QueryCurrentPlanRequest) Marshal() (dAtA []byte, err error)
func (*QueryCurrentPlanRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryCurrentPlanRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryCurrentPlanRequest) Size() (n int)
func (*QueryCurrentPlanRequest) Unmarshal(dAtA []byte) error

type QueryCurrentPlanResponse struct {
	Plan *Plan "protobuf:\"bytes,1,opt,name=plan,proto3\" json:\"plan,omitempty\""
}

func (*QueryCurrentPlanResponse) Reset()
func (*QueryCurrentPlanResponse) String() string
func (*QueryCurrentPlanResponse) ProtoMessage()
func (*QueryCurrentPlanResponse) Descriptor() ([]byte, []int)
func (*QueryCurrentPlanResponse) XXX_Unmarshal(b []byte) error
func (*QueryCurrentPlanResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryCurrentPlanResponse) XXX_Merge(src p0.Message)
func (*QueryCurrentPlanResponse) XXX_Size() int
func (*QueryCurrentPlanResponse) XXX_DiscardUnknown()
func (*QueryCurrentPlanResponse) GetPlan() *Plan
func (*QueryCurrentPlanResponse) Marshal() (dAtA []byte, err error)
func (*QueryCurrentPlanResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryCurrentPlanResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryCurrentPlanResponse) Size() (n int)
func (*QueryCurrentPlanResponse) Unmarshal(dAtA []byte) error

type QueryModuleVersionsRequest struct {
	ModuleName string "protobuf:\"bytes,1,opt,name=module_name,json=moduleName,proto3\" json:\"module_name,omitempty\""
}

func (*QueryModuleVersionsRequest) Reset()
func (*QueryModuleVersionsRequest) String() string
func (*QueryModuleVersionsRequest) ProtoMessage()
func (*QueryModuleVersionsRequest) Descriptor() ([]byte, []int)
func (*QueryModuleVersionsRequest) XXX_Unmarshal(b []byte) error
func (*QueryModuleVersionsRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryModuleVersionsRequest) XXX_Merge(src p0.Message)
func (*QueryModuleVersionsRequest) XXX_Size() int
func (*QueryModuleVersionsRequest) XXX_DiscardUnknown()
func (*QueryModuleVersionsRequest) GetModuleName() string
func (*QueryModuleVersionsRequest) Marshal() (dAtA []byte, err error)
func (*QueryModuleVersionsRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryModuleVersionsRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryModuleVersionsRequest) Size() (n int)
func (*QueryModuleVersionsRequest) Unmarshal(dAtA []byte) error

type QueryModuleVersionsResponse struct {
	ModuleVersions []*ModuleVersion "protobuf:\"bytes,1,rep,name=module_versions,json=moduleVersions,proto3\" json:\"module_versions,omitempty\""
}

func (*QueryModuleVersionsResponse) Reset()
func (*QueryModuleVersionsResponse) String() string
func (*QueryModuleVersionsResponse) ProtoMessage()
func (*QueryModuleVersionsResponse) Descriptor() ([]byte, []int)
func (*QueryModuleVersionsResponse) XXX_Unmarshal(b []byte) error
func (*QueryModuleVersionsResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryModuleVersionsResponse) XXX_Merge(src p0.Message)
func (*QueryModuleVersionsResponse) XXX_Size() int
func (*QueryModuleVersionsResponse) XXX_DiscardUnknown()
func (*QueryModuleVersionsResponse) GetModuleVersions() []*ModuleVersion
func (*QueryModuleVersionsResponse) Marshal() (dAtA []byte, err error)
func (*QueryModuleVersionsResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryModuleVersionsResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryModuleVersionsResponse) Size() (n int)
func (*QueryModuleVersionsResponse) Unmarshal(dAtA []byte) error

type QueryServer interface {
	AppliedPlan(p2.Context, *QueryAppliedPlanRequest) (*QueryAppliedPlanResponse, error)
	Authority(p2.Context, *QueryAuthorityRequest) (*QueryAuthorityResponse, error)
	CurrentPlan(p2.Context, *QueryCurrentPlanRequest) (*QueryCurrentPlanResponse, error)
	ModuleVersions(p2.Context, *QueryModuleVersionsRequest) (*QueryModuleVersionsResponse, error)
	UpgradedConsensusState(p2.Context, *QueryUpgradedConsensusStateRequest) (*QueryUpgradedConsensusStateResponse, error)
}
type QueryUpgradedConsensusStateRequest struct {
	LastHeight int64 "protobuf:\"varint,1,opt,name=last_height,json=lastHeight,proto3\" json:\"last_height,omitempty\""
}

func (*QueryUpgradedConsensusStateRequest) Reset()
func (*QueryUpgradedConsensusStateRequest) String() string
func (*QueryUpgradedConsensusStateRequest) ProtoMessage()
func (*QueryUpgradedConsensusStateRequest) Descriptor() ([]byte, []int)
func (*QueryUpgradedConsensusStateRequest) XXX_Unmarshal(b []byte) error
func (*QueryUpgradedConsensusStateRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryUpgradedConsensusStateRequest) XXX_Merge(src p0.Message)
func (*QueryUpgradedConsensusStateRequest) XXX_Size() int
func (*QueryUpgradedConsensusStateRequest) XXX_DiscardUnknown()
func (*QueryUpgradedConsensusStateRequest) GetLastHeight() int64
func (*QueryUpgradedConsensusStateRequest) Marshal() (dAtA []byte, err error)
func (*QueryUpgradedConsensusStateRequest) MarshalTo(dAtA []byte) (int, error)
func (*QueryUpgradedConsensusStateRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryUpgradedConsensusStateRequest) Size() (n int)
func (*QueryUpgradedConsensusStateRequest) Unmarshal(dAtA []byte) error

type QueryUpgradedConsensusStateResponse struct {
	UpgradedConsensusState []byte "protobuf:\"bytes,2,opt,name=upgraded_consensus_state,json=upgradedConsensusState,proto3\" json:\"upgraded_consensus_state,omitempty\""
}

func (*QueryUpgradedConsensusStateResponse) Reset()
func (*QueryUpgradedConsensusStateResponse) String() string
func (*QueryUpgradedConsensusStateResponse) ProtoMessage()
func (*QueryUpgradedConsensusStateResponse) Descriptor() ([]byte, []int)
func (*QueryUpgradedConsensusStateResponse) XXX_Unmarshal(b []byte) error
func (*QueryUpgradedConsensusStateResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*QueryUpgradedConsensusStateResponse) XXX_Merge(src p0.Message)
func (*QueryUpgradedConsensusStateResponse) XXX_Size() int
func (*QueryUpgradedConsensusStateResponse) XXX_DiscardUnknown()
func (*QueryUpgradedConsensusStateResponse) GetUpgradedConsensusState() []byte
func (*QueryUpgradedConsensusStateResponse) Marshal() (dAtA []byte, err error)
func (*QueryUpgradedConsensusStateResponse) MarshalTo(dAtA []byte) (int, error)
func (*QueryUpgradedConsensusStateResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*QueryUpgradedConsensusStateResponse) Size() (n int)
func (*QueryUpgradedConsensusStateResponse) Unmarshal(dAtA []byte) error

var Query_serviceDesc p3.ServiceDesc

func RegisterInterfaces(registry p8.InterfaceRegistry)
func RegisterLegacyAminoCodec(cdc *p9.LegacyAmino)
func RegisterMsgServer(s p5.Server, srv MsgServer)
func RegisterQueryHandler(ctx p2.Context, mux *p10.ServeMux, conn *p3.ClientConn) error
func RegisterQueryHandlerClient(ctx p2.Context, mux *p10.ServeMux, client QueryClient) error
func RegisterQueryHandlerFromEndpoint(ctx p2.Context, mux *p10.ServeMux, endpoint string, opts []p3.DialOption) (err error)
func RegisterQueryHandlerServer(ctx p2.Context, mux *p10.ServeMux, server QueryServer) error
func RegisterQueryServer(s p5.Server, srv QueryServer)

const RouterKey = "upgrade"

type SoftwareUpgradeProposal struct {
	Title       string "protobuf:\"bytes,1,opt,name=title,proto3\" json:\"title,omitempty\""
	Description string "protobuf:\"bytes,2,opt,name=description,proto3\" json:\"description,omitempty\""
	Plan        Plan   "protobuf:\"bytes,3,opt,name=plan,proto3\" json:\"plan\""
}

func (*SoftwareUpgradeProposal) GetTitle() string
func (*SoftwareUpgradeProposal) GetDescription() string
func (*SoftwareUpgradeProposal) ProposalRoute() string
func (*SoftwareUpgradeProposal) ProposalType() string
func (*SoftwareUpgradeProposal) ValidateBasic() error
func (*SoftwareUpgradeProposal) Reset()
func (*SoftwareUpgradeProposal) String() string
func (*SoftwareUpgradeProposal) ProtoMessage()
func (*SoftwareUpgradeProposal) Descriptor() ([]byte, []int)
func (*SoftwareUpgradeProposal) XXX_Unmarshal(b []byte) error
func (*SoftwareUpgradeProposal) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SoftwareUpgradeProposal) XXX_Merge(src p0.Message)
func (*SoftwareUpgradeProposal) XXX_Size() int
func (*SoftwareUpgradeProposal) XXX_DiscardUnknown()
func (*SoftwareUpgradeProposal) Equal(that interface{}) bool
func (*SoftwareUpgradeProposal) Marshal() (dAtA []byte, err error)
func (*SoftwareUpgradeProposal) MarshalTo(dAtA []byte) (int, error)
func (*SoftwareUpgradeProposal) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SoftwareUpgradeProposal) Size() (n int)
func (*SoftwareUpgradeProposal) Unmarshal(dAtA []byte) error

const StoreKey = "upgrade"

type UnimplementedMsgServer struct{}

func (*UnimplementedMsgServer) SoftwareUpgrade(ctx p2.Context, req *MsgSoftwareUpgrade) (*MsgSoftwareUpgradeResponse, error)
func (*UnimplementedMsgServer) CancelUpgrade(ctx p2.Context, req *MsgCancelUpgrade) (*MsgCancelUpgradeResponse, error)

type UnimplementedQueryServer struct{}

func (*UnimplementedQueryServer) CurrentPlan(ctx p2.Context, req *QueryCurrentPlanRequest) (*QueryCurrentPlanResponse, error)
func (*UnimplementedQueryServer) AppliedPlan(ctx p2.Context, req *QueryAppliedPlanRequest) (*QueryAppliedPlanResponse, error)
func (*UnimplementedQueryServer) UpgradedConsensusState(ctx p2.Context, req *QueryUpgradedConsensusStateRequest) (*QueryUpgradedConsensusStateResponse, error)
func (*UnimplementedQueryServer) ModuleVersions(ctx p2.Context, req *QueryModuleVersionsRequest) (*QueryModuleVersionsResponse, error)
func (*UnimplementedQueryServer) Authority(ctx p2.Context, req *QueryAuthorityRequest) (*QueryAuthorityResponse, error)

type UpgradeHandler func(ctx p2.Context, plan Plan, fromVM p11.VersionMap) (p11.VersionMap, error)

const UpgradeInfoFilename = "upgrade-info.json"

func UpgradeStoreLoader(upgradeHeight int64, storeUpgrades *p12.StoreUpgrades) p13.StoreLoader
func UpgradedClientKey(height int64) []byte
func UpgradedConsStateKey(height int64) []byte

const VersionMapByte = 2
