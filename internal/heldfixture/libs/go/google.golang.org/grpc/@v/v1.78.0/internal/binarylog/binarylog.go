// Declarations of google.golang.org/grpc/internal/binarylog at v1.78.0 (declarations only, no body).

package binarylog

import (
	p4 "context"
	p1 "google.golang.org/grpc/binarylog/grpc_binarylog_v1"
	p2 "google.golang.org/grpc/metadata"
	p5 "io"
	p0 "net"
	p3 "time"
)

var AddrToProto func(addr p0.Addr) *p1.Address
var AllLogger Logger

type Cancel struct{ OnClientSide bool }

func (*Cancel) toProto() *p1.GrpcLogEntry

type ClientHalfClose struct{ OnClientSide bool }

func (*ClientHalfClose) toProto() *p1.GrpcLogEntry

type ClientHeader struct {
	OnClientSide bool
	Header       p2.MD
	MethodName   string
	Authority    string
	Timeout      p3.Duration
	PeerAddr     p0.Addr
}

func (*ClientHeader) toProto() *p1.GrpcLogEntry

type ClientMessage struct {
	OnClientSide bool
	Message      any
}

func (*ClientMessage) toProto() *p1.GrpcLogEntry

var DefaultSink Sink

func GetLogger() Logger
func GetMethodLogger(methodName string) MethodLogger

type LogEntryConfig interface{ toProto() *p1.GrpcLogEntry }
type Logger interface {
	GetMethodLogger(methodName string) MethodLogger
}
type LoggerConfig struct {
	All       *MethodLoggerConfig
	Services  map[string]*MethodLoggerConfig
	Methods   map[string]*MethodLoggerConfig
	Blacklist map[string]struct{}
}

var MdToMetadataProto func(md p2.MD) *p1.Metadata

type MethodLogger interface {
	Log(p4.Context, LogEntryConfig)
}
type MethodLoggerConfig struct {
	Header  uint64
	Message uint64
}

func NewBufferedSink(o p5.WriteCloser) Sink
func NewLoggerFromConfig(config LoggerConfig) Logger
func NewLoggerFromConfigString(s string) Logger
func NewTruncatingMethodLogger(h uint64, m uint64) *TruncatingMethodLogger

type ServerHeader struct {
	OnClientSide bool
	Header       p2.MD
	PeerAddr     p0.Addr
}

func (*ServerHeader) toProto() *p1.GrpcLogEntry

type ServerMessage struct {
	OnClientSide bool
	Message      any
}

func (*ServerMessage) toProto() *p1.GrpcLogEntry

type ServerTrailer struct {
	OnClientSide bool
	Trailer      p2.MD
	Err          error
	PeerAddr     p0.Addr
}

func (*ServerTrailer) toProto() *p1.GrpcLogEntry
func SetLogger(l Logger)

type Sink interface {
	Close() error
	Write(*p1.GrpcLogEntry) error
}
type TruncatingMethodLogger struct {
	headerMaxLen    uint64
	messageMaxLen   uint64
	callID          uint64
	idWithinCallGen *callIDGenerator
	sink            Sink
}

func (*TruncatingMethodLogger) Build(c LogEntryConfig) *p1.GrpcLogEntry
func (*TruncatingMethodLogger) Log(_ p4.Context, c LogEntryConfig)
func (*TruncatingMethodLogger) truncateMetadata(mdPb *p1.Metadata) (truncated bool)
func (*TruncatingMethodLogger) truncateMessage(msgPb *p1.Message) (truncated bool)

type callIDGenerator struct{ id uint64 }

func (*callIDGenerator) next() uint64
func (*callIDGenerator) reset()
