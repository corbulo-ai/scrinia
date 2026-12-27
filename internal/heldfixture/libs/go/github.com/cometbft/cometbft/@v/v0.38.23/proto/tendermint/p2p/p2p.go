// Declarations of github.com/cometbft/cometbft/proto/tendermint/p2p at v0.38.23 (declarations only, no body).

package p2p

import (
	p0 "github.com/cometbft/cometbft/proto/tendermint/crypto"
	p1 "github.com/cosmos/gogoproto/proto"
)

type AuthSigMessage struct {
	PubKey p0.PublicKey "protobuf:\"bytes,1,opt,name=pub_key,json=pubKey,proto3\" json:\"pub_key\""
	Sig    []byte       "protobuf:\"bytes,2,opt,name=sig,proto3\" json:\"sig,omitempty\""
}

func (*AuthSigMessage) Reset()
func (*AuthSigMessage) String() string
func (*AuthSigMessage) ProtoMessage()
func (*AuthSigMessage) Descriptor() ([]byte, []int)
func (*AuthSigMessage) XXX_Unmarshal(b []byte) error
func (*AuthSigMessage) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*AuthSigMessage) XXX_Merge(src p1.Message)
func (*AuthSigMessage) XXX_Size() int
func (*AuthSigMessage) XXX_DiscardUnknown()
func (*AuthSigMessage) GetPubKey() p0.PublicKey
func (*AuthSigMessage) GetSig() []byte
func (*AuthSigMessage) Marshal() (dAtA []byte, err error)
func (*AuthSigMessage) MarshalTo(dAtA []byte) (int, error)
func (*AuthSigMessage) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*AuthSigMessage) Size() (n int)
func (*AuthSigMessage) Unmarshal(dAtA []byte) error

type DefaultNodeInfo struct {
	ProtocolVersion ProtocolVersion      "protobuf:\"bytes,1,opt,name=protocol_version,json=protocolVersion,proto3\" json:\"protocol_version\""
	DefaultNodeID   string               "protobuf:\"bytes,2,opt,name=default_node_id,json=defaultNodeId,proto3\" json:\"default_node_id,omitempty\""
	ListenAddr      string               "protobuf:\"bytes,3,opt,name=listen_addr,json=listenAddr,proto3\" json:\"listen_addr,omitempty\""
	Network         string               "protobuf:\"bytes,4,opt,name=network,proto3\" json:\"network,omitempty\""
	Version         string               "protobuf:\"bytes,5,opt,name=version,proto3\" json:\"version,omitempty\""
	Channels        []byte               "protobuf:\"bytes,6,opt,name=channels,proto3\" json:\"channels,omitempty\""
	Moniker         string               "protobuf:\"bytes,7,opt,name=moniker,proto3\" json:\"moniker,omitempty\""
	Other           DefaultNodeInfoOther "protobuf:\"bytes,8,opt,name=other,proto3\" json:\"other\""
}

func (*DefaultNodeInfo) Reset()
func (*DefaultNodeInfo) String() string
func (*DefaultNodeInfo) ProtoMessage()
func (*DefaultNodeInfo) Descriptor() ([]byte, []int)
func (*DefaultNodeInfo) XXX_Unmarshal(b []byte) error
func (*DefaultNodeInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*DefaultNodeInfo) XXX_Merge(src p1.Message)
func (*DefaultNodeInfo) XXX_Size() int
func (*DefaultNodeInfo) XXX_DiscardUnknown()
func (*DefaultNodeInfo) GetProtocolVersion() ProtocolVersion
func (*DefaultNodeInfo) GetDefaultNodeID() string
func (*DefaultNodeInfo) GetListenAddr() string
func (*DefaultNodeInfo) GetNetwork() string
func (*DefaultNodeInfo) GetVersion() string
func (*DefaultNodeInfo) GetChannels() []byte
func (*DefaultNodeInfo) GetMoniker() string
func (*DefaultNodeInfo) GetOther() DefaultNodeInfoOther
func (*DefaultNodeInfo) Marshal() (dAtA []byte, err error)
func (*DefaultNodeInfo) MarshalTo(dAtA []byte) (int, error)
func (*DefaultNodeInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*DefaultNodeInfo) Size() (n int)
func (*DefaultNodeInfo) Unmarshal(dAtA []byte) error

