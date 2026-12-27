// Declarations of github.com/cosmos/cosmos-sdk/codec/types at v0.53.8 (declarations only, no body).

package types

import (
	p3 "cosmossdk.io/x/tx/signing"
	p4 "github.com/cosmos/gogoproto/jsonpb"
	p2 "github.com/cosmos/gogoproto/proto"
	p0 "github.com/cosmos/gogoproto/types/any"
	p1 "google.golang.org/protobuf/reflect/protoreflect"
)

type AminoJSONPacker = p0.AminoJSONPacker
type AminoJSONUnpacker = p0.AminoJSONUnpacker
type AminoPacker = p0.AminoPacker
type AminoUnpacker = p0.AminoUnpacker
type Any = p0.Any
type AnyUnpacker = p0.AnyUnpacker

var Debug bool

type InterfaceRegistryOptions struct {
	ProtoFiles     p3.ProtoFileResolver
	SigningOptions p3.Options
}

var MaxUnpackAnyRecursionDepth int
var MaxUnpackAnySubCalls int

func MsgTypeURL(msg p2.Message) string

var NewAnyWithValue func(v p2.Message) (*p0.Any, error)

func NewInterfaceRegistry() InterfaceRegistry
func NewInterfaceRegistryWithOptions(options InterfaceRegistryOptions) (InterfaceRegistry, error)

type ProtoJSONPacker = p0.ProtoJSONPacker

func UnpackInterfaces(x interface{}, unpacker p0.AnyUnpacker) error

type UnpackInterfacesMessage interface {
	UnpackInterfaces(unpacker p0.AnyUnpacker) error
}

var UnsafePackAny func(x interface{}) *p0.Any
