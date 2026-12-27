// Declarations of google.golang.org/grpc at v1.78.0 (declarations only, no body).

package grpc

import (
	p1 "context"
	p34 "fmt"
	p18 "google.golang.org/grpc/backoff"
	p14 "google.golang.org/grpc/balancer"
	p28 "google.golang.org/grpc/channelz"
	p16 "google.golang.org/grpc/codes"
	p12 "google.golang.org/grpc/connectivity"
	p19 "google.golang.org/grpc/credentials"
	p20 "google.golang.org/grpc/encoding"
	p31 "google.golang.org/grpc/experimental/stats"
	p29 "google.golang.org/grpc/internal"
	p33 "google.golang.org/grpc/internal/backoff"
	p30 "google.golang.org/grpc/internal/balancer/gracefulswitch"
	p32 "google.golang.org/grpc/internal/binarylog"
	p3 "google.golang.org/grpc/internal/channelz"
	p11 "google.golang.org/grpc/internal/grpcsync"
	p4 "google.golang.org/grpc/internal/idle"
	p7 "google.golang.org/grpc/internal/resolver"
	p22 "google.golang.org/grpc/internal/serviceconfig"
	p5 "google.golang.org/grpc/internal/stats"
	p26 "google.golang.org/grpc/internal/transport"
	p10 "google.golang.org/grpc/keepalive"
	p24 "google.golang.org/grpc/mem"
	p15 "google.golang.org/grpc/metadata"
	p23 "google.golang.org/grpc/peer"
	p2 "google.golang.org/grpc/resolver"
	p13 "google.golang.org/grpc/serviceconfig"
	p6 "google.golang.org/grpc/stats"
	p21 "google.golang.org/grpc/tap"
	p17 "io"
	p25 "net"
	p27 "net/http"
	p9 "sync"
	p8 "sync/atomic"
	p0 "time"
)

type AuthorityOverrideCallOption struct{ Authority string }

func (AuthorityOverrideCallOption) before(c *callInfo) error
func (AuthorityOverrideCallOption) after(*callInfo, *csAttempt)

type BackoffConfig struct{ MaxDelay p0.Duration }
type BidiStreamingClient[Req any, Res any] interface {
	Recv() (*Res, error)
	Send(*Req) error
	ClientStream
}
type BidiStreamingServer[Req any, Res any] interface {
	Recv() (*Req, error)
	Send(*Res) error
	ServerStream
}

func CallAuthority(authority string) CallOption
func CallContentSubtype(contentSubtype string) CallOption
func CallCustomCodec(codec Codec) CallOption

type CallOption interface {
	after(*callInfo, *csAttempt)
	before(*callInfo) error
}

func ChainStreamInterceptor(interceptors ...StreamServerInterceptor) ServerOption
func ChainUnaryInterceptor(interceptors ...UnaryServerInterceptor) ServerOption

type ClientConn struct {
	ctx                 p1.Context
	cancel              p1.CancelFunc
	target              string
	parsedTarget        p2.Target
	authority           string
	dopts               dialOptions
	channelz            *p3.Channel
	resolverBuilder     p2.Builder
	idlenessMgr         *p4.Manager
	metricsRecorderList *p5.MetricsRecorderList
	statsHandler        p6.Handler
	csMgr               *connectivityStateManager
	pickerWrapper       *pickerWrapper
	safeConfigSelector  p7.SafeConfigSelector
	retryThrottler      p8.Value
	mu                  p9.RWMutex
	resolverWrapper     *ccResolverWrapper
	balancerWrapper     *ccBalancerWrapper
	sc                  *ServiceConfig
	conns               map[*addrConn]struct{}
	keepaliveParams     p10.ClientParameters
	firstResolveEvent   *p11.Event
	lceMu               p9.Mutex
	lastConnectionError error
}

