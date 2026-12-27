// Declarations of go.temporal.io/sdk/converter at v1.39.0 (declarations only, no body).

package converter

import (
	p4 "github.com/gogo/protobuf/jsonpb"
	p0 "go.temporal.io/api/common/v1"
	p1 "go.temporal.io/api/failure/v1"
	p6 "go.temporal.io/api/temporalproto"
	p2 "google.golang.org/grpc"
	p5 "google.golang.org/protobuf/encoding/protojson"
	p3 "net/http"
)

type ByteSlicePayloadConverter struct{}

func (*ByteSlicePayloadConverter) ToPayload(value interface{}) (*p0.Payload, error)
func (*ByteSlicePayloadConverter) FromPayload(payload *p0.Payload, valuePtr interface{}) error
func (*ByteSlicePayloadConverter) ToString(payload *p0.Payload) string
func (*ByteSlicePayloadConverter) Encoding() string

type CodecDataConverter struct {
	parent DataConverter
	codecs []PayloadCodec
}

func (*CodecDataConverter) encode(payloads []*p0.Payload) ([]*p0.Payload, error)
func (*CodecDataConverter) decode(payloads []*p0.Payload) ([]*p0.Payload, error)
func (*CodecDataConverter) ToPayload(value interface{}) (*p0.Payload, error)
func (*CodecDataConverter) ToPayloads(value ...interface{}) (*p0.Payloads, error)
func (*CodecDataConverter) FromPayload(payload *p0.Payload, valuePtr interface{}) error
func (*CodecDataConverter) FromPayloads(payloads *p0.Payloads, valuePtrs ...interface{}) error
func (*CodecDataConverter) ToString(payload *p0.Payload) string
func (*CodecDataConverter) ToStrings(payloads *p0.Payloads) []string

type CompositeDataConverter struct {
	payloadConverters map[string]PayloadConverter
	orderedEncodings  []string
}

func (*CompositeDataConverter) ToPayloads(values ...interface{}) (*p0.Payloads, error)
func (*CompositeDataConverter) FromPayloads(payloads *p0.Payloads, valuePtrs ...interface{}) error
func (*CompositeDataConverter) ToPayload(value interface{}) (*p0.Payload, error)
func (*CompositeDataConverter) FromPayload(payload *p0.Payload, valuePtr interface{}) error
func (*CompositeDataConverter) ToString(payload *p0.Payload) string
func (*CompositeDataConverter) ToStrings(payloads *p0.Payloads) []string

type DataConverter interface {
	FromPayload(payload *p0.Payload, valuePtr interface{}) error
	FromPayloads(payloads *p0.Payloads, valuePtrs ...interface{}) error
	ToPayload(value interface{}) (*p0.Payload, error)
	ToPayloads(value ...interface{}) (*p0.Payloads, error)
	ToString(input *p0.Payload) string
	ToStrings(input *p0.Payloads) []string
}

func DecodeCommonFailureAttributes(dc DataConverter, failure *p1.Failure)
func EncodeCommonFailureAttributes(dc DataConverter, failure *p1.Failure) error

type EncodedValue interface {
	Get(valuePtr interface{}) error
	HasValue() bool
}
type EncodedValues interface {
	Get(valuePtr ...interface{}) error
	HasValues() bool
}

var ErrEncodingIsNotSet error
var ErrEncodingIsNotSupported error
var ErrMetadataIsNotSet error
var ErrTypeIsNotByteSlice error
var ErrTypeNotImplementProtoMessage error
var ErrUnableToDecode error
var ErrUnableToEncode error
var ErrUnableToFindConverter error
var ErrUnableToSetValue error
var ErrValuePtrIsNotPointer error
var ErrValuePtrMustConcreteType error

type FailureConverter interface {
	ErrorToFailure(err error) *p1.Failure
	FailureToError(failure *p1.Failure) error
}

func GetDefaultDataConverter() DataConverter

type JSONPayloadConverter struct{}

func (*JSONPayloadConverter) ToPayload(value interface{}) (*p0.Payload, error)
func (*JSONPayloadConverter) FromPayload(payload *p0.Payload, valuePtr interface{}) error
func (*JSONPayloadConverter) ToString(payload *p0.Payload) string
func (*JSONPayloadConverter) Encoding() string

const MetadataEncoding = "encoding"
const MetadataEncodingBinary = "binary/plain"
const MetadataEncodingJSON = "json/plain"
const MetadataEncodingNil = "binary/null"
const MetadataEncodingProto = "binary/protobuf"
const MetadataEncodingProtoJSON = "json/protobuf"
const MetadataMessageType = "messageType"

