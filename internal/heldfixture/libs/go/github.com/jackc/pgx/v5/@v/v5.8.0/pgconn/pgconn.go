// Declarations of github.com/jackc/pgx/v5/pgconn at v5.8.0 (declarations only, no body).

package pgconn

import (
	p9 "container/list"
	p0 "context"
	p4 "crypto/tls"
	p5 "github.com/jackc/pgx/v5/pgconn/ctxwatch"
	p7 "github.com/jackc/pgx/v5/pgconn/internal/bgreader"
	p2 "github.com/jackc/pgx/v5/pgproto3"
	p1 "io"
	p6 "net"
	p8 "sync"
	p3 "time"
)

type AfterConnectFunc func(ctx p0.Context, pgconn *PgConn) error
type Batch struct {
	buf []byte
	err error
}

func (*Batch) ExecParams(sql string, paramValues [][]byte, paramOIDs []uint32, paramFormats []int16, resultFormats []int16)
func (*Batch) ExecPrepared(stmtName string, paramValues [][]byte, paramFormats []int16, resultFormats []int16)

type BuildFrontendFunc func(r p1.Reader, w p1.Writer) *p2.Frontend
type CancelRequestContextWatcherHandler struct {
	Conn                           *PgConn
	CancelRequestDelay             p3.Duration
	DeadlineDelay                  p3.Duration
	cancelFinishedChan             chan struct{}
	handleUnwatchAfterCancelCalled func()
}

func (*CancelRequestContextWatcherHandler) HandleCancel(p0.Context)
func (*CancelRequestContextWatcherHandler) HandleUnwatchAfterCancel()

type CloseComplete struct{}
type CommandTag struct{ s string }

func (CommandTag) RowsAffected() int64
func (CommandTag) String() string
func (CommandTag) Insert() bool
func (CommandTag) Update() bool
func (CommandTag) Delete() bool
func (CommandTag) Select() bool

type Config struct {
	Host                       string
	Port                       uint16
	Database                   string
	User                       string
	Password                   string
	TLSConfig                  *p4.Config
	ConnectTimeout             p3.Duration
	DialFunc                   DialFunc
	LookupFunc                 LookupFunc
	BuildFrontend              BuildFrontendFunc
	BuildContextWatcherHandler func(*PgConn) p5.Handler
	RuntimeParams              map[string]string
	KerberosSrvName            string
	KerberosSpn                string
	Fallbacks                  []*FallbackConfig
	SSLNegotiation             string
	AfterNetConnect            func(ctx p0.Context, config *Config, conn p6.Conn) (p6.Conn, error)
	ValidateConnect            ValidateConnectFunc
	AfterConnect               AfterConnectFunc
	OnNotice                   NoticeHandler
	OnNotification             NotificationHandler
	OnPgError                  PgErrorHandler
	createdByParseConfig       bool
}

func (*Config) Copy() *Config
func Connect(ctx p0.Context, connString string) (*PgConn, error)
func ConnectConfig(ctx p0.Context, config *Config) (*PgConn, error)

type ConnectError struct {
	Config *Config
	err    error
}

func (*ConnectError) Error() string
func (*ConnectError) Unwrap() error
func ConnectWithOptions(ctx p0.Context, connString string, parseConfigOptions ParseConfigOptions) (*PgConn, error)
func Construct(hc *HijackedConn) (*PgConn, error)

type DeadlineContextWatcherHandler struct {
	Conn          p6.Conn
	DeadlineDelay p3.Duration
}

func (*DeadlineContextWatcherHandler) HandleCancel(ctx p0.Context)
func (*DeadlineContextWatcherHandler) HandleUnwatchAfterCancel()

type DialFunc func(ctx p0.Context, network string, addr string) (p6.Conn, error)

func ErrorResponseToPgError(msg *p2.ErrorResponse) *PgError

type FallbackConfig struct {
	Host      string
	Port      uint16
	TLSConfig *p4.Config
}
type FieldDescription struct {
	Name                 string
	TableOID             uint32
	TableAttributeNumber uint16
	DataTypeOID          uint32
	DataTypeSize         int16
	TypeModifier         int32
	Format               int16
}
type GSS interface {
	Continue(inToken []byte) (done bool, outToken []byte, err error)
	GetInitToken(host string, service string) ([]byte, error)
	GetInitTokenFromSPN(spn string) ([]byte, error)
}
type GetSSLPasswordFunc func(ctx p0.Context) string
type HijackedConn struct {
	Conn              p6.Conn
	PID               uint32
	SecretKey         uint32
	ParameterStatuses map[string]string
	TxStatus          byte
	Frontend          *p2.Frontend
	Config            *Config
	CustomData        map[string]any
}
type LookupFunc func(ctx p0.Context, host string) (addrs []string, err error)
type MultiResultReader struct {
	pgConn *PgConn
	ctx    p0.Context
	rr     *ResultReader
	closed bool
	err    error
}

