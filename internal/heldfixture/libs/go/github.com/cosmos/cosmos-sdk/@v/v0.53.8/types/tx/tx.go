// Declarations of github.com/cosmos/cosmos-sdk/types/tx at v0.53.8 (declarations only, no body).

package tx

import (
	p8 "context"
	p5 "github.com/cometbft/cometbft/proto/tendermint/types"
	p12 "github.com/cosmos/cosmos-sdk/codec"
	p1 "github.com/cosmos/cosmos-sdk/codec/types"
	p6 "github.com/cosmos/cosmos-sdk/crypto/types"
	p3 "github.com/cosmos/cosmos-sdk/types"
	p4 "github.com/cosmos/cosmos-sdk/types/query"
	p2 "github.com/cosmos/cosmos-sdk/types/tx/signing"
	p7 "github.com/cosmos/gogoproto/grpc"
	p0 "github.com/cosmos/gogoproto/proto"
	p11 "github.com/cosmos/gogoproto/types/any"
	p9 "github.com/grpc-ecosystem/grpc-gateway/runtime"
	p10 "google.golang.org/grpc"
	p13 "google.golang.org/protobuf/proto"
	p14 "time"
)

type AuthInfo struct {
	SignerInfos []*SignerInfo "protobuf:\"bytes,1,rep,name=signer_infos,json=signerInfos,proto3\" json:\"signer_infos,omitempty\""
	Fee         *Fee          "protobuf:\"bytes,2,opt,name=fee,proto3\" json:\"fee,omitempty\""
	Tip         *Tip          "protobuf:\"bytes,3,opt,name=tip,proto3\" json:\"tip,omitempty\""
}

func (*AuthInfo) Reset()
func (*AuthInfo) String() string
func (*AuthInfo) ProtoMessage()
func (*AuthInfo) Descriptor() ([]byte, []int)
func (*AuthInfo) XXX_Unmarshal(b []byte) error
func (*AuthInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*AuthInfo) XXX_Merge(src p0.Message)
func (*AuthInfo) XXX_Size() int
func (*AuthInfo) XXX_DiscardUnknown()
func (*AuthInfo) GetSignerInfos() []*SignerInfo
func (*AuthInfo) GetFee() *Fee
func (*AuthInfo) GetTip() *Tip
func (*AuthInfo) Marshal() (dAtA []byte, err error)
func (*AuthInfo) MarshalTo(dAtA []byte) (int, error)
func (*AuthInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*AuthInfo) Size() (n int)
func (*AuthInfo) Unmarshal(dAtA []byte) error
func (*AuthInfo) UnpackInterfaces(unpacker p1.AnyUnpacker) error

type AuxSignerData struct {
	Address string            "protobuf:\"bytes,1,opt,name=address,proto3\" json:\"address,omitempty\""
	SignDoc *SignDocDirectAux "protobuf:\"bytes,2,opt,name=sign_doc,json=signDoc,proto3\" json:\"sign_doc,omitempty\""
	Mode    p2.SignMode       "protobuf:\"varint,3,opt,name=mode,proto3,enum=cosmos.tx.signing.v1beta1.SignMode\" json:\"mode,omitempty\""
	Sig     []byte            "protobuf:\"bytes,4,opt,name=sig,proto3\" json:\"sig,omitempty\""
}

func (*AuxSignerData) ValidateBasic() error
func (*AuxSignerData) GetSignatureV2() (p2.SignatureV2, error)
func (*AuxSignerData) UnpackInterfaces(unpacker p1.AnyUnpacker) error
func (*AuxSignerData) Reset()
func (*AuxSignerData) String() string
func (*AuxSignerData) ProtoMessage()
func (*AuxSignerData) Descriptor() ([]byte, []int)
func (*AuxSignerData) XXX_Unmarshal(b []byte) error
func (*AuxSignerData) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*AuxSignerData) XXX_Merge(src p0.Message)
func (*AuxSignerData) XXX_Size() int
func (*AuxSignerData) XXX_DiscardUnknown()
func (*AuxSignerData) GetAddress() string
func (*AuxSignerData) GetSignDoc() *SignDocDirectAux
func (*AuxSignerData) GetMode() p2.SignMode
func (*AuxSignerData) GetSig() []byte
func (*AuxSignerData) Marshal() (dAtA []byte, err error)
func (*AuxSignerData) MarshalTo(dAtA []byte) (int, error)
func (*AuxSignerData) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*AuxSignerData) Size() (n int)
func (*AuxSignerData) Unmarshal(dAtA []byte) error

type BroadcastMode int32

func (BroadcastMode) String() string
func (BroadcastMode) EnumDescriptor() ([]byte, []int)

const BroadcastMode_BROADCAST_MODE_ASYNC BroadcastMode = 3
const BroadcastMode_BROADCAST_MODE_BLOCK BroadcastMode = 1
const BroadcastMode_BROADCAST_MODE_SYNC BroadcastMode = 2
const BroadcastMode_BROADCAST_MODE_UNSPECIFIED BroadcastMode = 0

var BroadcastMode_name map[int32]string
var BroadcastMode_value map[string]int32

type BroadcastTxRequest struct {
	TxBytes []byte        "protobuf:\"bytes,1,opt,name=tx_bytes,json=txBytes,proto3\" json:\"tx_bytes,omitempty\""
	Mode    BroadcastMode "protobuf:\"varint,2,opt,name=mode,proto3,enum=cosmos.tx.v1beta1.BroadcastMode\" json:\"mode,omitempty\""
}

func (*BroadcastTxRequest) Reset()
func (*BroadcastTxRequest) String() string
func (*BroadcastTxRequest) ProtoMessage()
func (*BroadcastTxRequest) Descriptor() ([]byte, []int)
func (*BroadcastTxRequest) XXX_Unmarshal(b []byte) error
func (*BroadcastTxRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*BroadcastTxRequest) XXX_Merge(src p0.Message)
func (*BroadcastTxRequest) XXX_Size() int
func (*BroadcastTxRequest) XXX_DiscardUnknown()
func (*BroadcastTxRequest) GetTxBytes() []byte
func (*BroadcastTxRequest) GetMode() BroadcastMode
func (*BroadcastTxRequest) Marshal() (dAtA []byte, err error)
func (*BroadcastTxRequest) MarshalTo(dAtA []byte) (int, error)
func (*BroadcastTxRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*BroadcastTxRequest) Size() (n int)
func (*BroadcastTxRequest) Unmarshal(dAtA []byte) error

