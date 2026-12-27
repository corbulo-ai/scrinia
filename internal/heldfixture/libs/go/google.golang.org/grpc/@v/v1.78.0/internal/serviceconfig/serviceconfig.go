// Declarations of google.golang.org/grpc/internal/serviceconfig at v1.78.0 (declarations only, no body).

package serviceconfig

import (
	p2 "google.golang.org/grpc/codes"
	p0 "google.golang.org/grpc/serviceconfig"
	p1 "time"
)

type BalancerConfig struct {
	Name   string
	Config p0.LoadBalancingConfig
}

func (*BalancerConfig) MarshalJSON() ([]byte, error)
func (*BalancerConfig) UnmarshalJSON(b []byte) error

type Duration int64

func (Duration) String() string
func (Duration) MarshalJSON() ([]byte, error)
func (*Duration) UnmarshalJSON(b []byte) error

type MethodConfig struct {
	WaitForReady *bool
	Timeout      *p1.Duration
	MaxReqSize   *int
	MaxRespSize  *int
	RetryPolicy  *RetryPolicy
}
type RetryPolicy struct {
	MaxAttempts          int
	InitialBackoff       p1.Duration
	MaxBackoff           p1.Duration
	BackoffMultiplier    float64
	RetryableStatusCodes map[p2.Code]bool
}
