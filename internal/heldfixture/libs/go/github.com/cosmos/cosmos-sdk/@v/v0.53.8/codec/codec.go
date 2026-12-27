// Declarations of github.com/cosmos/cosmos-sdk/codec at v0.53.8 (declarations only, no body).

package codec

import (
	p2 "cosmossdk.io/collections/codec"
	p1 "github.com/cosmos/cosmos-sdk/codec/types"
	p7 "github.com/cosmos/gogoproto/jsonpb"
	p0 "github.com/cosmos/gogoproto/proto"
	p5 "github.com/tendermint/go-amino"
	p4 "google.golang.org/grpc/encoding"
	p3 "google.golang.org/protobuf/proto"
	p6 "io"
)

type AminoCodec struct{ *LegacyAmino }

func (*AminoCodec) Marshal(o p0.Message) ([]byte, error)
func (*AminoCodec) MustMarshal(o p0.Message) []byte
func (*AminoCodec) MarshalLengthPrefixed(o p0.Message) ([]byte, error)
func (*AminoCodec) MustMarshalLengthPrefixed(o p0.Message) []byte
func (*AminoCodec) Unmarshal(bz []byte, ptr p0.Message) error
func (*AminoCodec) MustUnmarshal(bz []byte, ptr p0.Message)
func (*AminoCodec) UnmarshalLengthPrefixed(bz []byte, ptr p0.Message) error
func (*AminoCodec) MustUnmarshalLengthPrefixed(bz []byte, ptr p0.Message)
func (*AminoCodec) MarshalJSON(o p0.Message) ([]byte, error)
func (*AminoCodec) MustMarshalJSON(o p0.Message) []byte
func (*AminoCodec) UnmarshalJSON(bz []byte, ptr p0.Message) error
func (*AminoCodec) MustUnmarshalJSON(bz []byte, ptr p0.Message)
func (*AminoCodec) MarshalInterface(i p0.Message) ([]byte, error)
func (*AminoCodec) UnmarshalInterface(bz []byte, ptr any) error
func (*AminoCodec) MarshalInterfaceJSON(i p0.Message) ([]byte, error)
func (*AminoCodec) UnmarshalInterfaceJSON(bz []byte, ptr any) error

type AminoMarshaler interface {
	MarshalAmino() ([]byte, error)
	MarshalAminoJSON() ([]byte, error)
	UnmarshalAmino([]byte) error
	UnmarshalAminoJSON([]byte) error
}
type BinaryCodec interface {
	Marshal(o p0.Message) ([]byte, error)
	MarshalInterface(i p0.Message) ([]byte, error)
	MarshalLengthPrefixed(o p0.Message) ([]byte, error)
	MustMarshal(o p0.Message) []byte
	MustMarshalLengthPrefixed(o p0.Message) []byte
	MustUnmarshal(bz []byte, ptr p0.Message)
	MustUnmarshalLengthPrefixed(bz []byte, ptr p0.Message)
	Unmarshal(bz []byte, ptr p0.Message) error
	UnmarshalInterface(bz []byte, ptr any) error
	UnmarshalLengthPrefixed(bz []byte, ptr p0.Message) error
	p1.AnyUnpacker
}

var BoolValue p2.ValueCodec[bool]

type Codec interface {
	GetMsgAnySigners(msg *p1.Any) ([][]byte, p3.Message, error)
	GetMsgV1Signers(msg p0.Message) ([][]byte, p3.Message, error)
	GetMsgV2Signers(msg p3.Message) ([][]byte, error)
	InterfaceRegistry() p1.InterfaceRegistry
	mustEmbedCodec()
	BinaryCodec
	JSONCodec
}

func CollInterfaceValue[T p0.Message](codec BinaryCodec) p2.ValueCodec[T]
func CollValue[T any, PT protoMessage[T]](cdc BinaryCodec) p2.ValueCodec[T]
func CollValueV2[T any, PT protoMessageV2[T]]() p2.ValueCodec[PT]

type GRPCCodecProvider interface{ GRPCCodec() p4.Codec }
type JSONCodec interface {
	MarshalInterfaceJSON(i p0.Message) ([]byte, error)
	MarshalJSON(o p0.Message) ([]byte, error)
	MustMarshalJSON(o p0.Message) []byte
	MustUnmarshalJSON(bz []byte, ptr p0.Message)
	UnmarshalInterfaceJSON(bz []byte, ptr any) error
	UnmarshalJSON(bz []byte, ptr p0.Message) error
}
type LegacyAmino struct{ Amino *p5.Codec }

