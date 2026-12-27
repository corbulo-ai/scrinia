// Declarations of google.golang.org/grpc/binarylog/grpc_binarylog_v1 at v1.78.0 (declarations only, no body).

package grpc_binarylog_v1

import (
	p1 "google.golang.org/protobuf/reflect/protoreflect"
	p0 "google.golang.org/protobuf/runtime/protoimpl"
	p2 "google.golang.org/protobuf/types/known/durationpb"
	p3 "google.golang.org/protobuf/types/known/timestamppb"
)

type Address struct {
	state         p0.MessageState "protogen:\"open.v1\""
	Type          Address_Type    "protobuf:\"varint,1,opt,name=type,proto3,enum=grpc.binarylog.v1.Address_Type\" json:\"type,omitempty\""
	Address       string          "protobuf:\"bytes,2,opt,name=address,proto3\" json:\"address,omitempty\""
	IpPort        uint32          "protobuf:\"varint,3,opt,name=ip_port,json=ipPort,proto3\" json:\"ip_port,omitempty\""
	unknownFields p0.UnknownFields
	sizeCache     p0.SizeCache
}

func (*Address) Reset()
func (*Address) String() string
func (*Address) ProtoMessage()
func (*Address) ProtoReflect() p1.Message
func (*Address) Descriptor() ([]byte, []int)
func (*Address) GetType() Address_Type
func (*Address) GetAddress() string
func (*Address) GetIpPort() uint32

const Address_TYPE_IPV4 Address_Type = 1
const Address_TYPE_IPV6 Address_Type = 2
const Address_TYPE_UNIX Address_Type = 3
const Address_TYPE_UNKNOWN Address_Type = 0

type Address_Type int32

func (Address_Type) Enum() *Address_Type
func (Address_Type) String() string
func (Address_Type) Descriptor() p1.EnumDescriptor
func (Address_Type) Type() p1.EnumType
func (Address_Type) Number() p1.EnumNumber
func (Address_Type) EnumDescriptor() ([]byte, []int)

var Address_Type_name map[int32]string
var Address_Type_value map[string]int32

type ClientHeader struct {
	state         p0.MessageState "protogen:\"open.v1\""
	Metadata      *Metadata       "protobuf:\"bytes,1,opt,name=metadata,proto3\" json:\"metadata,omitempty\""
	MethodName    string          "protobuf:\"bytes,2,opt,name=method_name,json=methodName,proto3\" json:\"method_name,omitempty\""
	Authority     string          "protobuf:\"bytes,3,opt,name=authority,proto3\" json:\"authority,omitempty\""
	Timeout       *p2.Duration    "protobuf:\"bytes,4,opt,name=timeout,proto3\" json:\"timeout,omitempty\""
	unknownFields p0.UnknownFields
	sizeCache     p0.SizeCache
}

func (*ClientHeader) Reset()
func (*ClientHeader) String() string
func (*ClientHeader) ProtoMessage()
func (*ClientHeader) ProtoReflect() p1.Message
func (*ClientHeader) Descriptor() ([]byte, []int)
func (*ClientHeader) GetMetadata() *Metadata
func (*ClientHeader) GetMethodName() string
func (*ClientHeader) GetAuthority() string
func (*ClientHeader) GetTimeout() *p2.Duration

var File_grpc_binlog_v1_binarylog_proto p1.FileDescriptor

type GrpcLogEntry struct {
	state                p0.MessageState        "protogen:\"open.v1\""
	Timestamp            *p3.Timestamp          "protobuf:\"bytes,1,opt,name=timestamp,proto3\" json:\"timestamp,omitempty\""
	CallId               uint64                 "protobuf:\"varint,2,opt,name=call_id,json=callId,proto3\" json:\"call_id,omitempty\""
	SequenceIdWithinCall uint64                 "protobuf:\"varint,3,opt,name=sequence_id_within_call,json=sequenceIdWithinCall,proto3\" json:\"sequence_id_within_call,omitempty\""
	Type                 GrpcLogEntry_EventType "protobuf:\"varint,4,opt,name=type,proto3,enum=grpc.binarylog.v1.GrpcLogEntry_EventType\" json:\"type,omitempty\""
	Logger               GrpcLogEntry_Logger    "protobuf:\"varint,5,opt,name=logger,proto3,enum=grpc.binarylog.v1.GrpcLogEntry_Logger\" json:\"logger,omitempty\""
	Payload              isGrpcLogEntry_Payload "protobuf_oneof:\"payload\""
	PayloadTruncated     bool                   "protobuf:\"varint,10,opt,name=payload_truncated,json=payloadTruncated,proto3\" json:\"payload_truncated,omitempty\""
	Peer                 *Address               "protobuf:\"bytes,11,opt,name=peer,proto3\" json:\"peer,omitempty\""
	unknownFields        p0.UnknownFields
	sizeCache            p0.SizeCache
}