type BroadcastTxResponse struct {
	TxResponse *p3.TxResponse "protobuf:\"bytes,1,opt,name=tx_response,json=txResponse,proto3\" json:\"tx_response,omitempty\""
}

func (*BroadcastTxResponse) Reset()
func (*BroadcastTxResponse) String() string
func (*BroadcastTxResponse) ProtoMessage()
func (*BroadcastTxResponse) Descriptor() ([]byte, []int)
func (*BroadcastTxResponse) XXX_Unmarshal(b []byte) error
func (*BroadcastTxResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*BroadcastTxResponse) XXX_Merge(src p0.Message)
func (*BroadcastTxResponse) XXX_Size() int
func (*BroadcastTxResponse) XXX_DiscardUnknown()
func (*BroadcastTxResponse) GetTxResponse() *p3.TxResponse
func (*BroadcastTxResponse) Marshal() (dAtA []byte, err error)
func (*BroadcastTxResponse) MarshalTo(dAtA []byte) (int, error)
func (*BroadcastTxResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*BroadcastTxResponse) Size() (n int)
func (*BroadcastTxResponse) Unmarshal(dAtA []byte) error

var ErrIntOverflowService error
var ErrIntOverflowTx error
var ErrInvalidLengthService error
var ErrInvalidLengthTx error
var ErrUnexpectedEndOfGroupService error
var ErrUnexpectedEndOfGroupTx error

type Fee struct {
	Amount   p3.Coins "protobuf:\"bytes,1,rep,name=amount,proto3,castrepeated=github.com/cosmos/cosmos-sdk/types.Coins\" json:\"amount\""
	GasLimit uint64   "protobuf:\"varint,2,opt,name=gas_limit,json=gasLimit,proto3\" json:\"gas_limit,omitempty\""
	Payer    string   "protobuf:\"bytes,3,opt,name=payer,proto3\" json:\"payer,omitempty\""
	Granter  string   "protobuf:\"bytes,4,opt,name=granter,proto3\" json:\"granter,omitempty\""
}

func (*Fee) Reset()
func (*Fee) String() string
func (*Fee) ProtoMessage()
func (*Fee) Descriptor() ([]byte, []int)
func (*Fee) XXX_Unmarshal(b []byte) error
func (*Fee) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Fee) XXX_Merge(src p0.Message)
func (*Fee) XXX_Size() int
func (*Fee) XXX_DiscardUnknown()
func (*Fee) GetAmount() p3.Coins
func (*Fee) GetGasLimit() uint64
func (*Fee) GetPayer() string
func (*Fee) GetGranter() string
func (*Fee) Marshal() (dAtA []byte, err error)
func (*Fee) MarshalTo(dAtA []byte) (int, error)
func (*Fee) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Fee) Size() (n int)
func (*Fee) Unmarshal(dAtA []byte) error

type GetBlockWithTxsRequest struct {
	Height     int64           "protobuf:\"varint,1,opt,name=height,proto3\" json:\"height,omitempty\""
	Pagination *p4.PageRequest "protobuf:\"bytes,2,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
}

func (*GetBlockWithTxsRequest) Reset()
func (*GetBlockWithTxsRequest) String() string
func (*GetBlockWithTxsRequest) ProtoMessage()
func (*GetBlockWithTxsRequest) Descriptor() ([]byte, []int)
func (*GetBlockWithTxsRequest) XXX_Unmarshal(b []byte) error
func (*GetBlockWithTxsRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*GetBlockWithTxsRequest) XXX_Merge(src p0.Message)
func (*GetBlockWithTxsRequest) XXX_Size() int
func (*GetBlockWithTxsRequest) XXX_DiscardUnknown()
func (*GetBlockWithTxsRequest) GetHeight() int64
func (*GetBlockWithTxsRequest) GetPagination() *p4.PageRequest
func (*GetBlockWithTxsRequest) Marshal() (dAtA []byte, err error)
func (*GetBlockWithTxsRequest) MarshalTo(dAtA []byte) (int, error)
func (*GetBlockWithTxsRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*GetBlockWithTxsRequest) Size() (n int)
func (*GetBlockWithTxsRequest) Unmarshal(dAtA []byte) error

type GetBlockWithTxsResponse struct {
	Txs        []*Tx            "protobuf:\"bytes,1,rep,name=txs,proto3\" json:\"txs,omitempty\""
	BlockId    *p5.BlockID      "protobuf:\"bytes,2,opt,name=block_id,json=blockId,proto3\" json:\"block_id,omitempty\""
	Block      *p5.Block        "protobuf:\"bytes,3,opt,name=block,proto3\" json:\"block,omitempty\""
	Pagination *p4.PageResponse "protobuf:\"bytes,4,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
}

func (*GetBlockWithTxsResponse) Reset()
func (*GetBlockWithTxsResponse) String() string
func (*GetBlockWithTxsResponse) ProtoMessage()
func (*GetBlockWithTxsResponse) Descriptor() ([]byte, []int)
func (*GetBlockWithTxsResponse) XXX_Unmarshal(b []byte) error
func (*GetBlockWithTxsResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*GetBlockWithTxsResponse) XXX_Merge(src p0.Message)
func (*GetBlockWithTxsResponse) XXX_Size() int
func (*GetBlockWithTxsResponse) XXX_DiscardUnknown()
func (*GetBlockWithTxsResponse) GetTxs() []*Tx
func (*GetBlockWithTxsResponse) GetBlockId() *p5.BlockID
func (*GetBlockWithTxsResponse) GetBlock() *p5.Block
func (*GetBlockWithTxsResponse) GetPagination() *p4.PageResponse
func (*GetBlockWithTxsResponse) Marshal() (dAtA []byte, err error)
func (*GetBlockWithTxsResponse) MarshalTo(dAtA []byte) (int, error)
func (*GetBlockWithTxsResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*GetBlockWithTxsResponse) Size() (n int)
func (*GetBlockWithTxsResponse) Unmarshal(dAtA []byte) error
func GetMsgs(anys []*p1.Any, name string) ([]p3.Msg, error)

type GetTxRequest struct {
	Hash string "protobuf:\"bytes,1,opt,name=hash,proto3\" json:\"hash,omitempty\""
}

