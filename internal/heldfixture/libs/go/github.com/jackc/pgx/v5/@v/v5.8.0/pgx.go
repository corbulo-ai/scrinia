// Declarations of github.com/jackc/pgx/v5 at v5.8.0 (declarations only, no body).

package pgx

import (
	p1 "context"
	p2 "github.com/jackc/pgx/v5/internal/stmtcache"
	p0 "github.com/jackc/pgx/v5/pgconn"
	p3 "github.com/jackc/pgx/v5/pgtype"
	p4 "reflect"
	p5 "time"
)

func AppendRows[T any, S ~[]T](slice S, rows Rows, fn RowToFunc[T]) (S, error)

type Batch struct{ QueuedQueries []*QueuedQuery }

func (*Batch) Queue(query string, arguments ...any) *QueuedQuery
func (*Batch) Len() int

type BatchResults interface {
	Close() error
	Exec() (p0.CommandTag, error)
	Query() (Rows, error)
	QueryRow() Row
}
type BatchTracer interface {
	TraceBatchEnd(ctx p1.Context, conn *Conn, data TraceBatchEndData)
	TraceBatchQuery(ctx p1.Context, conn *Conn, data TraceBatchQueryData)
	TraceBatchStart(ctx p1.Context, conn *Conn, data TraceBatchStartData) p1.Context
}

func BeginFunc(ctx p1.Context, db interface {
	Begin(ctx p1.Context) (Tx, error)
}, fn func(Tx) error) (err error)
func BeginTxFunc(ctx p1.Context, db interface {
	BeginTx(ctx p1.Context, txOptions TxOptions) (Tx, error)
}, txOptions TxOptions, fn func(Tx) error) (err error)

const BinaryFormatCode = 1

func CollectExactlyOneRow[T any](rows Rows, fn RowToFunc[T]) (T, error)
func CollectOneRow[T any](rows Rows, fn RowToFunc[T]) (T, error)
func CollectRows[T any](rows Rows, fn RowToFunc[T]) ([]T, error)

type CollectableRow interface {
	FieldDescriptions() []p0.FieldDescription
	RawValues() [][]byte
	Scan(dest ...any) error
	Values() ([]any, error)
}
type Conn struct {
	pgConn                  *p0.PgConn
	config                  *ConnConfig
	preparedStatements      map[string]*p0.StatementDescription
	failedDescribeStatement string
	statementCache          p2.Cache
	descriptionCache        p2.Cache
	queryTracer             QueryTracer
	batchTracer             BatchTracer
	copyFromTracer          CopyFromTracer
	prepareTracer           PrepareTracer
	notifications           []*p0.Notification
	doneChan                chan struct{}
	closedChan              chan error
	typeMap                 *p3.Map
	wbuf                    []byte
	eqb                     ExtendedQueryBuilder
}

