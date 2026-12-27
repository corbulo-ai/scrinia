// Declarations of google.golang.org/grpc/internal/channelz at v1.78.0 (declarations only, no body).

package channelz

import (
	p5 "fmt"
	p8 "golang.org/x/sys/unix"
	p2 "google.golang.org/grpc/connectivity"
	p7 "google.golang.org/grpc/credentials"
	p0 "google.golang.org/grpc/grpclog"
	p6 "net"
	p4 "sync"
	p1 "sync/atomic"
	p3 "time"
)

func AddTraceEvent(l p0.DepthLoggerV2, e Entity, depth int, desc *TraceEvent)

type Channel struct {
	Entity
	ID             int64
	RefName        string
	closeCalled    bool
	nestedChans    map[int64]string
	subChans       map[int64]string
	Parent         *Channel
	trace          *ChannelTrace
	traceRefCount  int32
	ChannelMetrics ChannelMetrics
}

func (*Channel) channelzIdentifier()
func (*Channel) String() string
func (*Channel) id() int64
func (*Channel) SubChans() map[int64]string
func (*Channel) NestedChans() map[int64]string
func (*Channel) Trace() *ChannelTrace
func (*Channel) addChild(id int64, e entry)
func (*Channel) deleteChild(id int64)
func (*Channel) triggerDelete()
func (*Channel) getParentID() int64
func (*Channel) deleteSelfFromTree() (deleted bool)
func (*Channel) deleteSelfFromMap() (delete bool)
func (*Channel) deleteSelfIfReady()
func (*Channel) getChannelTrace() *ChannelTrace
func (*Channel) incrTraceRefCount()
func (*Channel) decrTraceRefCount()
func (*Channel) getTraceRefCount() int
func (*Channel) getRefName() string

type ChannelMetrics struct {
	State                    p1.Pointer[p2.State]
	Target                   p1.Pointer[string]
	CallsStarted             p1.Int64
	CallsSucceeded           p1.Int64
	CallsFailed              p1.Int64
	LastCallStartedTimestamp p1.Int64
}

func (*ChannelMetrics) CopyFrom(o *ChannelMetrics)
func (*ChannelMetrics) Equal(o any) bool
func (*ChannelMetrics) String() string

type ChannelTrace struct {
	cm           *channelMap
	clearCalled  bool
	CreationTime p3.Time
	EventNum     int64
	mu           p4.Mutex
	Events       []*traceEvent
}

func (*ChannelTrace) copy() *ChannelTrace
func (*ChannelTrace) append(e *traceEvent)
func (*ChannelTrace) clear()

const CtError Severity = 3
const CtInfo Severity = 1
const CtUnknown Severity = 0
const CtWarning Severity = 2

type Entity interface {
	id() int64
	isEntity()
	p5.Stringer
}

var EntriesPerPage int

type EphemeralSocketMetrics struct {
	LocalFlowControlWindow  int64
	RemoteFlowControlWindow int64
}

func Error(l p0.DepthLoggerV2, e Entity, args ...any)
func Errorf(l p0.DepthLoggerV2, e Entity, format string, args ...any)
func GetChannel(id int64) *Channel
func GetServer(id int64) *Server
func GetServerSockets(id int64, startID int64, maxResults int) ([]*Socket, bool)
func GetServers(id int64, maxResults int) ([]*Server, bool)
func GetSocket(id int64) *Socket
func GetSocketOption(socket any) *SocketOptionData
func GetSubChannel(id int64) *SubChannel
func GetTopChannels(id int64, maxResults int) ([]*Channel, bool)

var IDGen IDGenerator

type IDGenerator struct{ id int64 }

func (*IDGenerator) Reset()
func (*IDGenerator) genID() int64

type Identifier interface {
	channelzIdentifier()
	Entity
}

func Info(l p0.DepthLoggerV2, e Entity, args ...any)
func Infof(l p0.DepthLoggerV2, e Entity, format string, args ...any)
func IsOn() bool
func NewChannelMetricForTesting(state p2.State, target string, started int64, succeeded int64, failed int64, timestamp int64) *ChannelMetrics
func NewServerMetricsForTesting(started int64, succeeded int64, failed int64, timestamp int64) *ServerMetrics

const RefChannel RefChannelType = 1

type RefChannelType int

func (RefChannelType) String() string

const RefListenSocket RefChannelType = 4
const RefNormalSocket RefChannelType = 5
const RefServer RefChannelType = 3
const RefSubChannel RefChannelType = 2
const RefUnknown RefChannelType = 0

func RegisterChannel(parent *Channel, target string) *Channel
func RegisterServer(ref string) *Server
func RegisterSocket(skt *Socket) *Socket
func RegisterSubChannel(parent *Channel, ref string) *SubChannel
func RemoveEntry(id int64)
func ResetMaxTraceEntryToDefault()

type Server struct {
	Entity
	ID            int64
	RefName       string
	ServerMetrics ServerMetrics
	closeCalled   bool
	sockets       map[int64]string
	listenSockets map[int64]string
	cm            *channelMap
}

