// Declarations of github.com/cometbft/cometbft/proto/tendermint/version at v0.38.23 (declarations only, no body).

package version

import (
	p0 "github.com/cosmos/gogoproto/proto"
)

type App struct {
	Protocol uint64 "protobuf:\"varint,1,opt,name=protocol,proto3\" json:\"protocol,omitempty\""
	Software string "protobuf:\"bytes,2,opt,name=software,proto3\" json:\"software,omitempty\""
}

func (*App) Reset()
func (*App) String() string
func (*App) ProtoMessage()
func (*App) Descriptor() ([]byte, []int)
func (*App) XXX_Unmarshal(b []byte) error
func (*App) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*App) XXX_Merge(src p0.Message)
func (*App) XXX_Size() int
func (*App) XXX_DiscardUnknown()
func (*App) GetProtocol() uint64
func (*App) GetSoftware() string
func (*App) Marshal() (dAtA []byte, err error)
func (*App) MarshalTo(dAtA []byte) (int, error)
func (*App) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*App) Size() (n int)
func (*App) Unmarshal(dAtA []byte) error

type Consensus struct {
	Block uint64 "protobuf:\"varint,1,opt,name=block,proto3\" json:\"block,omitempty\""
	App   uint64 "protobuf:\"varint,2,opt,name=app,proto3\" json:\"app,omitempty\""
}

func (*Consensus) Reset()
func (*Consensus) String() string
func (*Consensus) ProtoMessage()
func (*Consensus) Descriptor() ([]byte, []int)
func (*Consensus) XXX_Unmarshal(b []byte) error
func (*Consensus) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Consensus) XXX_Merge(src p0.Message)
func (*Consensus) XXX_Size() int
func (*Consensus) XXX_DiscardUnknown()
func (*Consensus) GetBlock() uint64
func (*Consensus) GetApp() uint64
func (*Consensus) Equal(that interface{}) bool
func (*Consensus) Marshal() (dAtA []byte, err error)
func (*Consensus) MarshalTo(dAtA []byte) (int, error)
func (*Consensus) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Consensus) Size() (n int)
func (*Consensus) Unmarshal(dAtA []byte) error

var ErrIntOverflowTypes error
var ErrInvalidLengthTypes error
var ErrUnexpectedEndOfGroupTypes error