func (*ClientConn) Invoke(ctx p1.Context, method string, args any, reply any, opts ...CallOption) error
func (*ClientConn) addTraceEvent(msg string)
func (*ClientConn) exitIdleMode() error
func (*ClientConn) initIdleStateLocked()
func (*ClientConn) enterIdleMode()
func (*ClientConn) validateTransportCredentials() error
func (*ClientConn) channelzRegistration(target string)
func (*ClientConn) WaitForStateChange(ctx p1.Context, sourceState p12.State) bool
func (*ClientConn) GetState() p12.State
func (*ClientConn) Connect()
func (*ClientConn) waitForResolvedAddrs(ctx p1.Context) (bool, error)
func (*ClientConn) maybeApplyDefaultServiceConfig()
func (*ClientConn) updateResolverStateAndUnlock(s p2.State, err error) error
func (*ClientConn) applyFailingLBLocked(sc *p13.ParseResult)
func (*ClientConn) newAddrConnLocked(addrs []p2.Address, opts p14.NewSubConnOptions) (*addrConn, error)
func (*ClientConn) removeAddrConn(ac *addrConn, err error)
func (*ClientConn) Target() string
func (*ClientConn) CanonicalTarget() string
func (*ClientConn) incrCallsStarted()
func (*ClientConn) incrCallsSucceeded()
func (*ClientConn) incrCallsFailed()
func (*ClientConn) getServerName(addr p2.Address) string
func (*ClientConn) GetMethodConfig(method string) MethodConfig
func (*ClientConn) healthCheckConfig() *healthCheckConfig
func (*ClientConn) applyServiceConfigAndBalancer(sc *ServiceConfig, configSelector p7.ConfigSelector)
func (*ClientConn) resolveNow(o p2.ResolveNowOptions)
func (*ClientConn) resolveNowLocked(o p2.ResolveNowOptions)
func (*ClientConn) ResetConnectBackoff()
func (*ClientConn) Close() error
func (*ClientConn) getResolver(scheme string) p2.Builder
func (*ClientConn) updateConnectionError(err error)
func (*ClientConn) connectionError() error
func (*ClientConn) initParsedTargetAndResolverBuilder() error
func (*ClientConn) initAuthority() error
func (*ClientConn) NewStream(ctx p1.Context, desc *StreamDesc, method string, opts ...CallOption) (ClientStream, error)

type ClientConnInterface interface {
	Invoke(ctx p1.Context, method string, args any, reply any, opts ...CallOption) error
	NewStream(ctx p1.Context, desc *StreamDesc, method string, opts ...CallOption) (ClientStream, error)
}
type ClientStream interface {
	CloseSend() error
	Context() p1.Context
	Header() (p15.MD, error)
	RecvMsg(m any) error
	SendMsg(m any) error
	Trailer() p15.MD
}
type ClientStreamingClient[Req any, Res any] interface {
	CloseAndRecv() (*Res, error)
	Send(*Req) error
	ClientStream
}
type ClientStreamingServer[Req any, Res any] interface {
	Recv() (*Req, error)
	SendAndClose(*Res) error
	ServerStream
}

func ClientSupportedCompressors(ctx p1.Context) ([]string, error)
func Code(err error) p16.Code

type Codec interface {
	Marshal(v any) ([]byte, error)
	String() string
	Unmarshal(data []byte, v any) error
}
type Compressor interface {
	Do(w p17.Writer, p []byte) error
	Type() string
}
type CompressorCallOption struct{ CompressorType string }

func (CompressorCallOption) before(c *callInfo) error
func (CompressorCallOption) after(*callInfo, *csAttempt)

type ConnectParams struct {
	Backoff           p18.Config
	MinConnectTimeout p0.Duration
}

func ConnectionTimeout(d p0.Duration) ServerOption

type ContentSubtypeCallOption struct{ ContentSubtype string }

func (ContentSubtypeCallOption) before(c *callInfo) error
func (ContentSubtypeCallOption) after(*callInfo, *csAttempt)
func Creds(c p19.TransportCredentials) ServerOption
func CustomCodec(codec Codec) ServerOption

type CustomCodecCallOption struct{ Codec Codec }

func (CustomCodecCallOption) before(c *callInfo) error
func (CustomCodecCallOption) after(*callInfo, *csAttempt)

type Decompressor interface {
	Do(r p17.Reader) ([]byte, error)
	Type() string
}

var DefaultBackoffConfig BackoffConfig

func Dial(target string, opts ...DialOption) (*ClientConn, error)
func DialContext(ctx p1.Context, target string, opts ...DialOption) (conn *ClientConn, err error)

type DialOption interface{ apply(*dialOptions) }
type EmptyCallOption struct{}

func (EmptyCallOption) before(*callInfo) error
func (EmptyCallOption) after(*callInfo, *csAttempt)

type EmptyDialOption struct{}

func (EmptyDialOption) apply(*dialOptions)

type EmptyServerOption struct{}

func (EmptyServerOption) apply(*serverOptions)

var EnableTracing bool
var ErrClientConnClosing error
var ErrClientConnTimeout error
var ErrServerStopped error

func ErrorDesc(err error) string
func Errorf(c p16.Code, format string, a ...any) error
func FailFast(failFast bool) CallOption

type FailFastCallOption struct{ FailFast bool }

func (FailFastCallOption) before(c *callInfo) error
func (FailFastCallOption) after(*callInfo, *csAttempt)
func FailOnNonTempDialError(f bool) DialOption
func ForceCodec(codec p20.Codec) CallOption

type ForceCodecCallOption struct{ Codec p20.Codec }

func (ForceCodecCallOption) before(c *callInfo) error
func (ForceCodecCallOption) after(*callInfo, *csAttempt)
func ForceCodecV2(codec p20.CodecV2) CallOption

