// Declarations of github.com/cosmos/cosmos-sdk/types/tx/signing at v0.53.8 (declarations only, no body).

package signing

import (
	p2 "github.com/cosmos/cosmos-sdk/codec/types"
	p0 "github.com/cosmos/cosmos-sdk/crypto/types"
	p3 "github.com/cosmos/gogoproto/proto"
	p1 "github.com/cosmos/gogoproto/types/any"
)

var ErrIntOverflowSigning error
var ErrInvalidLengthSigning error
var ErrUnexpectedEndOfGroupSigning error

type MultiSignatureData struct {
	BitArray   *p0.CompactBitArray
	Signatures []SignatureData
}

func (*MultiSignatureData) isSignatureData()

type SignMode int32

func (SignMode) String() string
func (SignMode) EnumDescriptor() ([]byte, []int)

const SignMode_SIGN_MODE_DIRECT SignMode = 1
const SignMode_SIGN_MODE_DIRECT_AUX SignMode = 3
const SignMode_SIGN_MODE_EIP_191 SignMode = 191
const SignMode_SIGN_MODE_LEGACY_AMINO_JSON SignMode = 127
const SignMode_SIGN_MODE_TEXTUAL SignMode = 2
const SignMode_SIGN_MODE_UNSPECIFIED SignMode = 0

var SignMode_name map[int32]string
var SignMode_value map[string]int32

type SignatureData interface{ isSignatureData() }

func SignatureDataFromProto(descData *SignatureDescriptor_Data) SignatureData
func SignatureDataToProto(data SignatureData) *SignatureDescriptor_Data

type SignatureDescriptor struct {
	PublicKey *p1.Any                   "protobuf:\"bytes,1,opt,name=public_key,json=publicKey,proto3\" json:\"public_key,omitempty\""
	Data      *SignatureDescriptor_Data "protobuf:\"bytes,2,opt,name=data,proto3\" json:\"data,omitempty\""
	Sequence  uint64                    "protobuf:\"varint,3,opt,name=sequence,proto3\" json:\"sequence,omitempty\""
}

func (*SignatureDescriptor) UnpackInterfaces(unpacker p2.AnyUnpacker) error
func (*SignatureDescriptor) Reset()
func (*SignatureDescriptor) String() string
func (*SignatureDescriptor) ProtoMessage()
func (*SignatureDescriptor) Descriptor() ([]byte, []int)
func (*SignatureDescriptor) XXX_Unmarshal(b []byte) error
func (*SignatureDescriptor) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SignatureDescriptor) XXX_Merge(src p3.Message)
func (*SignatureDescriptor) XXX_Size() int
func (*SignatureDescriptor) XXX_DiscardUnknown()
func (*SignatureDescriptor) GetPublicKey() *p1.Any
func (*SignatureDescriptor) GetData() *SignatureDescriptor_Data
func (*SignatureDescriptor) GetSequence() uint64
func (*SignatureDescriptor) Marshal() (dAtA []byte, err error)
func (*SignatureDescriptor) MarshalTo(dAtA []byte) (int, error)
func (*SignatureDescriptor) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignatureDescriptor) Size() (n int)
func (*SignatureDescriptor) Unmarshal(dAtA []byte) error

type SignatureDescriptor_Data struct {
	Sum isSignatureDescriptor_Data_Sum "protobuf_oneof:\"sum\""
}

func (*SignatureDescriptor_Data) Reset()
func (*SignatureDescriptor_Data) String() string
func (*SignatureDescriptor_Data) ProtoMessage()
func (*SignatureDescriptor_Data) Descriptor() ([]byte, []int)
func (*SignatureDescriptor_Data) XXX_Unmarshal(b []byte) error
func (*SignatureDescriptor_Data) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SignatureDescriptor_Data) XXX_Merge(src p3.Message)
func (*SignatureDescriptor_Data) XXX_Size() int
func (*SignatureDescriptor_Data) XXX_DiscardUnknown()
func (*SignatureDescriptor_Data) GetSum() isSignatureDescriptor_Data_Sum
func (*SignatureDescriptor_Data) GetSingle() *SignatureDescriptor_Data_Single
func (*SignatureDescriptor_Data) GetMulti() *SignatureDescriptor_Data_Multi
func (*SignatureDescriptor_Data) XXX_OneofWrappers() []interface{}
func (*SignatureDescriptor_Data) Marshal() (dAtA []byte, err error)
func (*SignatureDescriptor_Data) MarshalTo(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data) Size() (n int)
func (*SignatureDescriptor_Data) Unmarshal(dAtA []byte) error

type SignatureDescriptor_Data_Multi struct {
	Bitarray   *p0.CompactBitArray         "protobuf:\"bytes,1,opt,name=bitarray,proto3\" json:\"bitarray,omitempty\""
	Signatures []*SignatureDescriptor_Data "protobuf:\"bytes,2,rep,name=signatures,proto3\" json:\"signatures,omitempty\""
}