func (*GetTxRequest) Reset()
func (*GetTxRequest) String() string
func (*GetTxRequest) ProtoMessage()
func (*GetTxRequest) Descriptor() ([]byte, []int)
func (*GetTxRequest) XXX_Unmarshal(b []byte) error
func (*GetTxRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*GetTxRequest) XXX_Merge(src p0.Message)
func (*GetTxRequest) XXX_Size() int
func (*GetTxRequest) XXX_DiscardUnknown()
func (*GetTxRequest) GetHash() string
func (*GetTxRequest) Marshal() (dAtA []byte, err error)
func (*GetTxRequest) MarshalTo(dAtA []byte) (int, error)
func (*GetTxRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*GetTxRequest) Size() (n int)
func (*GetTxRequest) Unmarshal(dAtA []byte) error

type GetTxResponse struct {
	Tx         *Tx            "protobuf:\"bytes,1,opt,name=tx,proto3\" json:\"tx,omitempty\""
	TxResponse *p3.TxResponse "protobuf:\"bytes,2,opt,name=tx_response,json=txResponse,proto3\" json:\"tx_response,omitempty\""
}

func (*GetTxResponse) Reset()
func (*GetTxResponse) String() string
func (*GetTxResponse) ProtoMessage()
func (*GetTxResponse) Descriptor() ([]byte, []int)
func (*GetTxResponse) XXX_Unmarshal(b []byte) error
func (*GetTxResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*GetTxResponse) XXX_Merge(src p0.Message)
func (*GetTxResponse) XXX_Size() int
func (*GetTxResponse) XXX_DiscardUnknown()
func (*GetTxResponse) GetTx() *Tx
func (*GetTxResponse) GetTxResponse() *p3.TxResponse
func (*GetTxResponse) Marshal() (dAtA []byte, err error)
func (*GetTxResponse) MarshalTo(dAtA []byte) (int, error)
func (*GetTxResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*GetTxResponse) Size() (n int)
func (*GetTxResponse) Unmarshal(dAtA []byte) error

type GetTxsEventRequest struct {
	Events     []string        "protobuf:\"bytes,1,rep,name=events,proto3\" json:\"events,omitempty\""
	Pagination *p4.PageRequest "protobuf:\"bytes,2,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
	OrderBy    OrderBy         "protobuf:\"varint,3,opt,name=order_by,json=orderBy,proto3,enum=cosmos.tx.v1beta1.OrderBy\" json:\"order_by,omitempty\""
	Page       uint64          "protobuf:\"varint,4,opt,name=page,proto3\" json:\"page,omitempty\""
	Limit      uint64          "protobuf:\"varint,5,opt,name=limit,proto3\" json:\"limit,omitempty\""
	Query      string          "protobuf:\"bytes,6,opt,name=query,proto3\" json:\"query,omitempty\""
}

func (*GetTxsEventRequest) Reset()
func (*GetTxsEventRequest) String() string
func (*GetTxsEventRequest) ProtoMessage()
func (*GetTxsEventRequest) Descriptor() ([]byte, []int)
func (*GetTxsEventRequest) XXX_Unmarshal(b []byte) error
func (*GetTxsEventRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*GetTxsEventRequest) XXX_Merge(src p0.Message)
func (*GetTxsEventRequest) XXX_Size() int
func (*GetTxsEventRequest) XXX_DiscardUnknown()
func (*GetTxsEventRequest) GetEvents() []string
func (*GetTxsEventRequest) GetPagination() *p4.PageRequest
func (*GetTxsEventRequest) GetOrderBy() OrderBy
func (*GetTxsEventRequest) GetPage() uint64
func (*GetTxsEventRequest) GetLimit() uint64
func (*GetTxsEventRequest) GetQuery() string
func (*GetTxsEventRequest) Marshal() (dAtA []byte, err error)
func (*GetTxsEventRequest) MarshalTo(dAtA []byte) (int, error)
func (*GetTxsEventRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*GetTxsEventRequest) Size() (n int)
func (*GetTxsEventRequest) Unmarshal(dAtA []byte) error

type GetTxsEventResponse struct {
	Txs         []*Tx            "protobuf:\"bytes,1,rep,name=txs,proto3\" json:\"txs,omitempty\""
	TxResponses []*p3.TxResponse "protobuf:\"bytes,2,rep,name=tx_responses,json=txResponses,proto3\" json:\"tx_responses,omitempty\""
	Pagination  *p4.PageResponse "protobuf:\"bytes,3,opt,name=pagination,proto3\" json:\"pagination,omitempty\""
	Total       uint64           "protobuf:\"varint,4,opt,name=total,proto3\" json:\"total,omitempty\""
}

func (*GetTxsEventResponse) Reset()
func (*GetTxsEventResponse) String() string
func (*GetTxsEventResponse) ProtoMessage()
func (*GetTxsEventResponse) Descriptor() ([]byte, []int)
func (*GetTxsEventResponse) XXX_Unmarshal(b []byte) error
func (*GetTxsEventResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*GetTxsEventResponse) XXX_Merge(src p0.Message)
func (*GetTxsEventResponse) XXX_Size() int
func (*GetTxsEventResponse) XXX_DiscardUnknown()
func (*GetTxsEventResponse) GetTxs() []*Tx
func (*GetTxsEventResponse) GetTxResponses() []*p3.TxResponse
func (*GetTxsEventResponse) GetPagination() *p4.PageResponse
func (*GetTxsEventResponse) GetTotal() uint64
func (*GetTxsEventResponse) Marshal() (dAtA []byte, err error)
func (*GetTxsEventResponse) MarshalTo(dAtA []byte) (int, error)
func (*GetTxsEventResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*GetTxsEventResponse) Size() (n int)
func (*GetTxsEventResponse) Unmarshal(dAtA []byte) error

const MaxGasWanted uint64 = 9223372036854775807

type ModeInfo struct {
	Sum isModeInfo_Sum "protobuf_oneof:\"sum\""
}

func (*ModeInfo) Reset()
func (*ModeInfo) String() string
func (*ModeInfo) ProtoMessage()
func (*ModeInfo) Descriptor() ([]byte, []int)
func (*ModeInfo) XXX_Unmarshal(b []byte) error
func (*ModeInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ModeInfo) XXX_Merge(src p0.Message)
func (*ModeInfo) XXX_Size() int
func (*ModeInfo) XXX_DiscardUnknown()
func (*ModeInfo) GetSum() isModeInfo_Sum
func (*ModeInfo) GetSingle() *ModeInfo_Single
func (*ModeInfo) GetMulti() *ModeInfo_Multi
func (*ModeInfo) XXX_OneofWrappers() []interface{}
func (*ModeInfo) Marshal() (dAtA []byte, err error)
func (*ModeInfo) MarshalTo(dAtA []byte) (int, error)
func (*ModeInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ModeInfo) Size() (n int)
func (*ModeInfo) Unmarshal(dAtA []byte) error

