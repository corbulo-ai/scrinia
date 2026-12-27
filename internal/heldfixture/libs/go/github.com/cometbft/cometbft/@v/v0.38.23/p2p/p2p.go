// Declarations of github.com/cometbft/cometbft/p2p at v0.38.23 (declarations only, no body).

package p2p

import (
	p9 "context"
	p7 "github.com/cometbft/cometbft/config"
	p11 "github.com/cometbft/cometbft/crypto"
	p3 "github.com/cometbft/cometbft/libs/bytes"
	p12 "github.com/cometbft/cometbft/libs/cmap"
	p16 "github.com/cometbft/cometbft/libs/log"
	p13 "github.com/cometbft/cometbft/libs/rand"
	p0 "github.com/cometbft/cometbft/libs/service"
	p8 "github.com/cometbft/cometbft/libs/sync"
	p1 "github.com/cometbft/cometbft/p2p/conn"
	p4 "github.com/cometbft/cometbft/proto/tendermint/p2p"
	p5 "github.com/cosmos/gogoproto/proto"
	p10 "github.com/go-kit/kit/metrics"
	p2 "net"
	p15 "reflect"
	p14 "sync"
	p6 "time"
)

func AddPeerToSwitchPeerSet(sw *Switch, peer Peer)

type AddrBook interface {
	AddAddress(addr *NetAddress, src *NetAddress) error
	AddOurAddress(*NetAddress)
	AddPrivateIDs([]string)
	HasAddress(*NetAddress) bool
	MarkGood(ID)
	OurAddress(*NetAddress) bool
	RemoveAddress(*NetAddress)
	Save()
}
type AddrBookMock struct {
	Addrs        map[string]struct{}
	OurAddrs     map[string]struct{}
	PrivateAddrs map[string]struct{}
}

func (*AddrBookMock) AddAddress(addr *NetAddress, _ *NetAddress) error
func (*AddrBookMock) AddOurAddress(addr *NetAddress)
func (*AddrBookMock) OurAddress(addr *NetAddress) bool
func (*AddrBookMock) MarkGood(ID)
func (*AddrBookMock) HasAddress(addr *NetAddress) bool
func (*AddrBookMock) RemoveAddress(addr *NetAddress)
func (*AddrBookMock) Save()
func (*AddrBookMock) AddPrivateIDs(addrs []string)

type BaseReactor struct {
	p0.BaseService
	Switch *Switch
}

func (*BaseReactor) SetSwitch(sw *Switch)
func (*BaseReactor) GetChannels() []*p1.ChannelDescriptor
func (*BaseReactor) AddPeer(Peer)
func (*BaseReactor) RemovePeer(Peer, interface{})
func (*BaseReactor) Receive(Envelope)
func (*BaseReactor) InitPeer(peer Peer) Peer

type ChannelDescriptor = p1.ChannelDescriptor

func ConnDuplicateIPFilter() ConnFilterFunc

type ConnFilterFunc func(ConnSet, p2.Conn, []p2.IP) error
type ConnSet interface {
	Has(p2.Conn) bool
	HasIP(p2.IP) bool
	Remove(p2.Conn)
	RemoveAddr(p2.Addr)
	Set(p2.Conn, []p2.IP)
}

func Connect2Switches(switches []*Switch, i int, j int)

type ConnectionStatus = p1.ConnectionStatus

func CreateRandomPeer(outbound bool) Peer
func CreateRoutableAddr() (addr string, netAddr *NetAddress)

type DefaultNodeInfo struct {
	ProtocolVersion ProtocolVersion      "json:\"protocol_version\""
	DefaultNodeID   ID                   "json:\"id\""
	ListenAddr      string               "json:\"listen_addr\""
	Network         string               "json:\"network\""
	Version         string               "json:\"version\""
	Channels        p3.HexBytes          "json:\"channels\""
	Moniker         string               "json:\"moniker\""
	Other           DefaultNodeInfoOther "json:\"other\""
}

func (DefaultNodeInfo) ID() ID
func (DefaultNodeInfo) Validate() error
func (DefaultNodeInfo) CompatibleWith(otherInfo NodeInfo) error
func (DefaultNodeInfo) NetAddress() (*NetAddress, error)
func (DefaultNodeInfo) HasChannel(chID byte) bool
func (DefaultNodeInfo) ToProto() *p4.DefaultNodeInfo
func DefaultNodeInfoFromToProto(pb *p4.DefaultNodeInfo) (DefaultNodeInfo, error)