func (*MultiResultReader) ReadAll() ([]*Result, error)
func (*MultiResultReader) receiveMessage() (p2.BackendMessage, error)
func (*MultiResultReader) NextResult() bool
func (*MultiResultReader) ResultReader() *ResultReader
func (*MultiResultReader) Close() error
func NetworkAddress(host string, port uint16) (network string, address string)
func NewCommandTag(s string) CommandTag

type NewGSSFunc func() (GSS, error)

func NewParseConfigError(conn string, msg string, err error) error

type NotPreferredError struct {
	err         error
	safeToRetry bool
}

func (*NotPreferredError) Error() string
func (*NotPreferredError) SafeToRetry() bool
func (*NotPreferredError) Unwrap() error

type Notice struct {
	Severity            string
	SeverityUnlocalized string
	Code                string
	Message             string
	Detail              string
	Hint                string
	Position            int32
	InternalPosition    int32
	InternalQuery       string
	Where               string
	SchemaName          string
	TableName           string
	ColumnName          string
	DataTypeName        string
	ConstraintName      string
	File                string
	Line                int32
	Routine             string
}
type NoticeHandler func(*PgConn, *Notice)
type Notification struct {
	PID     uint32
	Channel string
	Payload string
}
type NotificationHandler func(*PgConn, *Notification)

func ParseConfig(connString string) (*Config, error)

type ParseConfigError struct {
	ConnString string
	msg        string
	err        error
}

func (*ParseConfigError) Error() string
func (*ParseConfigError) Unwrap() error

type ParseConfigOptions struct{ GetSSLPassword GetSSLPasswordFunc }

func ParseConfigWithOptions(connString string, options ParseConfigOptions) (*Config, error)

type PgConn struct {
	conn                p6.Conn
	pid                 uint32
	secretKey           uint32
	parameterStatuses   map[string]string
	txStatus            byte
	frontend            *p2.Frontend
	bgReader            *p7.BGReader
	slowWriteTimer      *p3.Timer
	bgReaderStarted     chan struct{}
	customData          map[string]any
	config              *Config
	status              byte
	bufferingReceive    bool
	bufferingReceiveMux p8.Mutex
	bufferingReceiveMsg p2.BackendMessage
	bufferingReceiveErr error
	peekedMsg           p2.BackendMessage
	resultReader        ResultReader
	multiResultReader   MultiResultReader
	pipeline            Pipeline
	contextWatcher      *p5.ContextWatcher
	fieldDescriptions   [16]FieldDescription
	cleanupDone         chan struct{}
}

func (*PgConn) scramAuth(serverAuthMechanisms []string) error
func (*PgConn) rxSASLContinue() (*p2.AuthenticationSASLContinue, error)
func (*PgConn) rxSASLFinal() (*p2.AuthenticationSASLFinal, error)
func (*PgConn) gssAuth() error
func (*PgConn) rxGSSContinue() (*p2.AuthenticationGSSContinue, error)
func (*PgConn) txPasswordMessage(password string) (err error)
func (*PgConn) signalMessage() chan struct{}
func (*PgConn) ReceiveMessage(ctx p0.Context) (p2.BackendMessage, error)
func (*PgConn) peekMessage() (p2.BackendMessage, error)
func (*PgConn) receiveMessage() (p2.BackendMessage, error)
func (*PgConn) Conn() p6.Conn
func (*PgConn) PID() uint32
func (*PgConn) TxStatus() byte
func (*PgConn) SecretKey() uint32
func (*PgConn) Frontend() *p2.Frontend
func (*PgConn) Close(ctx p0.Context) error
func (*PgConn) asyncClose()
func (*PgConn) CleanupDone() chan struct{}
func (*PgConn) IsClosed() bool
func (*PgConn) IsBusy() bool
func (*PgConn) lock() error
func (*PgConn) unlock()
func (*PgConn) ParameterStatus(key string) string
func (*PgConn) convertRowDescription(dst []FieldDescription, rd *p2.RowDescription) []FieldDescription
func (*PgConn) Prepare(ctx p0.Context, name string, sql string, paramOIDs []uint32) (*StatementDescription, error)
func (*PgConn) Deallocate(ctx p0.Context, name string) error
func (*PgConn) CancelRequest(ctx p0.Context) error
func (*PgConn) WaitForNotification(ctx p0.Context) error
func (*PgConn) Exec(ctx p0.Context, sql string) *MultiResultReader
func (*PgConn) ExecParams(ctx p0.Context, sql string, paramValues [][]byte, paramOIDs []uint32, paramFormats []int16, resultFormats []int16) *ResultReader
func (*PgConn) ExecPrepared(ctx p0.Context, stmtName string, paramValues [][]byte, paramFormats []int16, resultFormats []int16) *ResultReader
func (*PgConn) execExtendedPrefix(ctx p0.Context, paramValues [][]byte) *ResultReader
func (*PgConn) execExtendedSuffix(result *ResultReader)
func (*PgConn) CopyTo(ctx p0.Context, w p1.Writer, sql string) (CommandTag, error)
func (*PgConn) CopyFrom(ctx p0.Context, r p1.Reader, sql string) (CommandTag, error)
func (*PgConn) ExecBatch(ctx p0.Context, batch *Batch) *MultiResultReader
func (*PgConn) EscapeString(s string) (string, error)
func (*PgConn) CheckConn() error
func (*PgConn) Ping(ctx p0.Context) error
func (*PgConn) makeCommandTag(buf []byte) CommandTag
func (*PgConn) enterPotentialWriteReadDeadlock()
func (*PgConn) exitPotentialWriteReadDeadlock()
func (*PgConn) flushWithPotentialWriteReadDeadlock() error
func (*PgConn) SyncConn(ctx p0.Context) error
func (*PgConn) CustomData() map[string]any
func (*PgConn) Hijack() (*HijackedConn, error)
func (*PgConn) StartPipeline(ctx p0.Context) *Pipeline