type ModeInfo_Multi struct {
	Bitarray  *p6.CompactBitArray "protobuf:\"bytes,1,opt,name=bitarray,proto3\" json:\"bitarray,omitempty\""
	ModeInfos []*ModeInfo         "protobuf:\"bytes,2,rep,name=mode_infos,json=modeInfos,proto3\" json:\"mode_infos,omitempty\""
}

func (*ModeInfo_Multi) Reset()
func (*ModeInfo_Multi) String() string
func (*ModeInfo_Multi) ProtoMessage()
func (*ModeInfo_Multi) Descriptor() ([]byte, []int)
func (*ModeInfo_Multi) XXX_Unmarshal(b []byte) error
func (*ModeInfo_Multi) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ModeInfo_Multi) XXX_Merge(src p0.Message)
func (*ModeInfo_Multi) XXX_Size() int
func (*ModeInfo_Multi) XXX_DiscardUnknown()
func (*ModeInfo_Multi) GetBitarray() *p6.CompactBitArray
func (*ModeInfo_Multi) GetModeInfos() []*ModeInfo
func (*ModeInfo_Multi) Marshal() (dAtA []byte, err error)
func (*ModeInfo_Multi) MarshalTo(dAtA []byte) (int, error)
func (*ModeInfo_Multi) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ModeInfo_Multi) Size() (n int)
func (*ModeInfo_Multi) Unmarshal(dAtA []byte) error

type ModeInfo_Multi_ struct {
	Multi *ModeInfo_Multi "protobuf:\"bytes,2,opt,name=multi,proto3,oneof\" json:\"multi,omitempty\""
}

func (*ModeInfo_Multi_) isModeInfo_Sum()
func (*ModeInfo_Multi_) MarshalTo(dAtA []byte) (int, error)
func (*ModeInfo_Multi_) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ModeInfo_Multi_) Size() (n int)

type ModeInfo_Single struct {
	Mode p2.SignMode "protobuf:\"varint,1,opt,name=mode,proto3,enum=cosmos.tx.signing.v1beta1.SignMode\" json:\"mode,omitempty\""
}

func (*ModeInfo_Single) Reset()
func (*ModeInfo_Single) String() string
func (*ModeInfo_Single) ProtoMessage()
func (*ModeInfo_Single) Descriptor() ([]byte, []int)
func (*ModeInfo_Single) XXX_Unmarshal(b []byte) error
func (*ModeInfo_Single) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ModeInfo_Single) XXX_Merge(src p0.Message)
func (*ModeInfo_Single) XXX_Size() int
func (*ModeInfo_Single) XXX_DiscardUnknown()
func (*ModeInfo_Single) GetMode() p2.SignMode
func (*ModeInfo_Single) Marshal() (dAtA []byte, err error)
func (*ModeInfo_Single) MarshalTo(dAtA []byte) (int, error)
func (*ModeInfo_Single) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ModeInfo_Single) Size() (n int)
func (*ModeInfo_Single) Unmarshal(dAtA []byte) error

type ModeInfo_Single_ struct {
	Single *ModeInfo_Single "protobuf:\"bytes,1,opt,name=single,proto3,oneof\" json:\"single,omitempty\""
}

func (*ModeInfo_Single_) isModeInfo_Sum()
func (*ModeInfo_Single_) MarshalTo(dAtA []byte) (int, error)
func (*ModeInfo_Single_) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ModeInfo_Single_) Size() (n int)

type MsgResponse interface{}

func NewServiceClient(cc p7.ClientConn) ServiceClient

type OrderBy int32

func (OrderBy) String() string
func (OrderBy) EnumDescriptor() ([]byte, []int)

const OrderBy_ORDER_BY_ASC OrderBy = 1
const OrderBy_ORDER_BY_DESC OrderBy = 2
const OrderBy_ORDER_BY_UNSPECIFIED OrderBy = 0

var OrderBy_name map[int32]string
var OrderBy_value map[string]int32

func RegisterInterfaces(registry p1.InterfaceRegistry)
func RegisterServiceHandler(ctx p8.Context, mux *p9.ServeMux, conn *p10.ClientConn) error
func RegisterServiceHandlerClient(ctx p8.Context, mux *p9.ServeMux, client ServiceClient) error
func RegisterServiceHandlerFromEndpoint(ctx p8.Context, mux *p9.ServeMux, endpoint string, opts []p10.DialOption) (err error)
func RegisterServiceHandlerServer(ctx p8.Context, mux *p9.ServeMux, server ServiceServer) error
func RegisterServiceServer(s p7.Server, srv ServiceServer)

type ServiceClient interface {
	BroadcastTx(ctx p8.Context, in *BroadcastTxRequest, opts ...p10.CallOption) (*BroadcastTxResponse, error)
	GetBlockWithTxs(ctx p8.Context, in *GetBlockWithTxsRequest, opts ...p10.CallOption) (*GetBlockWithTxsResponse, error)
	GetTx(ctx p8.Context, in *GetTxRequest, opts ...p10.CallOption) (*GetTxResponse, error)
	GetTxsEvent(ctx p8.Context, in *GetTxsEventRequest, opts ...p10.CallOption) (*GetTxsEventResponse, error)
	Simulate(ctx p8.Context, in *SimulateRequest, opts ...p10.CallOption) (*SimulateResponse, error)
	TxDecode(ctx p8.Context, in *TxDecodeRequest, opts ...p10.CallOption) (*TxDecodeResponse, error)
	TxDecodeAmino(ctx p8.Context, in *TxDecodeAminoRequest, opts ...p10.CallOption) (*TxDecodeAminoResponse, error)
	TxEncode(ctx p8.Context, in *TxEncodeRequest, opts ...p10.CallOption) (*TxEncodeResponse, error)
	TxEncodeAmino(ctx p8.Context, in *TxEncodeAminoRequest, opts ...p10.CallOption) (*TxEncodeAminoResponse, error)
}
type ServiceServer interface {
	BroadcastTx(p8.Context, *BroadcastTxRequest) (*BroadcastTxResponse, error)
	GetBlockWithTxs(p8.Context, *GetBlockWithTxsRequest) (*GetBlockWithTxsResponse, error)
	GetTx(p8.Context, *GetTxRequest) (*GetTxResponse, error)
	GetTxsEvent(p8.Context, *GetTxsEventRequest) (*GetTxsEventResponse, error)
	Simulate(p8.Context, *SimulateRequest) (*SimulateResponse, error)
	TxDecode(p8.Context, *TxDecodeRequest) (*TxDecodeResponse, error)
	TxDecodeAmino(p8.Context, *TxDecodeAminoRequest) (*TxDecodeAminoResponse, error)
	TxEncode(p8.Context, *TxEncodeRequest) (*TxEncodeResponse, error)
	TxEncodeAmino(p8.Context, *TxEncodeAminoRequest) (*TxEncodeAminoResponse, error)
}