type DefaultNodeInfoOther struct {
	TxIndex    string "json:\"tx_index\""
	RPCAddress string "json:\"rpc_address\""
}

const EmptyNetAddress = "<nil-NetAddress>"

type Envelope struct {
	Src       Peer
	Message   p5.Message
	ChannelID byte
}
type ErrCurrentlyDialingOrExistingAddress struct{ Addr string }

func (ErrCurrentlyDialingOrExistingAddress) Error() string

type ErrFilterTimeout struct{}

func (ErrFilterTimeout) Error() string

type ErrNetAddressInvalid struct {
	Addr string
	Err  error
}

func (ErrNetAddressInvalid) Error() string

type ErrNetAddressLookup struct {
	Addr string
	Err  error
}

func (ErrNetAddressLookup) Error() string

type ErrNetAddressNoID struct{ Addr string }

func (ErrNetAddressNoID) Error() string

type ErrPeerRemoval struct{}

func (ErrPeerRemoval) Error() string

type ErrRejected struct {
	addr              NetAddress
	conn              p2.Conn
	err               error
	id                ID
	isAuthFailure     bool
	isDuplicate       bool
	isFiltered        bool
	isIncompatible    bool
	isNodeInfoInvalid bool
	isSelf            bool
}

func (ErrRejected) Addr() NetAddress
func (ErrRejected) Error() string
func (ErrRejected) IsAuthFailure() bool
func (ErrRejected) IsDuplicate() bool
func (ErrRejected) IsFiltered() bool
func (ErrRejected) IsIncompatible() bool
func (ErrRejected) IsNodeInfoInvalid() bool
func (ErrRejected) IsSelf() bool

type ErrSwitchAuthenticationFailure struct {
	Dialed *NetAddress
	Got    ID
}

func (ErrSwitchAuthenticationFailure) Error() string

type ErrSwitchConnectToSelf struct{ Addr *NetAddress }

func (ErrSwitchConnectToSelf) Error() string

type ErrSwitchDuplicatePeerID struct{ ID ID }

func (ErrSwitchDuplicatePeerID) Error() string

type ErrSwitchDuplicatePeerIP struct{ IP p2.IP }

func (ErrSwitchDuplicatePeerIP) Error() string

type ErrTransportClosed struct{}

func (ErrTransportClosed) Error() string
func FuzzConn(conn p2.Conn) p2.Conn
func FuzzConnAfter(conn p2.Conn, d p6.Duration) p2.Conn
func FuzzConnAfterFromConfig(conn p2.Conn, d p6.Duration, config *p7.FuzzConnConfig) p2.Conn
func FuzzConnFromConfig(conn p2.Conn, config *p7.FuzzConnConfig) p2.Conn

type FuzzedConnection struct {
	conn   p2.Conn
	mtx    p8.Mutex
	start  <-chan p6.Time
	active bool
	config *p7.FuzzConnConfig
}

func (*FuzzedConnection) Config() *p7.FuzzConnConfig
func (*FuzzedConnection) Read(data []byte) (n int, err error)
func (*FuzzedConnection) Write(data []byte) (n int, err error)
func (*FuzzedConnection) Close() error
func (*FuzzedConnection) LocalAddr() p2.Addr
func (*FuzzedConnection) RemoteAddr() p2.Addr
func (*FuzzedConnection) SetDeadline(t p6.Time) error
func (*FuzzedConnection) SetReadDeadline(t p6.Time) error
func (*FuzzedConnection) SetWriteDeadline(t p6.Time) error
func (*FuzzedConnection) randomDuration() p6.Duration
func (*FuzzedConnection) fuzz() bool
func (*FuzzedConnection) shouldFuzz() bool

type ID string

func IDAddressString(id ID, protocolHostPort string) string

const IDByteLength = 20

type IPResolver interface {
	LookupIPAddr(p9.Context, string) ([]p2.IPAddr, error)
}
type IPeerSet interface {
	Get(key ID) Peer
	Has(key ID) bool
	HasIP(ip p2.IP) bool
	List() []Peer
	Size() int
}

func LoadNodeKey(filePath string) (*NodeKey, error)
func LoadOrGenNodeKey(filePath string) (*NodeKey, error)
func MConnConfig(cfg *p7.P2PConfig) p1.MConnConfig
func MakeConnectedSwitches(cfg *p7.P2PConfig, n int, initSwitch func(int, *Switch) *Switch, connect func([]*Switch, int, int)) []*Switch
func MakePoWTarget(difficulty uint, targetBits uint) []byte
func MakeSwitch(cfg *p7.P2PConfig, i int, initSwitch func(int, *Switch) *Switch, opts ...SwitchOption) *Switch
func MaxNodeInfoSize() int