type DefaultNodeInfoOther struct {
	TxIndex    string "protobuf:\"bytes,1,opt,name=tx_index,json=txIndex,proto3\" json:\"tx_index,omitempty\""
	RPCAddress string "protobuf:\"bytes,2,opt,name=rpc_address,json=rpcAddress,proto3\" json:\"rpc_address,omitempty\""
}

func (*DefaultNodeInfoOther) Reset()
func (*DefaultNodeInfoOther) String() string
func (*DefaultNodeInfoOther) ProtoMessage()
func (*DefaultNodeInfoOther) Descriptor() ([]byte, []int)
func (*DefaultNodeInfoOther) XXX_Unmarshal(b []byte) error
func (*DefaultNodeInfoOther) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*DefaultNodeInfoOther) XXX_Merge(src p1.Message)
func (*DefaultNodeInfoOther) XXX_Size() int
func (*DefaultNodeInfoOther) XXX_DiscardUnknown()
func (*DefaultNodeInfoOther) GetTxIndex() string
func (*DefaultNodeInfoOther) GetRPCAddress() string
func (*DefaultNodeInfoOther) Marshal() (dAtA []byte, err error)
func (*DefaultNodeInfoOther) MarshalTo(dAtA []byte) (int, error)
func (*DefaultNodeInfoOther) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*DefaultNodeInfoOther) Size() (n int)
func (*DefaultNodeInfoOther) Unmarshal(dAtA []byte) error

var ErrIntOverflowConn error
var ErrIntOverflowPex error
var ErrIntOverflowTypes error
var ErrInvalidLengthConn error
var ErrInvalidLengthPex error
var ErrInvalidLengthTypes error
var ErrUnexpectedEndOfGroupConn error
var ErrUnexpectedEndOfGroupPex error
var ErrUnexpectedEndOfGroupTypes error

type Message struct {
	Sum isMessage_Sum "protobuf_oneof:\"sum\""
}

func (*Message) Unwrap() (p1.Message, error)
func (*Message) Reset()
func (*Message) String() string
func (*Message) ProtoMessage()
func (*Message) Descriptor() ([]byte, []int)
func (*Message) XXX_Unmarshal(b []byte) error
func (*Message) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Message) XXX_Merge(src p1.Message)
func (*Message) XXX_Size() int
func (*Message) XXX_DiscardUnknown()
func (*Message) GetSum() isMessage_Sum
func (*Message) GetPexRequest() *PexRequest
func (*Message) GetPexAddrs() *PexAddrs
func (*Message) XXX_OneofWrappers() []interface{}
func (*Message) Marshal() (dAtA []byte, err error)
func (*Message) MarshalTo(dAtA []byte) (int, error)
func (*Message) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Message) Size() (n int)
func (*Message) Unmarshal(dAtA []byte) error

type Message_PexAddrs struct {
	PexAddrs *PexAddrs "protobuf:\"bytes,2,opt,name=pex_addrs,json=pexAddrs,proto3,oneof\" json:\"pex_addrs,omitempty\""
}

func (*Message_PexAddrs) isMessage_Sum()
func (*Message_PexAddrs) MarshalTo(dAtA []byte) (int, error)
func (*Message_PexAddrs) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Message_PexAddrs) Size() (n int)

type Message_PexRequest struct {
	PexRequest *PexRequest "protobuf:\"bytes,1,opt,name=pex_request,json=pexRequest,proto3,oneof\" json:\"pex_request,omitempty\""
}

func (*Message_PexRequest) isMessage_Sum()
func (*Message_PexRequest) MarshalTo(dAtA []byte) (int, error)
func (*Message_PexRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Message_PexRequest) Size() (n int)

type NetAddress struct {
	ID   string "protobuf:\"bytes,1,opt,name=id,proto3\" json:\"id,omitempty\""
	IP   string "protobuf:\"bytes,2,opt,name=ip,proto3\" json:\"ip,omitempty\""
	Port uint32 "protobuf:\"varint,3,opt,name=port,proto3\" json:\"port,omitempty\""
}

func (*NetAddress) Reset()
func (*NetAddress) String() string
func (*NetAddress) ProtoMessage()
func (*NetAddress) Descriptor() ([]byte, []int)
func (*NetAddress) XXX_Unmarshal(b []byte) error
func (*NetAddress) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*NetAddress) XXX_Merge(src p1.Message)
func (*NetAddress) XXX_Size() int
func (*NetAddress) XXX_DiscardUnknown()
func (*NetAddress) GetID() string
func (*NetAddress) GetIP() string
func (*NetAddress) GetPort() uint32
func (*NetAddress) Marshal() (dAtA []byte, err error)
func (*NetAddress) MarshalTo(dAtA []byte) (int, error)
func (*NetAddress) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*NetAddress) Size() (n int)
func (*NetAddress) Unmarshal(dAtA []byte) error