var Service_serviceDesc p10.ServiceDesc

func SetMsgs(msgs []p3.Msg) ([]*p1.Any, error)

type SignDoc struct {
	BodyBytes     []byte "protobuf:\"bytes,1,opt,name=body_bytes,json=bodyBytes,proto3\" json:\"body_bytes,omitempty\""
	AuthInfoBytes []byte "protobuf:\"bytes,2,opt,name=auth_info_bytes,json=authInfoBytes,proto3\" json:\"auth_info_bytes,omitempty\""
	ChainId       string "protobuf:\"bytes,3,opt,name=chain_id,json=chainId,proto3\" json:\"chain_id,omitempty\""
	AccountNumber uint64 "protobuf:\"varint,4,opt,name=account_number,json=accountNumber,proto3\" json:\"account_number,omitempty\""
}

func (*SignDoc) Reset()
func (*SignDoc) String() string
func (*SignDoc) ProtoMessage()
func (*SignDoc) Descriptor() ([]byte, []int)
func (*SignDoc) XXX_Unmarshal(b []byte) error
func (*SignDoc) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SignDoc) XXX_Merge(src p0.Message)
func (*SignDoc) XXX_Size() int
func (*SignDoc) XXX_DiscardUnknown()
func (*SignDoc) GetBodyBytes() []byte
func (*SignDoc) GetAuthInfoBytes() []byte
func (*SignDoc) GetChainId() string
func (*SignDoc) GetAccountNumber() uint64
func (*SignDoc) Marshal() (dAtA []byte, err error)
func (*SignDoc) MarshalTo(dAtA []byte) (int, error)
func (*SignDoc) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignDoc) Size() (n int)
func (*SignDoc) Unmarshal(dAtA []byte) error

type SignDocDirectAux struct {
	BodyBytes     []byte   "protobuf:\"bytes,1,opt,name=body_bytes,json=bodyBytes,proto3\" json:\"body_bytes,omitempty\""
	PublicKey     *p11.Any "protobuf:\"bytes,2,opt,name=public_key,json=publicKey,proto3\" json:\"public_key,omitempty\""
	ChainId       string   "protobuf:\"bytes,3,opt,name=chain_id,json=chainId,proto3\" json:\"chain_id,omitempty\""
	AccountNumber uint64   "protobuf:\"varint,4,opt,name=account_number,json=accountNumber,proto3\" json:\"account_number,omitempty\""
	Sequence      uint64   "protobuf:\"varint,5,opt,name=sequence,proto3\" json:\"sequence,omitempty\""
	Tip           *Tip     "protobuf:\"bytes,6,opt,name=tip,proto3\" json:\"tip,omitempty\""
}

func (*SignDocDirectAux) ValidateBasic() error
func (*SignDocDirectAux) UnpackInterfaces(unpacker p1.AnyUnpacker) error
func (*SignDocDirectAux) Reset()
func (*SignDocDirectAux) String() string
func (*SignDocDirectAux) ProtoMessage()
func (*SignDocDirectAux) Descriptor() ([]byte, []int)
func (*SignDocDirectAux) XXX_Unmarshal(b []byte) error
func (*SignDocDirectAux) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SignDocDirectAux) XXX_Merge(src p0.Message)
func (*SignDocDirectAux) XXX_Size() int
func (*SignDocDirectAux) XXX_DiscardUnknown()
func (*SignDocDirectAux) GetBodyBytes() []byte
func (*SignDocDirectAux) GetPublicKey() *p11.Any
func (*SignDocDirectAux) GetChainId() string
func (*SignDocDirectAux) GetAccountNumber() uint64
func (*SignDocDirectAux) GetSequence() uint64
func (*SignDocDirectAux) GetTip() *Tip
func (*SignDocDirectAux) Marshal() (dAtA []byte, err error)
func (*SignDocDirectAux) MarshalTo(dAtA []byte) (int, error)
func (*SignDocDirectAux) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignDocDirectAux) Size() (n int)
func (*SignDocDirectAux) Unmarshal(dAtA []byte) error

type SignerInfo struct {
	PublicKey *p11.Any  "protobuf:\"bytes,1,opt,name=public_key,json=publicKey,proto3\" json:\"public_key,omitempty\""
	ModeInfo  *ModeInfo "protobuf:\"bytes,2,opt,name=mode_info,json=modeInfo,proto3\" json:\"mode_info,omitempty\""
	Sequence  uint64    "protobuf:\"varint,3,opt,name=sequence,proto3\" json:\"sequence,omitempty\""
}

func (*SignerInfo) Reset()
func (*SignerInfo) String() string
func (*SignerInfo) ProtoMessage()
func (*SignerInfo) Descriptor() ([]byte, []int)
func (*SignerInfo) XXX_Unmarshal(b []byte) error
func (*SignerInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SignerInfo) XXX_Merge(src p0.Message)
func (*SignerInfo) XXX_Size() int
func (*SignerInfo) XXX_DiscardUnknown()
func (*SignerInfo) GetPublicKey() *p11.Any
func (*SignerInfo) GetModeInfo() *ModeInfo
func (*SignerInfo) GetSequence() uint64
func (*SignerInfo) Marshal() (dAtA []byte, err error)
func (*SignerInfo) MarshalTo(dAtA []byte) (int, error)
func (*SignerInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignerInfo) Size() (n int)
func (*SignerInfo) Unmarshal(dAtA []byte) error
func (*SignerInfo) UnpackInterfaces(unpacker p1.AnyUnpacker) error

type SimulateRequest struct {
	Tx      *Tx    "protobuf:\"bytes,1,opt,name=tx,proto3\" json:\"tx,omitempty\""
	TxBytes []byte "protobuf:\"bytes,2,opt,name=tx_bytes,json=txBytes,proto3\" json:\"tx_bytes,omitempty\""
}