type Metrics struct {
	Peers                    p10.Gauge
	PeerReceiveBytesTotal    p10.Counter "metrics_labels:\"peer_id,chID\""
	PeerSendBytesTotal       p10.Counter "metrics_labels:\"peer_id,chID\""
	PeerPendingSendBytes     p10.Gauge   "metrics_labels:\"peer_id\""
	NumTxs                   p10.Gauge   "metrics_labels:\"peer_id\""
	MessageReceiveBytesTotal p10.Counter "metrics_labels:\"message_type\""
	MessageSendBytesTotal    p10.Counter "metrics_labels:\"message_type\""
}

const MetricsSubsystem = "p2p"

type MultiplexTransport struct {
	netAddr                NetAddress
	listener               p2.Listener
	maxIncomingConnections int
	acceptc                chan accept
	closec                 chan struct{}
	conns                  ConnSet
	connFilters            []ConnFilterFunc
	dialTimeout            p6.Duration
	filterTimeout          p6.Duration
	handshakeTimeout       p6.Duration
	nodeInfo               NodeInfo
	nodeKey                NodeKey
	resolver               IPResolver
	mConfig                p1.MConnConfig
}

func (*MultiplexTransport) NetAddress() NetAddress
func (*MultiplexTransport) Accept(cfg peerConfig) (Peer, error)
func (*MultiplexTransport) Dial(addr NetAddress, cfg peerConfig) (Peer, error)
func (*MultiplexTransport) Close() error
func (*MultiplexTransport) Listen(addr NetAddress) error
func (*MultiplexTransport) AddChannel(chID byte)
func (*MultiplexTransport) acceptPeers()
func (*MultiplexTransport) Cleanup(p Peer)
func (*MultiplexTransport) cleanup(c p2.Conn) error
func (*MultiplexTransport) filterConn(c p2.Conn) (err error)
func (*MultiplexTransport) upgrade(c p2.Conn, dialedAddr *NetAddress) (secretConn *p1.SecretConnection, nodeInfo NodeInfo, err error)
func (*MultiplexTransport) wrapPeer(c p2.Conn, ni NodeInfo, cfg peerConfig, socketAddr *NetAddress) Peer
func MultiplexTransportConnFilters(filters ...ConnFilterFunc) MultiplexTransportOption
func MultiplexTransportFilterTimeout(timeout p6.Duration) MultiplexTransportOption
func MultiplexTransportMaxIncomingConnections(n int) MultiplexTransportOption

type MultiplexTransportOption func(*MultiplexTransport)

func MultiplexTransportResolver(resolver IPResolver) MultiplexTransportOption

type NetAddress struct {
	ID   ID     "json:\"id\""
	IP   p2.IP  "json:\"ip\""
	Port uint16 "json:\"port\""
}

func (*NetAddress) ToProto() p4.NetAddress
func (*NetAddress) Equals(other interface{}) bool
func (*NetAddress) Same(other interface{}) bool
func (*NetAddress) String() string
func (*NetAddress) DialString() string
func (*NetAddress) Dial() (p2.Conn, error)
func (*NetAddress) DialTimeout(timeout p6.Duration) (p2.Conn, error)
func (*NetAddress) Routable() bool
func (*NetAddress) Valid() error
func (*NetAddress) HasID() bool
func (*NetAddress) Local() bool
func (*NetAddress) ReachabilityTo(o *NetAddress) int
func (*NetAddress) RFC1918() bool
func (*NetAddress) RFC3849() bool
func (*NetAddress) RFC3927() bool
func (*NetAddress) RFC3964() bool
func (*NetAddress) RFC4193() bool
func (*NetAddress) RFC4380() bool
func (*NetAddress) RFC4843() bool
func (*NetAddress) RFC4862() bool
func (*NetAddress) RFC6052() bool
func (*NetAddress) RFC6145() bool
func (*NetAddress) OnionCatTor() bool
func NetAddressFromProto(pb p4.NetAddress) (*NetAddress, error)
func NetAddressesFromProto(pbs []p4.NetAddress) ([]*NetAddress, error)
func NetAddressesToProto(nas []*NetAddress) []p4.NetAddress
func NewBaseReactor(name string, impl Reactor) *BaseReactor
func NewConnSet() ConnSet
func NewMultiplexTransport(nodeInfo NodeInfo, nodeKey NodeKey, mConfig p1.MConnConfig) *MultiplexTransport
func NewNetAddress(id ID, addr p2.Addr) *NetAddress
func NewNetAddressIPPort(ip p2.IP, port uint16) *NetAddress
func NewNetAddressString(addr string) (*NetAddress, error)
func NewNetAddressStrings(addrs []string) ([]*NetAddress, []error)
func NewPeerSet() *PeerSet
func NewProtocolVersion(p2p uint64, block uint64, app uint64) ProtocolVersion
func NewSwitch(cfg *p7.P2PConfig, transport Transport, options ...SwitchOption) *Switch

