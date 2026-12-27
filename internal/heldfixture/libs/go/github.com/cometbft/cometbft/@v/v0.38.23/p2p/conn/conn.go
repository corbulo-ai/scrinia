// Declarations of github.com/cometbft/cometbft/p2p/conn at v0.38.23 (declarations only, no body).

package conn

import (
	p9 "bufio"
	p14 "crypto/cipher"
	p6 "github.com/cometbft/cometbft/config"
	p13 "github.com/cometbft/cometbft/crypto"
	p5 "github.com/cometbft/cometbft/libs/flowrate"
	p0 "github.com/cometbft/cometbft/libs/log"
	p2 "github.com/cometbft/cometbft/libs/protoio"
	p7 "github.com/cometbft/cometbft/libs/service"
	p10 "github.com/cometbft/cometbft/libs/sync"
	p11 "github.com/cometbft/cometbft/libs/timer"
	p1 "github.com/cometbft/cometbft/proto/tendermint/p2p"
	p3 "github.com/cosmos/gogoproto/proto"
	p12 "io"
	p8 "net"
	p4 "time"
)

type Channel struct {
	conn                    *MConnection
	desc                    ChannelDescriptor
	sendQueue               chan []byte
	sendQueueSize           int32
	recving                 []byte
	sending                 []byte
	recentlySent            int64
	maxPacketMsgPayloadSize int
	Logger                  p0.Logger
}

func (*Channel) SetLogger(l p0.Logger)
func (*Channel) sendBytes(bytes []byte) bool
func (*Channel) trySendBytes(bytes []byte) bool
func (*Channel) loadSendQueueSize() (size int)
func (*Channel) canSend() bool
func (*Channel) isSendPending() bool
func (*Channel) nextPacketMsg() p1.PacketMsg
func (*Channel) writePacketMsgTo(w p2.Writer) (n int, err error)
func (*Channel) recvPacketMsg(packet p1.PacketMsg) ([]byte, error)
func (*Channel) updateStats()

type ChannelDescriptor struct {
	ID                  byte
	Priority            int
	SendQueueCapacity   int
	RecvBufferCapacity  int
	RecvMessageCapacity int
	MessageType         p3.Message
}

func (ChannelDescriptor) FillDefaults() (filled ChannelDescriptor)

type ChannelStatus struct {
	ID                byte
	SendQueueCapacity int
	SendQueueSize     int
	Priority          int
	RecentlySent      int64
}
type ConnectionStatus struct {
	Duration    p4.Duration
	SendMonitor p5.Status
	RecvMonitor p5.Status
	Channels    []ChannelStatus
}

func DefaultMConnConfig() MConnConfig

var ErrSmallOrderRemotePubKey error

type MConnConfig struct {
	SendRate                int64              "mapstructure:\"send_rate\""
	RecvRate                int64              "mapstructure:\"recv_rate\""
	MaxPacketMsgPayloadSize int                "mapstructure:\"max_packet_msg_payload_size\""
	FlushThrottle           p4.Duration        "mapstructure:\"flush_throttle\""
	PingInterval            p4.Duration        "mapstructure:\"ping_interval\""
	PongTimeout             p4.Duration        "mapstructure:\"pong_timeout\""
	TestFuzz                bool               "mapstructure:\"test_fuzz\""
	TestFuzzConfig          *p6.FuzzConnConfig "mapstructure:\"test_fuzz_config\""
}
type MConnection struct {
	p7.BaseService
	conn              p8.Conn
	bufConnReader     *p9.Reader
	bufConnWriter     *p9.Writer
	sendMonitor       *p5.Monitor
	recvMonitor       *p5.Monitor
	send              chan struct{}
	pong              chan struct{}
	channels          []*Channel
	channelsIdx       map[byte]*Channel
	onReceive         receiveCbFunc
	onError           errorCbFunc
	errored           uint32
	config            MConnConfig
	quitSendRoutine   chan struct{}
	doneSendRoutine   chan struct{}
	quitRecvRoutine   chan struct{}
	stopMtx           p10.Mutex
	flushTimer        *p11.ThrottleTimer
	pingTimer         *p4.Ticker
	pongTimer         *p4.Timer
	pongTimeoutCh     chan bool
	chStatsTimer      *p4.Ticker
	created           p4.Time
	_maxPacketMsgSize int
}

func (*MConnection) SetLogger(l p0.Logger)
func (*MConnection) OnStart() error
func (*MConnection) stopServices() (alreadyStopped bool)
func (*MConnection) FlushStop()
func (*MConnection) OnStop()
func (*MConnection) String() string
func (*MConnection) flush()
func (*MConnection) _recover()
func (*MConnection) stopForError(r interface{})
func (*MConnection) Send(chID byte, msgBytes []byte) bool
func (*MConnection) TrySend(chID byte, msgBytes []byte) bool
func (*MConnection) CanSend(chID byte) bool
func (*MConnection) sendRoutine()
func (*MConnection) sendSomePacketMsgs(w p2.Writer) bool
func (*MConnection) sendBatchPacketMsgs(w p2.Writer, batchSize int) bool
func (*MConnection) sendPacketMsgOnChannel(w p2.Writer, sendChannel *Channel) (int, bool)
func (*MConnection) recvRoutine()
func (*MConnection) stopPongTimer()
func (*MConnection) maxPacketMsgSize() int
func (*MConnection) Status() ConnectionStatus
func MakeSecretConnection(conn p12.ReadWriteCloser, locPrivKey p13.PrivKey) (*SecretConnection, error)
func NetPipe() (p8.Conn, p8.Conn)
func NewMConnection(conn p8.Conn, chDescs []*ChannelDescriptor, onReceive receiveCbFunc, onError errorCbFunc) *MConnection
func NewMConnectionWithConfig(conn p8.Conn, chDescs []*ChannelDescriptor, onReceive receiveCbFunc, onError errorCbFunc, config MConnConfig) *MConnection

type errorCbFunc func(interface{})
type receiveCbFunc func(chID byte, msgBytes []byte)