func (*LegacyAmino) Seal()
func (*LegacyAmino) marshalAnys(o any) error
func (*LegacyAmino) unmarshalAnys(o any) error
func (*LegacyAmino) jsonMarshalAnys(o any) error
func (*LegacyAmino) jsonUnmarshalAnys(o any) error
func (*LegacyAmino) Marshal(o any) ([]byte, error)
func (*LegacyAmino) MustMarshal(o any) []byte
func (*LegacyAmino) MarshalLengthPrefixed(o any) ([]byte, error)
func (*LegacyAmino) MustMarshalLengthPrefixed(o any) []byte
func (*LegacyAmino) Unmarshal(bz []byte, ptr any) error
func (*LegacyAmino) MustUnmarshal(bz []byte, ptr any)
func (*LegacyAmino) UnmarshalLengthPrefixed(bz []byte, ptr any) error
func (*LegacyAmino) MustUnmarshalLengthPrefixed(bz []byte, ptr any)
func (*LegacyAmino) MarshalJSON(o any) ([]byte, error)
func (*LegacyAmino) MustMarshalJSON(o any) []byte
func (*LegacyAmino) UnmarshalJSON(bz []byte, ptr any) error
func (*LegacyAmino) MustUnmarshalJSON(bz []byte, ptr any)
func (*LegacyAmino) UnpackAny(*p1.Any, any) error
func (*LegacyAmino) RegisterInterface(ptr any, iopts *p5.InterfaceOptions)
func (*LegacyAmino) RegisterConcrete(o any, name string, copts *p5.ConcreteOptions)
func (*LegacyAmino) MarshalJSONIndent(o any, prefix string, indent string) ([]byte, error)
func (*LegacyAmino) PrintTypes(out p6.Writer) error
func MarshalJSONIndent(cdc *LegacyAmino, obj any) ([]byte, error)
func MarshalYAML(cdc JSONCodec, toPrint p0.Message) ([]byte, error)
func MustMarshalJSONIndent(cdc *LegacyAmino, obj any) []byte
func NewAminoCodec(codec *LegacyAmino) *AminoCodec
func NewLegacyAmino() *LegacyAmino
func NewProtoCodec(interfaceRegistry p1.InterfaceRegistry) *ProtoCodec

type ProtoCodec struct{ interfaceRegistry p1.InterfaceRegistry }

func (*ProtoCodec) Marshal(o p0.Message) ([]byte, error)
func (*ProtoCodec) MustMarshal(o p0.Message) []byte
func (*ProtoCodec) MarshalLengthPrefixed(o p0.Message) ([]byte, error)
func (*ProtoCodec) MustMarshalLengthPrefixed(o p0.Message) []byte
func (*ProtoCodec) Unmarshal(bz []byte, ptr p0.Message) error
func (*ProtoCodec) MustUnmarshal(bz []byte, ptr p0.Message)
func (*ProtoCodec) UnmarshalLengthPrefixed(bz []byte, ptr p0.Message) error
func (*ProtoCodec) MustUnmarshalLengthPrefixed(bz []byte, ptr p0.Message)
func (*ProtoCodec) MarshalJSON(o p0.Message) ([]byte, error)
func (*ProtoCodec) MustMarshalJSON(o p0.Message) []byte
func (*ProtoCodec) MarshalAminoJSON(msg p0.Message) ([]byte, error)
func (*ProtoCodec) UnmarshalJSON(bz []byte, ptr p0.Message) error
func (*ProtoCodec) MustUnmarshalJSON(bz []byte, ptr p0.Message)
func (*ProtoCodec) MarshalInterface(i p0.Message) ([]byte, error)
func (*ProtoCodec) UnmarshalInterface(bz []byte, ptr any) error
func (*ProtoCodec) MarshalInterfaceJSON(x p0.Message) ([]byte, error)
func (*ProtoCodec) UnmarshalInterfaceJSON(bz []byte, iface any) error
func (*ProtoCodec) UnpackAny(any *p1.Any, iface any) error
func (*ProtoCodec) InterfaceRegistry() p1.InterfaceRegistry
func (ProtoCodec) GetMsgAnySigners(msg *p1.Any) ([][]byte, p3.Message, error)
func (*ProtoCodec) GetMsgV2Signers(msg p3.Message) ([][]byte, error)
func (*ProtoCodec) GetMsgV1Signers(msg p0.Message) ([][]byte, p3.Message, error)
func (*ProtoCodec) GRPCCodec() p4.Codec
func (*ProtoCodec) mustEmbedCodec()

type ProtoCodecMarshaler interface{ Codec }

func ProtoMarshalJSON(msg p0.Message, resolver p7.AnyResolver) ([]byte, error)

type ProtoMarshaler interface {
	Marshal() ([]byte, error)
	MarshalTo(data []byte) (n int, err error)
	MarshalToSizedBuffer(dAtA []byte) (int, error)
	Size() int
	Unmarshal(data []byte) error
	p0.Message
}

func RegisterEvidences(cdc *LegacyAmino)

type protoMessage[T any] interface {
	*T
	p0.Message
}
type protoMessageV2[T any] interface {
	*T
	p3.Message
}