type NodeInfo interface {
	ID() ID
	nodeInfoAddress
	nodeInfoTransport
}
type NodeKey struct {
	PrivKey p11.PrivKey "json:\"priv_key\""
}

func (*NodeKey) ID() ID
func (*NodeKey) PubKey() p11.PubKey
func (*NodeKey) SaveAs(filePath string) error
func NopMetrics() *Metrics

type Peer interface {
	CloseConn() error
	FlushStop()
	Get(string) interface{}
	GetRemovalFailed() bool
	ID() ID
	IsOutbound() bool
	IsPersistent() bool
	NodeInfo() NodeInfo
	RemoteAddr() p2.Addr
	RemoteIP() p2.IP
	Send(Envelope) bool
	Set(string, interface{})
	SetRemovalFailed()
	SocketAddr() *NetAddress
	Status() p1.ConnectionStatus
	TrySend(Envelope) bool
	p0.Service
}
type PeerFilterFunc func(IPeerSet, Peer) error

func PeerMetrics(metrics *Metrics) PeerOption

type PeerOption func(*peer)
type PeerSet struct {
	mtx    p8.Mutex
	lookup map[ID]*peerSetItem
	list   []Peer
}

func (*PeerSet) Add(peer Peer) error
func (*PeerSet) Has(peerKey ID) bool
func (*PeerSet) HasIP(peerIP p2.IP) bool
func (*PeerSet) hasIP(peerIP p2.IP) bool
func (*PeerSet) Get(peerKey ID) Peer
func (*PeerSet) Remove(peer Peer) bool
func (*PeerSet) Size() int
func (*PeerSet) List() []Peer
func PrometheusMetrics(namespace string, labelsAndValues ...string) *Metrics

type ProtocolVersion struct {
	P2P   uint64 "json:\"p2p\""
	Block uint64 "json:\"block\""
	App   uint64 "json:\"app\""
}

func PubKeyToID(pubKey p11.PubKey) ID

type Reactor interface {
	AddPeer(peer Peer)
	GetChannels() []*p1.ChannelDescriptor
	InitPeer(peer Peer) Peer
	Receive(Envelope)
	RemovePeer(peer Peer, reason interface{})
	SetSwitch(*Switch)
	p0.Service
}

func StartSwitches(switches []*Switch) error

type Switch struct {
	p0.BaseService
	config               *p7.P2PConfig
	reactors             map[string]Reactor
	chDescs              []*p1.ChannelDescriptor
	reactorsByCh         map[byte]Reactor
	msgTypeByChID        map[byte]p5.Message
	peers                *PeerSet
	dialing              *p12.CMap
	reconnecting         *p12.CMap
	nodeInfo             NodeInfo
	nodeKey              *NodeKey
	addrBook             AddrBook
	persistentPeersAddrs []*NetAddress
	unconditionalPeerIDs map[ID]struct{}
	transport            Transport
	filterTimeout        p6.Duration
	peerFilters          []PeerFilterFunc
	rng                  *p13.Rand
	metrics              *Metrics
	mlc                  *metricsLabelCache
}