type ForceCodecV2CallOption struct{ CodecV2 p20.CodecV2 }

func (ForceCodecV2CallOption) before(c *callInfo) error
func (ForceCodecV2CallOption) after(*callInfo, *csAttempt)
func ForceServerCodec(codec p20.Codec) ServerOption
func ForceServerCodecV2(codecV2 p20.CodecV2) ServerOption

type GenericClientStream[Req any, Res any] struct{ ClientStream }

func (*GenericClientStream[Req, Res]) Send(m *Req) error
func (*GenericClientStream[Req, Res]) Recv() (*Res, error)
func (*GenericClientStream[Req, Res]) CloseAndRecv() (*Res, error)

type GenericServerStream[Req any, Res any] struct{ ServerStream }

func (*GenericServerStream[Req, Res]) Send(m *Res) error
func (*GenericServerStream[Req, Res]) SendAndClose(m *Res) error
func (*GenericServerStream[Req, Res]) Recv() (*Req, error)
func Header(md *p15.MD) CallOption

type HeaderCallOption struct{ HeaderAddr *p15.MD }

func (HeaderCallOption) before(*callInfo) error
func (HeaderCallOption) after(_ *callInfo, attempt *csAttempt)
func HeaderTableSize(s uint32) ServerOption
func InTapHandle(h p21.ServerInHandle) ServerOption
func InitialConnWindowSize(s int32) ServerOption
func InitialWindowSize(s int32) ServerOption
func Invoke(ctx p1.Context, method string, args any, reply any, cc *ClientConn, opts ...CallOption) error
func KeepaliveEnforcementPolicy(kep p10.EnforcementPolicy) ServerOption
func KeepaliveParams(kp p10.ServerParameters) ServerOption
func MaxCallRecvMsgSize(bytes int) CallOption
func MaxCallSendMsgSize(bytes int) CallOption
func MaxConcurrentStreams(n uint32) ServerOption
func MaxHeaderListSize(s uint32) ServerOption

type MaxHeaderListSizeDialOption struct{ MaxHeaderListSize uint32 }

func (MaxHeaderListSizeDialOption) apply(do *dialOptions)

type MaxHeaderListSizeServerOption struct{ MaxHeaderListSize uint32 }

func (MaxHeaderListSizeServerOption) apply(so *serverOptions)
func MaxMsgSize(m int) ServerOption
func MaxRecvMsgSize(m int) ServerOption

type MaxRecvMsgSizeCallOption struct{ MaxRecvMsgSize int }

func (MaxRecvMsgSizeCallOption) before(c *callInfo) error
func (MaxRecvMsgSizeCallOption) after(*callInfo, *csAttempt)
func MaxRetryRPCBufferSize(bytes int) CallOption

type MaxRetryRPCBufferSizeCallOption struct{ MaxRetryRPCBufferSize int }

func (MaxRetryRPCBufferSizeCallOption) before(c *callInfo) error
func (MaxRetryRPCBufferSizeCallOption) after(*callInfo, *csAttempt)
func MaxSendMsgSize(m int) ServerOption

type MaxSendMsgSizeCallOption struct{ MaxSendMsgSize int }

func (MaxSendMsgSizeCallOption) before(c *callInfo) error
func (MaxSendMsgSizeCallOption) after(*callInfo, *csAttempt)
func Method(ctx p1.Context) (string, bool)

type MethodConfig = p22.MethodConfig
type MethodDesc struct {
	MethodName string
	Handler    MethodHandler
}

func MethodFromServerStream(stream ServerStream) (string, bool)

type MethodHandler func(srv any, ctx p1.Context, dec func(any) error, interceptor UnaryServerInterceptor) (any, error)
type MethodInfo struct {
	Name           string
	IsClientStream bool
	IsServerStream bool
}

func NewClient(target string, opts ...DialOption) (conn *ClientConn, err error)
func NewClientStream(ctx p1.Context, desc *StreamDesc, cc *ClientConn, method string, opts ...CallOption) (ClientStream, error)
func NewContextWithServerTransportStream(ctx p1.Context, stream ServerTransportStream) p1.Context
func NewGZIPCompressor() Compressor
func NewGZIPCompressorWithLevel(level int) (Compressor, error)
func NewGZIPDecompressor() Decompressor
func NewServer(opt ...ServerOption) *Server
func NumStreamWorkers(numServerWorkers uint32) ServerOption
func OnFinish(onFinish func(err error)) CallOption

type OnFinishCallOption struct{ OnFinish func(error) }

func (OnFinishCallOption) before(c *callInfo) error
func (OnFinishCallOption) after(*callInfo, *csAttempt)
func Peer(p *p23.Peer) CallOption

type PeerCallOption struct{ PeerAddr *p23.Peer }

