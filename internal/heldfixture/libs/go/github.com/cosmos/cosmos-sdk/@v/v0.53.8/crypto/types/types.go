// Declarations of github.com/cosmos/cosmos-sdk/crypto/types at v0.53.8 (declarations only, no body).

package types

import (
	p0 "github.com/cometbft/cometbft/libs/bytes"
	p1 "github.com/cosmos/gogoproto/proto"
)

type Address = p0.HexBytes
type CompactBitArray struct {
	ExtraBitsStored uint32 "protobuf:\"varint,1,opt,name=extra_bits_stored,json=extraBitsStored,proto3\" json:\"extra_bits_stored,omitempty\""
	Elems           []byte "protobuf:\"bytes,2,opt,name=elems,proto3\" json:\"elems,omitempty\""
}

func (*CompactBitArray) Count() int
func (*CompactBitArray) GetIndex(i int) bool
func (*CompactBitArray) SetIndex(i int, v bool) bool
func (*CompactBitArray) NumTrueBitsBefore(index int) int
func (*CompactBitArray) Copy() *CompactBitArray
func (*CompactBitArray) Equal(other *CompactBitArray) bool
func (*CompactBitArray) String() string
func (*CompactBitArray) StringIndented(indent string) string
func (*CompactBitArray) MarshalJSON() ([]byte, error)
func (*CompactBitArray) UnmarshalJSON(bz []byte) error
func (*CompactBitArray) CompactMarshal() []byte
func (*CompactBitArray) Reset()
func (*CompactBitArray) ProtoMessage()
func (*CompactBitArray) Descriptor() ([]byte, []int)
func (*CompactBitArray) XXX_Unmarshal(b []byte) error
func (*CompactBitArray) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*CompactBitArray) XXX_Merge(src p1.Message)
func (*CompactBitArray) XXX_Size() int
func (*CompactBitArray) XXX_DiscardUnknown()
func (*CompactBitArray) GetExtraBitsStored() uint32
func (*CompactBitArray) GetElems() []byte
func (*CompactBitArray) Marshal() (dAtA []byte, err error)
func (*CompactBitArray) MarshalTo(dAtA []byte) (int, error)
func (*CompactBitArray) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*CompactBitArray) Size() (n int)
func (*CompactBitArray) Unmarshal(dAtA []byte) error
func CompactUnmarshal(bz []byte) (*CompactBitArray, error)

var ErrIntOverflowMultisig error
var ErrInvalidLengthMultisig error
var ErrUnexpectedEndOfGroupMultisig error

type LedgerPrivKey interface {
	Bytes() []byte
	Equals(LedgerPrivKey) bool
	PubKey() PubKey
	Sign(msg []byte) ([]byte, error)
	Type() string
}
type LedgerPrivKeyAminoJSON interface {
	SignLedgerAminoJSON(msg []byte) ([]byte, error)
	LedgerPrivKey
}
type MultiSignature struct {
	Signatures       [][]byte "protobuf:\"bytes,1,rep,name=signatures,proto3\" json:\"signatures,omitempty\""
	XXX_unrecognized []byte   "json:\"-\""
}

func (*MultiSignature) Reset()
func (*MultiSignature) String() string
func (*MultiSignature) ProtoMessage()
func (*MultiSignature) Descriptor() ([]byte, []int)
func (*MultiSignature) XXX_Unmarshal(b []byte) error
func (*MultiSignature) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MultiSignature) XXX_Merge(src p1.Message)
func (*MultiSignature) XXX_Size() int
func (*MultiSignature) XXX_DiscardUnknown()
func (*MultiSignature) GetSignatures() [][]byte
func (*MultiSignature) Marshal() (dAtA []byte, err error)
func (*MultiSignature) MarshalTo(dAtA []byte) (int, error)
func (*MultiSignature) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MultiSignature) Size() (n int)
func (*MultiSignature) Unmarshal(dAtA []byte) error
func NewCompactBitArray(bits int) *CompactBitArray

type PrivKey interface {
	p1.Message
	LedgerPrivKey
}
type PubKey interface {
	Address() Address
	Bytes() []byte
	Equals(PubKey) bool
	Type() string
	VerifySignature(msg []byte, sig []byte) bool
	p1.Message
}
