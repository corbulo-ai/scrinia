// Declarations of google.golang.org/grpc/balancer at v1.78.0 (declarations only, no body).

package balancer

import (
	p1 "context"
	p8 "encoding/json"
	p3 "google.golang.org/grpc/channelz"
	p9 "google.golang.org/grpc/connectivity"
	p0 "google.golang.org/grpc/credentials"
	p5 "google.golang.org/grpc/experimental/stats"
	p6 "google.golang.org/grpc/internal"
	p10 "google.golang.org/grpc/metadata"
	p4 "google.golang.org/grpc/resolver"
	p7 "google.golang.org/grpc/serviceconfig"
	p2 "net"
)

type Balancer interface {
	Close()
	ExitIdle()
	ResolverError(error)
	UpdateClientConnState(ClientConnState) error
	UpdateSubConnState(SubConn, SubConnState)
}
type BuildOptions struct {
	DialCreds       p0.TransportCredentials
	CredsBundle     p0.Bundle
	Dialer          func(p1.Context, string) (p2.Conn, error)
	Authority       string
	ChannelzParent  p3.Identifier
	CustomUserAgent string
	Target          p4.Target
}
type Builder interface {
	Build(cc ClientConn, opts BuildOptions) Balancer
	Name() string
}
type ClientConn interface {
	MetricsRecorder() p5.MetricsRecorder
	NewSubConn([]p4.Address, NewSubConnOptions) (SubConn, error)
	RemoveSubConn(SubConn)
	ResolveNow(p4.ResolveNowOptions)
	Target() string
	UpdateAddresses(SubConn, []p4.Address)
	UpdateState(State)
	p6.EnforceClientConnEmbedding
}
type ClientConnState struct {
	ResolverState  p4.State
	BalancerConfig p7.LoadBalancingConfig
}
type ConfigParser interface {
	ParseConfig(LoadBalancingConfigJSON p8.RawMessage) (p7.LoadBalancingConfig, error)
}
type ConnectivityStateEvaluator struct {
	numReady            uint64
	numConnecting       uint64
	numTransientFailure uint64
	numIdle             uint64
}

func (*ConnectivityStateEvaluator) RecordTransition(oldState p9.State, newState p9.State) p9.State
func (*ConnectivityStateEvaluator) CurrentState() p9.State

type DoneInfo struct {
	Err           error
	Trailer       p10.MD
	BytesSent     bool
	BytesReceived bool
	ServerLoad    any
}

var ErrBadResolverState error
var ErrNoSubConnAvailable error
var ErrTransientFailure error

type ExitIdler interface{ ExitIdle() }

func Get(name string) Builder

type NewSubConnOptions struct {
	CredsBundle        p0.Bundle
	HealthCheckEnabled bool
	StateListener      func(SubConnState)
}
type PickInfo struct {
	FullMethodName string
	Ctx            p1.Context
}
type PickResult struct {
	SubConn  SubConn
	Done     func(DoneInfo)
	Metadata p10.MD
}
type Picker interface {
	Pick(info PickInfo) (PickResult, error)
}
type Producer interface{}
type ProducerBuilder interface {
	Build(grpcClientConnInterface any) (p Producer, close func())
}

func Register(b Builder)

type State struct {
	ConnectivityState p9.State
	Picker            Picker
}
type SubConn interface {
	Connect()
	GetOrBuildProducer(ProducerBuilder) (p Producer, close func())
	RegisterHealthListener(func(SubConnState))
	Shutdown()
	UpdateAddresses([]p4.Address)
	p6.EnforceSubConnEmbedding
}
type SubConnState struct {
	ConnectivityState p9.State
	ConnectionError   error
	connectedAddress  p4.Address
}

func TransientFailureError(e error) error
