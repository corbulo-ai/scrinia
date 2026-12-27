// Declarations of go.temporal.io/sdk/activity at v1.39.0 (declarations only, no body).

package activity

import (
	p1 "context"
	p0 "go.temporal.io/sdk/internal"
	p3 "go.temporal.io/sdk/internal/common/metrics"
	p2 "go.temporal.io/sdk/log"
)

type DynamicRegisterOptions = p0.DynamicRegisterActivityOptions

var ErrActivityPaused error
var ErrActivityReset error
var ErrResultPending error

func GetClient(ctx p1.Context) p0.Client
func GetHeartbeatDetails(ctx p1.Context, d ...interface{}) error
func GetInfo(ctx p1.Context) Info
func GetLogger(ctx p1.Context) p2.Logger
func GetMetricsHandler(ctx p1.Context) p3.Handler
func GetWorkerStopChannel(ctx p1.Context) <-chan struct{}
func HasHeartbeatDetails(ctx p1.Context) bool

type Info = p0.ActivityInfo

func IsActivity(ctx p1.Context) bool
func RecordHeartbeat(ctx p1.Context, details ...interface{})

type RegisterOptions = p0.RegisterActivityOptions
type Type = p0.ActivityType