type PgError struct {
	Severity            string
	SeverityUnlocalized string
	Code                string
	Message             string
	Detail              string
	Hint                string
	Position            int32
	InternalPosition    int32
	InternalQuery       string
	Where               string
	SchemaName          string
	TableName           string
	ColumnName          string
	DataTypeName        string
	ConstraintName      string
	File                string
	Line                int32
	Routine             string
}

func (*PgError) Error() string
func (*PgError) SQLState() string

type PgErrorHandler func(*PgConn, *PgError) bool
type Pipeline struct {
	conn   *PgConn
	ctx    p0.Context
	state  pipelineState
	err    error
	closed bool
}

func (*Pipeline) SendPrepare(name string, sql string, paramOIDs []uint32)
func (*Pipeline) SendDeallocate(name string)
func (*Pipeline) SendQueryParams(sql string, paramValues [][]byte, paramOIDs []uint32, paramFormats []int16, resultFormats []int16)
func (*Pipeline) SendQueryPrepared(stmtName string, paramValues [][]byte, paramFormats []int16, resultFormats []int16)
func (*Pipeline) SendFlushRequest()
func (*Pipeline) SendPipelineSync()
func (*Pipeline) Flush() error
func (*Pipeline) Sync() error
func (*Pipeline) GetResults() (results any, err error)
func (*Pipeline) getResults() (results any, err error)
func (*Pipeline) getResultsPrepare() (*StatementDescription, error)
func (*Pipeline) Close() error

type PipelineSync struct{}
type PrepareError struct {
	err           error
	ParseComplete bool
}

func (*PrepareError) Error() string
func (*PrepareError) Unwrap() error
func RegisterGSSProvider(newGSSArg NewGSSFunc)

type Result struct {
	FieldDescriptions []FieldDescription
	Rows              [][][]byte
	CommandTag        CommandTag
	Err               error
}
type ResultReader struct {
	pgConn            *PgConn
	multiResultReader *MultiResultReader
	pipeline          *Pipeline
	ctx               p0.Context
	fieldDescriptions []FieldDescription
	rowValues         [][]byte
	commandTag        CommandTag
	commandConcluded  bool
	closed            bool
	err               error
}

func (*ResultReader) Read() *Result
func (*ResultReader) NextRow() bool
func (*ResultReader) FieldDescriptions() []FieldDescription
func (*ResultReader) Values() [][]byte
func (*ResultReader) Close() (CommandTag, error)
func (*ResultReader) readUntilRowDescription()
func (*ResultReader) receiveMessage() (msg p2.BackendMessage, err error)
func (*ResultReader) concludeCommand(commandTag CommandTag, err error)
func SafeToRetry(err error) bool

type StatementDescription struct {
	Name      string
	SQL       string
	ParamOIDs []uint32
	Fields    []FieldDescription
}

func Timeout(err error) bool

type ValidateConnectFunc func(ctx p0.Context, pgconn *PgConn) error

func ValidateConnectTargetSessionAttrsPreferStandby(ctx p0.Context, pgConn *PgConn) error
func ValidateConnectTargetSessionAttrsPrimary(ctx p0.Context, pgConn *PgConn) error
func ValidateConnectTargetSessionAttrsReadOnly(ctx p0.Context, pgConn *PgConn) error
func ValidateConnectTargetSessionAttrsReadWrite(ctx p0.Context, pgConn *PgConn) error
func ValidateConnectTargetSessionAttrsStandby(ctx p0.Context, pgConn *PgConn) error

type pipelineRequestType int
type pipelineState struct {
	requestEventQueue          p9.List
	lastRequestType            pipelineRequestType
	pgErr                      *PgError
	expectedReadyForQueryCount int
}

func (*pipelineState) Init()
func (*pipelineState) RegisterSendingToServer()
func (*pipelineState) registerFlushingBufferOnServer()
func (*pipelineState) PushBackRequestType(req pipelineRequestType)
func (*pipelineState) ExtractFrontRequestType() pipelineRequestType
func (*pipelineState) HandleError(err *PgError)
func (*pipelineState) HandleReadyForQuery()
func (*pipelineState) PendingSync() bool
func (*pipelineState) ExpectedReadyForQuery() int