type Packet struct {
	Sum isPacket_Sum "protobuf_oneof:\"sum\""
}

func (*Packet) Reset()
func (*Packet) String() string
func (*Packet) ProtoMessage()
func (*Packet) Descriptor() ([]byte, []int)
func (*Packet) XXX_Unmarshal(b []byte) error
func (*Packet) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Packet) XXX_Merge(src p1.Message)
func (*Packet) XXX_Size() int
func (*Packet) XXX_DiscardUnknown()
func (*Packet) GetSum() isPacket_Sum
func (*Packet) GetPacketPing() *PacketPing
func (*Packet) GetPacketPong() *PacketPong
func (*Packet) GetPacketMsg() *PacketMsg
func (*Packet) XXX_OneofWrappers() []interface{}
func (*Packet) Marshal() (dAtA []byte, err error)
func (*Packet) MarshalTo(dAtA []byte) (int, error)
func (*Packet) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Packet) Size() (n int)
func (*Packet) Unmarshal(dAtA []byte) error

type PacketMsg struct {
	ChannelID int32  "protobuf:\"varint,1,opt,name=channel_id,json=channelId,proto3\" json:\"channel_id,omitempty\""
	EOF       bool   "protobuf:\"varint,2,opt,name=eof,proto3\" json:\"eof,omitempty\""
	Data      []byte "protobuf:\"bytes,3,opt,name=data,proto3\" json:\"data,omitempty\""
}

func (*PacketMsg) Reset()
func (*PacketMsg) String() string
func (*PacketMsg) ProtoMessage()
func (*PacketMsg) Descriptor() ([]byte, []int)
func (*PacketMsg) XXX_Unmarshal(b []byte) error
func (*PacketMsg) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*PacketMsg) XXX_Merge(src p1.Message)
func (*PacketMsg) XXX_Size() int
func (*PacketMsg) XXX_DiscardUnknown()
func (*PacketMsg) GetChannelID() int32
func (*PacketMsg) GetEOF() bool
func (*PacketMsg) GetData() []byte
func (*PacketMsg) Marshal() (dAtA []byte, err error)
func (*PacketMsg) MarshalTo(dAtA []byte) (int, error)
func (*PacketMsg) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PacketMsg) Size() (n int)
func (*PacketMsg) Unmarshal(dAtA []byte) error

type PacketPing struct{}

func (*PacketPing) Reset()
func (*PacketPing) String() string
func (*PacketPing) ProtoMessage()
func (*PacketPing) Descriptor() ([]byte, []int)
func (*PacketPing) XXX_Unmarshal(b []byte) error
func (*PacketPing) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*PacketPing) XXX_Merge(src p1.Message)
func (*PacketPing) XXX_Size() int
func (*PacketPing) XXX_DiscardUnknown()
func (*PacketPing) Marshal() (dAtA []byte, err error)
func (*PacketPing) MarshalTo(dAtA []byte) (int, error)
func (*PacketPing) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PacketPing) Size() (n int)
func (*PacketPing) Unmarshal(dAtA []byte) error

type PacketPong struct{}

func (*PacketPong) Reset()
func (*PacketPong) String() string
func (*PacketPong) ProtoMessage()
func (*PacketPong) Descriptor() ([]byte, []int)
func (*PacketPong) XXX_Unmarshal(b []byte) error
func (*PacketPong) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*PacketPong) XXX_Merge(src p1.Message)
func (*PacketPong) XXX_Size() int
func (*PacketPong) XXX_DiscardUnknown()
func (*PacketPong) Marshal() (dAtA []byte, err error)
func (*PacketPong) MarshalTo(dAtA []byte) (int, error)
func (*PacketPong) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PacketPong) Size() (n int)
func (*PacketPong) Unmarshal(dAtA []byte) error

type Packet_PacketMsg struct {
	PacketMsg *PacketMsg "protobuf:\"bytes,3,opt,name=packet_msg,json=packetMsg,proto3,oneof\" json:\"packet_msg,omitempty\""
}