func (PeerCallOption) before(*callInfo) error
func (PeerCallOption) after(_ *callInfo, attempt *csAttempt)
func PerRPCCredentials(creds p19.PerRPCCredentials) CallOption

type PerRPCCredsCallOption struct{ Creds p19.PerRPCCredentials }

func (PerRPCCredsCallOption) before(c *callInfo) error
func (PerRPCCredsCallOption) after(*callInfo, *csAttempt)

var PickFirstBalancerName string

type PreparedMsg struct {
	encodedData p24.BufferSlice
	hdr         []byte
	payload     p24.BufferSlice
	pf          payloadFormat
}

func (*PreparedMsg) Encode(s Stream, msg any) error
func RPCCompressor(cp Compressor) ServerOption
func RPCDecompressor(dc Decompressor) ServerOption
func ReadBufferSize(s int) ServerOption
func SendHeader(ctx p1.Context, md p15.MD) error

type Server struct {
	opts                     serverOptions
	statsHandler             p6.Handler
	mu                       p9.Mutex
	lis                      map[p25.Listener]bool
	conns                    map[string]map[p26.ServerTransport]bool
	serve                    bool
	drain                    bool
	cv                       *p9.Cond
	services                 map[string]*serviceInfo
	events                   traceEventLog
	quit                     *p11.Event
	done                     *p11.Event
	channelzRemoveOnce       p9.Once
	serveWG                  p9.WaitGroup
	handlersWG               p9.WaitGroup
	channelz                 *p3.Server
	serverWorkerChannel      chan func()
	serverWorkerChannelClose func()
}

func (*Server) serverWorker()
func (*Server) initServerWorkers()
func (*Server) printf(format string, a ...any)
func (*Server) errorf(format string, a ...any)
func (*Server) RegisterService(sd *ServiceDesc, ss any)
func (*Server) register(sd *ServiceDesc, ss any)
func (*Server) GetServiceInfo() map[string]ServiceInfo
func (*Server) Serve(lis p25.Listener) error
func (*Server) handleRawConn(lisAddr string, rawConn p25.Conn)
func (*Server) newHTTP2Transport(c p25.Conn) p26.ServerTransport
func (*Server) serveStreams(ctx p1.Context, st p26.ServerTransport, rawConn p25.Conn)
func (*Server) ServeHTTP(w p27.ResponseWriter, r *p27.Request)
func (*Server) addConn(addr string, st p26.ServerTransport) bool
func (*Server) removeConn(addr string, st p26.ServerTransport)
func (*Server) incrCallsStarted()
func (*Server) incrCallsSucceeded()
func (*Server) incrCallsFailed()
func (*Server) sendResponse(ctx p1.Context, stream *p26.ServerStream, msg any, cp Compressor, opts *p26.WriteOptions, comp p20.Compressor) error
func (*Server) processUnaryRPC(ctx p1.Context, stream *p26.ServerStream, info *serviceInfo, md *MethodDesc, trInfo *traceInfo) (err error)
func (*Server) processStreamingRPC(ctx p1.Context, stream *p26.ServerStream, info *serviceInfo, sd *StreamDesc, trInfo *traceInfo) (err error)
func (*Server) handleStream(t p26.ServerTransport, stream *p26.ServerStream)
func (*Server) Stop()
func (*Server) GracefulStop()
func (*Server) stop(graceful bool)
func (*Server) closeServerTransportsLocked()
func (*Server) drainAllServerTransportsLocked()
func (*Server) closeListenersLocked()
func (*Server) getCodec(contentSubtype string) baseCodec
func (*Server) isRegisteredMethod(serviceMethod string) bool

type ServerOption interface{ apply(*serverOptions) }
type ServerStream interface {
	Context() p1.Context
	RecvMsg(m any) error
	SendHeader(p15.MD) error
	SendMsg(m any) error
	SetHeader(p15.MD) error
	SetTrailer(p15.MD)
}
type ServerStreamingClient[Res any] interface {
	Recv() (*Res, error)
	ClientStream
}
type ServerStreamingServer[Res any] interface {
	Send(*Res) error
	ServerStream
}
type ServerTransportStream interface {
	Method() string
	SendHeader(md p15.MD) error
	SetHeader(md p15.MD) error
	SetTrailer(md p15.MD) error
}

func ServerTransportStreamFromContext(ctx p1.Context) ServerTransportStream

type ServiceConfig struct {
	p13.Config
	lbConfig          p13.LoadBalancingConfig
	Methods           map[string]MethodConfig
	retryThrottling   *retryThrottlingPolicy
	healthCheckConfig *healthCheckConfig
	rawJSONString     string
}
type ServiceDesc struct {
	ServiceName string
	HandlerType any
	Methods     []MethodDesc
	Streams     []StreamDesc
	Metadata    any
}
type ServiceInfo struct {
	Methods  []MethodInfo
	Metadata any
}
type ServiceRegistrar interface {
	RegisterService(desc *ServiceDesc, impl any)
}

