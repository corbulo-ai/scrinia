// Declarations of google.golang.org/grpc/experimental/stats at v1.78.0 (declarations only, no body).

package stats

import (
	p0 "google.golang.org/grpc/stats"
)

type AsyncMetric interface {
	Descriptor() *MetricDescriptor
	isAsync()
}
type AsyncMetricsRecorder interface {
	RecordInt64AsyncGauge(handle *Int64AsyncGaugeHandle, incr int64, labels ...string)
}

var DefaultMetrics *p0.MetricSet

func DescriptorForMetric(metricName string) *MetricDescriptor

type Float64CountHandle struct {
	Name           string
	Description    string
	Unit           string
	Labels         []string
	OptionalLabels []string
	Default        bool
	Type           MetricType
	Bounds         []float64
}

func (*Float64CountHandle) Descriptor() *MetricDescriptor
func (*Float64CountHandle) Record(recorder MetricsRecorder, incr float64, labels ...string)

type Float64HistoHandle struct {
	Name           string
	Description    string
	Unit           string
	Labels         []string
	OptionalLabels []string
	Default        bool
	Type           MetricType
	Bounds         []float64
}

func (*Float64HistoHandle) Descriptor() *MetricDescriptor
func (*Float64HistoHandle) Record(recorder MetricsRecorder, incr float64, labels ...string)

type Int64AsyncGaugeHandle struct {
	Name           string
	Description    string
	Unit           string
	Labels         []string
	OptionalLabels []string
	Default        bool
	Type           MetricType
	Bounds         []float64
}

func (*Int64AsyncGaugeHandle) isAsync()
func (*Int64AsyncGaugeHandle) Descriptor() *MetricDescriptor
func (*Int64AsyncGaugeHandle) Record(recorder AsyncMetricsRecorder, value int64, labels ...string)

type Int64CountHandle struct {
	Name           string
	Description    string
	Unit           string
	Labels         []string
	OptionalLabels []string
	Default        bool
	Type           MetricType
	Bounds         []float64
}

func (*Int64CountHandle) Descriptor() *MetricDescriptor
func (*Int64CountHandle) Record(recorder MetricsRecorder, incr int64, labels ...string)

type Int64GaugeHandle struct {
	Name           string
	Description    string
	Unit           string
	Labels         []string
	OptionalLabels []string
	Default        bool
	Type           MetricType
	Bounds         []float64
}

func (*Int64GaugeHandle) Descriptor() *MetricDescriptor
func (*Int64GaugeHandle) Record(recorder MetricsRecorder, incr int64, labels ...string)

type Int64HistoHandle struct {
	Name           string
	Description    string
	Unit           string
	Labels         []string
	OptionalLabels []string
	Default        bool
	Type           MetricType
	Bounds         []float64
}

func (*Int64HistoHandle) Descriptor() *MetricDescriptor
func (*Int64HistoHandle) Record(recorder MetricsRecorder, incr int64, labels ...string)

type Int64UpDownCountHandle struct {
	Name           string
	Description    string
	Unit           string
	Labels         []string
	OptionalLabels []string
	Default        bool
	Type           MetricType
	Bounds         []float64
}

func (*Int64UpDownCountHandle) Descriptor() *MetricDescriptor
func (*Int64UpDownCountHandle) Record(recorder MetricsRecorder, v int64, labels ...string)

type Metric = string
type MetricDescriptor struct {
	Name           string
	Description    string
	Unit           string
	Labels         []string
	OptionalLabels []string
	Default        bool
	Type           MetricType
	Bounds         []float64
}
type MetricType int

const MetricTypeFloatCount MetricType = 1
const MetricTypeFloatHisto MetricType = 3
const MetricTypeIntAsyncGauge MetricType = 6
const MetricTypeIntCount MetricType = 0
const MetricTypeIntGauge MetricType = 4
const MetricTypeIntHisto MetricType = 2
const MetricTypeIntUpDownCount MetricType = 5

type Metrics = p0.MetricSet
type MetricsRecorder interface {
	RecordFloat64Count(handle *Float64CountHandle, incr float64, labels ...string)
	RecordFloat64Histo(handle *Float64HistoHandle, incr float64, labels ...string)
	RecordInt64Count(handle *Int64CountHandle, incr int64, labels ...string)
	RecordInt64Gauge(handle *Int64GaugeHandle, incr int64, labels ...string)
	RecordInt64Histo(handle *Int64HistoHandle, incr int64, labels ...string)
	RecordInt64UpDownCount(handle *Int64UpDownCountHandle, incr int64, labels ...string)
}

func NewMetrics(metrics ...Metric) *Metrics
func RegisterFloat64Count(descriptor MetricDescriptor) *Float64CountHandle
func RegisterFloat64Histo(descriptor MetricDescriptor) *Float64HistoHandle
func RegisterInt64AsyncGauge(descriptor MetricDescriptor) *Int64AsyncGaugeHandle
func RegisterInt64Count(descriptor MetricDescriptor) *Int64CountHandle
func RegisterInt64Gauge(descriptor MetricDescriptor) *Int64GaugeHandle
func RegisterInt64Histo(descriptor MetricDescriptor) *Int64HistoHandle
func RegisterInt64UpDownCount(descriptor MetricDescriptor) *Int64UpDownCountHandle
