// Declarations of google.golang.org/grpc/backoff at v1.78.0 (declarations only, no body).

package backoff

import (
	p0 "time"
)

type Config struct {
	BaseDelay  p0.Duration
	Multiplier float64
	Jitter     float64
	MaxDelay   p0.Duration
}

var DefaultConfig Config