func (*Conn) Close(ctx p1.Context) error
func (*Conn) Prepare(ctx p1.Context, name string, sql string) (sd *p0.StatementDescription, err error)
func (*Conn) Deallocate(ctx p1.Context, name string) error
func (*Conn) DeallocateAll(ctx p1.Context) error
func (*Conn) bufferNotifications(_ *p0.PgConn, n *p0.Notification)
func (*Conn) WaitForNotification(ctx p1.Context) (*p0.Notification, error)
func (*Conn) IsClosed() bool
func (*Conn) die()
func (*Conn) Ping(ctx p1.Context) error
func (*Conn) PgConn() *p0.PgConn
func (*Conn) TypeMap() *p3.Map
func (*Conn) Config() *ConnConfig
func (*Conn) Exec(ctx p1.Context, sql string, arguments ...any) (p0.CommandTag, error)
func (*Conn) exec(ctx p1.Context, sql string, arguments ...any) (commandTag p0.CommandTag, err error)
func (*Conn) execSimpleProtocol(ctx p1.Context, sql string, arguments []any) (commandTag p0.CommandTag, err error)
func (*Conn) execParams(ctx p1.Context, sd *p0.StatementDescription, arguments []any) (p0.CommandTag, error)
func (*Conn) execPrepared(ctx p1.Context, sd *p0.StatementDescription, arguments []any) (p0.CommandTag, error)
func (*Conn) execSQLParams(ctx p1.Context, sql string, args []any) (p0.CommandTag, error)
func (*Conn) getRows(ctx p1.Context, sql string, args []any) *baseRows
func (*Conn) Query(ctx p1.Context, sql string, args ...any) (Rows, error)
func (*Conn) getStatementDescription(ctx p1.Context, mode QueryExecMode, sql string) (sd *p0.StatementDescription, err error)
func (*Conn) QueryRow(ctx p1.Context, sql string, args ...any) Row
func (*Conn) SendBatch(ctx p1.Context, b *Batch) (br BatchResults)
func (*Conn) sendBatchQueryExecModeSimpleProtocol(ctx p1.Context, b *Batch) *batchResults
func (*Conn) sendBatchQueryExecModeExec(ctx p1.Context, b *Batch) *batchResults
func (*Conn) sendBatchQueryExecModeCacheStatement(ctx p1.Context, b *Batch) (pbr *pipelineBatchResults)
func (*Conn) sendBatchQueryExecModeCacheDescribe(ctx p1.Context, b *Batch) (pbr *pipelineBatchResults)
func (*Conn) sendBatchQueryExecModeDescribeExec(ctx p1.Context, b *Batch) (pbr *pipelineBatchResults)
func (*Conn) sendBatchExtendedWithDescription(ctx p1.Context, b *Batch, distinctNewQueries []*p0.StatementDescription, sdCache p2.Cache) (pbr *pipelineBatchResults)
func (*Conn) sanitizeForSimpleQuery(sql string, args ...any) (string, error)
func (*Conn) LoadType(ctx p1.Context, typeName string) (*p3.Type, error)
func (*Conn) getArrayElementOID(ctx p1.Context, oid uint32) (uint32, error)
func (*Conn) getRangeElementOID(ctx p1.Context, oid uint32) (uint32, error)
func (*Conn) getMultiRangeElementOID(ctx p1.Context, oid uint32) (uint32, error)
func (*Conn) getCompositeFields(ctx p1.Context, oid uint32) ([]p3.CompositeCodecField, error)
func (*Conn) deallocateInvalidatedCachedStatements(ctx p1.Context) error
func (*Conn) CopyFrom(ctx p1.Context, tableName Identifier, columnNames []string, rowSrc CopyFromSource) (int64, error)
func (*Conn) LoadTypes(ctx p1.Context, typeNames []string) ([]*p3.Type, error)
func (*Conn) Begin(ctx p1.Context) (Tx, error)
func (*Conn) BeginTx(ctx p1.Context, txOptions TxOptions) (Tx, error)

type ConnConfig struct {
	p0.Config
	Tracer                   QueryTracer
	connString               string
	StatementCacheCapacity   int
	DescriptionCacheCapacity int
	DefaultQueryExecMode     QueryExecMode
	createdByParseConfig     bool
}

func (*ConnConfig) Copy() *ConnConfig
func (*ConnConfig) ConnString() string
func Connect(ctx p1.Context, connString string) (*Conn, error)
func ConnectConfig(ctx p1.Context, connConfig *ConnConfig) (*Conn, error)

type ConnectTracer interface {
	TraceConnectEnd(ctx p1.Context, data TraceConnectEndData)
	TraceConnectStart(ctx p1.Context, data TraceConnectStartData) p1.Context
}

func ConnectWithOptions(ctx p1.Context, connString string, options ParseConfigOptions) (*Conn, error)
func CopyFromFunc(nxtf func() (row []any, err error)) CopyFromSource
func CopyFromRows(rows [][]any) CopyFromSource
func CopyFromSlice(length int, next func(int) ([]any, error)) CopyFromSource

type CopyFromSource interface {
	Err() error
	Next() bool
	Values() ([]any, error)
}
type CopyFromTracer interface {
	TraceCopyFromEnd(ctx p1.Context, conn *Conn, data TraceCopyFromEndData)
	TraceCopyFromStart(ctx p1.Context, conn *Conn, data TraceCopyFromStartData) p1.Context
}

const Deferrable TxDeferrableMode = "deferrable"

var ErrNoRows error
var ErrTooManyRows error
var ErrTxClosed error
var ErrTxCommitRollback error

type ExtendedQueryBuilder struct {
	ParamValues     [][]byte
	paramValueBytes []byte
	ParamFormats    []int16
	ResultFormats   []int16
}

func (*ExtendedQueryBuilder) Build(m *p3.Map, sd *p0.StatementDescription, args []any) error
func (*ExtendedQueryBuilder) appendParam(m *p3.Map, oid uint32, format int16, arg any) error
func (*ExtendedQueryBuilder) appendResultFormat(format int16)
func (*ExtendedQueryBuilder) reset()
func (*ExtendedQueryBuilder) encodeExtendedParamValue(m *p3.Map, oid uint32, formatCode int16, arg any) ([]byte, error)
func (*ExtendedQueryBuilder) chooseParameterFormatCode(m *p3.Map, oid uint32, arg any) int16
func ForEachRow(rows Rows, scans []any, fn func() error) (p0.CommandTag, error)

