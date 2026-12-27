// Declarations of google.golang.org/grpc/internal/transport at v1.78.0 (declarations only, no body).

package transport

import (
	p21 "bytes"
	p5 "context"
	p18 "golang.org/x/net/http2"
	p19 "golang.org/x/net/http2/hpack"
	p11 "google.golang.org/grpc/codes"
	p0 "google.golang.org/grpc/credentials"
	p10 "google.golang.org/grpc/internal/channelz"
	p20 "google.golang.org/grpc/internal/grpclog"
	p8 "google.golang.org/grpc/keepalive"
	p4 "google.golang.org/grpc/mem"
	p1 "google.golang.org/grpc/metadata"
	p6 "google.golang.org/grpc/peer"
	p12 "google.golang.org/grpc/resolver"
	p9 "google.golang.org/grpc/stats"
	p2 "google.golang.org/grpc/status"
	p15 "google.golang.org/grpc/tap"
	p17 "io"
	p7 "net"
	p13 "net/http"
	p16 "sync"
	p3 "sync/atomic"
	p14 "time"
)

type CallHdr struct {
	Host                string
	Method              string
	SendCompress        string
	AcceptedCompressors *string
	Creds               p0.PerRPCCredentials
	ContentSubtype      string
	PreviousAttempts    int
	DoneFunc            func()
	Authority           string
}
type ClientStream struct {
	Stream
	ct               *http2Client
	done             chan struct{}
	doneFunc         func()
	headerChan       chan struct{}
	header           p1.MD
	status           *p2.Status
	headerValid      bool
	noHeaders        bool
	headerChanClosed uint32
	bytesReceived    p3.Bool
	unprocessed      p3.Bool
}

func (*ClientStream) Read(n int) (p4.BufferSlice, error)
func (*ClientStream) Close(err error)
func (*ClientStream) Write(hdr []byte, data p4.BufferSlice, opts *WriteOptions) error
func (*ClientStream) BytesReceived() bool
func (*ClientStream) Unprocessed() bool
func (*ClientStream) waitOnHeader()
func (*ClientStream) RecvCompress() string
func (*ClientStream) Done() <-chan struct{}
func (*ClientStream) Header() (p1.MD, error)
func (*ClientStream) TrailersOnly() bool
func (*ClientStream) Status() *p2.Status
func (*ClientStream) requestRead(n int)
func (*ClientStream) updateWindow(n int)

type ClientTransport interface {
	Close(err error)
	Error() <-chan struct{}
	GetGoAwayReason() (GoAwayReason, string)
	GoAway() <-chan struct{}
	GracefulClose()
	NewStream(ctx p5.Context, callHdr *CallHdr) (*ClientStream, error)
	Peer() *p6.Peer
}
type ConnectOptions struct {
	UserAgent              string
	Dialer                 func(p5.Context, string) (p7.Conn, error)
	FailOnNonTempDialError bool
	PerRPCCredentials      []p0.PerRPCCredentials
	TransportCredentials   p0.TransportCredentials
	CredsBundle            p0.Bundle
	KeepaliveParams        p8.ClientParameters
	StatsHandlers          []p9.Handler
	InitialWindowSize      int32
	InitialConnWindowSize  int32
	WriteBufferSize        int
	ReadBufferSize         int
	SharedWriteBuffer      bool
	ChannelzParent         *p10.SubChannel
	MaxHeaderListSize      *uint32
	BufferPool             p4.BufferPool
	StaticWindowSize       bool
}
type ConnectionError struct {
	Desc string
	temp bool
	err  error
}

func (ConnectionError) Error() string
func (ConnectionError) Temporary() bool
func (ConnectionError) Origin() error
func (ConnectionError) Unwrap() error
func ContextErr(err error) error

var ErrConnClosing ConnectionError
var ErrHeaderListSizeLimitViolation error
var ErrIllegalHeaderWrite error

func GetConnection(ctx p5.Context) p7.Conn

const GoAwayInvalid GoAwayReason = 0
const GoAwayNoReason GoAwayReason = 1

type GoAwayReason uint8

const GoAwayTooManyPings GoAwayReason = 2

var HTTPStatusConvTab map[int]p11.Code
var MaxStreamID uint32

func NewHTTP2Client(connectCtx p5.Context, ctx p5.Context, addr p12.Address, opts ConnectOptions, onClose func(GoAwayReason)) (_ ClientTransport, err error)
func NewServerHandlerTransport(w p13.ResponseWriter, r *p13.Request, stats p9.Handler, bufferPool p4.BufferPool) (ServerTransport, error)
func NewServerTransport(conn p7.Conn, config *ServerConfig) (_ ServerTransport, err error)