func (*SimulateRequest) Reset()
func (*SimulateRequest) String() string
func (*SimulateRequest) ProtoMessage()
func (*SimulateRequest) Descriptor() ([]byte, []int)
func (*SimulateRequest) XXX_Unmarshal(b []byte) error
func (*SimulateRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SimulateRequest) XXX_Merge(src p0.Message)
func (*SimulateRequest) XXX_Size() int
func (*SimulateRequest) XXX_DiscardUnknown()
func (*SimulateRequest) GetTx() *Tx
func (*SimulateRequest) GetTxBytes() []byte
func (*SimulateRequest) Marshal() (dAtA []byte, err error)
func (*SimulateRequest) MarshalTo(dAtA []byte) (int, error)
func (*SimulateRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SimulateRequest) Size() (n int)
func (*SimulateRequest) Unmarshal(dAtA []byte) error

type SimulateResponse struct {
	GasInfo *p3.GasInfo "protobuf:\"bytes,1,opt,name=gas_info,json=gasInfo,proto3\" json:\"gas_info,omitempty\""
	Result  *p3.Result  "protobuf:\"bytes,2,opt,name=result,proto3\" json:\"result,omitempty\""
}

func (*SimulateResponse) Reset()
func (*SimulateResponse) String() string
func (*SimulateResponse) ProtoMessage()
func (*SimulateResponse) Descriptor() ([]byte, []int)
func (*SimulateResponse) XXX_Unmarshal(b []byte) error
func (*SimulateResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SimulateResponse) XXX_Merge(src p0.Message)
func (*SimulateResponse) XXX_Size() int
func (*SimulateResponse) XXX_DiscardUnknown()
func (*SimulateResponse) GetGasInfo() *p3.GasInfo
func (*SimulateResponse) GetResult() *p3.Result
func (*SimulateResponse) Marshal() (dAtA []byte, err error)
func (*SimulateResponse) MarshalTo(dAtA []byte) (int, error)
func (*SimulateResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SimulateResponse) Size() (n int)
func (*SimulateResponse) Unmarshal(dAtA []byte) error

type Tip struct {
	Amount p3.Coins "protobuf:\"bytes,1,rep,name=amount,proto3,castrepeated=github.com/cosmos/cosmos-sdk/types.Coins\" json:\"amount\""
	Tipper string   "protobuf:\"bytes,2,opt,name=tipper,proto3\" json:\"tipper,omitempty\""
}

func (*Tip) Reset()
func (*Tip) String() string
func (*Tip) ProtoMessage()
func (*Tip) Descriptor() ([]byte, []int)
func (*Tip) XXX_Unmarshal(b []byte) error
func (*Tip) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Tip) XXX_Merge(src p0.Message)
func (*Tip) XXX_Size() int
func (*Tip) XXX_DiscardUnknown()
func (*Tip) GetAmount() p3.Coins
func (*Tip) GetTipper() string
func (*Tip) Marshal() (dAtA []byte, err error)
func (*Tip) MarshalTo(dAtA []byte) (int, error)
func (*Tip) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Tip) Size() (n int)
func (*Tip) Unmarshal(dAtA []byte) error

type Tx struct {
	Body       *TxBody   "protobuf:\"bytes,1,opt,name=body,proto3\" json:\"body,omitempty\""
	AuthInfo   *AuthInfo "protobuf:\"bytes,2,opt,name=auth_info,json=authInfo,proto3\" json:\"auth_info,omitempty\""
	Signatures [][]byte  "protobuf:\"bytes,3,rep,name=signatures,proto3\" json:\"signatures,omitempty\""
}

func (*Tx) Reset()
func (*Tx) String() string
func (*Tx) ProtoMessage()
func (*Tx) Descriptor() ([]byte, []int)
func (*Tx) XXX_Unmarshal(b []byte) error
func (*Tx) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Tx) XXX_Merge(src p0.Message)
func (*Tx) XXX_Size() int
func (*Tx) XXX_DiscardUnknown()
func (*Tx) GetBody() *TxBody
func (*Tx) GetAuthInfo() *AuthInfo
func (*Tx) GetSignatures() [][]byte
func (*Tx) Marshal() (dAtA []byte, err error)
func (*Tx) MarshalTo(dAtA []byte) (int, error)
func (*Tx) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Tx) Size() (n int)
func (*Tx) Unmarshal(dAtA []byte) error
func (*Tx) GetMsgs() []p3.Msg
func (*Tx) ValidateBasic() error
func (*Tx) GetSigners(cdc p12.Codec) ([][]byte, []p13.Message, error)
func (*Tx) GetGas() uint64
func (*Tx) GetFee() p3.Coins
func (*Tx) FeePayer(cdc p12.Codec) []byte
func (*Tx) FeeGranter(cdc p12.Codec) []byte
func (*Tx) UnpackInterfaces(unpacker p1.AnyUnpacker) error

type TxBody struct {
	Messages                    []*p11.Any "protobuf:\"bytes,1,rep,name=messages,proto3\" json:\"messages,omitempty\""
	Memo                        string     "protobuf:\"bytes,2,opt,name=memo,proto3\" json:\"memo,omitempty\""
	TimeoutHeight               uint64     "protobuf:\"varint,3,opt,name=timeout_height,json=timeoutHeight,proto3\" json:\"timeout_height,omitempty\""
	Unordered                   bool       "protobuf:\"varint,4,opt,name=unordered,proto3\" json:\"unordered,omitempty\""
	TimeoutTimestamp            *p14.Time  "protobuf:\"bytes,5,opt,name=timeout_timestamp,json=timeoutTimestamp,proto3,stdtime\" json:\"timeout_timestamp,omitempty\""
	ExtensionOptions            []*p11.Any "protobuf:\"bytes,1023,rep,name=extension_options,json=extensionOptions,proto3\" json:\"extension_options,omitempty\""
	NonCriticalExtensionOptions []*p11.Any "protobuf:\"bytes,2047,rep,name=non_critical_extension_options,json=nonCriticalExtensionOptions,proto3\" json:\"non_critical_extension_options,omitempty\""
}