type Identifier []string

func (Identifier) Sanitize() string

type LargeObject struct {
	ctx p1.Context
	tx  Tx
	fd  int32
}

func (*LargeObject) Write(p []byte) (int, error)
func (*LargeObject) Read(p []byte) (int, error)
func (*LargeObject) Seek(offset int64, whence int) (n int64, err error)
func (*LargeObject) Tell() (n int64, err error)
func (*LargeObject) Truncate(size int64) (err error)
func (*LargeObject) Close() error

type LargeObjectMode int32

const LargeObjectModeRead LargeObjectMode = 262144
const LargeObjectModeWrite LargeObjectMode = 131072

type LargeObjects struct{ tx Tx }

func (*LargeObjects) Create(ctx p1.Context, oid uint32) (uint32, error)
func (*LargeObjects) Open(ctx p1.Context, oid uint32, mode LargeObjectMode) (*LargeObject, error)
func (*LargeObjects) Unlink(ctx p1.Context, oid uint32) error

type NamedArgs map[string]any

func (NamedArgs) RewriteQuery(ctx p1.Context, conn *Conn, sql string, args []any) (newSQL string, newArgs []any, err error)

const NotDeferrable TxDeferrableMode = "not deferrable"

func ParseConfig(connString string) (*ConnConfig, error)

type ParseConfigOptions struct{ p0.ParseConfigOptions }

func ParseConfigWithOptions(connString string, options ParseConfigOptions) (*ConnConfig, error)

type PrepareTracer interface {
	TracePrepareEnd(ctx p1.Context, conn *Conn, data TracePrepareEndData)
	TracePrepareStart(ctx p1.Context, conn *Conn, data TracePrepareStartData) p1.Context
}
type QueryExecMode int32

func (QueryExecMode) String() string

const QueryExecModeCacheDescribe QueryExecMode = 2
const QueryExecModeCacheStatement QueryExecMode = 1
const QueryExecModeDescribeExec QueryExecMode = 3
const QueryExecModeExec QueryExecMode = 4
const QueryExecModeSimpleProtocol QueryExecMode = 5

type QueryResultFormats []int16
type QueryResultFormatsByOID map[uint32]int16
type QueryRewriter interface {
	RewriteQuery(ctx p1.Context, conn *Conn, sql string, args []any) (newSQL string, newArgs []any, err error)
}
type QueryTracer interface {
	TraceQueryEnd(ctx p1.Context, conn *Conn, data TraceQueryEndData)
	TraceQueryStart(ctx p1.Context, conn *Conn, data TraceQueryStartData) p1.Context
}
type QueuedQuery struct {
	SQL       string
	Arguments []any
	Fn        batchItemFunc
	sd        *p0.StatementDescription
}

func (*QueuedQuery) Query(fn func(rows Rows) error)
func (*QueuedQuery) QueryRow(fn func(row Row) error)
func (*QueuedQuery) Exec(fn func(ct p0.CommandTag) error)

const ReadCommitted TxIsoLevel = "read committed"
const ReadOnly TxAccessMode = "read only"
const ReadUncommitted TxIsoLevel = "read uncommitted"
const ReadWrite TxAccessMode = "read write"
const RepeatableRead TxIsoLevel = "repeatable read"

type Row interface{ Scan(dest ...any) error }
type RowScanner interface{ ScanRow(rows Rows) error }

func RowTo[T any](row CollectableRow) (T, error)
func RowToAddrOf[T any](row CollectableRow) (*T, error)
func RowToAddrOfStructByName[T any](row CollectableRow) (*T, error)
func RowToAddrOfStructByNameLax[T any](row CollectableRow) (*T, error)
func RowToAddrOfStructByPos[T any](row CollectableRow) (*T, error)

type RowToFunc[T any] func(row CollectableRow) (T, error)

func RowToMap(row CollectableRow) (map[string]any, error)
func RowToStructByName[T any](row CollectableRow) (T, error)
func RowToStructByNameLax[T any](row CollectableRow) (T, error)
func RowToStructByPos[T any](row CollectableRow) (T, error)

type Rows interface {
	Close()
	CommandTag() p0.CommandTag
	Conn() *Conn
	Err() error
	FieldDescriptions() []p0.FieldDescription
	Next() bool
	RawValues() [][]byte
	Scan(dest ...any) error
	Values() ([]any, error)
}

func RowsFromResultReader(typeMap *p3.Map, resultReader *p0.ResultReader) Rows

type ScanArgError struct {
	ColumnIndex int
	FieldName   string
	Err         error
}