type NewStreamError struct {
	Err                   error
	AllowTransparentRetry bool
}

func (NewStreamError) Error() string
func ParseDialTarget(target string) (string, string)

type ServerConfig struct {
	MaxStreams            uint32
	ConnectionTimeout     p14.Duration
	Credentials           p0.TransportCredentials
	InTapHandle           p15.ServerInHandle
	StatsHandler          p9.Handler
	KeepaliveParams       p8.ServerParameters
	KeepalivePolicy       p8.EnforcementPolicy
	InitialWindowSize     int32
	InitialConnWindowSize int32
	WriteBufferSize       int
	ReadBufferSize        int
	SharedWriteBuffer     bool
	ChannelzParent        *p10.Server
	MaxHeaderListSize     *uint32
	HeaderTableSize       *uint32
	BufferPool            p4.BufferPool
	StaticWindowSize      bool
}
type ServerStream struct {
	Stream
	st                          internalServerTransport
	ctxDone                     <-chan struct{}
	cancel                      func()
	clientAdvertisedCompressors string
	hdrMu                       p16.Mutex
	header                      p1.MD
	headerSent                  p3.Bool
	headerWireLength            int
}

func (*ServerStream) Read(n int) (p4.BufferSlice, error)
func (*ServerStream) SendHeader(md p1.MD) error
func (*ServerStream) Write(hdr []byte, data p4.BufferSlice, opts *WriteOptions) error
func (*ServerStream) WriteStatus(st *p2.Status) error
func (*ServerStream) isHeaderSent() bool
func (*ServerStream) updateHeaderSent() bool
func (*ServerStream) RecvCompress() string
func (*ServerStream) SendCompress() string
func (*ServerStream) ContentSubtype() string
func (*ServerStream) SetSendCompress(name string) error
func (*ServerStream) SetContext(ctx p5.Context)
func (*ServerStream) ClientAdvertisedCompressors() []string
func (*ServerStream) Header() (p1.MD, error)
func (*ServerStream) HeaderWireLength() int
func (*ServerStream) SetHeader(md p1.MD) error
func (*ServerStream) SetTrailer(md p1.MD) error
func (*ServerStream) requestRead(n int)
func (*ServerStream) updateWindow(n int)

type ServerTransport interface {
	Close(err error)
	Drain(debugData string)
	HandleStreams(p5.Context, func(*ServerStream))
	Peer() *p6.Peer
}

func SetConnection(ctx p5.Context, conn p7.Conn) p5.Context

type Stream struct {
	ctx            p5.Context
	method         string
	recvCompress   string
	sendCompress   string
	readRequester  readRequester
	contentSubtype string
	trailer        p1.MD
	state          streamState
	id             uint32
	buf            recvBuffer
	trReader       transportReader
	fc             inFlow
	wq             writeQuota
}

func (*Stream) swapState(st streamState) streamState
func (*Stream) compareAndSwapState(oldState streamState, newState streamState) bool
func (*Stream) getState() streamState
func (*Stream) Trailer() p1.MD
func (*Stream) Context() p5.Context
func (*Stream) Method() string
func (*Stream) write(m recvMsg)
func (*Stream) ReadMessageHeader(header []byte) (err error)
func (*Stream) read(n int) (data p4.BufferSlice, err error)
func (*Stream) GoString() string

type WriteOptions struct{ Last bool }
type bdpEstimator struct {
	sentAt            p14.Time
	mu                p16.Mutex
	bdp               uint32
	sample            uint32
	bwMax             float64
	isSent            bool
	updateFlowControl func(n uint32)
	sampleCount       uint64
	rtt               float64
}

func (*bdpEstimator) timesnap(d [8]byte)
func (*bdpEstimator) add(n uint32) bool
func (*bdpEstimator) calculate(d [8]byte)

type bufWriter struct {
	pool      *p16.Pool
	buf       []byte
	offset    int
	batchSize int
	conn      p17.Writer
	err       error
}

func (*bufWriter) Write(b []byte) (int, error)
func (*bufWriter) Flush() error
func (*bufWriter) flushKeepBuffer() error

type cbItem interface{ isTransportResponseFrame() bool }
type cleanupStream struct {
	streamID uint32
	rst      bool
	rstCode  p18.ErrCode
	onWrite  func()
}

func (*cleanupStream) isTransportResponseFrame() bool