func (*TxBody) Reset()
func (*TxBody) String() string
func (*TxBody) ProtoMessage()
func (*TxBody) Descriptor() ([]byte, []int)
func (*TxBody) XXX_Unmarshal(b []byte) error
func (*TxBody) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxBody) XXX_Merge(src p0.Message)
func (*TxBody) XXX_Size() int
func (*TxBody) XXX_DiscardUnknown()
func (*TxBody) GetMessages() []*p11.Any
func (*TxBody) GetMemo() string
func (*TxBody) GetTimeoutHeight() uint64
func (*TxBody) GetUnordered() bool
func (*TxBody) GetTimeoutTimestamp() *p14.Time
func (*TxBody) GetExtensionOptions() []*p11.Any
func (*TxBody) GetNonCriticalExtensionOptions() []*p11.Any
func (*TxBody) Marshal() (dAtA []byte, err error)
func (*TxBody) MarshalTo(dAtA []byte) (int, error)
func (*TxBody) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxBody) Size() (n int)
func (*TxBody) Unmarshal(dAtA []byte) error
func (*TxBody) UnpackInterfaces(unpacker p1.AnyUnpacker) error

type TxDecodeAminoRequest struct {
	AminoBinary []byte "protobuf:\"bytes,1,opt,name=amino_binary,json=aminoBinary,proto3\" json:\"amino_binary,omitempty\""
}

func (*TxDecodeAminoRequest) Reset()
func (*TxDecodeAminoRequest) String() string
func (*TxDecodeAminoRequest) ProtoMessage()
func (*TxDecodeAminoRequest) Descriptor() ([]byte, []int)
func (*TxDecodeAminoRequest) XXX_Unmarshal(b []byte) error
func (*TxDecodeAminoRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxDecodeAminoRequest) XXX_Merge(src p0.Message)
func (*TxDecodeAminoRequest) XXX_Size() int
func (*TxDecodeAminoRequest) XXX_DiscardUnknown()
func (*TxDecodeAminoRequest) GetAminoBinary() []byte
func (*TxDecodeAminoRequest) Marshal() (dAtA []byte, err error)
func (*TxDecodeAminoRequest) MarshalTo(dAtA []byte) (int, error)
func (*TxDecodeAminoRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxDecodeAminoRequest) Size() (n int)
func (*TxDecodeAminoRequest) Unmarshal(dAtA []byte) error

type TxDecodeAminoResponse struct {
	AminoJson string "protobuf:\"bytes,1,opt,name=amino_json,json=aminoJson,proto3\" json:\"amino_json,omitempty\""
}

func (*TxDecodeAminoResponse) Reset()
func (*TxDecodeAminoResponse) String() string
func (*TxDecodeAminoResponse) ProtoMessage()
func (*TxDecodeAminoResponse) Descriptor() ([]byte, []int)
func (*TxDecodeAminoResponse) XXX_Unmarshal(b []byte) error
func (*TxDecodeAminoResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxDecodeAminoResponse) XXX_Merge(src p0.Message)
func (*TxDecodeAminoResponse) XXX_Size() int
func (*TxDecodeAminoResponse) XXX_DiscardUnknown()
func (*TxDecodeAminoResponse) GetAminoJson() string
func (*TxDecodeAminoResponse) Marshal() (dAtA []byte, err error)
func (*TxDecodeAminoResponse) MarshalTo(dAtA []byte) (int, error)
func (*TxDecodeAminoResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxDecodeAminoResponse) Size() (n int)
func (*TxDecodeAminoResponse) Unmarshal(dAtA []byte) error

type TxDecodeRequest struct {
	TxBytes []byte "protobuf:\"bytes,1,opt,name=tx_bytes,json=txBytes,proto3\" json:\"tx_bytes,omitempty\""
}

func (*TxDecodeRequest) Reset()
func (*TxDecodeRequest) String() string
func (*TxDecodeRequest) ProtoMessage()
func (*TxDecodeRequest) Descriptor() ([]byte, []int)
func (*TxDecodeRequest) XXX_Unmarshal(b []byte) error
func (*TxDecodeRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxDecodeRequest) XXX_Merge(src p0.Message)
func (*TxDecodeRequest) XXX_Size() int
func (*TxDecodeRequest) XXX_DiscardUnknown()
func (*TxDecodeRequest) GetTxBytes() []byte
func (*TxDecodeRequest) Marshal() (dAtA []byte, err error)
func (*TxDecodeRequest) MarshalTo(dAtA []byte) (int, error)
func (*TxDecodeRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxDecodeRequest) Size() (n int)
func (*TxDecodeRequest) Unmarshal(dAtA []byte) error

type TxDecodeResponse struct {
	Tx *Tx "protobuf:\"bytes,1,opt,name=tx,proto3\" json:\"tx,omitempty\""
}

func (*TxDecodeResponse) Reset()
func (*TxDecodeResponse) String() string
func (*TxDecodeResponse) ProtoMessage()
func (*TxDecodeResponse) Descriptor() ([]byte, []int)
func (*TxDecodeResponse) XXX_Unmarshal(b []byte) error
func (*TxDecodeResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxDecodeResponse) XXX_Merge(src p0.Message)
func (*TxDecodeResponse) XXX_Size() int
func (*TxDecodeResponse) XXX_DiscardUnknown()
func (*TxDecodeResponse) GetTx() *Tx
func (*TxDecodeResponse) Marshal() (dAtA []byte, err error)
func (*TxDecodeResponse) MarshalTo(dAtA []byte) (int, error)
func (*TxDecodeResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxDecodeResponse) Size() (n int)
func (*TxDecodeResponse) Unmarshal(dAtA []byte) error

type TxEncodeAminoRequest struct {
	AminoJson string "protobuf:\"bytes,1,opt,name=amino_json,json=aminoJson,proto3\" json:\"amino_json,omitempty\""
}

func (*TxEncodeAminoRequest) Reset()
func (*TxEncodeAminoRequest) String() string
func (*TxEncodeAminoRequest) ProtoMessage()
func (*TxEncodeAminoRequest) Descriptor() ([]byte, []int)
func (*TxEncodeAminoRequest) XXX_Unmarshal(b []byte) error
func (*TxEncodeAminoRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxEncodeAminoRequest) XXX_Merge(src p0.Message)
func (*TxEncodeAminoRequest) XXX_Size() int
func (*TxEncodeAminoRequest) XXX_DiscardUnknown()
func (*TxEncodeAminoRequest) GetAminoJson() string
func (*TxEncodeAminoRequest) Marshal() (dAtA []byte, err error)
func (*TxEncodeAminoRequest) MarshalTo(dAtA []byte) (int, error)
func (*TxEncodeAminoRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxEncodeAminoRequest) Size() (n int)
func (*TxEncodeAminoRequest) Unmarshal(dAtA []byte) error