func (ScanArgError) Error() string
func (ScanArgError) Unwrap() error
func ScanRow(typeMap *p3.Map, fieldDescriptions []p0.FieldDescription, values [][]byte, dest ...any) error

const Serializable TxIsoLevel = "serializable"

type StrictNamedArgs map[string]any

func (StrictNamedArgs) RewriteQuery(ctx p1.Context, conn *Conn, sql string, args []any) (newSQL string, newArgs []any, err error)

const TextFormatCode = 0

type TraceBatchEndData struct{ Err error }
type TraceBatchQueryData struct {
	SQL        string
	Args       []any
	CommandTag p0.CommandTag
	Err        error
}
type TraceBatchStartData struct{ Batch *Batch }
type TraceConnectEndData struct {
	Conn *Conn
	Err  error
}
type TraceConnectStartData struct{ ConnConfig *ConnConfig }
type TraceCopyFromEndData struct {
	CommandTag p0.CommandTag
	Err        error
}
type TraceCopyFromStartData struct {
	TableName   Identifier
	ColumnNames []string
}
type TracePrepareEndData struct {
	AlreadyPrepared bool
	Err             error
}
type TracePrepareStartData struct {
	Name string
	SQL  string
}
type TraceQueryEndData struct {
	CommandTag p0.CommandTag
	Err        error
}
type TraceQueryStartData struct {
	SQL  string
	Args []any
}
type Tx interface {
	Begin(ctx p1.Context) (Tx, error)
	Commit(ctx p1.Context) error
	Conn() *Conn
	CopyFrom(ctx p1.Context, tableName Identifier, columnNames []string, rowSrc CopyFromSource) (int64, error)
	Exec(ctx p1.Context, sql string, arguments ...any) (commandTag p0.CommandTag, err error)
	LargeObjects() LargeObjects
	Prepare(ctx p1.Context, name string, sql string) (*p0.StatementDescription, error)
	Query(ctx p1.Context, sql string, args ...any) (Rows, error)
	QueryRow(ctx p1.Context, sql string, args ...any) Row
	Rollback(ctx p1.Context) error
	SendBatch(ctx p1.Context, b *Batch) BatchResults
}
type TxAccessMode string
type TxDeferrableMode string
type TxIsoLevel string
type TxOptions struct {
	IsoLevel       TxIsoLevel
	AccessMode     TxAccessMode
	DeferrableMode TxDeferrableMode
	BeginQuery     string
	CommitQuery    string
}

func (TxOptions) beginSQL() string

type baseRows struct {
	typeMap           *p3.Map
	resultReader      *p0.ResultReader
	values            [][]byte
	commandTag        p0.CommandTag
	err               error
	closed            bool
	scanPlans         []p3.ScanPlan
	scanTypes         []p4.Type
	conn              *Conn
	multiResultReader *p0.MultiResultReader
	queryTracer       QueryTracer
	batchTracer       BatchTracer
	ctx               p1.Context
	startTime         p5.Time
	sql               string
	args              []any
	rowCount          int
}

func (*baseRows) FieldDescriptions() []p0.FieldDescription
func (*baseRows) Close()
func (*baseRows) CommandTag() p0.CommandTag
func (*baseRows) Err() error
func (*baseRows) fatal(err error)
func (*baseRows) Next() bool
func (*baseRows) Scan(dest ...any) error
func (*baseRows) Values() ([]any, error)
func (*baseRows) RawValues() [][]byte
func (*baseRows) Conn() *Conn

type batchItemFunc func(br BatchResults) error
type batchResults struct {
	ctx       p1.Context
	conn      *Conn
	mrr       *p0.MultiResultReader
	err       error
	b         *Batch
	qqIdx     int
	closed    bool
	endTraced bool
}

func (*batchResults) Exec() (p0.CommandTag, error)
func (*batchResults) Query() (Rows, error)
func (*batchResults) QueryRow() Row
func (*batchResults) Close() error
func (*batchResults) earlyError() error
func (*batchResults) nextQueryAndArgs() (query string, args []any, ok bool)

type pipelineBatchResults struct {
	ctx       p1.Context
	conn      *Conn
	pipeline  *p0.Pipeline
	lastRows  *baseRows
	err       error
	b         *Batch
	qqIdx     int
	closed    bool
	endTraced bool
}

func (*pipelineBatchResults) Exec() (p0.CommandTag, error)
func (*pipelineBatchResults) Query() (Rows, error)
func (*pipelineBatchResults) QueryRow() Row
func (*pipelineBatchResults) Close() error
func (*pipelineBatchResults) earlyError() error
func (*pipelineBatchResults) nextQueryAndArgs() (query string, args []any, err error)