type controlBuffer struct {
	wakeupCh                chan struct{}
	done                    <-chan struct{}
	mu                      p16.Mutex
	consumerWaiting         bool
	closed                  bool
	list                    *itemList
	transportResponseFrames int
	trfChan                 p3.Pointer[chan struct{}]
}

func (*controlBuffer) throttle()
func (*controlBuffer) put(it cbItem) error
func (*controlBuffer) executeAndPut(f func() bool, it cbItem) (bool, error)
func (*controlBuffer) get(block bool) (any, error)
func (*controlBuffer) getOnceLocked() (any, error)
func (*controlBuffer) finish()

type dataFrame struct {
	streamID    uint32
	endStream   bool
	h           []byte
	data        p4.BufferSlice
	processing  bool
	onEachWrite func()
}

func (*dataFrame) isTransportResponseFrame() bool

type earlyAbortStream struct {
	httpStatus     uint32
	streamID       uint32
	contentSubtype string
	status         *p2.Status
	rst            bool
}

func (*earlyAbortStream) isTransportResponseFrame() bool

type framer struct {
	writer    *bufWriter
	fr        *p18.Framer
	headerBuf []byte
	reader    p17.Reader
	dataFrame parsedDataFrame
	pool      p4.BufferPool
	errDetail error
}

func (*framer) writeData(streamID uint32, endStream bool, data [][]byte) error
func (*framer) readFrame() (any, error)
func (*framer) errorDetail() error
func (*framer) readDataFrame(fh p18.FrameHeader) (err error)

type goAway struct {
	code      p18.ErrCode
	debugData []byte
	headsUp   bool
	closeConn error
}

func (*goAway) isTransportResponseFrame() bool

type headerFrame struct {
	streamID   uint32
	hf         []p19.HeaderField
	endStream  bool
	initStream func(uint32) error
	onWrite    func()
	wq         *writeQuota
	cleanup    *cleanupStream
	onOrphaned func(error)
}

func (*headerFrame) isTransportResponseFrame() bool

type http2Client struct {
	lastRead              int64
	ctx                   p5.Context
	cancel                p5.CancelFunc
	ctxDone               <-chan struct{}
	userAgent             string
	address               p12.Address
	md                    p1.MD
	conn                  p7.Conn
	loopy                 *loopyWriter
	remoteAddr            p7.Addr
	localAddr             p7.Addr
	authInfo              p0.AuthInfo
	readerDone            chan struct{}
	writerDone            chan struct{}
	goAway                chan struct{}
	keepaliveDone         chan struct{}
	framer                *framer
	controlBuf            *controlBuffer
	fc                    *trInFlow
	scheme                string
	isSecure              bool
	perRPCCreds           []p0.PerRPCCredentials
	kp                    p8.ClientParameters
	keepaliveEnabled      bool
	statsHandler          p9.Handler
	initialWindowSize     int32
	maxSendHeaderListSize *uint32
	bdpEst                *bdpEstimator
	maxConcurrentStreams  uint32
	streamQuota           int64
	streamsQuotaAvailable chan struct{}
	waitingStreams        uint32
	registeredCompressors string
	mu                    p16.Mutex
	nextID                uint32
	state                 transportState
	activeStreams         map[uint32]*ClientStream
	prevGoAwayID          uint32
	goAwayReason          GoAwayReason
	goAwayDebugMessage    string
	kpDormancyCond        *p16.Cond
	kpDormant             bool
	channelz              *p10.Socket
	onClose               func(GoAwayReason)
	bufferPool            p4.BufferPool
	connectionID          uint64
	logger                *p20.PrefixLogger
}

