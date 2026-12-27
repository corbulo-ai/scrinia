// Declarations of google.golang.org/grpc/keepalive at v1.78.0 (declarations only, no body).

package keepalive

import (
	p0 "time"
)

type ClientParameters struct {
	Time                p0.Duration
	Timeout             p0.Duration
	PermitWithoutStream bool
}
type EnforcementPolicy struct {
	MinTime             p0.Duration
	PermitWithoutStream bool
}
type ServerParameters struct {
	MaxConnectionIdle     p0.Duration
	MaxConnectionAge      p0.Duration
	MaxConnectionAgeGrace p0.Duration
	Time                  p0.Duration
	Timeout               p0.Duration
}