func SetHeader(ctx p1.Context, md p15.MD) error
func SetSendCompressor(ctx p1.Context, name string) error
func SetTrailer(ctx p1.Context, md p15.MD) error
func SharedWriteBuffer(val bool) ServerOption
func StaticConnWindowSize(s int32) ServerOption
func StaticMethod() CallOption

type StaticMethodCallOption struct{ EmptyCallOption }

func StaticStreamWindowSize(s int32) ServerOption
func StatsHandler(h p6.Handler) ServerOption

type Stream interface {
	Context() p1.Context
	RecvMsg(m any) error
	SendMsg(m any) error
}
type StreamClientInterceptor func(ctx p1.Context, desc *StreamDesc, cc *ClientConn, method string, streamer Streamer, opts ...CallOption) (ClientStream, error)
type StreamDesc struct {
	StreamName    string
	Handler       StreamHandler
	ServerStreams bool
	ClientStreams bool
}
type StreamHandler func(srv any, stream ServerStream) error

func StreamInterceptor(i StreamServerInterceptor) ServerOption

type StreamServerInfo struct {
	FullMethod     string
	IsClientStream bool
	IsServerStream bool
}
type StreamServerInterceptor func(srv any, ss ServerStream, info *StreamServerInfo, handler StreamHandler) error
type Streamer func(ctx p1.Context, desc *StreamDesc, cc *ClientConn, method string, opts ...CallOption) (ClientStream, error)

const SupportPackageIsVersion3 = true
const SupportPackageIsVersion4 = true
const SupportPackageIsVersion5 = true
const SupportPackageIsVersion6 = true
const SupportPackageIsVersion7 = true
const SupportPackageIsVersion8 = true
const SupportPackageIsVersion9 = true

func Trailer(md *p15.MD) CallOption

type TrailerCallOption struct{ TrailerAddr *p15.MD }

func (TrailerCallOption) before(*callInfo) error
func (TrailerCallOption) after(_ *callInfo, attempt *csAttempt)

type UnaryClientInterceptor func(ctx p1.Context, method string, req any, reply any, cc *ClientConn, invoker UnaryInvoker, opts ...CallOption) error
type UnaryHandler func(ctx p1.Context, req any) (any, error)

func UnaryInterceptor(i UnaryServerInterceptor) ServerOption

type UnaryInvoker func(ctx p1.Context, method string, req any, reply any, cc *ClientConn, opts ...CallOption) error
type UnaryServerInfo struct {
	Server     any
	FullMethod string
}
type UnaryServerInterceptor func(ctx p1.Context, req any, info *UnaryServerInfo, handler UnaryHandler) (resp any, err error)

func UnknownServiceHandler(streamHandler StreamHandler) ServerOption
func UseCompressor(name string) CallOption

const Version = "1.78.0"

func WaitForHandlers(w bool) ServerOption
func WaitForReady(waitForReady bool) CallOption
func WithAuthority(a string) DialOption
func WithBackoffConfig(b BackoffConfig) DialOption
func WithBackoffMaxDelay(md p0.Duration) DialOption
func WithBlock() DialOption
func WithChainStreamInterceptor(interceptors ...StreamClientInterceptor) DialOption
func WithChainUnaryInterceptor(interceptors ...UnaryClientInterceptor) DialOption
func WithChannelzParentID(c p28.Identifier) DialOption
func WithCodec(c Codec) DialOption
func WithCompressor(cp Compressor) DialOption
func WithConnectParams(p ConnectParams) DialOption
func WithContextDialer(f func(p1.Context, string) (p25.Conn, error)) DialOption
func WithCredentialsBundle(b p19.Bundle) DialOption
func WithDecompressor(dc Decompressor) DialOption
func WithDefaultCallOptions(cos ...CallOption) DialOption
func WithDefaultServiceConfig(s string) DialOption
func WithDialer(f func(string, p0.Duration) (p25.Conn, error)) DialOption
func WithDisableHealthCheck() DialOption
func WithDisableRetry() DialOption
func WithDisableServiceConfig() DialOption
func WithIdleTimeout(d p0.Duration) DialOption
func WithInitialConnWindowSize(s int32) DialOption
func WithInitialWindowSize(s int32) DialOption
func WithInsecure() DialOption
func WithKeepaliveParams(kp p10.ClientParameters) DialOption
func WithLocalDNSResolution() DialOption
func WithMaxCallAttempts(n int) DialOption
func WithMaxHeaderListSize(s uint32) DialOption
func WithMaxMsgSize(s int) DialOption
func WithNoProxy() DialOption
func WithPerRPCCredentials(creds p19.PerRPCCredentials) DialOption
func WithReadBufferSize(s int) DialOption
func WithResolvers(rs ...p2.Builder) DialOption
func WithReturnConnectionError() DialOption
func WithSharedWriteBuffer(val bool) DialOption
func WithStaticConnWindowSize(s int32) DialOption
func WithStaticStreamWindowSize(s int32) DialOption
func WithStatsHandler(h p6.Handler) DialOption
func WithStreamInterceptor(f StreamClientInterceptor) DialOption
func WithTimeout(d p0.Duration) DialOption
func WithTransportCredentials(creds p19.TransportCredentials) DialOption
func WithUnaryInterceptor(f UnaryClientInterceptor) DialOption
func WithUserAgent(s string) DialOption
func WithWriteBufferSize(s int) DialOption
func WriteBufferSize(s int) ServerOption

