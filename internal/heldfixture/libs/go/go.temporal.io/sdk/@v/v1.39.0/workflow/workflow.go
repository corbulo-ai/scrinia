// Declarations of go.temporal.io/sdk/workflow at v1.39.0 (declarations only, no body).

package workflow

import (
	p3 "cmp"
	p2 "go.temporal.io/sdk/converter"
	p0 "go.temporal.io/sdk/internal"
	p5 "go.temporal.io/sdk/internal/common/metrics"
	p4 "go.temporal.io/sdk/log"
	p6 "go.temporal.io/sdk/temporal"
	p1 "time"
)

type ActivityOptions = p0.ActivityOptions

func AllHandlersFinished(ctx Context) bool
func Await(ctx Context, condition func() bool) error

type AwaitOptions = p0.AwaitOptions

func AwaitWithOptions(ctx Context, options AwaitOptions, condition func() bool) (ok bool, err error)
func AwaitWithTimeout(ctx Context, timeout p1.Duration, condition func() bool) (ok bool, err error)

type CancelFunc = p0.CancelFunc
type Channel = p0.Channel
type ChildWorkflowFuture = p0.ChildWorkflowFuture
type ChildWorkflowOptions = p0.ChildWorkflowOptions

func CompleteSession(ctx Context)

type Context = p0.Context
type ContextAware = p0.ContextAware
type ContextPropagator = p0.ContextPropagator
type ContinueAsNewError = p0.ContinueAsNewError
type ContinueAsNewErrorOptions = p0.ContinueAsNewErrorOptions

func CreateSession(ctx Context, sessionOptions *SessionOptions) (Context, error)
func DataConverterWithoutDeadlockDetection(c p2.DataConverter) p2.DataConverter

const DefaultVersion Version = -1

func DeterministicKeys[K p3.Ordered, V any](m map[K]V) []K
func DeterministicKeysFunc[K comparable, V any](m map[K]V, cmp func(K, K) int) []K

type DynamicRegisterOptions = p0.DynamicRegisterWorkflowOptions
type DynamicRuntimeOptions = p0.DynamicRuntimeWorkflowOptions

var ErrCanceled error
var ErrDeadlineExceeded error
var ErrSessionFailed error

func ExecuteActivity(ctx Context, activity interface{}, args ...interface{}) Future
func ExecuteChildWorkflow(ctx Context, childWorkflow interface{}, args ...interface{}) ChildWorkflowFuture
func ExecuteLocalActivity(ctx Context, activity interface{}, args ...interface{}) Future

type Execution = p0.WorkflowExecution
type Future = p0.Future

func GetActivityOptions(ctx Context) ActivityOptions
func GetChildWorkflowOptions(ctx Context) ChildWorkflowOptions
func GetCurrentDetails(ctx Context) string
func GetCurrentUpdateInfo(ctx Context) *UpdateInfo
func GetInfo(ctx Context) *Info
func GetLastCompletionResult(ctx Context, d ...interface{}) error
func GetLastError(ctx Context) error
func GetLocalActivityOptions(ctx Context) LocalActivityOptions
func GetLogger(ctx Context) p4.Logger
func GetMetricsHandler(ctx Context) p5.Handler
func GetSessionInfo(ctx Context) *SessionInfo
func GetSignalChannel(ctx Context, signalName string) ReceiveChannel
func GetSignalChannelWithOptions(ctx Context, signalName string, options SignalChannelOptions) ReceiveChannel
func GetTypedSearchAttributes(ctx Context) p6.SearchAttributes
func GetUnhandledSignalNames(ctx Context) []string
func GetVersion(ctx Context, changeID string, minSupported Version, maxSupported Version) Version
func Go(ctx Context, f func(ctx Context))
func GoNamed(ctx Context, name string, f func(ctx Context))

type HandlerUnfinishedPolicy = p0.HandlerUnfinishedPolicy

const HandlerUnfinishedPolicyAbandon p0.HandlerUnfinishedPolicy = 1
const HandlerUnfinishedPolicyWarnAndAbandon p0.HandlerUnfinishedPolicy = 0

func HasLastCompletionResult(ctx Context) bool

type HeaderReader = p0.HeaderReader
type HeaderWriter = p0.HeaderWriter
type Info = p0.WorkflowInfo

func IsContinueAsNewError(err error) bool
func IsReplaying(ctx Context) bool

type LoadDynamicRuntimeOptionsDetails = p0.LoadDynamicRuntimeOptionsDetails
type LocalActivityOptions = p0.LocalActivityOptions

func MutableSideEffect(ctx Context, id string, f func(ctx Context) interface{}, equals func(a interface{}, b interface{}) bool) p2.EncodedValue

type MutableSideEffectOptions = p0.MutableSideEffectOptions

func MutableSideEffectWithOptions(ctx Context, id string, options MutableSideEffectOptions, f func(ctx Context) interface{}, equals func(a interface{}, b interface{}) bool) p2.EncodedValue

type Mutex = p0.Mutex

func NewBufferedChannel(ctx Context, size int) Channel
func NewChannel(ctx Context) Channel
func NewContinueAsNewError(ctx Context, wfn interface{}, args ...interface{}) error
func NewContinueAsNewErrorWithOptions(ctx Context, options ContinueAsNewErrorOptions, wfn interface{}, args ...interface{}) error
func NewDisconnectedContext(parent Context) (ctx Context, cancel CancelFunc)
func NewFuture(ctx Context) (Future, Settable)
func NewMutex(ctx Context) Mutex
func NewNamedBufferedChannel(ctx Context, name string, size int) Channel
func NewNamedChannel(ctx Context, name string) Channel
func NewNamedSelector(ctx Context, name string) Selector
func NewNexusClient(endpoint string, service string) NexusClient
func NewSelector(ctx Context) Selector
func NewSemaphore(ctx Context, n int64) Semaphore
func NewTimer(ctx Context, d p1.Duration) Future
func NewTimerWithOptions(ctx Context, d p1.Duration, options TimerOptions) Future
func NewWaitGroup(ctx Context) WaitGroup

