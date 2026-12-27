// Declarations of github.com/jackc/pgx/v5/pgxpool at v5.8.0 (declarations only, no body).

package pgxpool

import (
	p0 "context"
	p1 "github.com/jackc/pgx/v5"
	p4 "github.com/jackc/pgx/v5/pgconn"
	p3 "github.com/jackc/puddle/v2"
	p5 "sync"
	p2 "time"
)

type AcquireTracer interface {
	TraceAcquireEnd(ctx p0.Context, pool *Pool, data TraceAcquireEndData)
	TraceAcquireStart(ctx p0.Context, pool *Pool, data TraceAcquireStartData) p0.Context
}
type Config struct {
	ConnConfig            *p1.ConnConfig
	BeforeConnect         func(p0.Context, *p1.ConnConfig) error
	AfterConnect          func(p0.Context, *p1.Conn) error
	BeforeAcquire         func(p0.Context, *p1.Conn) bool
	PrepareConn           func(p0.Context, *p1.Conn) (bool, error)
	AfterRelease          func(*p1.Conn) bool
	BeforeClose           func(*p1.Conn)
	ShouldPing            func(p0.Context, ShouldPingParams) bool
	MaxConnLifetime       p2.Duration
	MaxConnLifetimeJitter p2.Duration
	MaxConnIdleTime       p2.Duration
	PingTimeout           p2.Duration
	MaxConns              int32
	MinConns              int32
	MinIdleConns          int32
	HealthCheckPeriod     p2.Duration
	createdByParseConfig  bool
}

func (*Config) Copy() *Config
func (*Config) ConnString() string

type Conn struct {
	res *p3.Resource[*connResource]
	p   *Pool
}

func (*Conn) Release()
func (*Conn) Hijack() *p1.Conn
func (*Conn) Exec(ctx p0.Context, sql string, arguments ...any) (p4.CommandTag, error)
func (*Conn) Query(ctx p0.Context, sql string, args ...any) (p1.Rows, error)
func (*Conn) QueryRow(ctx p0.Context, sql string, args ...any) p1.Row
func (*Conn) SendBatch(ctx p0.Context, b *p1.Batch) p1.BatchResults
func (*Conn) CopyFrom(ctx p0.Context, tableName p1.Identifier, columnNames []string, rowSrc p1.CopyFromSource) (int64, error)
func (*Conn) Begin(ctx p0.Context) (p1.Tx, error)
func (*Conn) BeginTx(ctx p0.Context, txOptions p1.TxOptions) (p1.Tx, error)
func (*Conn) Ping(ctx p0.Context) error
func (*Conn) Conn() *p1.Conn
func (*Conn) connResource() *connResource
func (*Conn) getPoolRow(r p1.Row) *poolRow
func (*Conn) getPoolRows(r p1.Rows) *poolRows
func New(ctx p0.Context, connString string) (*Pool, error)
func NewWithConfig(ctx p0.Context, config *Config) (*Pool, error)
func ParseConfig(connString string) (*Config, error)

type Pool struct {
	newConnsCount         int64
	lifetimeDestroyCount  int64
	idleDestroyCount      int64
	p                     *p3.Pool[*connResource]
	config                *Config
	beforeConnect         func(p0.Context, *p1.ConnConfig) error
	afterConnect          func(p0.Context, *p1.Conn) error
	prepareConn           func(p0.Context, *p1.Conn) (bool, error)
	afterRelease          func(*p1.Conn) bool
	beforeClose           func(*p1.Conn)
	shouldPing            func(p0.Context, ShouldPingParams) bool
	minConns              int32
	minIdleConns          int32
	maxConns              int32
	maxConnLifetime       p2.Duration
	maxConnLifetimeJitter p2.Duration
	maxConnIdleTime       p2.Duration
	healthCheckPeriod     p2.Duration
	pingTimeout           p2.Duration
	healthCheckMu         p5.Mutex
	healthCheckTimer      *p2.Timer
	healthCheckChan       chan struct{}
	acquireTracer         AcquireTracer
	releaseTracer         ReleaseTracer
	closeOnce             p5.Once
	closeChan             chan struct{}
}

