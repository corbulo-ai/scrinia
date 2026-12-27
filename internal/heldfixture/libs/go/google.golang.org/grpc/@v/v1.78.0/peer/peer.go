// Declarations of google.golang.org/grpc/peer at v1.78.0 (declarations only, no body).

package peer

import (
	p0 "context"
	p2 "google.golang.org/grpc/credentials"
	p1 "net"
)

func FromContext(ctx p0.Context) (p *Peer, ok bool)
func NewContext(ctx p0.Context, p *Peer) p0.Context

type Peer struct {
	Addr      p1.Addr
	LocalAddr p1.Addr
	AuthInfo  p2.AuthInfo
}

func (*Peer) String() string
