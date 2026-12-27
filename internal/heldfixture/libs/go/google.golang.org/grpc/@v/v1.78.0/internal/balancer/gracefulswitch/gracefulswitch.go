// Declarations of google.golang.org/grpc/internal/balancer/gracefulswitch at v1.78.0 (declarations only, no body).

package gracefulswitch

import (
	p3 "encoding/json"
	p0 "google.golang.org/grpc/balancer"
	p4 "google.golang.org/grpc/resolver"
	p2 "google.golang.org/grpc/serviceconfig"
	p1 "sync"
)

type Balancer struct {
	bOpts            p0.BuildOptions
	cc               p0.ClientConn
	mu               p1.Mutex
	balancerCurrent  *balancerWrapper
	balancerPending  *balancerWrapper
	closed           bool
	currentMu        p1.Mutex
	activeGoroutines p1.WaitGroup
}

func (*Balancer) swap()
func (*Balancer) balancerCurrentOrPending(bw *balancerWrapper) bool
func (*Balancer) SwitchTo(builder p0.Builder) error
func (*Balancer) switchTo(builder p0.Builder) (*balancerWrapper, error)
func (*Balancer) latestBalancer() *balancerWrapper
func (*Balancer) UpdateClientConnState(state p0.ClientConnState) error
func (*Balancer) ResolverError(err error)
func (*Balancer) ExitIdle()
func (*Balancer) updateSubConnState(sc p0.SubConn, state p0.SubConnState, cb func(p0.SubConnState))
func (*Balancer) UpdateSubConnState(sc p0.SubConn, state p0.SubConnState)
func (*Balancer) Close()
func ChildName(l p2.LoadBalancingConfig) string
func NewBalancer(cc p0.ClientConn, opts p0.BuildOptions) *Balancer
func ParseConfig(cfg p3.RawMessage) (p2.LoadBalancingConfig, error)

type balancerWrapper struct {
	p0.ClientConn
	p0.Balancer
	gsb       *Balancer
	builder   p0.Builder
	lastState p0.State
	subconns  map[p0.SubConn]bool
}

func (*balancerWrapper) Close()
func (*balancerWrapper) UpdateState(state p0.State)
func (*balancerWrapper) NewSubConn(addrs []p4.Address, opts p0.NewSubConnOptions) (p0.SubConn, error)
func (*balancerWrapper) ResolveNow(opts p4.ResolveNowOptions)
func (*balancerWrapper) RemoveSubConn(sc p0.SubConn)
func (*balancerWrapper) UpdateAddresses(sc p0.SubConn, addrs []p4.Address)
