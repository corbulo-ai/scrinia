// Declarations of github.com/cometbft/cometbft/proto/tendermint/crypto at v0.38.23 (declarations only, no body).

package crypto

import (
	p0 "github.com/cosmos/gogoproto/proto"
)

type DominoOp struct {
	Key    string "protobuf:\"bytes,1,opt,name=key,proto3\" json:\"key,omitempty\""
	Input  string "protobuf:\"bytes,2,opt,name=input,proto3\" json:\"input,omitempty\""
	Output string "protobuf:\"bytes,3,opt,name=output,proto3\" json:\"output,omitempty\""
}

func (*DominoOp) Reset()
func (*DominoOp) String() string
func (*DominoOp) ProtoMessage()
func (*DominoOp) Descriptor() ([]byte, []int)
func (*DominoOp) XXX_Unmarshal(b []byte) error
func (*DominoOp) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*DominoOp) XXX_Merge(src p0.Message)
func (*DominoOp) XXX_Size() int
func (*DominoOp) XXX_DiscardUnknown()
func (*DominoOp) GetKey() string
func (*DominoOp) GetInput() string
func (*DominoOp) GetOutput() string
func (*DominoOp) Marshal() (dAtA []byte, err error)
func (*DominoOp) MarshalTo(dAtA []byte) (int, error)
func (*DominoOp) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*DominoOp) Size() (n int)
func (*DominoOp) Unmarshal(dAtA []byte) error

var ErrIntOverflowKeys error
var ErrIntOverflowProof error
var ErrInvalidLengthKeys error
var ErrInvalidLengthProof error
var ErrUnexpectedEndOfGroupKeys error
var ErrUnexpectedEndOfGroupProof error

type Proof struct {
	Total    int64    "protobuf:\"varint,1,opt,name=total,proto3\" json:\"total,omitempty\""
	Index    int64    "protobuf:\"varint,2,opt,name=index,proto3\" json:\"index,omitempty\""
	LeafHash []byte   "protobuf:\"bytes,3,opt,name=leaf_hash,json=leafHash,proto3\" json:\"leaf_hash,omitempty\""
	Aunts    [][]byte "protobuf:\"bytes,4,rep,name=aunts,proto3\" json:\"aunts,omitempty\""
}

func (*Proof) Reset()
func (*Proof) String() string
func (*Proof) ProtoMessage()
func (*Proof) Descriptor() ([]byte, []int)
func (*Proof) XXX_Unmarshal(b []byte) error
func (*Proof) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Proof) XXX_Merge(src p0.Message)
func (*Proof) XXX_Size() int
func (*Proof) XXX_DiscardUnknown()
func (*Proof) GetTotal() int64
func (*Proof) GetIndex() int64
func (*Proof) GetLeafHash() []byte
func (*Proof) GetAunts() [][]byte
func (*Proof) Marshal() (dAtA []byte, err error)
func (*Proof) MarshalTo(dAtA []byte) (int, error)
func (*Proof) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Proof) Size() (n int)
func (*Proof) Unmarshal(dAtA []byte) error

type ProofOp struct {
	Type string "protobuf:\"bytes,1,opt,name=type,proto3\" json:\"type,omitempty\""
	Key  []byte "protobuf:\"bytes,2,opt,name=key,proto3\" json:\"key,omitempty\""
	Data []byte "protobuf:\"bytes,3,opt,name=data,proto3\" json:\"data,omitempty\""
}

func (*ProofOp) Reset()
func (*ProofOp) String() string
func (*ProofOp) ProtoMessage()
func (*ProofOp) Descriptor() ([]byte, []int)
func (*ProofOp) XXX_Unmarshal(b []byte) error
func (*ProofOp) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ProofOp) XXX_Merge(src p0.Message)
func (*ProofOp) XXX_Size() int
func (*ProofOp) XXX_DiscardUnknown()
func (*ProofOp) GetType() string
func (*ProofOp) GetKey() []byte
func (*ProofOp) GetData() []byte
func (*ProofOp) Marshal() (dAtA []byte, err error)
func (*ProofOp) MarshalTo(dAtA []byte) (int, error)
func (*ProofOp) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ProofOp) Size() (n int)
func (*ProofOp) Unmarshal(dAtA []byte) error

type ProofOps struct {
	Ops []ProofOp "protobuf:\"bytes,1,rep,name=ops,proto3\" json:\"ops\""
}

