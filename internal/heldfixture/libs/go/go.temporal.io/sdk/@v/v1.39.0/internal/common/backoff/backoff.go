// Declarations of go.temporal.io/sdk/internal/common/backoff at v1.39.0 (declarations only, no body).

package backoff

import (
	p3 "context"
	p2 "go.temporal.io/sdk/internal/common/retry"
	p1 "sync"
	p0 "time"
)

type Clock interface{ Now() p0.Time }
type ConcurrentRetrier struct {
	p1.Mutex
	retrier                 Retrier
	secondaryRetrier        Retrier
	failureCount            int64
	includeSecondaryRetrier bool
}

func (*ConcurrentRetrier) Throttle(doneCh <-chan struct{})
func (*ConcurrentRetrier) GetElapsedTime() p0.Duration
func (*ConcurrentRetrier) throttleInternal(doneCh <-chan struct{}) p0.Duration
func (*ConcurrentRetrier) Succeeded()
func (*ConcurrentRetrier) Failed(includeSecondaryRetryPolicy bool)
func (*ConcurrentRetrier) SetSecondaryRetryPolicy(retryPolicy RetryPolicy)

type ExponentialRetryPolicy struct {
	initialInterval    p0.Duration
	backoffCoefficient float64
	maximumInterval    p0.Duration
	expirationInterval p0.Duration
	maximumAttempts    int
}

func (*ExponentialRetryPolicy) SetInitialInterval(initialInterval p0.Duration)
func (*ExponentialRetryPolicy) SetBackoffCoefficient(backoffCoefficient float64)
func (*ExponentialRetryPolicy) SetMaximumInterval(maximumInterval p0.Duration)
func (*ExponentialRetryPolicy) SetExpirationInterval(expirationInterval p0.Duration)
func (*ExponentialRetryPolicy) SetMaximumAttempts(maximumAttempts int)
func (*ExponentialRetryPolicy) ComputeNextDelay(elapsedTime p0.Duration, attempt int) p0.Duration
func (*ExponentialRetryPolicy) GrpcRetryConfig() *p2.GrpcRetryConfig
func IgnoreErrors(errorsToExclude []error) func(error) bool

type IsRetryable func(error) bool

func NewConcurrentRetrier(retryPolicy RetryPolicy) *ConcurrentRetrier
func NewExponentialRetryPolicy(initialInterval p0.Duration) *ExponentialRetryPolicy
func NewRetrier(policy RetryPolicy, clock Clock) Retrier

type Operation func() error
type Retrier interface {
	GetElapsedTime() p0.Duration
	NextBackOff() p0.Duration
	Reset()
}

func Retry(ctx p3.Context, operation Operation, policy RetryPolicy, isRetryable IsRetryable) error

type RetryPolicy interface {
	ComputeNextDelay(elapsedTime p0.Duration, attempt int) p0.Duration
	GrpcRetryConfig() *p2.GrpcRetryConfig
}

var SystemClock systemClock

type systemClock struct{}

func (systemClock) Now() p0.Time