type acBalancerWrapper struct {
	p29.EnforceSubConnEmbedding
	ac            *addrConn
	ccb           *ccBalancerWrapper
	stateListener func(p14.SubConnState)
	producersMu   p9.Mutex
	producers     map[p14.ProducerBuilder]*refCountedProducer
	healthMu      p9.Mutex
	healthData    *healthData
}

func (*acBalancerWrapper) updateState(s p12.State, curAddr p2.Address, err error)
func (*acBalancerWrapper) String() string
func (*acBalancerWrapper) UpdateAddresses(addrs []p2.Address)
func (*acBalancerWrapper) Connect()
func (*acBalancerWrapper) Shutdown()
func (*acBalancerWrapper) NewStream(ctx p1.Context, desc *StreamDesc, method string, opts ...CallOption) (ClientStream, error)
func (*acBalancerWrapper) Invoke(ctx p1.Context, method string, args any, reply any, opts ...CallOption) error
func (*acBalancerWrapper) GetOrBuildProducer(pb p14.ProducerBuilder) (p14.Producer, func())
func (*acBalancerWrapper) closeProducers()
func (*acBalancerWrapper) healthListenerRegFn() func(p1.Context, func(p14.SubConnState)) func()
func (*acBalancerWrapper) RegisterHealthListener(listener func(p14.SubConnState))

type addrConn struct {
	ctx                 p1.Context
	cancel              p1.CancelFunc
	cc                  *ClientConn
	dopts               dialOptions
	acbw                *acBalancerWrapper
	scopts              p14.NewSubConnOptions
	transport           p26.ClientTransport
	mu                  p9.Mutex
	curAddr             p2.Address
	addrs               []p2.Address
	state               p12.State
	backoffIdx          int
	resetBackoff        chan struct{}
	channelz            *p3.SubChannel
	localityLabel       string
	backendServiceLabel string
}

func (*addrConn) connect() error
func (*addrConn) updateAddrs(addrs []p2.Address)
func (*addrConn) updateConnectivityState(s p12.State, lastErr error)
func (*addrConn) adjustParams(r p26.GoAwayReason)
func (*addrConn) resetTransportAndUnlock()
func (*addrConn) updateTelemetryLabelsLocked()
func (*addrConn) securityLevelLocked() string
func (*addrConn) tryAllAddrs(ctx p1.Context, addrs []p2.Address, connectDeadline p0.Time) error
func (*addrConn) createTransport(ctx p1.Context, addr p2.Address, copts p26.ConnectOptions, connectDeadline p0.Time) error
func (*addrConn) startHealthCheck(ctx p1.Context)
func (*addrConn) resetConnectBackoff()
func (*addrConn) getReadyTransport() p26.ClientTransport
func (*addrConn) tearDown(err error)
func (*addrConn) incrCallsStarted()
func (*addrConn) incrCallsSucceeded()
func (*addrConn) incrCallsFailed()

type baseCodec interface {
	Marshal(v any) (p24.BufferSlice, error)
	Unmarshal(data p24.BufferSlice, v any) error
}
type callInfo struct {
	compressorName              string
	failFast                    bool
	maxReceiveMessageSize       *int
	maxSendMessageSize          *int
	creds                       p19.PerRPCCredentials
	contentSubtype              string
	codec                       baseCodec
	maxRetryRPCBufferSize       int
	onFinish                    []func(err error)
	authority                   string
	acceptedResponseCompressors []string
}
type ccBalancerWrapper struct {
	p29.EnforceClientConnEmbedding
	cc               *ClientConn
	opts             p14.BuildOptions
	serializer       *p11.CallbackSerializer
	serializerCancel p1.CancelFunc
	curBalancerName  string
	balancer         *p30.Balancer
	mu               p9.Mutex
	closed           bool
}