func (*SignatureDescriptor_Data_Multi) Reset()
func (*SignatureDescriptor_Data_Multi) String() string
func (*SignatureDescriptor_Data_Multi) ProtoMessage()
func (*SignatureDescriptor_Data_Multi) Descriptor() ([]byte, []int)
func (*SignatureDescriptor_Data_Multi) XXX_Unmarshal(b []byte) error
func (*SignatureDescriptor_Data_Multi) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SignatureDescriptor_Data_Multi) XXX_Merge(src p3.Message)
func (*SignatureDescriptor_Data_Multi) XXX_Size() int
func (*SignatureDescriptor_Data_Multi) XXX_DiscardUnknown()
func (*SignatureDescriptor_Data_Multi) GetBitarray() *p0.CompactBitArray
func (*SignatureDescriptor_Data_Multi) GetSignatures() []*SignatureDescriptor_Data
func (*SignatureDescriptor_Data_Multi) Marshal() (dAtA []byte, err error)
func (*SignatureDescriptor_Data_Multi) MarshalTo(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data_Multi) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data_Multi) Size() (n int)
func (*SignatureDescriptor_Data_Multi) Unmarshal(dAtA []byte) error

type SignatureDescriptor_Data_Multi_ struct {
	Multi *SignatureDescriptor_Data_Multi "protobuf:\"bytes,2,opt,name=multi,proto3,oneof\" json:\"multi,omitempty\""
}

func (*SignatureDescriptor_Data_Multi_) isSignatureDescriptor_Data_Sum()
func (*SignatureDescriptor_Data_Multi_) MarshalTo(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data_Multi_) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data_Multi_) Size() (n int)

type SignatureDescriptor_Data_Single struct {
	Mode      SignMode "protobuf:\"varint,1,opt,name=mode,proto3,enum=cosmos.tx.signing.v1beta1.SignMode\" json:\"mode,omitempty\""
	Signature []byte   "protobuf:\"bytes,2,opt,name=signature,proto3\" json:\"signature,omitempty\""
}

func (*SignatureDescriptor_Data_Single) Reset()
func (*SignatureDescriptor_Data_Single) String() string
func (*SignatureDescriptor_Data_Single) ProtoMessage()
func (*SignatureDescriptor_Data_Single) Descriptor() ([]byte, []int)
func (*SignatureDescriptor_Data_Single) XXX_Unmarshal(b []byte) error
func (*SignatureDescriptor_Data_Single) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SignatureDescriptor_Data_Single) XXX_Merge(src p3.Message)
func (*SignatureDescriptor_Data_Single) XXX_Size() int
func (*SignatureDescriptor_Data_Single) XXX_DiscardUnknown()
func (*SignatureDescriptor_Data_Single) GetMode() SignMode
func (*SignatureDescriptor_Data_Single) GetSignature() []byte
func (*SignatureDescriptor_Data_Single) Marshal() (dAtA []byte, err error)
func (*SignatureDescriptor_Data_Single) MarshalTo(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data_Single) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data_Single) Size() (n int)
func (*SignatureDescriptor_Data_Single) Unmarshal(dAtA []byte) error

type SignatureDescriptor_Data_Single_ struct {
	Single *SignatureDescriptor_Data_Single "protobuf:\"bytes,1,opt,name=single,proto3,oneof\" json:\"single,omitempty\""
}

func (*SignatureDescriptor_Data_Single_) isSignatureDescriptor_Data_Sum()
func (*SignatureDescriptor_Data_Single_) MarshalTo(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data_Single_) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignatureDescriptor_Data_Single_) Size() (n int)

type SignatureDescriptors struct {
	Signatures []*SignatureDescriptor "protobuf:\"bytes,1,rep,name=signatures,proto3\" json:\"signatures,omitempty\""
}

func (*SignatureDescriptors) UnpackInterfaces(unpacker p2.AnyUnpacker) error
func (*SignatureDescriptors) Reset()
func (*SignatureDescriptors) String() string
func (*SignatureDescriptors) ProtoMessage()
func (*SignatureDescriptors) Descriptor() ([]byte, []int)
func (*SignatureDescriptors) XXX_Unmarshal(b []byte) error
func (*SignatureDescriptors) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SignatureDescriptors) XXX_Merge(src p3.Message)
func (*SignatureDescriptors) XXX_Size() int
func (*SignatureDescriptors) XXX_DiscardUnknown()
func (*SignatureDescriptors) GetSignatures() []*SignatureDescriptor
func (*SignatureDescriptors) Marshal() (dAtA []byte, err error)
func (*SignatureDescriptors) MarshalTo(dAtA []byte) (int, error)
func (*SignatureDescriptors) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SignatureDescriptors) Size() (n int)
func (*SignatureDescriptors) Unmarshal(dAtA []byte) error

type SignatureV2 struct {
	PubKey   p0.PubKey
	Data     SignatureData
	Sequence uint64
}
type SingleSignatureData struct {
	SignMode  SignMode
	Signature []byte
}

func (*SingleSignatureData) isSignatureData()

type isSignatureDescriptor_Data_Sum interface {
	MarshalTo([]byte) (int, error)
	Size() int
	isSignatureDescriptor_Data_Sum()
}
