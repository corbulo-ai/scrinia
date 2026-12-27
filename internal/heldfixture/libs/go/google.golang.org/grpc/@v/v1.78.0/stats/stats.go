// Declarations of google.golang.org/grpc/stats at v1.78.0 (declarations only, no body).

package stats

import (
	p3 "context"
	p2 "google.golang.org/grpc/metadata"
	p1 "net"
	p0 "time"
)

type Begin struct {
	Client                    bool
	BeginTime                 p0.Time
	FailFast                  bool
	IsClientStream            bool
	IsServerStream            bool
	IsTransparentRetryAttempt bool
}

func (*Begin) IsClient() bool
func (*Begin) isRPCStats()

type ConnBegin struct{ Client bool }

func (*ConnBegin) IsClient() bool
func (*ConnBegin) isConnStats()

type ConnEnd struct{ Client bool }

func (*ConnEnd) IsClient() bool
func (*ConnEnd) isConnStats()

type ConnStats interface {
	IsClient() bool
	isConnStats()
}
type ConnTagInfo struct {
	RemoteAddr p1.Addr
	LocalAddr  p1.Addr
}
type DelayedPickComplete struct{}

func (*DelayedPickComplete) IsClient() bool
func (*DelayedPickComplete) isRPCStats()

type End struct {
	Client    bool
	BeginTime p0.Time
	EndTime   p0.Time
	Trailer   p2.MD
	Error     error
}

func (*End) IsClient() bool
func (*End) isRPCStats()

type Handler interface {
	HandleConn(p3.Context, ConnStats)
	HandleRPC(p3.Context, RPCStats)
	TagConn(p3.Context, *ConnTagInfo) p3.Context
	TagRPC(p3.Context, *RPCTagInfo) p3.Context
}
type InHeader struct {
	Client      bool
	WireLength  int
	Compression string
	Header      p2.MD
	FullMethod  string
	RemoteAddr  p1.Addr
	LocalAddr   p1.Addr
}

func (*InHeader) IsClient() bool
func (*InHeader) isRPCStats()

type InPayload struct {
	Client           bool
	Payload          any
	Length           int
	CompressedLength int
	WireLength       int
	RecvTime         p0.Time
}

func (*InPayload) IsClient() bool
func (*InPayload) isRPCStats()

type InTrailer struct {
	Client     bool
	WireLength int
	Trailer    p2.MD
}

func (*InTrailer) IsClient() bool
func (*InTrailer) isRPCStats()

type MetricSet struct{ metrics map[string]bool }

func (*MetricSet) Metrics() map[string]bool
func (*MetricSet) Add(metricNames ...string) *MetricSet
func (*MetricSet) Join(metrics *MetricSet) *MetricSet
func (*MetricSet) Remove(metricNames ...string) *MetricSet
func NewMetricSet(metricNames ...string) *MetricSet

type OutHeader struct {
	Client      bool
	Compression string
	Header      p2.MD
	FullMethod  string
	RemoteAddr  p1.Addr
	LocalAddr   p1.Addr
}

func (*OutHeader) IsClient() bool
func (*OutHeader) isRPCStats()

type OutPayload struct {
	Client           bool
	Payload          any
	Length           int
	CompressedLength int
	WireLength       int
	SentTime         p0.Time
}

func (*OutPayload) IsClient() bool
func (*OutPayload) isRPCStats()

type OutTrailer struct {
	Client     bool
	WireLength int
	Trailer    p2.MD
}

func (*OutTrailer) IsClient() bool
func (*OutTrailer) isRPCStats()

type PickerUpdated = DelayedPickComplete
type RPCStats interface {
	IsClient() bool
	isRPCStats()
}
type RPCTagInfo struct {
	FullMethodName      string
	FailFast            bool
	NameResolutionDelay bool
}

func SetTags(ctx p3.Context, b []byte) p3.Context
func SetTrace(ctx p3.Context, b []byte) p3.Context
func Tags(ctx p3.Context) []byte
func Trace(ctx p3.Context) []byte