func (*ccBalancerWrapper) MetricsRecorder() p31.MetricsRecorder
func (*ccBalancerWrapper) updateClientConnState(ccs *p14.ClientConnState) error
func (*ccBalancerWrapper) resolverError(err error)
func (*ccBalancerWrapper) close()
func (*ccBalancerWrapper) exitIdle()
func (*ccBalancerWrapper) NewSubConn(addrs []p2.Address, opts p14.NewSubConnOptions) (p14.SubConn, error)
func (*ccBalancerWrapper) RemoveSubConn(p14.SubConn)
func (*ccBalancerWrapper) UpdateAddresses(sc p14.SubConn, addrs []p2.Address)
func (*ccBalancerWrapper) UpdateState(s p14.State)
func (*ccBalancerWrapper) ResolveNow(o p2.ResolveNowOptions)
func (*ccBalancerWrapper) Target() string

type ccResolverWrapper struct {
	cc                  *ClientConn
	ignoreServiceConfig bool
	serializer          *p11.CallbackSerializer
	serializerCancel    p1.CancelFunc
	resolver            p2.Resolver
	mu                  p9.Mutex
	curState            p2.State
	closed              bool
}

func (*ccResolverWrapper) start() error
func (*ccResolverWrapper) resolveNow(o p2.ResolveNowOptions)
func (*ccResolverWrapper) close()
func (*ccResolverWrapper) UpdateState(s p2.State) error
func (*ccResolverWrapper) ReportError(err error)
func (*ccResolverWrapper) NewAddress(addrs []p2.Address)
func (*ccResolverWrapper) ParseServiceConfig(scJSON string) *p13.ParseResult
func (*ccResolverWrapper) addChannelzTraceEvent(s p2.State)

type clientStream struct {
	callHdr                 *p26.CallHdr
	opts                    []CallOption
	callInfo                *callInfo
	cc                      *ClientConn
	desc                    *StreamDesc
	codec                   baseCodec
	compressorV0            Compressor
	compressorV1            p20.Compressor
	cancel                  p1.CancelFunc
	sentLast                bool
	receivedFirstMsg        bool
	methodConfig            *MethodConfig
	ctx                     p1.Context
	retryThrottler          *retryThrottler
	binlogs                 []p32.MethodLogger
	serverHeaderBinlogged   bool
	mu                      p9.Mutex
	firstAttempt            bool
	numRetries              int
	numRetriesSincePushback int
	finished                bool
	attempt                 *csAttempt
	committed               bool
	onCommit                func()
	replayBuffer            []replayOp
	replayBufferSize        int
	nameResolutionDelay     bool
}

func (*clientStream) newAttemptLocked(isTransparent bool) (*csAttempt, error)
func (*clientStream) commitAttemptLocked()
func (*clientStream) commitAttempt()
func (*clientStream) retryLocked(attempt *csAttempt, lastErr error) error
func (*clientStream) Context() p1.Context
func (*clientStream) withRetry(op func(a *csAttempt) error, onSuccess func()) error
func (*clientStream) Header() (p15.MD, error)
func (*clientStream) Trailer() p15.MD
func (*clientStream) replayBufferLocked(attempt *csAttempt) error
func (*clientStream) bufferForRetryLocked(sz int, op func(a *csAttempt) error, cleanup func())
func (*clientStream) SendMsg(m any) (err error)
func (*clientStream) RecvMsg(m any) error
func (*clientStream) CloseSend() error
func (*clientStream) finish(err error)

type connectivityStateManager struct {
	mu         p9.Mutex
	state      p12.State
	notifyChan chan struct{}
	channelz   *p3.Channel
	pubSub     *p11.PubSub
}

func (*connectivityStateManager) updateState(state p12.State)
func (*connectivityStateManager) getState() p12.State
func (*connectivityStateManager) getNotifyChan() <-chan struct{}

type csAttempt struct {
	ctx                   p1.Context
	cs                    *clientStream
	transport             p26.ClientTransport
	transportStream       *p26.ClientStream
	parser                parser
	pickResult            p14.PickResult
	finished              bool
	decompressorV0        Decompressor
	decompressorV1        p20.Compressor
	decompressorSet       bool
	mu                    p9.Mutex
	trInfo                *traceInfo
	statsHandler          p6.Handler
	beginTime             p0.Time
	allowTransparentRetry bool
	drop                  bool
}

func (*csAttempt) getTransport() error
func (*csAttempt) newStream() error
func (*csAttempt) shouldRetry(err error) (bool, error)
func (*csAttempt) sendMsg(m any, hdr []byte, payld p24.BufferSlice, dataLength int, payloadLength int) error
func (*csAttempt) recvMsg(m any, payInfo *payloadInfo) (err error)
func (*csAttempt) finish(err error)