func (*ProofOps) Reset()
func (*ProofOps) String() string
func (*ProofOps) ProtoMessage()
func (*ProofOps) Descriptor() ([]byte, []int)
func (*ProofOps) XXX_Unmarshal(b []byte) error
func (*ProofOps) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ProofOps) XXX_Merge(src p0.Message)
func (*ProofOps) XXX_Size() int
func (*ProofOps) XXX_DiscardUnknown()
func (*ProofOps) GetOps() []ProofOp
func (*ProofOps) Marshal() (dAtA []byte, err error)
func (*ProofOps) MarshalTo(dAtA []byte) (int, error)
func (*ProofOps) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ProofOps) Size() (n int)
func (*ProofOps) Unmarshal(dAtA []byte) error

type PublicKey struct {
	Sum isPublicKey_Sum "protobuf_oneof:\"sum\""
}

func (*PublicKey) Reset()
func (*PublicKey) String() string
func (*PublicKey) ProtoMessage()
func (*PublicKey) Descriptor() ([]byte, []int)
func (*PublicKey) XXX_Unmarshal(b []byte) error
func (*PublicKey) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*PublicKey) XXX_Merge(src p0.Message)
func (*PublicKey) XXX_Size() int
func (*PublicKey) XXX_DiscardUnknown()
func (*PublicKey) GetSum() isPublicKey_Sum
func (*PublicKey) GetEd25519() []byte
func (*PublicKey) GetSecp256K1() []byte
func (*PublicKey) XXX_OneofWrappers() []interface{}
func (*PublicKey) Compare(that interface{}) int
func (*PublicKey) Equal(that interface{}) bool
func (*PublicKey) Marshal() (dAtA []byte, err error)
func (*PublicKey) MarshalTo(dAtA []byte) (int, error)
func (*PublicKey) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PublicKey) Size() (n int)
func (*PublicKey) Unmarshal(dAtA []byte) error

type PublicKey_Ed25519 struct {
	Ed25519 []byte "protobuf:\"bytes,1,opt,name=ed25519,proto3,oneof\" json:\"ed25519,omitempty\""
}

func (*PublicKey_Ed25519) isPublicKey_Sum()
func (*PublicKey_Ed25519) Compare(that interface{}) int
func (*PublicKey_Ed25519) Equal(that interface{}) bool
func (*PublicKey_Ed25519) MarshalTo(dAtA []byte) (int, error)
func (*PublicKey_Ed25519) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PublicKey_Ed25519) Size() (n int)

type PublicKey_Secp256K1 struct {
	Secp256K1 []byte "protobuf:\"bytes,2,opt,name=secp256k1,proto3,oneof\" json:\"secp256k1,omitempty\""
}

func (*PublicKey_Secp256K1) isPublicKey_Sum()
func (*PublicKey_Secp256K1) Compare(that interface{}) int
func (*PublicKey_Secp256K1) Equal(that interface{}) bool
func (*PublicKey_Secp256K1) MarshalTo(dAtA []byte) (int, error)
func (*PublicKey_Secp256K1) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PublicKey_Secp256K1) Size() (n int)

type ValueOp struct {
	Key   []byte "protobuf:\"bytes,1,opt,name=key,proto3\" json:\"key,omitempty\""
	Proof *Proof "protobuf:\"bytes,2,opt,name=proof,proto3\" json:\"proof,omitempty\""
}

func (*ValueOp) Reset()
func (*ValueOp) String() string
func (*ValueOp) ProtoMessage()
func (*ValueOp) Descriptor() ([]byte, []int)
func (*ValueOp) XXX_Unmarshal(b []byte) error
func (*ValueOp) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ValueOp) XXX_Merge(src p0.Message)
func (*ValueOp) XXX_Size() int
func (*ValueOp) XXX_DiscardUnknown()
func (*ValueOp) GetKey() []byte
func (*ValueOp) GetProof() *Proof
func (*ValueOp) Marshal() (dAtA []byte, err error)
func (*ValueOp) MarshalTo(dAtA []byte) (int, error)
func (*ValueOp) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ValueOp) Size() (n int)
func (*ValueOp) Unmarshal(dAtA []byte) error

type isPublicKey_Sum interface {
	Compare(interface{}) int
	Equal(interface{}) bool
	MarshalTo([]byte) (int, error)
	Size() int
	isPublicKey_Sum()
}