func (*Server) ListenSockets() map[int64]string
func (*Server) String() string
func (*Server) id() int64
func (*Server) addChild(id int64, e entry)
func (*Server) deleteChild(id int64)
func (*Server) triggerDelete()
func (*Server) deleteSelfIfReady()
func (*Server) getParentID() int64

type ServerMetrics struct {
	CallsStarted             p1.Int64
	CallsSucceeded           p1.Int64
	CallsFailed              p1.Int64
	LastCallStartedTimestamp p1.Int64
}

func (*ServerMetrics) CopyFrom(o *ServerMetrics)
func SetMaxTraceEntry(i int32)

type Severity int
type Socket struct {
	Entity
	SocketType       SocketType
	ID               int64
	Parent           Entity
	cm               *channelMap
	SocketMetrics    SocketMetrics
	EphemeralMetrics func() *EphemeralSocketMetrics
	RefName          string
	LocalAddr        p6.Addr
	RemoteAddr       p6.Addr
	RemoteName       string
	SocketOptions    *SocketOptionData
	Security         p7.ChannelzSecurityValue
}

func (*Socket) String() string
func (*Socket) id() int64
func (*Socket) addChild(id int64, e entry)
func (*Socket) deleteChild(id int64)
func (*Socket) triggerDelete()
func (*Socket) deleteSelfIfReady()
func (*Socket) getParentID() int64

type SocketMetrics struct {
	StreamsStarted                   p1.Int64
	StreamsSucceeded                 p1.Int64
	StreamsFailed                    p1.Int64
	MessagesSent                     p1.Int64
	MessagesReceived                 p1.Int64
	KeepAlivesSent                   p1.Int64
	LastLocalStreamCreatedTimestamp  p1.Int64
	LastRemoteStreamCreatedTimestamp p1.Int64
	LastMessageSentTimestamp         p1.Int64
	LastMessageReceivedTimestamp     p1.Int64
}
type SocketOptionData struct {
	Linger      *p8.Linger
	RecvTimeout *p8.Timeval
	SendTimeout *p8.Timeval
	TCPInfo     *p8.TCPInfo
}

func (*SocketOptionData) Getsockopt(fd uintptr)

type SocketType string

const SocketTypeListen = "ListenSocket"
const SocketTypeNormal = "NormalSocket"

type SubChannel struct {
	Entity
	ID             int64
	RefName        string
	closeCalled    bool
	sockets        map[int64]string
	parent         *Channel
	trace          *ChannelTrace
	traceRefCount  int32
	ChannelMetrics ChannelMetrics
}

func (*SubChannel) String() string
func (*SubChannel) id() int64
func (*SubChannel) Sockets() map[int64]string
func (*SubChannel) Trace() *ChannelTrace
func (*SubChannel) addChild(id int64, e entry)
func (*SubChannel) deleteChild(id int64)
func (*SubChannel) triggerDelete()
func (*SubChannel) getParentID() int64
func (*SubChannel) deleteSelfFromTree() (deleted bool)
func (*SubChannel) deleteSelfFromMap() (delete bool)
func (*SubChannel) deleteSelfIfReady()
func (*SubChannel) getChannelTrace() *ChannelTrace
func (*SubChannel) incrTraceRefCount()
func (*SubChannel) decrTraceRefCount()
func (*SubChannel) getTraceRefCount() int
func (*SubChannel) getRefName() string

type TraceEvent struct {
	Desc     string
	Severity Severity
	Parent   *TraceEvent
}

func TurnOn()
func Warning(l p0.DepthLoggerV2, e Entity, args ...any)
func Warningf(l p0.DepthLoggerV2, e Entity, format string, args ...any)

type channelMap struct {
	mu               p4.RWMutex
	topLevelChannels map[int64]struct{}
	channels         map[int64]*Channel
	subChannels      map[int64]*SubChannel
	sockets          map[int64]*Socket
	servers          map[int64]*Server
}

func (*channelMap) addServer(id int64, s *Server)
func (*channelMap) addChannel(id int64, cn *Channel, isTopChannel bool, pid int64)
func (*channelMap) addSubChannel(id int64, sc *SubChannel, pid int64)
func (*channelMap) addSocket(s *Socket)
func (*channelMap) removeEntry(id int64)
func (*channelMap) decrTraceRefCount(id int64)
func (*channelMap) findEntry(id int64) entry
func (*channelMap) deleteEntry(id int64) entry
func (*channelMap) traceEvent(id int64, desc *TraceEvent)
func (*channelMap) getTopChannels(id int64, maxResults int) ([]*Channel, bool)
func (*channelMap) getServers(id int64, maxResults int) ([]*Server, bool)
func (*channelMap) getServerSockets(id int64, startID int64, maxResults int) ([]*Socket, bool)
func (*channelMap) getChannel(id int64) *Channel
func (*channelMap) getSubChannel(id int64) *SubChannel
func (*channelMap) getSocket(id int64) *Socket
func (*channelMap) getServer(id int64) *Server

type entry interface {
	addChild(id int64, e entry)
	deleteChild(id int64)
	deleteSelfIfReady()
	getParentID() int64
	triggerDelete()
	Entity
}
type traceEvent struct {
	Desc      string
	Severity  Severity
	Timestamp p3.Time
	RefID     int64
	RefName   string
	RefType   RefChannelType
}
