// Declarations of github.com/cometbft/cometbft/libs/flowrate at v0.38.23 (declarations only, no body).

package flowrate

import (
	p0 "github.com/cometbft/cometbft/libs/sync"
	p2 "io"
	p1 "time"
)

var ErrLimit error

type Limiter interface {
	Done() int64
	SetBlocking(new bool) (old bool)
	SetLimit(new int64) (old int64)
	SetTransferSize(bytes int64)
	Status() Status
}
type Monitor struct {
	mu      p0.Mutex
	active  bool
	start   p1.Duration
	bytes   int64
	samples int64
	rSample float64
	rEMA    float64
	rPeak   float64
	rWindow float64
	sBytes  int64
	sLast   p1.Duration
	sRate   p1.Duration
	tBytes  int64
	tLast   p1.Duration
}

func (*Monitor) Update(n int) int
func (*Monitor) SetREMA(rEMA float64)
func (*Monitor) IO(n int, err error) (int, error)
func (*Monitor) Done() int64
func (*Monitor) Status() Status
func (*Monitor) Limit(want int, rate int64, block bool) (n int)
func (*Monitor) SetTransferSize(bytes int64)
func (*Monitor) update(n int) (now p1.Duration)
func (*Monitor) reset(sampleTime p1.Duration)
func (*Monitor) waitNextSample(now p1.Duration) p1.Duration
func New(sampleRate p1.Duration, windowSize p1.Duration) *Monitor
func NewReader(r p2.Reader, limit int64) *Reader
func NewWriter(w p2.Writer, limit int64) *Writer

type Percent uint32

func (Percent) Float() float64
func (Percent) String() string

type Reader struct {
	p2.Reader
	*Monitor
	limit int64
	block bool
}

func (*Reader) Read(p []byte) (n int, err error)
func (*Reader) SetLimit(new int64) (old int64)
func (*Reader) SetBlocking(new bool) (old bool)
func (*Reader) Close() error

type Status struct {
	Start    p1.Time
	Bytes    int64
	Samples  int64
	InstRate int64
	CurRate  int64
	AvgRate  int64
	PeakRate int64
	BytesRem int64
	Duration p1.Duration
	Idle     p1.Duration
	TimeRem  p1.Duration
	Progress Percent
	Active   bool
}
type Writer struct {
	p2.Writer
	*Monitor
	limit int64
	block bool
}

func (*Writer) Write(p []byte) (n int, err error)
func (*Writer) SetLimit(new int64) (old int64)
func (*Writer) SetBlocking(new bool) (old bool)
func (*Writer) Close() error