func (*http2Client) newStream(ctx p5.Context, callHdr *CallHdr) *ClientStream
func (*http2Client) Peer() *p6.Peer
func (*http2Client) outgoingGoAwayHandler(g *goAway) (bool, error)
func (*http2Client) createHeaderFields(ctx p5.Context, callHdr *CallHdr) ([]p19.HeaderField, error)
func (*http2Client) createAudience(callHdr *CallHdr) string
func (*http2Client) getTrAuthData(ctx p5.Context, audience string) (map[string]string, error)
func (*http2Client) getCallAuthData(ctx p5.Context, audience string, callHdr *CallHdr) (map[string]string, error)
func (*http2Client) NewStream(ctx p5.Context, callHdr *CallHdr) (*ClientStream, error)
func (*http2Client) closeStream(s *ClientStream, err error, rst bool, rstCode p18.ErrCode, st *p2.Status, mdata map[string][]string, eosReceived bool)
func (*http2Client) Close(err error)
func (*http2Client) GracefulClose()
func (*http2Client) write(s *ClientStream, hdr []byte, data p4.BufferSlice, opts *WriteOptions) error
func (*http2Client) getStream(f p18.Frame) *ClientStream
func (*http2Client) adjustWindow(s *ClientStream, n uint32)
func (*http2Client) updateWindow(s *ClientStream, n uint32)
func (*http2Client) updateFlowControl(n uint32)
func (*http2Client) handleData(f *parsedDataFrame)
func (*http2Client) handleRSTStream(f *p18.RSTStreamFrame)
func (*http2Client) handleSettings(f *p18.SettingsFrame, isFirst bool)
func (*http2Client) handlePing(f *p18.PingFrame)
func (*http2Client) handleGoAway(f *p18.GoAwayFrame) error
func (*http2Client) setGoAwayReason(f *p18.GoAwayFrame)
func (*http2Client) GetGoAwayReason() (GoAwayReason, string)
func (*http2Client) handleWindowUpdate(f *p18.WindowUpdateFrame)
func (*http2Client) operateHeaders(frame *p18.MetaHeadersFrame)
func (*http2Client) readServerPreface() error
func (*http2Client) reader(errCh chan<- error)
func (*http2Client) keepalive()
func (*http2Client) Error() <-chan struct{}
func (*http2Client) GoAway() <-chan struct{}
func (*http2Client) socketMetrics() *p10.EphemeralSocketMetrics
func (*http2Client) incrMsgSent()
func (*http2Client) incrMsgRecv()
func (*http2Client) getOutFlowWindow() int64
func (*http2Client) stateForTesting() transportState

type inFlow struct {
	mu            p16.Mutex
	limit         uint32
	pendingData   uint32
	pendingUpdate uint32
	delta         uint32
}

func (*inFlow) newLimit(n uint32)
func (*inFlow) maybeAdjust(n uint32) uint32
func (*inFlow) onData(n uint32) error
func (*inFlow) onRead(n uint32) uint32

type incomingGoAway struct{}

func (*incomingGoAway) isTransportResponseFrame() bool

type incomingSettings struct{ ss []p18.Setting }

func (*incomingSettings) isTransportResponseFrame() bool

type incomingWindowUpdate struct {
	streamID  uint32
	increment uint32
}

func (*incomingWindowUpdate) isTransportResponseFrame() bool

type internalServerTransport interface {
	adjustWindow(s *ServerStream, n uint32)
	incrMsgRecv()
	updateWindow(s *ServerStream, n uint32)
	write(s *ServerStream, hdr []byte, data p4.BufferSlice, opts *WriteOptions) error
	writeHeader(s *ServerStream, md p1.MD) error
	writeStatus(s *ServerStream, st *p2.Status) error
	ServerTransport
}
type itemList struct {
	head *itemNode
	tail *itemNode
}

func (*itemList) enqueue(i any)
func (*itemList) peek() any
func (*itemList) dequeue() any
func (*itemList) dequeueAll() *itemNode
func (*itemList) isEmpty() bool

type itemNode struct {
	it   any
	next *itemNode
}
type loopyWriter struct {
	side            side
	cbuf            *controlBuffer
	sendQuota       uint32
	oiws            uint32
	estdStreams     map[uint32]*outStream
	activeStreams   *outStreamList
	framer          *framer
	hBuf            *p21.Buffer
	hEnc            *p19.Encoder
	bdpEst          *bdpEstimator
	draining        bool
	conn            p7.Conn
	logger          *p20.PrefixLogger
	bufferPool      p4.BufferPool
	ssGoAwayHandler func(*goAway) (bool, error)
	writeBuf        [][]byte
}

func (*loopyWriter) run() (err error)
func (*loopyWriter) outgoingWindowUpdateHandler(w *outgoingWindowUpdate) error
func (*loopyWriter) incomingWindowUpdateHandler(w *incomingWindowUpdate)
func (*loopyWriter) outgoingSettingsHandler(s *outgoingSettings) error
func (*loopyWriter) incomingSettingsHandler(s *incomingSettings) error
func (*loopyWriter) registerStreamHandler(h *registerStream)
func (*loopyWriter) headerHandler(h *headerFrame) error
func (*loopyWriter) originateStream(str *outStream, hdr *headerFrame) error
func (*loopyWriter) writeHeader(streamID uint32, endStream bool, hf []p19.HeaderField, onWrite func()) error
func (*loopyWriter) preprocessData(df *dataFrame)
func (*loopyWriter) pingHandler(p *ping) error
func (*loopyWriter) outFlowControlSizeRequestHandler(o *outFlowControlSizeRequest)
func (*loopyWriter) cleanupStreamHandler(c *cleanupStream) error
func (*loopyWriter) earlyAbortStreamHandler(eas *earlyAbortStream) error
func (*loopyWriter) incomingGoAwayHandler(*incomingGoAway) error
func (*loopyWriter) goAwayHandler(g *goAway) error
func (*loopyWriter) handle(i any) error
func (*loopyWriter) applySettings(ss []p18.Setting)
func (*loopyWriter) processData() (bool, error)

