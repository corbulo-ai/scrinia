// Declarations of github.com/cometbft/cometbft/rpc/jsonrpc/client at v0.38.23 (declarations only, no body).

package client

import (
	p0 "context"
	p8 "github.com/cometbft/cometbft/libs/service"
	p2 "github.com/cometbft/cometbft/libs/sync"
	p3 "github.com/cometbft/cometbft/rpc/jsonrpc/types"
	p5 "github.com/gorilla/websocket"
	p9 "github.com/rcrowley/go-metrics"
	p6 "net"
	p1 "net/http"
	p7 "sync"
	p4 "time"
)

type Caller interface {
	Call(ctx p0.Context, method string, params map[string]interface{}, result interface{}) (interface{}, error)
}
type Client struct {
	address   string
	username  string
	password  string
	client    *p1.Client
	mtx       p2.Mutex
	nextReqID int
}

func (*Client) Call(ctx p0.Context, method string, params map[string]interface{}, result interface{}) (interface{}, error)
func (*Client) String() string
func (*Client) NewRequestBatch() *RequestBatch
func (*Client) sendBatch(ctx p0.Context, requests []*jsonRPCBufferedRequest) ([]interface{}, error)
func (*Client) nextRequestID() p3.JSONRPCIntID
func DefaultHTTPClient(remoteAddr string) (*p1.Client, error)

type HTTPClient interface {
	Call(ctx p0.Context, method string, params map[string]interface{}, result interface{}) (interface{}, error)
}

func MaxReconnectAttempts(max int) func(*WSClient)
func New(remote string) (*Client, error)
func NewURI(remote string) (*URIClient, error)
func NewWS(remoteAddr string, endpoint string, options ...func(*WSClient)) (*WSClient, error)
func NewWithHTTPClient(remote string, client *p1.Client) (*Client, error)
func OnReconnect(cb func()) func(*WSClient)
func PingPeriod(pingPeriod p4.Duration) func(*WSClient)
func ReadWait(readWait p4.Duration) func(*WSClient)

type RequestBatch struct {
	client   *Client
	mtx      p2.Mutex
	requests []*jsonRPCBufferedRequest
}

func (*RequestBatch) Count() int
func (*RequestBatch) enqueue(req *jsonRPCBufferedRequest)
func (*RequestBatch) Clear() int
func (*RequestBatch) clear() int
func (*RequestBatch) Send(ctx p0.Context) ([]interface{}, error)
func (*RequestBatch) Call(_ p0.Context, method string, params map[string]interface{}, result interface{}) (interface{}, error)

type URIClient struct {
	address string
	client  *p1.Client
}

func (*URIClient) Call(ctx p0.Context, method string, params map[string]interface{}, result interface{}) (interface{}, error)

const URIClientRequestID p3.JSONRPCIntID = -1

type WSClient struct {
	conn                 *p5.Conn
	Address              string
	Endpoint             string
	Username             string
	Password             string
	Dialer               func(string, string) (p6.Conn, error)
	ResponsesCh          chan p3.RPCResponse
	onReconnect          func()
	send                 chan p3.RPCRequest
	backlog              chan p3.RPCRequest
	reconnectAfter       chan error
	readRoutineQuit      chan struct{}
	maxReconnectAttempts int
	protocol             string
	wg                   p7.WaitGroup
	mtx                  p2.RWMutex
	sentLastPingAt       p4.Time
	reconnecting         bool
	nextReqID            int
	writeWait            p4.Duration
	readWait             p4.Duration
	pingPeriod           p4.Duration
	p8.BaseService
	PingPongLatencyTimer p9.Timer
}

func (*WSClient) String() string
func (*WSClient) OnStart() error
func (*WSClient) Stop() error
func (*WSClient) IsReconnecting() bool
func (*WSClient) IsActive() bool
func (*WSClient) Send(ctx p0.Context, request p3.RPCRequest) error
func (*WSClient) Call(ctx p0.Context, method string, params map[string]interface{}) error
func (*WSClient) CallWithArrayParams(ctx p0.Context, method string, params []interface{}) error
func (*WSClient) nextRequestID() p3.JSONRPCIntID
func (*WSClient) dial() error
func (*WSClient) reconnect() error
func (*WSClient) startReadWriteRoutines()
func (*WSClient) processBacklog() error
func (*WSClient) reconnectRoutine()
func (*WSClient) writeRoutine()
func (*WSClient) readRoutine()
func (*WSClient) Subscribe(ctx p0.Context, query string) error
func (*WSClient) Unsubscribe(ctx p0.Context, query string) error
func (*WSClient) UnsubscribeAll(ctx p0.Context) error
func WriteWait(writeWait p4.Duration) func(*WSClient)

type jsonRPCBufferedRequest struct {
	request p3.RPCRequest
	result  interface{}
}
