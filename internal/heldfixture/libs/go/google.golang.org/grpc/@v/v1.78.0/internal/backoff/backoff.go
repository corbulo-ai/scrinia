// Declarations of google.golang.org/grpc/internal/backoff at v1.78.0 (declarations only, no body).

package backoff

import (
	p2 "context"
	p0 "google.golang.org/grpc/backoff"
	p1 "time"
)

var DefaultExponential Exponential
var ErrResetBackoff error

type Exponential struct{ Config p0.Config }

func (Exponential) Backoff(retries int) p1.Duration
func RunF(ctx p2.Context, f func() error, backoff func(int) p1.Duration)

type Strategy interface{ Backoff(retries int) p1.Duration }