func (*Pool) Close()
func (*Pool) isExpired(res *p3.Resource[*connResource]) bool
func (*Pool) triggerHealthCheck()
func (*Pool) backgroundHealthCheck()
func (*Pool) checkHealth()
func (*Pool) checkConnsHealth() bool
func (*Pool) checkMinConns() error
func (*Pool) createIdleResources(parentCtx p0.Context, targetResources int) error
func (*Pool) Acquire(ctx p0.Context) (c *Conn, err error)
func (*Pool) AcquireFunc(ctx p0.Context, f func(*Conn) error) error
func (*Pool) AcquireAllIdle(ctx p0.Context) []*Conn
func (*Pool) Reset()
func (*Pool) Config() *Config
func (*Pool) Stat() *Stat
func (*Pool) Exec(ctx p0.Context, sql string, arguments ...any) (p4.CommandTag, error)
func (*Pool) Query(ctx p0.Context, sql string, args ...any) (p1.Rows, error)
func (*Pool) QueryRow(ctx p0.Context, sql string, args ...any) p1.Row
func (*Pool) SendBatch(ctx p0.Context, b *p1.Batch) p1.BatchResults
func (*Pool) Begin(ctx p0.Context) (p1.Tx, error)
func (*Pool) BeginTx(ctx p0.Context, txOptions p1.TxOptions) (p1.Tx, error)
func (*Pool) CopyFrom(ctx p0.Context, tableName p1.Identifier, columnNames []string, rowSrc p1.CopyFromSource) (int64, error)
func (*Pool) Ping(ctx p0.Context) error

type ReleaseTracer interface {
	TraceRelease(pool *Pool, data TraceReleaseData)
}
type ShouldPingParams struct {
	Conn         *p1.Conn
	IdleDuration p2.Duration
}
type Stat struct {
	s                    *p3.Stat
	newConnsCount        int64
	lifetimeDestroyCount int64
	idleDestroyCount     int64
}

func (*Stat) AcquireCount() int64
func (*Stat) AcquireDuration() p2.Duration
func (*Stat) AcquiredConns() int32
func (*Stat) CanceledAcquireCount() int64
func (*Stat) ConstructingConns() int32
func (*Stat) EmptyAcquireCount() int64
func (*Stat) IdleConns() int32
func (*Stat) MaxConns() int32
func (*Stat) TotalConns() int32
func (*Stat) NewConnsCount() int64
func (*Stat) MaxLifetimeDestroyCount() int64
func (*Stat) MaxIdleDestroyCount() int64
func (*Stat) EmptyAcquireWaitTime() p2.Duration

type TraceAcquireEndData struct {
	Conn *p1.Conn
	Err  error
}
type TraceAcquireStartData struct{}
type TraceReleaseData struct{ Conn *p1.Conn }
type Tx struct {
	t p1.Tx
	c *Conn
}

func (*Tx) Begin(ctx p0.Context) (p1.Tx, error)
func (*Tx) Commit(ctx p0.Context) error
func (*Tx) Rollback(ctx p0.Context) error
func (*Tx) CopyFrom(ctx p0.Context, tableName p1.Identifier, columnNames []string, rowSrc p1.CopyFromSource) (int64, error)
func (*Tx) SendBatch(ctx p0.Context, b *p1.Batch) p1.BatchResults
func (*Tx) LargeObjects() p1.LargeObjects
func (*Tx) Prepare(ctx p0.Context, name string, sql string) (*p4.StatementDescription, error)
func (*Tx) Exec(ctx p0.Context, sql string, arguments ...any) (p4.CommandTag, error)
func (*Tx) Query(ctx p0.Context, sql string, args ...any) (p1.Rows, error)
func (*Tx) QueryRow(ctx p0.Context, sql string, args ...any) p1.Row
func (*Tx) Conn() *p1.Conn

type connResource struct {
	conn       *p1.Conn
	conns      []Conn
	poolRows   []poolRow
	poolRowss  []poolRows
	maxAgeTime p2.Time
}

func (*connResource) getConn(p *Pool, res *p3.Resource[*connResource]) *Conn
func (*connResource) getPoolRow(c *Conn, r p1.Row) *poolRow
func (*connResource) getPoolRows(c *Conn, r p1.Rows) *poolRows

type poolRow struct {
	r   p1.Row
	c   *Conn
	err error
}

func (*poolRow) Scan(dest ...any) error

type poolRows struct {
	r   p1.Rows
	c   *Conn
	err error
}

func (*poolRows) Close()
func (*poolRows) Err() error
func (*poolRows) CommandTag() p4.CommandTag
func (*poolRows) FieldDescriptions() []p4.FieldDescription
func (*poolRows) Next() bool
func (*poolRows) Scan(dest ...any) error
func (*poolRows) Values() ([]any, error)
func (*poolRows) RawValues() [][]byte
func (*poolRows) Conn() *p1.Conn