func (*Switch) NetAddress() *NetAddress
func (*Switch) AddReactor(name string, reactor Reactor) Reactor
func (*Switch) RemoveReactor(name string, reactor Reactor)
func (*Switch) Reactors() map[string]Reactor
func (*Switch) Reactor(name string) Reactor
func (*Switch) SetNodeInfo(nodeInfo NodeInfo)
func (*Switch) NodeInfo() NodeInfo
func (*Switch) SetNodeKey(nodeKey *NodeKey)
func (*Switch) OnStart() error
func (*Switch) OnStop()
func (*Switch) Broadcast(e Envelope) chan bool
func (*Switch) NumPeers() (outbound int, inbound int, dialing int)
func (*Switch) IsPeerUnconditional(id ID) bool
func (*Switch) MaxNumOutboundPeers() int
func (*Switch) Peers() IPeerSet
func (*Switch) StopPeerForError(peer Peer, reason interface{})
func (*Switch) StopPeerGracefully(peer Peer)
func (*Switch) stopAndRemovePeer(peer Peer, reason interface{})
func (*Switch) reconnectToPeer(addr *NetAddress)
func (*Switch) SetAddrBook(addrBook AddrBook)
func (*Switch) MarkPeerAsGood(peer Peer)
func (*Switch) DialPeersAsync(peers []string) error
func (*Switch) dialPeersAsync(netAddrs []*NetAddress)
func (*Switch) DialPeerWithAddress(addr *NetAddress) error
func (*Switch) randomSleep(interval p6.Duration)
func (*Switch) IsDialingOrExistingAddress(addr *NetAddress) bool
func (*Switch) AddPersistentPeers(addrs []string) error
func (*Switch) AddUnconditionalPeerIDs(ids []string) error
func (*Switch) AddPrivatePeerIDs(ids []string) error
func (*Switch) IsPeerPersistent(na *NetAddress) bool
func (*Switch) acceptRoutine()
func (*Switch) addOutboundPeerWithConfig(addr *NetAddress, cfg *p7.P2PConfig) error
func (*Switch) filterPeer(p Peer) error
func (*Switch) addPeer(p Peer) error
func (*Switch) addPeerWithConnection(conn p2.Conn) error
func SwitchFilterTimeout(timeout p6.Duration) SwitchOption

type SwitchOption func(*Switch)

func SwitchPeerFilters(filters ...PeerFilterFunc) SwitchOption

const TestHost = "localhost"

type Transport interface {
	Accept(peerConfig) (Peer, error)
	Cleanup(Peer)
	Dial(NetAddress, peerConfig) (Peer, error)
	NetAddress() NetAddress
}
type Unwrapper interface {
	Unwrap() (p5.Message, error)
	p5.Message
}

func WithMetrics(metrics *Metrics) SwitchOption

type Wrapper interface {
	Wrap() p5.Message
	p5.Message
}
type accept struct {
	netAddr  *NetAddress
	conn     p2.Conn
	nodeInfo NodeInfo
	err      error
}
type metricsLabelCache struct {
	mtx               *p14.RWMutex
	messageLabelNames map[p15.Type]string
}

func (*metricsLabelCache) ValueToMetricLabel(i interface{}) string

type nodeInfoAddress interface{ NetAddress() (*NetAddress, error) }
type nodeInfoTransport interface {
	CompatibleWith(other NodeInfo) error
	Validate() error
}
type peer struct {
	p0.BaseService
	peerConn
	mconn                *p1.MConnection
	nodeInfo             NodeInfo
	channels             []byte
	Data                 *p12.CMap
	metrics              *Metrics
	metricsTicker        *p6.Ticker
	mlc                  *metricsLabelCache
	removalAttemptFailed bool
}

func (*peer) String() string
func (*peer) SetLogger(l p16.Logger)
func (*peer) OnStart() error
func (*peer) FlushStop()
func (*peer) OnStop()
func (*peer) ID() ID
func (*peer) IsOutbound() bool
func (*peer) IsPersistent() bool
func (*peer) NodeInfo() NodeInfo
func (*peer) SocketAddr() *NetAddress
func (*peer) Status() p1.ConnectionStatus
func (*peer) Send(e Envelope) bool
func (*peer) TrySend(e Envelope) bool
func (*peer) send(chID byte, msg p5.Message, sendFunc func(byte, []byte) bool) bool
func (*peer) Get(key string) interface{}
func (*peer) Set(key string, data interface{})
func (*peer) hasChannel(chID byte) bool
func (*peer) CloseConn() error
func (*peer) SetRemovalFailed()
func (*peer) GetRemovalFailed() bool
func (*peer) RemoteAddr() p2.Addr
func (*peer) CanSend(chID byte) bool
func (*peer) metricsReporter()

type peerConfig struct {
	chDescs       []*p1.ChannelDescriptor
	onPeerError   func(Peer, interface{})
	outbound      bool
	isPersistent  func(*NetAddress) bool
	reactorsByCh  map[byte]Reactor
	msgTypeByChID map[byte]p5.Message
	metrics       *Metrics
	mlc           *metricsLabelCache
}
type peerConn struct {
	outbound   bool
	persistent bool
	conn       p2.Conn
	socketAddr *NetAddress
	ip         p2.IP
}

func (peerConn) ID() ID
func (peerConn) RemoteIP() p2.IP
func (*peerConn) CloseConn()

type peerSetItem struct {
	peer  Peer
	index int
}