type dialOptions struct {
	unaryInt                    UnaryClientInterceptor
	streamInt                   StreamClientInterceptor
	chainUnaryInts              []UnaryClientInterceptor
	chainStreamInts             []StreamClientInterceptor
	compressorV0                Compressor
	dc                          Decompressor
	bs                          p33.Strategy
	block                       bool
	returnLastError             bool
	timeout                     p0.Duration
	authority                   string
	binaryLogger                p32.Logger
	copts                       p26.ConnectOptions
	callOptions                 []CallOption
	channelzParent              p28.Identifier
	disableServiceConfig        bool
	disableRetry                bool
	disableHealthCheck          bool
	minConnectTimeout           func() p0.Duration
	defaultServiceConfig        *ServiceConfig
	defaultServiceConfigRawJSON *string
	resolvers                   []p2.Builder
	idleTimeout                 p0.Duration
	defaultScheme               string
	maxCallAttempts             int
	enableLocalDNSResolution    bool
	useProxy                    bool
}
type firstLine struct {
	mu         p9.Mutex
	client     bool
	remoteAddr p25.Addr
	deadline   p0.Duration
}

func (*firstLine) SetRemoteAddr(addr p25.Addr)
func (*firstLine) String() string

type healthCheckConfig struct{ ServiceName string }
type healthData struct {
	connectivityState   p12.State
	closeHealthProducer func()
}
type noCopy struct{}

func (*noCopy) Lock()
func (*noCopy) Unlock()

type parser struct {
	_          noCopy
	r          streamReader
	header     [5]byte
	bufferPool p24.BufferPool
}

func (*parser) recvMsg(maxReceiveMessageSize int) (payloadFormat, p24.BufferSlice, error)

type payloadFormat uint8

func (payloadFormat) isCompressed() bool

type payloadInfo struct {
	compressedLength  int
	uncompressedBytes p24.BufferSlice
}

func (*payloadInfo) free()

type pick struct {
	transport p26.ClientTransport
	result    p14.PickResult
	blocked   bool
}
type pickerGeneration struct {
	picker     p14.Picker
	blockingCh chan struct{}
}
type pickerWrapper struct{ pickerGen p8.Pointer[pickerGeneration] }

func (*pickerWrapper) updatePicker(p p14.Picker)
func (*pickerWrapper) pick(ctx p1.Context, failfast bool, info p14.PickInfo) (pick, error)
func (*pickerWrapper) close()
func (*pickerWrapper) reset()

type refCountedProducer struct {
	producer p14.Producer
	refs     int
	close    func()
}
type replayOp struct {
	op      func(a *csAttempt) error
	cleanup func()
}
type retryThrottler struct {
	max    float64
	thresh float64
	ratio  float64
	mu     p9.Mutex
	tokens float64
}

func (*retryThrottler) throttle() bool
func (*retryThrottler) successfulRPC()

type retryThrottlingPolicy struct {
	MaxTokens  float64
	TokenRatio float64
}
type serverOptions struct {
	creds                 p19.TransportCredentials
	codec                 baseCodec
	cp                    Compressor
	dc                    Decompressor
	unaryInt              UnaryServerInterceptor
	streamInt             StreamServerInterceptor
	chainUnaryInts        []UnaryServerInterceptor
	chainStreamInts       []StreamServerInterceptor
	binaryLogger          p32.Logger
	inTapHandle           p21.ServerInHandle
	statsHandlers         []p6.Handler
	maxConcurrentStreams  uint32
	maxReceiveMessageSize int
	maxSendMessageSize    int
	unknownStreamDesc     *StreamDesc
	keepaliveParams       p10.ServerParameters
	keepalivePolicy       p10.EnforcementPolicy
	initialWindowSize     int32
	initialConnWindowSize int32
	writeBufferSize       int
	readBufferSize        int
	sharedWriteBuffer     bool
	connectionTimeout     p0.Duration
	maxHeaderListSize     *uint32
	headerTableSize       *uint32
	numServerWorkers      uint32
	bufferPool            p24.BufferPool
	waitForHandlers       bool
	staticWindowSize      bool
}
type serviceInfo struct {
	serviceImpl any
	methods     map[string]*MethodDesc
	streams     map[string]*StreamDesc
	mdata       any
}
type streamReader interface {
	Read(n int) (p24.BufferSlice, error)
	ReadMessageHeader(header []byte) error
}
type traceEventLog interface {
	Errorf(format string, a ...any)
	Finish()
	Printf(format string, a ...any)
}
type traceInfo struct {
	tr        traceLog
	firstLine firstLine
}
type traceLog interface {
	Finish()
	LazyLog(x p34.Stringer, sensitive bool)
	LazyPrintf(format string, a ...any)
	SetError()
	SetMaxEvents(m int)
	SetRecycler(f func(any))
	SetTraceInfo(traceID uint64, spanID uint64)
}