type TxEncodeAminoResponse struct {
	AminoBinary []byte "protobuf:\"bytes,1,opt,name=amino_binary,json=aminoBinary,proto3\" json:\"amino_binary,omitempty\""
}

func (*TxEncodeAminoResponse) Reset()
func (*TxEncodeAminoResponse) String() string
func (*TxEncodeAminoResponse) ProtoMessage()
func (*TxEncodeAminoResponse) Descriptor() ([]byte, []int)
func (*TxEncodeAminoResponse) XXX_Unmarshal(b []byte) error
func (*TxEncodeAminoResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxEncodeAminoResponse) XXX_Merge(src p0.Message)
func (*TxEncodeAminoResponse) XXX_Size() int
func (*TxEncodeAminoResponse) XXX_DiscardUnknown()
func (*TxEncodeAminoResponse) GetAminoBinary() []byte
func (*TxEncodeAminoResponse) Marshal() (dAtA []byte, err error)
func (*TxEncodeAminoResponse) MarshalTo(dAtA []byte) (int, error)
func (*TxEncodeAminoResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxEncodeAminoResponse) Size() (n int)
func (*TxEncodeAminoResponse) Unmarshal(dAtA []byte) error

type TxEncodeRequest struct {
	Tx *Tx "protobuf:\"bytes,1,opt,name=tx,proto3\" json:\"tx,omitempty\""
}

func (*TxEncodeRequest) Reset()
func (*TxEncodeRequest) String() string
func (*TxEncodeRequest) ProtoMessage()
func (*TxEncodeRequest) Descriptor() ([]byte, []int)
func (*TxEncodeRequest) XXX_Unmarshal(b []byte) error
func (*TxEncodeRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxEncodeRequest) XXX_Merge(src p0.Message)
func (*TxEncodeRequest) XXX_Size() int
func (*TxEncodeRequest) XXX_DiscardUnknown()
func (*TxEncodeRequest) GetTx() *Tx
func (*TxEncodeRequest) Marshal() (dAtA []byte, err error)
func (*TxEncodeRequest) MarshalTo(dAtA []byte) (int, error)
func (*TxEncodeRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxEncodeRequest) Size() (n int)
func (*TxEncodeRequest) Unmarshal(dAtA []byte) error

type TxEncodeResponse struct {
	TxBytes []byte "protobuf:\"bytes,1,opt,name=tx_bytes,json=txBytes,proto3\" json:\"tx_bytes,omitempty\""
}

func (*TxEncodeResponse) Reset()
func (*TxEncodeResponse) String() string
func (*TxEncodeResponse) ProtoMessage()
func (*TxEncodeResponse) Descriptor() ([]byte, []int)
func (*TxEncodeResponse) XXX_Unmarshal(b []byte) error
func (*TxEncodeResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxEncodeResponse) XXX_Merge(src p0.Message)
func (*TxEncodeResponse) XXX_Size() int
func (*TxEncodeResponse) XXX_DiscardUnknown()
func (*TxEncodeResponse) GetTxBytes() []byte
func (*TxEncodeResponse) Marshal() (dAtA []byte, err error)
func (*TxEncodeResponse) MarshalTo(dAtA []byte) (int, error)
func (*TxEncodeResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxEncodeResponse) Size() (n int)
func (*TxEncodeResponse) Unmarshal(dAtA []byte) error

type TxExtensionOptionI interface{}
type TxRaw struct {
	BodyBytes     []byte   "protobuf:\"bytes,1,opt,name=body_bytes,json=bodyBytes,proto3\" json:\"body_bytes,omitempty\""
	AuthInfoBytes []byte   "protobuf:\"bytes,2,opt,name=auth_info_bytes,json=authInfoBytes,proto3\" json:\"auth_info_bytes,omitempty\""
	Signatures    [][]byte "protobuf:\"bytes,3,rep,name=signatures,proto3\" json:\"signatures,omitempty\""
}

func (*TxRaw) Reset()
func (*TxRaw) String() string
func (*TxRaw) ProtoMessage()
func (*TxRaw) Descriptor() ([]byte, []int)
func (*TxRaw) XXX_Unmarshal(b []byte) error
func (*TxRaw) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxRaw) XXX_Merge(src p0.Message)
func (*TxRaw) XXX_Size() int
func (*TxRaw) XXX_DiscardUnknown()
func (*TxRaw) GetBodyBytes() []byte
func (*TxRaw) GetAuthInfoBytes() []byte
func (*TxRaw) GetSignatures() [][]byte
func (*TxRaw) Marshal() (dAtA []byte, err error)
func (*TxRaw) MarshalTo(dAtA []byte) (int, error)
func (*TxRaw) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxRaw) Size() (n int)
func (*TxRaw) Unmarshal(dAtA []byte) error

type UnimplementedServiceServer struct{}

func (*UnimplementedServiceServer) Simulate(ctx p8.Context, req *SimulateRequest) (*SimulateResponse, error)
func (*UnimplementedServiceServer) GetTx(ctx p8.Context, req *GetTxRequest) (*GetTxResponse, error)
func (*UnimplementedServiceServer) BroadcastTx(ctx p8.Context, req *BroadcastTxRequest) (*BroadcastTxResponse, error)
func (*UnimplementedServiceServer) GetTxsEvent(ctx p8.Context, req *GetTxsEventRequest) (*GetTxsEventResponse, error)
func (*UnimplementedServiceServer) GetBlockWithTxs(ctx p8.Context, req *GetBlockWithTxsRequest) (*GetBlockWithTxsResponse, error)
func (*UnimplementedServiceServer) TxDecode(ctx p8.Context, req *TxDecodeRequest) (*TxDecodeResponse, error)
func (*UnimplementedServiceServer) TxEncode(ctx p8.Context, req *TxEncodeRequest) (*TxEncodeResponse, error)
func (*UnimplementedServiceServer) TxEncodeAmino(ctx p8.Context, req *TxEncodeAminoRequest) (*TxEncodeAminoResponse, error)
func (*UnimplementedServiceServer) TxDecodeAmino(ctx p8.Context, req *TxDecodeAminoRequest) (*TxDecodeAminoResponse, error)
func UnpackInterfaces(unpacker p1.AnyUnpacker, anys []*p1.Any) error

type isModeInfo_Sum interface {
	MarshalTo([]byte) (int, error)
	Size() int
	isModeInfo_Sum()
}