type noCopy struct{}

func (*noCopy) Lock()
func (*noCopy) Unlock()

type outFlowControlSizeRequest struct{ resp chan uint32 }

func (*outFlowControlSizeRequest) isTransportResponseFrame() bool

type outStream struct {
	id               uint32
	state            outStreamState
	itl              *itemList
	bytesOutStanding int
	wq               *writeQuota
	reader           p4.Reader
	next             *outStream
	prev             *outStream
}

func (*outStream) deleteSelf()

type outStreamList struct {
	head *outStream
	tail *outStream
}

func (*outStreamList) enqueue(s *outStream)
func (*outStreamList) dequeue() *outStream

type outStreamState int
type outgoingSettings struct{ ss []p18.Setting }

func (*outgoingSettings) isTransportResponseFrame() bool

type outgoingWindowUpdate struct {
	streamID  uint32
	increment uint32
}

func (*outgoingWindowUpdate) isTransportResponseFrame() bool

type parsedDataFrame struct {
	p18.FrameHeader
	data p4.Buffer
}

func (*parsedDataFrame) StreamEnded() bool
func (*parsedDataFrame) Header() p18.FrameHeader

type ping struct {
	ack  bool
	data [8]byte
}

func (*ping) isTransportResponseFrame() bool

type readRequester interface{ requestRead(int) }
type recvBuffer struct {
	c       chan recvMsg
	mu      p16.Mutex
	backlog []recvMsg
	err     error
}

func (*recvBuffer) init()
func (*recvBuffer) put(r recvMsg)
func (*recvBuffer) load()
func (*recvBuffer) get() <-chan recvMsg

type recvBufferReader struct {
	_            noCopy
	clientStream *ClientStream
	ctx          p5.Context
	ctxDone      <-chan struct{}
	recv         *recvBuffer
	last         p4.Buffer
	err          error
}

func (*recvBufferReader) ReadMessageHeader(header []byte) (n int, err error)
func (*recvBufferReader) Read(n int) (buf p4.Buffer, err error)
func (*recvBufferReader) readMessageHeader(header []byte) (n int, err error)
func (*recvBufferReader) read(n int) (buf p4.Buffer, err error)
func (*recvBufferReader) readMessageHeaderClient(header []byte) (n int, err error)
func (*recvBufferReader) readClient(n int) (buf p4.Buffer, err error)
func (*recvBufferReader) readMessageHeaderAdditional(m recvMsg, header []byte) (n int, err error)
func (*recvBufferReader) readAdditional(m recvMsg, n int) (b p4.Buffer, err error)

type recvMsg struct {
	buffer p4.Buffer
	err    error
}
type registerStream struct {
	streamID uint32
	wq       *writeQuota
}

func (*registerStream) isTransportResponseFrame() bool

type side int
type streamState uint32
type trInFlow struct {
	limit               uint32
	unacked             uint32
	effectiveWindowSize uint32
}

func (*trInFlow) newLimit(n uint32) uint32
func (*trInFlow) onData(n uint32) uint32
func (*trInFlow) reset() uint32
func (*trInFlow) updateEffectiveWindowSize()
func (*trInFlow) getSize() uint32

type transportReader struct {
	_             noCopy
	windowHandler windowHandler
	er            error
	reader        recvBufferReader
}

func (*transportReader) ReadMessageHeader(header []byte) (int, error)
func (*transportReader) Read(n int) (p4.Buffer, error)

type transportState int
type windowHandler interface{ updateWindow(int) }
type writeQuota struct {
	_         noCopy
	ch        chan struct{}
	done      <-chan struct{}
	replenish func(n int)
	quota     int32
}

func (*writeQuota) init(sz int32, done <-chan struct{})
func (*writeQuota) get(sz int32) error
func (*writeQuota) realReplenish(n int)