type NexusClient interface {
	Endpoint() string
	ExecuteOperation(ctx Context, operation any, input any, options NexusOperationOptions) NexusOperationFuture
	Service() string
}
type NexusOperationCancellationType = p0.NexusOperationCancellationType

const NexusOperationCancellationTypeAbandon NexusOperationCancellationType = 1
const NexusOperationCancellationTypeTryCancel NexusOperationCancellationType = 2
const NexusOperationCancellationTypeUnspecified NexusOperationCancellationType = 0
const NexusOperationCancellationTypeWaitCompleted NexusOperationCancellationType = 4
const NexusOperationCancellationTypeWaitRequested NexusOperationCancellationType = 3

type NexusOperationExecution = p0.NexusOperationExecution
type NexusOperationFuture = p0.NexusOperationFuture
type NexusOperationOptions = p0.NexusOperationOptions

func Now(ctx Context) p1.Time

type QueryHandlerOptions = p0.QueryHandlerOptions
type ReceiveChannel = p0.ReceiveChannel

func RecreateSession(ctx Context, recreateToken []byte, sessionOptions *SessionOptions) (Context, error)

type RegisterOptions = p0.RegisterWorkflowOptions

func RequestCancelExternalWorkflow(ctx Context, workflowID string, runID string) Future

type Selector = p0.Selector
type Semaphore = p0.Semaphore
type SendChannel = p0.SendChannel
type SessionInfo = p0.SessionInfo
type SessionOptions = p0.SessionOptions
type SessionState = p0.SessionState

var SessionStateClosed p0.SessionState
var SessionStateFailed p0.SessionState
var SessionStateOpen p0.SessionState

func SetCurrentDetails(ctx Context, details string)
func SetQueryHandler(ctx Context, queryType string, handler interface{}) error
func SetQueryHandlerWithOptions(ctx Context, queryType string, handler interface{}, options QueryHandlerOptions) error
func SetUpdateHandler(ctx Context, updateName string, handler interface{}) error
func SetUpdateHandlerWithOptions(ctx Context, updateName string, handler interface{}, opts UpdateHandlerOptions) error

type Settable = p0.Settable

func SideEffect(ctx Context, f func(ctx Context) interface{}) p2.EncodedValue

type SideEffectOptions = p0.SideEffectOptions

func SideEffectWithOptions(ctx Context, options SideEffectOptions, f func(ctx Context) interface{}) p2.EncodedValue

type SignalChannelOptions = p0.SignalChannelOptions

func SignalExternalWorkflow(ctx Context, workflowID string, runID string, signalName string, arg interface{}) Future
func Sleep(ctx Context, d p1.Duration) (err error)

type TimerOptions = p0.TimerOptions
type Type = p0.WorkflowType
type UpdateHandlerOptions = p0.UpdateHandlerOptions
type UpdateInfo = p0.UpdateInfo

func UpsertMemo(ctx Context, memo map[string]interface{}) error
func UpsertSearchAttributes(ctx Context, attributes map[string]interface{}) error
func UpsertTypedSearchAttributes(ctx Context, searchAttributeUpdate ...p6.SearchAttributeUpdate) error

type Version = p0.Version
type VersioningBehavior = p0.VersioningBehavior

const VersioningBehaviorAutoUpgrade p0.VersioningBehavior = 2
const VersioningBehaviorPinned p0.VersioningBehavior = 1
const VersioningBehaviorUnspecified p0.VersioningBehavior = 0

type WaitGroup = p0.WaitGroup

func WithActivityOptions(ctx Context, options ActivityOptions) Context
func WithCancel(parent Context) (ctx Context, cancel CancelFunc)
func WithChildOptions(ctx Context, cwo ChildWorkflowOptions) Context
func WithDataConverter(ctx Context, dc p2.DataConverter) Context
func WithHeartbeatTimeout(ctx Context, d p1.Duration) Context
func WithLocalActivityOptions(ctx Context, options LocalActivityOptions) Context
func WithPriority(ctx Context, priority p6.Priority) Context
func WithRetryPolicy(ctx Context, retryPolicy p6.RetryPolicy) Context
func WithScheduleToCloseTimeout(ctx Context, d p1.Duration) Context
func WithScheduleToStartTimeout(ctx Context, d p1.Duration) Context
func WithStartToCloseTimeout(ctx Context, d p1.Duration) Context
func WithTaskQueue(ctx Context, name string) Context
func WithValue(parent Context, key interface{}, val interface{}) Context
func WithWaitForCancellation(ctx Context, wait bool) Context
func WithWorkflowID(ctx Context, workflowID string) Context
func WithWorkflowNamespace(ctx Context, name string) Context
func WithWorkflowPriority(ctx Context, priority p0.Priority) Context
func WithWorkflowRunTimeout(ctx Context, d p1.Duration) Context
func WithWorkflowTaskQueue(ctx Context, name string) Context
func WithWorkflowTaskTimeout(ctx Context, d p1.Duration) Context
func WithWorkflowVersioningIntent(ctx Context, intent p6.VersioningIntent) Context