func (*Packet_PacketMsg) isPacket_Sum()
func (*Packet_PacketMsg) MarshalTo(dAtA []byte) (int, error)
func (*Packet_PacketMsg) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Packet_PacketMsg) Size() (n int)

type Packet_PacketPing struct {
	PacketPing *PacketPing "protobuf:\"bytes,1,opt,name=packet_ping,json=packetPing,proto3,oneof\" json:\"packet_ping,omitempty\""
}

func (*Packet_PacketPing) isPacket_Sum()
func (*Packet_PacketPing) MarshalTo(dAtA []byte) (int, error)
func (*Packet_PacketPing) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Packet_PacketPing) Size() (n int)

type Packet_PacketPong struct {
	PacketPong *PacketPong "protobuf:\"bytes,2,opt,name=packet_pong,json=packetPong,proto3,oneof\" json:\"packet_pong,omitempty\""
}

func (*Packet_PacketPong) isPacket_Sum()
func (*Packet_PacketPong) MarshalTo(dAtA []byte) (int, error)
func (*Packet_PacketPong) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Packet_PacketPong) Size() (n int)

type PexAddrs struct {
	Addrs []NetAddress "protobuf:\"bytes,1,rep,name=addrs,proto3\" json:\"addrs\""
}

func (*PexAddrs) Wrap() p1.Message
func (*PexAddrs) Reset()
func (*PexAddrs) String() string
func (*PexAddrs) ProtoMessage()
func (*PexAddrs) Descriptor() ([]byte, []int)
func (*PexAddrs) XXX_Unmarshal(b []byte) error
func (*PexAddrs) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*PexAddrs) XXX_Merge(src p1.Message)
func (*PexAddrs) XXX_Size() int
func (*PexAddrs) XXX_DiscardUnknown()
func (*PexAddrs) GetAddrs() []NetAddress
func (*PexAddrs) Marshal() (dAtA []byte, err error)
func (*PexAddrs) MarshalTo(dAtA []byte) (int, error)
func (*PexAddrs) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PexAddrs) Size() (n int)
func (*PexAddrs) Unmarshal(dAtA []byte) error

type PexRequest struct{}

func (*PexRequest) Wrap() p1.Message
func (*PexRequest) Reset()
func (*PexRequest) String() string
func (*PexRequest) ProtoMessage()
func (*PexRequest) Descriptor() ([]byte, []int)
func (*PexRequest) XXX_Unmarshal(b []byte) error
func (*PexRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*PexRequest) XXX_Merge(src p1.Message)
func (*PexRequest) XXX_Size() int
func (*PexRequest) XXX_DiscardUnknown()
func (*PexRequest) Marshal() (dAtA []byte, err error)
func (*PexRequest) MarshalTo(dAtA []byte) (int, error)
func (*PexRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PexRequest) Size() (n int)
func (*PexRequest) Unmarshal(dAtA []byte) error

type ProtocolVersion struct {
	P2P   uint64 "protobuf:\"varint,1,opt,name=p2p,proto3\" json:\"p2p,omitempty\""
	Block uint64 "protobuf:\"varint,2,opt,name=block,proto3\" json:\"block,omitempty\""
	App   uint64 "protobuf:\"varint,3,opt,name=app,proto3\" json:\"app,omitempty\""
}

func (*ProtocolVersion) Reset()
func (*ProtocolVersion) String() string
func (*ProtocolVersion) ProtoMessage()
func (*ProtocolVersion) Descriptor() ([]byte, []int)
func (*ProtocolVersion) XXX_Unmarshal(b []byte) error
func (*ProtocolVersion) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ProtocolVersion) XXX_Merge(src p1.Message)
func (*ProtocolVersion) XXX_Size() int
func (*ProtocolVersion) XXX_DiscardUnknown()
func (*ProtocolVersion) GetP2P() uint64
func (*ProtocolVersion) GetBlock() uint64
func (*ProtocolVersion) GetApp() uint64
func (*ProtocolVersion) Marshal() (dAtA []byte, err error)
func (*ProtocolVersion) MarshalTo(dAtA []byte) (int, error)
func (*ProtocolVersion) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ProtocolVersion) Size() (n int)
func (*ProtocolVersion) Unmarshal(dAtA []byte) error

type isMessage_Sum interface {
	MarshalTo([]byte) (int, error)
	Size() int
	isMessage_Sum()
}
type isPacket_Sum interface {
	MarshalTo([]byte) (int, error)
	Size() int
	isPacket_Sum()
}