func (*GrpcLogEntry) Reset()
func (*GrpcLogEntry) String() string
func (*GrpcLogEntry) ProtoMessage()
func (*GrpcLogEntry) ProtoReflect() p1.Message
func (*GrpcLogEntry) Descriptor() ([]byte, []int)
func (*GrpcLogEntry) GetTimestamp() *p3.Timestamp
func (*GrpcLogEntry) GetCallId() uint64
func (*GrpcLogEntry) GetSequenceIdWithinCall() uint64
func (*GrpcLogEntry) GetType() GrpcLogEntry_EventType
func (*GrpcLogEntry) GetLogger() GrpcLogEntry_Logger
func (*GrpcLogEntry) GetPayload() isGrpcLogEntry_Payload
func (*GrpcLogEntry) GetClientHeader() *ClientHeader
func (*GrpcLogEntry) GetServerHeader() *ServerHeader
func (*GrpcLogEntry) GetMessage() *Message
func (*GrpcLogEntry) GetTrailer() *Trailer
func (*GrpcLogEntry) GetPayloadTruncated() bool
func (*GrpcLogEntry) GetPeer() *Address

type GrpcLogEntry_ClientHeader struct {
	ClientHeader *ClientHeader "protobuf:\"bytes,6,opt,name=client_header,json=clientHeader,proto3,oneof\""
}

func (*GrpcLogEntry_ClientHeader) isGrpcLogEntry_Payload()

const GrpcLogEntry_EVENT_TYPE_CANCEL GrpcLogEntry_EventType = 7
const GrpcLogEntry_EVENT_TYPE_CLIENT_HALF_CLOSE GrpcLogEntry_EventType = 5
const GrpcLogEntry_EVENT_TYPE_CLIENT_HEADER GrpcLogEntry_EventType = 1
const GrpcLogEntry_EVENT_TYPE_CLIENT_MESSAGE GrpcLogEntry_EventType = 3
const GrpcLogEntry_EVENT_TYPE_SERVER_HEADER GrpcLogEntry_EventType = 2
const GrpcLogEntry_EVENT_TYPE_SERVER_MESSAGE GrpcLogEntry_EventType = 4
const GrpcLogEntry_EVENT_TYPE_SERVER_TRAILER GrpcLogEntry_EventType = 6
const GrpcLogEntry_EVENT_TYPE_UNKNOWN GrpcLogEntry_EventType = 0

type GrpcLogEntry_EventType int32

func (GrpcLogEntry_EventType) Enum() *GrpcLogEntry_EventType
func (GrpcLogEntry_EventType) String() string
func (GrpcLogEntry_EventType) Descriptor() p1.EnumDescriptor
func (GrpcLogEntry_EventType) Type() p1.EnumType
func (GrpcLogEntry_EventType) Number() p1.EnumNumber
func (GrpcLogEntry_EventType) EnumDescriptor() ([]byte, []int)

var GrpcLogEntry_EventType_name map[int32]string
var GrpcLogEntry_EventType_value map[string]int32

const GrpcLogEntry_LOGGER_CLIENT GrpcLogEntry_Logger = 1
const GrpcLogEntry_LOGGER_SERVER GrpcLogEntry_Logger = 2
const GrpcLogEntry_LOGGER_UNKNOWN GrpcLogEntry_Logger = 0

type GrpcLogEntry_Logger int32

func (GrpcLogEntry_Logger) Enum() *GrpcLogEntry_Logger
func (GrpcLogEntry_Logger) String() string
func (GrpcLogEntry_Logger) Descriptor() p1.EnumDescriptor
func (GrpcLogEntry_Logger) Type() p1.EnumType
func (GrpcLogEntry_Logger) Number() p1.EnumNumber
func (GrpcLogEntry_Logger) EnumDescriptor() ([]byte, []int)

var GrpcLogEntry_Logger_name map[int32]string
var GrpcLogEntry_Logger_value map[string]int32

type GrpcLogEntry_Message struct {
	Message *Message "protobuf:\"bytes,8,opt,name=message,proto3,oneof\""
}

func (*GrpcLogEntry_Message) isGrpcLogEntry_Payload()

