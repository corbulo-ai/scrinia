// Declarations of go.temporal.io/sdk/internal/common/retry at v1.39.0 (declarations only, no body).

package retry

import (
	p2 "context"
	p3 "google.golang.org/grpc"
	p1 "google.golang.org/grpc/status"
	p4 "sync/atomic"
	p0 "time"
)

var ConfigKey contextKey

const DefaultBackoffCoefficient = 0x.8p+2
const DefaultExpirationInterval p0.Duration = 60000000000
const DefaultJitter = 0x.cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccdp-2
const DefaultMaximumAttempts = 0
const DefaultMaximumInterval p0.Duration = 10000000000

type GrpcMessageTooLargeError struct {
	err    error
	status *p1.Status
}

func (*GrpcMessageTooLargeError) Error() string
func (*GrpcMessageTooLargeError) Unwrap() error
func (*GrpcMessageTooLargeError) GRPCStatus() *p1.Status
func GrpcMessageTooLargeErrorInterceptor(ctx p2.Context, method string, req interface{}, reply interface{}, cc *p3.ClientConn, invoker p3.UnaryInvoker, opts ...p3.CallOption) error

type GrpcRetryConfig struct {
	initialInterval    p0.Duration
	backoffCoefficient float64
	maximumInterval    p0.Duration
	expirationInterval p0.Duration
	jitter             float64
	maximumAttempts    int
}

func (*GrpcRetryConfig) SetBackoffCoefficient(backoffCoefficient float64)
func (*GrpcRetryConfig) SetMaximumInterval(maximumInterval p0.Duration)
func (*GrpcRetryConfig) SetExpirationInterval(expirationInterval p0.Duration)
func (*GrpcRetryConfig) SetJitter(jitter float64)
func (*GrpcRetryConfig) SetMaximumAttempts(maximumAttempts int)
func IsRetryable(err error, excludeInternalFromRetry *p4.Bool) bool
func NewGrpcRetryConfig(initialInterval p0.Duration) *GrpcRetryConfig
func NewRetryOptionsInterceptor(excludeInternal *p4.Bool) p3.UnaryClientInterceptor

const UnlimitedInterval = 0
const UnlimitedMaximumAttempts = 0

type contextKey struct{}

func (contextKey) String() string
