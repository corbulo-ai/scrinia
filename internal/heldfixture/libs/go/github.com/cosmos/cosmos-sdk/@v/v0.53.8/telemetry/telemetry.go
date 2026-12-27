// Declarations of github.com/cosmos/cosmos-sdk/telemetry at v0.53.8 (declarations only, no body).

package telemetry

import (
	p1 "github.com/hashicorp/go-metrics"
	p0 "net/http"
	p2 "time"
)

type Config struct {
	ServiceName             string     "mapstructure:\"service-name\""
	Enabled                 bool       "mapstructure:\"enabled\""
	EnableHostname          bool       "mapstructure:\"enable-hostname\""
	EnableHostnameLabel     bool       "mapstructure:\"enable-hostname-label\""
	EnableServiceLabel      bool       "mapstructure:\"enable-service-label\""
	PrometheusRetentionTime int64      "mapstructure:\"prometheus-retention-time\""
	GlobalLabels            [][]string "mapstructure:\"global-labels\""
	MetricsSink             string     "mapstructure:\"metrics-sink\" default:\"mem\""
	StatsdAddr              string     "mapstructure:\"statsd-addr\""
	DatadogHostname         string     "mapstructure:\"datadog-hostname\""
}

const ContentTypeText = "text/plain; version=0.0.4; charset=utf-8"

type DisplayableSink interface {
	DisplayMetrics(resp p0.ResponseWriter, req *p0.Request) (any, error)
}

func EnableTelemetry()

const FormatDefault = ""
const FormatPrometheus = "prometheus"
const FormatText = "text"

type GatherResponse struct {
	Metrics     []byte
	ContentType string
}

func IncrCounter(val float32, keys ...string)
func IncrCounterWithLabels(keys []string, val float32, labels []p1.Label)
func IsTelemetryEnabled() bool
func MeasureSince(start p2.Time, keys ...string)

const MetricKeyBeginBlocker = "begin_blocker"
const MetricKeyEndBlocker = "end_blocker"
const MetricKeyPreBlocker = "pre_blocker"
const MetricLabelNameModule = "module"
const MetricSinkDogsStatsd = "dogstatsd"
const MetricSinkInMem = "mem"
const MetricSinkStatsd = "statsd"

type Metrics struct {
	sink              p1.MetricSink
	prometheusEnabled bool
}

func (*Metrics) Gather(format string) (GatherResponse, error)
func (*Metrics) gatherPrometheus() (GatherResponse, error)
func (*Metrics) gatherGeneric() (GatherResponse, error)
func ModuleMeasureSince(module string, start p2.Time, keys ...string)
func ModuleSetGauge(module string, val float32, keys ...string)
func New(cfg Config) (_ *Metrics, rerr error)
func NewLabel(name string, value string) p1.Label
func Now() p2.Time
func SetGauge(val float32, keys ...string)
func SetGaugeWithLabels(keys []string, val float32, labels []p1.Label)
