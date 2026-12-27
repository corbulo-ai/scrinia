// Declarations of google.golang.org/grpc/internal/resolver at v1.78.0 (declarations only, no body).

package resolver

import (
	p0 "context"
	p3 "google.golang.org/grpc/internal/serviceconfig"
	p1 "google.golang.org/grpc/metadata"
	p2 "google.golang.org/grpc/resolver"
	p4 "sync"
)

type ClientInterceptor interface {
	NewStream(ctx p0.Context, ri RPCInfo, done func(), newStream func(ctx p0.Context, done func()) (ClientStream, error)) (ClientStream, error)
}
type ClientStream interface {
	CloseSend() error
	Context() p0.Context
	Header() (p1.MD, error)
	RecvMsg(m any) error
	SendMsg(m any) error
	Trailer() p1.MD
}
type ConfigSelector interface {
	SelectConfig(RPCInfo) (*RPCConfig, error)
}

func GetConfigSelector(state p2.State) ConfigSelector

type RPCConfig struct {
	Context      p0.Context
	MethodConfig p3.MethodConfig
	OnCommitted  func()
	Interceptor  ClientInterceptor
}
type RPCInfo struct {
	Context p0.Context
	Method  string
}
type SafeConfigSelector struct {
	mu p4.RWMutex
	cs ConfigSelector
}

func (*SafeConfigSelector) UpdateConfigSelector(cs ConfigSelector)
func (*SafeConfigSelector) SelectConfig(r RPCInfo) (*RPCConfig, error)

type ServerInterceptor interface{ AllowRPC(ctx p0.Context) error }

func SetConfigSelector(state p2.State, cs ConfigSelector) p2.State