type GrpcLogEntry_ServerHeader struct {
	ServerHeader *ServerHeader "protobuf:\"bytes,7,opt,name=server_header,json=serverHeader,proto3,oneof\""
}

func (*GrpcLogEntry_ServerHeader) isGrpcLogEntry_Payload()

type GrpcLogEntry_Trailer struct {
	Trailer *Trailer "protobuf:\"bytes,9,opt,name=trailer,proto3,oneof\""
}

func (*GrpcLogEntry_Trailer) isGrpcLogEntry_Payload()

type Message struct {
	state         p0.MessageState "protogen:\"open.v1\""
	Length        uint32          "protobuf:\"varint,1,opt,name=length,proto3\" json:\"length,omitempty\""
	Data          []byte          "protobuf:\"bytes,2,opt,name=data,proto3\" json:\"data,omitempty\""
	unknownFields p0.UnknownFields
	sizeCache     p0.SizeCache
}

func (*Message) Reset()
func (*Message) String() string
func (*Message) ProtoMessage()
func (*Message) ProtoReflect() p1.Message
func (*Message) Descriptor() ([]byte, []int)
func (*Message) GetLength() uint32
func (*Message) GetData() []byte

type Metadata struct {
	state         p0.MessageState  "protogen:\"open.v1\""
	Entry         []*MetadataEntry "protobuf:\"bytes,1,rep,name=entry,proto3\" json:\"entry,omitempty\""
	unknownFields p0.UnknownFields
	sizeCache     p0.SizeCache
}

func (*Metadata) Reset()
func (*Metadata) String() string
func (*Metadata) ProtoMessage()
func (*Metadata) ProtoReflect() p1.Message
func (*Metadata) Descriptor() ([]byte, []int)
func (*Metadata) GetEntry() []*MetadataEntry

type MetadataEntry struct {
	state         p0.MessageState "protogen:\"open.v1\""
	Key           string          "protobuf:\"bytes,1,opt,name=key,proto3\" json:\"key,omitempty\""
	Value         []byte          "protobuf:\"bytes,2,opt,name=value,proto3\" json:\"value,omitempty\""
	unknownFields p0.UnknownFields
	sizeCache     p0.SizeCache
}

func (*MetadataEntry) Reset()
func (*MetadataEntry) String() string
func (*MetadataEntry) ProtoMessage()
func (*MetadataEntry) ProtoReflect() p1.Message
func (*MetadataEntry) Descriptor() ([]byte, []int)
func (*MetadataEntry) GetKey() string
func (*MetadataEntry) GetValue() []byte

type ServerHeader struct {
	state         p0.MessageState "protogen:\"open.v1\""
	Metadata      *Metadata       "protobuf:\"bytes,1,opt,name=metadata,proto3\" json:\"metadata,omitempty\""
	unknownFields p0.UnknownFields
	sizeCache     p0.SizeCache
}

func (*ServerHeader) Reset()
func (*ServerHeader) String() string
func (*ServerHeader) ProtoMessage()
func (*ServerHeader) ProtoReflect() p1.Message
func (*ServerHeader) Descriptor() ([]byte, []int)
func (*ServerHeader) GetMetadata() *Metadata

type Trailer struct {
	state         p0.MessageState "protogen:\"open.v1\""
	Metadata      *Metadata       "protobuf:\"bytes,1,opt,name=metadata,proto3\" json:\"metadata,omitempty\""
	StatusCode    uint32          "protobuf:\"varint,2,opt,name=status_code,json=statusCode,proto3\" json:\"status_code,omitempty\""
	StatusMessage string          "protobuf:\"bytes,3,opt,name=status_message,json=statusMessage,proto3\" json:\"status_message,omitempty\""
	StatusDetails []byte          "protobuf:\"bytes,4,opt,name=status_details,json=statusDetails,proto3\" json:\"status_details,omitempty\""
	unknownFields p0.UnknownFields
	sizeCache     p0.SizeCache
}

func (*Trailer) Reset()
func (*Trailer) String() string
func (*Trailer) ProtoMessage()
func (*Trailer) ProtoReflect() p1.Message
func (*Trailer) Descriptor() ([]byte, []int)
func (*Trailer) GetMetadata() *Metadata
func (*Trailer) GetStatusCode() uint32
func (*Trailer) GetStatusMessage() string
func (*Trailer) GetStatusDetails() []byte

type isGrpcLogEntry_Payload interface{ isGrpcLogEntry_Payload() }
