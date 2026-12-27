// Declarations of google.golang.org/grpc/internal/stats at v1.78.0 (declarations only, no body).

package stats

import (
	p0 "context"
	p1 "google.golang.org/grpc/experimental/stats"
	p2 "google.golang.org/grpc/stats"
)

func GetLabels(ctx p0.Context) *Labels

type Labels struct{ TelemetryLabels map[string]string }
type MetricsRecorderList struct{ metricsRecorders []p1.MetricsRecorder }

func (*MetricsRecorderList) RecordInt64Count(handle *p1.Int64CountHandle, incr int64, labels ...string)
func (*MetricsRecorderList) RecordInt64UpDownCount(handle *p1.Int64UpDownCountHandle, incr int64, labels ...string)
func (*MetricsRecorderList) RecordFloat64Count(handle *p1.Float64CountHandle, incr float64, labels ...string)
func (*MetricsRecorderList) RecordInt64Histo(handle *p1.Int64HistoHandle, incr int64, labels ...string)
func (*MetricsRecorderList) RecordFloat64Histo(handle *p1.Float64HistoHandle, incr float64, labels ...string)
func (*MetricsRecorderList) RecordInt64Gauge(handle *p1.Int64GaugeHandle, incr int64, labels ...string)
func NewCombinedHandler(handlers ...p2.Handler) p2.Handler
func NewMetricsRecorderList(shs []p2.Handler) *MetricsRecorderList
func SetLabels(ctx p0.Context, labels *Labels) p0.Context