func NewByteSlicePayloadConverter() *ByteSlicePayloadConverter
func NewCodecDataConverter(parent DataConverter, codecs ...PayloadCodec) DataConverter
func NewCompositeDataConverter(payloadConverters ...PayloadConverter) DataConverter
func NewFailureGRPCClientInterceptor(options NewFailureGRPCClientInterceptorOptions) (p2.UnaryClientInterceptor, error)

type NewFailureGRPCClientInterceptorOptions struct {
	DataConverter          DataConverter
	EncodeCommonAttributes bool
}

func NewJSONPayloadConverter() *JSONPayloadConverter
func NewNilPayloadConverter() *NilPayloadConverter
func NewPayloadCodecGRPCClientInterceptor(options PayloadCodecGRPCClientInterceptorOptions) (p2.UnaryClientInterceptor, error)
func NewPayloadCodecHTTPHandler(e ...PayloadCodec) p3.Handler
func NewProtoJSONPayloadConverter() *ProtoJSONPayloadConverter
func NewProtoJSONPayloadConverterWithOptions(options ProtoJSONPayloadConverterOptions) *ProtoJSONPayloadConverter
func NewProtoPayloadConverter() *ProtoPayloadConverter
func NewProtoPayloadConverterWithOptions(options ProtoPayloadConverterOptions) *ProtoPayloadConverter
func NewRawValue(payload *p0.Payload) RawValue
func NewRemoteDataConverter(parent DataConverter, options RemoteDataConverterOptions) DataConverter
func NewRemotePayloadCodec(options RemotePayloadCodecOptions) PayloadCodec
func NewZlibCodec(options ZlibCodecOptions) PayloadCodec

type NilPayloadConverter struct{}

func (*NilPayloadConverter) ToPayload(value interface{}) (*p0.Payload, error)
func (*NilPayloadConverter) FromPayload(_ *p0.Payload, valuePtr interface{}) error
func (*NilPayloadConverter) ToString(*p0.Payload) string
func (*NilPayloadConverter) Encoding() string

type PayloadCodec interface {
	Decode([]*p0.Payload) ([]*p0.Payload, error)
	Encode([]*p0.Payload) ([]*p0.Payload, error)
}
type PayloadCodecGRPCClientInterceptorOptions struct{ Codecs []PayloadCodec }
type PayloadConverter interface {
	Encoding() string
	FromPayload(payload *p0.Payload, valuePtr interface{}) error
	ToPayload(value interface{}) (*p0.Payload, error)
	ToString(*p0.Payload) string
}
type ProtoJSONPayloadConverter struct {
	gogoMarshaler                 p4.Marshaler
	gogoUnmarshaler               p4.Unmarshaler
	protoMarshalOptions           p5.MarshalOptions
	protoUnmarshalOptions         p5.UnmarshalOptions
	temporalProtoUnmarshalOptions p6.CustomJSONUnmarshalOptions
	options                       ProtoJSONPayloadConverterOptions
}

func (*ProtoJSONPayloadConverter) ToPayload(value interface{}) (*p0.Payload, error)
func (*ProtoJSONPayloadConverter) FromPayload(payload *p0.Payload, valuePtr interface{}) error
func (*ProtoJSONPayloadConverter) ToString(payload *p0.Payload) string
func (*ProtoJSONPayloadConverter) Encoding() string
func (*ProtoJSONPayloadConverter) ExcludeProtobufMessageTypes() bool

type ProtoJSONPayloadConverterOptions struct {
	ExcludeProtobufMessageTypes bool
	AllowUnknownFields          bool
	UseProtoNames               bool
	UseEnumNumbers              bool
	EmitUnpopulated             bool
	LegacyTemporalProtoCompat   bool
}
type ProtoPayloadConverter struct{ options ProtoPayloadConverterOptions }

func (*ProtoPayloadConverter) ToPayload(value interface{}) (*p0.Payload, error)
func (*ProtoPayloadConverter) FromPayload(payload *p0.Payload, valuePtr interface{}) error
func (*ProtoPayloadConverter) ToString(payload *p0.Payload) string
func (*ProtoPayloadConverter) Encoding() string
func (*ProtoPayloadConverter) ExcludeProtobufMessageTypes() bool

type ProtoPayloadConverterOptions struct{ ExcludeProtobufMessageTypes bool }
type RawValue struct{ payload *p0.Payload }

func (RawValue) Payload() *p0.Payload
func (RawValue) MarshalJSON() ([]byte, error)
func (*RawValue) UnmarshalJSON(b []byte) error

type RemoteDataConverterOptions struct {
	Endpoint      string
	ModifyRequest func(*p3.Request) error
	Client        p3.Client
}
type RemotePayloadCodecOptions struct {
	Endpoint      string
	ModifyRequest func(*p3.Request) error
	Client        p3.Client
}
type ZlibCodecOptions struct{ AlwaysEncode bool }
