// Declarations of github.com/cometbft/cometbft/proto/tendermint/libs/bits at v0.38.23 (declarations only, no body).

package bits

import (
	p0 "github.com/cosmos/gogoproto/proto"
)

type BitArray struct {
	Bits  int64    "protobuf:\"varint,1,opt,name=bits,proto3\" json:\"bits,omitempty\""
	Elems []uint64 "protobuf:\"varint,2,rep,packed,name=elems,proto3\" json:\"elems,omitempty\""
}

func (*BitArray) Reset()
func (*BitArray) String() string
func (*BitArray) ProtoMessage()
func (*BitArray) Descriptor() ([]byte, []int)
func (*BitArray) XXX_Unmarshal(b []byte) error
func (*BitArray) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*BitArray) XXX_Merge(src p0.Message)
func (*BitArray) XXX_Size() int
func (*BitArray) XXX_DiscardUnknown()
func (*BitArray) GetBits() int64
func (*BitArray) GetElems() []uint64
func (*BitArray) Marshal() (dAtA []byte, err error)
func (*BitArray) MarshalTo(dAtA []byte) (int, error)
func (*BitArray) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*BitArray) Size() (n int)
func (*BitArray) Unmarshal(dAtA []byte) error

var ErrIntOverflowTypes error
var ErrInvalidLengthTypes error
var ErrUnexpectedEndOfGroupTypes error
