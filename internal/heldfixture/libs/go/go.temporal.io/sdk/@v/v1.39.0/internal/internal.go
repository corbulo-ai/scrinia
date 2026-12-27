// Declarations of go.temporal.io/sdk/internal at v1.39.0 (declarations only, no body).

package internal

import (
	p16 "cmp"
	p30 "container/list"
	p2 "context"
	p13 "crypto/tls"
	p33 "github.com/facebookgo/clock"
	p9 "github.com/nexus-rpc/sdk-go/nexus"
	p20 "github.com/stretchr/testify/mock"
	p26 "go.temporal.io/api/command/v1"
	p0 "go.temporal.io/api/common/v1"
	p25 "go.temporal.io/api/deployment/v1"
	p1 "go.temporal.io/api/enums/v1"
	p15 "go.temporal.io/api/failure/v1"
	p18 "go.temporal.io/api/history/v1"
	p31 "go.temporal.io/api/nexus/v1"
	p11 "go.temporal.io/api/operatorservice/v1"
	p32 "go.temporal.io/api/protocol/v1"
	p22 "go.temporal.io/api/query/v1"
	p27 "go.temporal.io/api/sdk/v1"
	p34 "go.temporal.io/api/taskqueue/v1"
	p12 "go.temporal.io/api/update/v1"
	p21 "go.temporal.io/api/workflow/v1"
	p6 "go.temporal.io/api/workflowservice/v1"
	p10 "go.temporal.io/sdk/converter"
	p29 "go.temporal.io/sdk/internal/common/backoff"
	p24 "go.temporal.io/sdk/internal/common/cache"
	p5 "go.temporal.io/sdk/internal/common/metrics"
	p35 "go.temporal.io/sdk/internal/protocol"
	p4 "go.temporal.io/sdk/log"
	p17 "golang.org/x/sync/semaphore"
	p28 "golang.org/x/time/rate"
	p14 "google.golang.org/grpc"
	p36 "google.golang.org/protobuf/proto"
	p19 "io"
	p23 "reflect"
	p8 "sync"
	p7 "sync/atomic"
	p3 "time"
)

type ActivityError struct {
	temporalError
	scheduledEventID int64
	startedEventID   int64
	identity         string
	activityType     *p0.ActivityType
	activityID       string
	retryState       p1.RetryState
	cause            error
}

func (*ActivityError) Error() string
func (*ActivityError) message() string
func (*ActivityError) Unwrap() error
func (*ActivityError) ScheduledEventID() int64
func (*ActivityError) StartedEventID() int64
func (*ActivityError) Identity() string
func (*ActivityError) ActivityType() *p0.ActivityType
func (*ActivityError) ActivityID() string
func (*ActivityError) RetryState() p1.RetryState

type ActivityID struct{ id string }

func (ActivityID) String() string

type ActivityInboundInterceptor interface {
	ExecuteActivity(ctx p2.Context, in *ExecuteActivityInput) (interface{}, error)
	Init(outbound ActivityOutboundInterceptor) error
	mustEmbedActivityInboundInterceptorBase()
}
type ActivityInboundInterceptorBase struct{ Next ActivityInboundInterceptor }

func (*ActivityInboundInterceptorBase) Init(outbound ActivityOutboundInterceptor) error
func (*ActivityInboundInterceptorBase) ExecuteActivity(ctx p2.Context, in *ExecuteActivityInput) (interface{}, error)
func (*ActivityInboundInterceptorBase) mustEmbedActivityInboundInterceptorBase()

type ActivityInfo struct {
	TaskToken              []byte
	WorkflowType           *WorkflowType
	WorkflowNamespace      string
	WorkflowExecution      WorkflowExecution
	ActivityID             string
	ActivityType           ActivityType
	TaskQueue              string
	HeartbeatTimeout       p3.Duration
	ScheduleToCloseTimeout p3.Duration
	StartToCloseTimeout    p3.Duration
	ScheduledTime          p3.Time
	StartedTime            p3.Time
	Deadline               p3.Time
	Attempt                int32
	IsLocalActivity        bool
	Priority               Priority
	RetryPolicy            *RetryPolicy
}
type ActivityNotRegisteredError struct {
	activityType   string
	supportedTypes []string
}

func (*ActivityNotRegisteredError) Error() string

type ActivityOptions struct {
	TaskQueue              string
	ScheduleToCloseTimeout p3.Duration
	ScheduleToStartTimeout p3.Duration
	StartToCloseTimeout    p3.Duration
	HeartbeatTimeout       p3.Duration
	WaitForCancellation    bool
	ActivityID             string
	RetryPolicy            *RetryPolicy
	DisableEagerExecution  bool
	VersioningIntent       VersioningIntent
	Summary                string
	Priority               Priority
}
type ActivityOutboundInterceptor interface {
	GetClient(ctx p2.Context) Client
	GetHeartbeatDetails(ctx p2.Context, d ...interface{}) error
	GetInfo(ctx p2.Context) ActivityInfo
	GetLogger(ctx p2.Context) p4.Logger
	GetMetricsHandler(ctx p2.Context) p5.Handler
	GetWorkerStopChannel(ctx p2.Context) <-chan struct{}
	HasHeartbeatDetails(ctx p2.Context) bool
	RecordHeartbeat(ctx p2.Context, details ...interface{})
	mustEmbedActivityOutboundInterceptorBase()
}
type ActivityOutboundInterceptorBase struct{ Next ActivityOutboundInterceptor }

func (*ActivityOutboundInterceptorBase) GetInfo(ctx p2.Context) ActivityInfo
func (*ActivityOutboundInterceptorBase) GetLogger(ctx p2.Context) p4.Logger
func (*ActivityOutboundInterceptorBase) GetMetricsHandler(ctx p2.Context) p5.Handler
func (*ActivityOutboundInterceptorBase) RecordHeartbeat(ctx p2.Context, details ...interface{})
func (*ActivityOutboundInterceptorBase) HasHeartbeatDetails(ctx p2.Context) bool
func (*ActivityOutboundInterceptorBase) GetHeartbeatDetails(ctx p2.Context, d ...interface{}) error
func (*ActivityOutboundInterceptorBase) GetWorkerStopChannel(ctx p2.Context) <-chan struct{}
func (*ActivityOutboundInterceptorBase) GetClient(ctx p2.Context) Client
func (*ActivityOutboundInterceptorBase) mustEmbedActivityOutboundInterceptorBase()

type ActivityTaskHandler interface {
	Execute(taskQueue string, task *p6.PollActivityTaskQueueResponse) (interface{}, error)
}
type ActivityType struct{ Name string }
type AggregatedWorker struct {
	executionParams       workerExecutionParameters
	memoizedStart         func() error
	client                *WorkflowClient
	workflowWorker        *workflowWorker
	activityWorker        *activityWorker
	sessionWorker         *sessionWorker
	nexusWorker           *nexusWorker
	logger                p4.Logger
	registry              *registry
	started               p7.Bool
	stopC                 chan struct{}
	fatalErr              error
	fatalErrLock          p8.Mutex
	capabilities          *p6.GetSystemInfoResponse_Capabilities
	workerInstanceKey     string
	plugins               []WorkerPlugin
	pluginRegistryOptions *WorkerPluginConfigureWorkerRegistryOptions
}

func (*AggregatedWorker) RegisterWorkflow(w interface{})
func (*AggregatedWorker) RegisterWorkflowWithOptions(w interface{}, options RegisterWorkflowOptions)
func (*AggregatedWorker) RegisterDynamicWorkflow(w interface{}, options DynamicRegisterWorkflowOptions)
func (*AggregatedWorker) RegisterActivity(a interface{})
func (*AggregatedWorker) RegisterActivityWithOptions(a interface{}, options RegisterActivityOptions)
func (*AggregatedWorker) RegisterDynamicActivity(a interface{}, options DynamicRegisterActivityOptions)
func (*AggregatedWorker) RegisterNexusService(service *p9.Service)
func (*AggregatedWorker) Start() error
func (*AggregatedWorker) start() error
func (*AggregatedWorker) assertNotStopped()
func (*AggregatedWorker) Run(interruptCh <-chan interface{}) error
func (*AggregatedWorker) Stop()
func AllHandlersFinished(ctx Context) bool

type ApplicationError struct {
	temporalError
	msg            string
	errType        string
	nonRetryable   bool
	cause          error
	details        p10.EncodedValues
	nextRetryDelay p3.Duration
	category       ApplicationErrorCategory
}

func (*ApplicationError) Error() string
func (*ApplicationError) message() string
func (*ApplicationError) Message() string
func (*ApplicationError) Type() string
func (*ApplicationError) HasDetails() bool
func (*ApplicationError) Details(d ...interface{}) error
func (*ApplicationError) NonRetryable() bool
func (*ApplicationError) Unwrap() error
func (*ApplicationError) NextRetryDelay() p3.Duration
func (*ApplicationError) Category() ApplicationErrorCategory

type ApplicationErrorCategory int

const ApplicationErrorCategoryBenign ApplicationErrorCategory = 1
const ApplicationErrorCategoryUnspecified ApplicationErrorCategory = 0

type ApplicationErrorOptions struct {
	NonRetryable   bool
	Cause          error
	Details        []interface{}
	NextRetryDelay p3.Duration
	Category       ApplicationErrorCategory
}
type AsyncActivityClient interface {
	ExecuteActivity(parameters ExecuteActivityParams, callback ResultHandler) ActivityID
	RequestCancelActivity(activityID ActivityID)
}
type AutoUpgradeVersioningOverride struct{}

func (*AutoUpgradeVersioningOverride) behavior() VersioningBehavior
func Await(ctx Context, condition func() bool) error

type AwaitOptions struct {
	Timeout      p3.Duration
	TimerOptions TimerOptions
}

func AwaitWithOptions(ctx Context, options AwaitOptions, condition func() bool) (ok bool, err error)
func AwaitWithTimeout(ctx Context, timeout p3.Duration, condition func() bool) (ok bool, err error)
func Background() Context

const BlockWorkflow WorkflowPanicPolicy = 0

type BuildIDOpAddNewCompatibleVersion struct {
	BuildID                   string
	ExistingCompatibleBuildID string
	MakeSetDefault            bool
}

func (*BuildIDOpAddNewCompatibleVersion) targetedBuildId() string

type BuildIDOpAddNewIDInNewDefaultSet struct{ BuildID string }

func (*BuildIDOpAddNewIDInNewDefaultSet) targetedBuildId() string

type BuildIDOpPromoteIDWithinSet struct{ BuildID string }

func (*BuildIDOpPromoteIDWithinSet) targetedBuildId() string

type BuildIDOpPromoteSet struct{ BuildID string }

func (*BuildIDOpPromoteSet) targetedBuildId() string

type BuildIDReachability struct {
	TaskQueueReachable    map[string]*TaskQueueReachability
	UnretrievedTaskQueues []string
}
type BuildIDTaskReachability int

const BuildIDTaskReachabilityClosedWorkflowsOnly = 2
const BuildIDTaskReachabilityReachable = 1
const BuildIDTaskReachabilityUnreachable = 3
const BuildIDTaskReachabilityUnspecified = 0

type CancelFunc func()
type CanceledError struct {
	temporalError
	details p10.EncodedValues
}

func (*CanceledError) Error() string
func (*CanceledError) message() string
func (*CanceledError) HasDetails() bool
func (*CanceledError) Details(d ...interface{}) error

type Channel interface {
	SendChannel
	ReceiveChannel
}
type CheckHealthRequest struct{}
type CheckHealthResponse struct{}
type ChildWorkflowExecutionAlreadyStartedError struct{}

func (*ChildWorkflowExecutionAlreadyStartedError) Error() string

type ChildWorkflowExecutionError struct {
	temporalError
	namespace        string
	workflowID       string
	runID            string
	workflowType     string
	initiatedEventID int64
	startedEventID   int64
	retryState       p1.RetryState
	cause            error
}

func (*ChildWorkflowExecutionError) Error() string
func (*ChildWorkflowExecutionError) message() string
func (*ChildWorkflowExecutionError) Unwrap() error
func (*ChildWorkflowExecutionError) Namespace() string
func (*ChildWorkflowExecutionError) WorkflowID() string
func (*ChildWorkflowExecutionError) RunID() string
func (*ChildWorkflowExecutionError) WorkflowType() string
func (*ChildWorkflowExecutionError) InitiatedEventID() int64
func (*ChildWorkflowExecutionError) StartedEventID() int64
func (*ChildWorkflowExecutionError) RetryState() p1.RetryState

type ChildWorkflowFuture interface {
	GetChildWorkflowExecution() Future
	SignalChildWorkflow(ctx Context, signalName string, data interface{}) Future
	Future
}
type ChildWorkflowOptions struct {
	Namespace                string
	WorkflowID               string
	TaskQueue                string
	WorkflowExecutionTimeout p3.Duration
	WorkflowRunTimeout       p3.Duration
	WorkflowTaskTimeout      p3.Duration
	WaitForCancellation      bool
	WorkflowIDReusePolicy    p1.WorkflowIdReusePolicy
	RetryPolicy              *RetryPolicy
	CronSchedule             string
	Memo                     map[string]interface{}
	SearchAttributes         map[string]interface{}
	TypedSearchAttributes    SearchAttributes
	ParentClosePolicy        p1.ParentClosePolicy
	VersioningIntent         VersioningIntent
	StaticSummary            string
	StaticDetails            string
	Priority                 Priority
}
type Client interface {
	CancelWorkflow(ctx p2.Context, workflowID string, runID string) error
	CheckHealth(ctx p2.Context, request *CheckHealthRequest) (*CheckHealthResponse, error)
	Close()
	CompleteActivity(ctx p2.Context, taskToken []byte, result interface{}, err error) error
	CompleteActivityByID(ctx p2.Context, namespace string, workflowID string, runID string, activityID string, result interface{}, err error) error
	CountWorkflow(ctx p2.Context, request *p6.CountWorkflowExecutionsRequest) (*p6.CountWorkflowExecutionsResponse, error)
	DeploymentClient() DeploymentClient
	DescribeTaskQueue(ctx p2.Context, taskqueue string, taskqueueType p1.TaskQueueType) (*p6.DescribeTaskQueueResponse, error)
	DescribeTaskQueueEnhanced(ctx p2.Context, options DescribeTaskQueueEnhancedOptions) (TaskQueueDescription, error)
	DescribeWorkflow(ctx p2.Context, workflowID string, runID string) (*WorkflowExecutionDescription, error)
	DescribeWorkflowExecution(ctx p2.Context, workflowID string, runID string) (*p6.DescribeWorkflowExecutionResponse, error)
	ExecuteWorkflow(ctx p2.Context, options StartWorkflowOptions, workflow interface{}, args ...interface{}) (WorkflowRun, error)
	GetSearchAttributes(ctx p2.Context) (*p6.GetSearchAttributesResponse, error)
	GetWorkerBuildIdCompatibility(ctx p2.Context, options *GetWorkerBuildIdCompatibilityOptions) (*WorkerBuildIDVersionSets, error)
	GetWorkerTaskReachability(ctx p2.Context, options *GetWorkerTaskReachabilityOptions) (*WorkerTaskReachability, error)
	GetWorkerVersioningRules(ctx p2.Context, options GetWorkerVersioningOptions) (*WorkerVersioningRules, error)
	GetWorkflow(ctx p2.Context, workflowID string, runID string) WorkflowRun
	GetWorkflowHistory(ctx p2.Context, workflowID string, runID string, isLongPoll bool, filterType p1.HistoryEventFilterType) HistoryEventIterator
	GetWorkflowUpdateHandle(GetWorkflowUpdateHandleOptions) WorkflowUpdateHandle
	ListArchivedWorkflow(ctx p2.Context, request *p6.ListArchivedWorkflowExecutionsRequest) (*p6.ListArchivedWorkflowExecutionsResponse, error)
	ListClosedWorkflow(ctx p2.Context, request *p6.ListClosedWorkflowExecutionsRequest) (*p6.ListClosedWorkflowExecutionsResponse, error)
	ListOpenWorkflow(ctx p2.Context, request *p6.ListOpenWorkflowExecutionsRequest) (*p6.ListOpenWorkflowExecutionsResponse, error)
	ListWorkflow(ctx p2.Context, request *p6.ListWorkflowExecutionsRequest) (*p6.ListWorkflowExecutionsResponse, error)
	NewWithStartWorkflowOperation(options StartWorkflowOptions, workflow interface{}, args ...interface{}) WithStartWorkflowOperation
	OperatorService() p11.OperatorServiceClient
	QueryWorkflow(ctx p2.Context, workflowID string, runID string, queryType string, args ...interface{}) (p10.EncodedValue, error)
	QueryWorkflowWithOptions(ctx p2.Context, request *QueryWorkflowWithOptionsRequest) (*QueryWorkflowWithOptionsResponse, error)
	RecordActivityHeartbeat(ctx p2.Context, taskToken []byte, details ...interface{}) error
	RecordActivityHeartbeatByID(ctx p2.Context, namespace string, workflowID string, runID string, activityID string, details ...interface{}) error
	ResetWorkflowExecution(ctx p2.Context, request *p6.ResetWorkflowExecutionRequest) (*p6.ResetWorkflowExecutionResponse, error)
	ScanWorkflow(ctx p2.Context, request *p6.ScanWorkflowExecutionsRequest) (*p6.ScanWorkflowExecutionsResponse, error)
	ScheduleClient() ScheduleClient
	SignalWithStartWorkflow(ctx p2.Context, workflowID string, signalName string, signalArg interface{}, options StartWorkflowOptions, workflow interface{}, workflowArgs ...interface{}) (WorkflowRun, error)
	SignalWorkflow(ctx p2.Context, workflowID string, runID string, signalName string, arg interface{}) error
	TerminateWorkflow(ctx p2.Context, workflowID string, runID string, reason string, details ...interface{}) error
	UpdateWithStartWorkflow(ctx p2.Context, options UpdateWithStartWorkflowOptions) (WorkflowUpdateHandle, error)
	UpdateWorkerBuildIdCompatibility(ctx p2.Context, options *UpdateWorkerBuildIdCompatibilityOptions) error
	UpdateWorkerVersioningRules(ctx p2.Context, options UpdateWorkerVersioningRulesOptions) (*WorkerVersioningRules, error)
	UpdateWorkflow(ctx p2.Context, options UpdateWorkflowOptions) (WorkflowUpdateHandle, error)
	UpdateWorkflowExecutionOptions(ctx p2.Context, options UpdateWorkflowExecutionOptionsRequest) (WorkflowExecutionOptions, error)
	WorkerDeploymentClient() WorkerDeploymentClient
	WorkflowService() p6.WorkflowServiceClient
}
type ClientCancelWorkflowInput struct {
	WorkflowID string
	RunID      string
}
type ClientDescribeWorkflowInput struct {
	WorkflowID string
	RunID      string
}
type ClientDescribeWorkflowOutput struct{ Response *WorkflowExecutionDescription }
type ClientExecuteWorkflowInput struct {
	Options      *StartWorkflowOptions
	WorkflowType string
	Args         []interface{}
}
type ClientInterceptor interface {
	InterceptClient(next ClientOutboundInterceptor) ClientOutboundInterceptor
	mustEmbedClientInterceptorBase()
}
type ClientInterceptorBase struct{}

func (*ClientInterceptorBase) InterceptClient(next ClientOutboundInterceptor) ClientOutboundInterceptor
func (*ClientInterceptorBase) mustEmbedClientInterceptorBase()

type ClientOptions struct {
	HostPort                   string
	Namespace                  string
	Credentials                Credentials
	Logger                     p4.Logger
	MetricsHandler             p5.Handler
	Identity                   string
	DataConverter              p10.DataConverter
	FailureConverter           p10.FailureConverter
	ContextPropagators         []ContextPropagator
	ConnectionOptions          ConnectionOptions
	HeadersProvider            HeadersProvider
	TrafficController          TrafficController
	Interceptors               []ClientInterceptor
	DisableErrorCodeMetricTags bool
	Plugins                    []ClientPlugin
}
type ClientOutboundInterceptor interface {
	CancelWorkflow(p2.Context, *ClientCancelWorkflowInput) error
	CreateSchedule(ctx p2.Context, options *ScheduleClientCreateInput) (ScheduleHandle, error)
	DescribeWorkflow(p2.Context, *ClientDescribeWorkflowInput) (*ClientDescribeWorkflowOutput, error)
	ExecuteWorkflow(p2.Context, *ClientExecuteWorkflowInput) (WorkflowRun, error)
	PollWorkflowUpdate(p2.Context, *ClientPollWorkflowUpdateInput) (*ClientPollWorkflowUpdateOutput, error)
	QueryWorkflow(p2.Context, *ClientQueryWorkflowInput) (p10.EncodedValue, error)
	SignalWithStartWorkflow(p2.Context, *ClientSignalWithStartWorkflowInput) (WorkflowRun, error)
	SignalWorkflow(p2.Context, *ClientSignalWorkflowInput) error
	TerminateWorkflow(p2.Context, *ClientTerminateWorkflowInput) error
	UpdateWithStartWorkflow(p2.Context, *ClientUpdateWithStartWorkflowInput) (WorkflowUpdateHandle, error)
	UpdateWorkflow(p2.Context, *ClientUpdateWorkflowInput) (WorkflowUpdateHandle, error)
	mustEmbedClientOutboundInterceptorBase()
}
type ClientOutboundInterceptorBase struct{ Next ClientOutboundInterceptor }

func (*ClientOutboundInterceptorBase) UpdateWorkflow(ctx p2.Context, in *ClientUpdateWorkflowInput) (WorkflowUpdateHandle, error)
func (*ClientOutboundInterceptorBase) PollWorkflowUpdate(ctx p2.Context, in *ClientPollWorkflowUpdateInput) (*ClientPollWorkflowUpdateOutput, error)
func (*ClientOutboundInterceptorBase) UpdateWithStartWorkflow(ctx p2.Context, in *ClientUpdateWithStartWorkflowInput) (WorkflowUpdateHandle, error)
func (*ClientOutboundInterceptorBase) ExecuteWorkflow(ctx p2.Context, in *ClientExecuteWorkflowInput) (WorkflowRun, error)
func (*ClientOutboundInterceptorBase) SignalWorkflow(ctx p2.Context, in *ClientSignalWorkflowInput) error
func (*ClientOutboundInterceptorBase) SignalWithStartWorkflow(ctx p2.Context, in *ClientSignalWithStartWorkflowInput) (WorkflowRun, error)
func (*ClientOutboundInterceptorBase) CancelWorkflow(ctx p2.Context, in *ClientCancelWorkflowInput) error
func (*ClientOutboundInterceptorBase) TerminateWorkflow(ctx p2.Context, in *ClientTerminateWorkflowInput) error
func (*ClientOutboundInterceptorBase) QueryWorkflow(ctx p2.Context, in *ClientQueryWorkflowInput) (p10.EncodedValue, error)
func (*ClientOutboundInterceptorBase) DescribeWorkflow(ctx p2.Context, in *ClientDescribeWorkflowInput) (*ClientDescribeWorkflowOutput, error)
func (*ClientOutboundInterceptorBase) CreateSchedule(ctx p2.Context, in *ScheduleClientCreateInput) (ScheduleHandle, error)
func (*ClientOutboundInterceptorBase) mustEmbedClientOutboundInterceptorBase()

type ClientPlugin interface {
	ConfigureClient(p2.Context, ClientPluginConfigureClientOptions) error
	Name() string
	NewClient(ctx p2.Context, options ClientPluginNewClientOptions, next func(p2.Context, ClientPluginNewClientOptions) error) error
	mustEmbedClientPluginBase()
}
type ClientPluginBase struct{}

func (ClientPluginBase) ConfigureClient(p2.Context, ClientPluginConfigureClientOptions) error
func (ClientPluginBase) NewClient(ctx p2.Context, options ClientPluginNewClientOptions, next func(p2.Context, ClientPluginNewClientOptions) error) error
func (ClientPluginBase) mustEmbedClientPluginBase()

type ClientPluginConfigureClientOptions struct{ ClientOptions *ClientOptions }
type ClientPluginNewClientOptions struct {
	ClientOptions ClientOptions
	Lazy          bool
	FromExisting  Client
}
type ClientPollWorkflowUpdateInput struct{ UpdateRef *p12.UpdateRef }
type ClientPollWorkflowUpdateOutput struct {
	Result p10.EncodedValue
	Error  error
}
type ClientQueryWorkflowInput struct {
	WorkflowID           string
	RunID                string
	QueryType            string
	Args                 []interface{}
	QueryRejectCondition p1.QueryRejectCondition
}
type ClientSignalWithStartWorkflowInput struct {
	SignalName   string
	SignalArg    interface{}
	Options      *StartWorkflowOptions
	WorkflowType string
	Args         []interface{}
}
type ClientSignalWorkflowInput struct {
	WorkflowID string
	RunID      string
	SignalName string
	Arg        interface{}
}
type ClientTerminateWorkflowInput struct {
	WorkflowID string
	RunID      string
	Reason     string
	Details    []interface{}
}
type ClientUpdateWithStartWorkflowInput struct {
	UpdateOptions          *UpdateWorkflowOptions
	StartWorkflowOperation WithStartWorkflowOperation
}
type ClientUpdateWorkflowInput struct {
	UpdateID            string
	WorkflowID          string
	UpdateName          string
	Args                []interface{}
	RunID               string
	FirstExecutionRunID string
	WaitForStage        WorkflowUpdateStage
}
type CompatibleVersionSet struct{ BuildIDs []string }

func CompleteSession(ctx Context)

type CompositeTuner struct {
	workflowSlotSupplier        SlotSupplier
	activitySlotSupplier        SlotSupplier
	localActivitySlotSupplier   SlotSupplier
	nexusSlotSupplier           SlotSupplier
	sessionActivitySlotSupplier SlotSupplier
}

func (*CompositeTuner) GetWorkflowTaskSlotSupplier() SlotSupplier
func (*CompositeTuner) GetActivityTaskSlotSupplier() SlotSupplier
func (*CompositeTuner) GetLocalActivitySlotSupplier() SlotSupplier
func (*CompositeTuner) GetNexusSlotSupplier() SlotSupplier
func (*CompositeTuner) GetSessionActivitySlotSupplier() SlotSupplier

type CompositeTunerOptions struct {
	WorkflowSlotSupplier        SlotSupplier
	ActivitySlotSupplier        SlotSupplier
	LocalActivitySlotSupplier   SlotSupplier
	NexusSlotSupplier           SlotSupplier
	SessionActivitySlotSupplier SlotSupplier
}
type ConnectionOptions struct {
	TLS                                 *p13.Config
	TLSDisabled                         bool
	Authority                           string
	DisableKeepAliveCheck               bool
	KeepAliveTime                       p3.Duration
	KeepAliveTimeout                    p3.Duration
	GetSystemInfoTimeout                p3.Duration
	DisableKeepAlivePermitWithoutStream bool
	MaxPayloadSize                      int
	DialOptions                         []p14.DialOption
	disableEagerConnection              bool
	excludeInternalFromRetry            *p7.Bool
}
type Context interface {
	Deadline() (deadline p3.Time, ok bool)
	Done() Channel
	Err() error
	Value(key interface{}) interface{}
}
type ContextAware interface {
	WithContext(ctx p2.Context) p10.DataConverter
	WithWorkflowContext(ctx Context) p10.DataConverter
}
type ContextPropagator interface {
	Extract(p2.Context, HeaderReader) (p2.Context, error)
	ExtractToWorkflow(Context, HeaderReader) (Context, error)
	Inject(p2.Context, HeaderWriter) error
	InjectFromWorkflow(Context, HeaderWriter) error
}
type ContinueAsNewError struct {
	WorkflowType             *WorkflowType
	Input                    *p0.Payloads
	Header                   *p0.Header
	TaskQueueName            string
	WorkflowRunTimeout       p3.Duration
	WorkflowTaskTimeout      p3.Duration
	WorkflowExecutionTimeout p3.Duration
	VersioningIntent         VersioningIntent
	RetryPolicy              *RetryPolicy
}

func (*ContinueAsNewError) Error() string
func (*ContinueAsNewError) message() string

type ContinueAsNewErrorOptions struct{ RetryPolicy *RetryPolicy }

func CreateSession(ctx Context, sessionOptions *SessionOptions) (Context, error)

type Credentials interface {
	applyToOptions(*ConnectionOptions) error
	gRPCInterceptor() p14.UnaryClientInterceptor
}

func DataConverterWithoutDeadlockDetection(c p10.DataConverter) p10.DataConverter

type DefaultFailureConverter struct {
	dataConverter          p10.DataConverter
	encodeCommonAttributes bool
}

func (*DefaultFailureConverter) ErrorToFailure(err error) *p15.Failure
func (*DefaultFailureConverter) FailureToError(failure *p15.Failure) error

type DefaultFailureConverterOptions struct {
	DataConverter          p10.DataConverter
	EncodeCommonAttributes bool
}

const DefaultNamespace = "default"
const DefaultVersion Version = -1

type Deployment struct {
	SeriesName string
	BuildID    string
}
type DeploymentClient interface {
	Describe(ctx p2.Context, options DeploymentDescribeOptions) (DeploymentDescription, error)
	GetCurrent(ctx p2.Context, options DeploymentGetCurrentOptions) (DeploymentGetCurrentResponse, error)
	GetReachability(ctx p2.Context, options DeploymentGetReachabilityOptions) (DeploymentReachabilityInfo, error)
	List(ctx p2.Context, options DeploymentListOptions) (DeploymentListIterator, error)
	SetCurrent(ctx p2.Context, options DeploymentSetCurrentOptions) (DeploymentSetCurrentResponse, error)
}
type DeploymentDescribeOptions struct{ Deployment Deployment }
type DeploymentDescription struct{ DeploymentInfo DeploymentInfo }
type DeploymentGetCurrentOptions struct{ SeriesName string }
type DeploymentGetCurrentResponse struct{ DeploymentInfo DeploymentInfo }
type DeploymentGetReachabilityOptions struct{ Deployment Deployment }
type DeploymentInfo struct {
	Deployment      Deployment
	CreateTime      p3.Time
	IsCurrent       bool
	TaskQueuesInfos []DeploymentTaskQueueInfo
	Metadata        map[string]*p0.Payload
}
type DeploymentListEntry struct {
	Deployment Deployment
	CreateTime p3.Time
	IsCurrent  bool
}
type DeploymentListIterator interface {
	HasNext() bool
	Next() (*DeploymentListEntry, error)
}
type DeploymentListOptions struct {
	PageSize   int
	SeriesName string
}
type DeploymentMetadataUpdate struct {
	UpsertEntries map[string]interface{}
	RemoveEntries []string
}
type DeploymentReachability int

const DeploymentReachabilityClosedWorkflows = 2

type DeploymentReachabilityInfo struct {
	DeploymentInfo DeploymentInfo
	Reachability   DeploymentReachability
	LastUpdateTime p3.Time
}

const DeploymentReachabilityReachable = 1
const DeploymentReachabilityUnreachable = 3
const DeploymentReachabilityUnspecified = 0

type DeploymentSetCurrentOptions struct {
	Deployment     Deployment
	MetadataUpdate DeploymentMetadataUpdate
}
type DeploymentSetCurrentResponse struct {
	Current  DeploymentInfo
	Previous DeploymentInfo
}
type DeploymentTaskQueueInfo struct {
	Name            string
	Type            TaskQueueType
	FirstPollerTime p3.Time
}
type DescribeTaskQueueEnhancedOptions struct {
	TaskQueue              string
	Versions               *TaskQueueVersionSelection
	TaskQueueTypes         []TaskQueueType
	ReportPollers          bool
	ReportTaskReachability bool
	ReportStats            bool
}

func (*DescribeTaskQueueEnhancedOptions) validateAndConvertToProto(namespace string) (*p6.DescribeTaskQueueRequest, error)
func DeterministicKeys[K p16.Ordered, V any](m map[K]V) []K
func DeterministicKeysFunc[K comparable, V any](m map[K]V, cmp func(a K, b K) int) []K
func DialClient(ctx p2.Context, options ClientOptions) (Client, error)

type DynamicRegisterActivityOptions struct{}
type DynamicRegisterWorkflowOptions struct {
	LoadDynamicRuntimeOptions func(details LoadDynamicRuntimeOptionsDetails) (DynamicRuntimeWorkflowOptions, error)
}
type DynamicRuntimeWorkflowOptions struct{ VersioningBehavior VersioningBehavior }

func EnableVerboseLogging(enable bool)

type EncodedValue struct {
	value         *p0.Payloads
	dataConverter p10.DataConverter
}

func (EncodedValue) Get(valuePtr interface{}) error
func (EncodedValue) HasValue() bool

type EncodedValues struct {
	values        *p0.Payloads
	dataConverter p10.DataConverter
}

func (EncodedValues) Get(valuePtr ...interface{}) error
func (EncodedValues) HasValues() bool

var ErrActivityPaused error
var ErrActivityReset error
var ErrActivityResultPending error
var ErrCanceled error
var ErrDeadlineExceeded error
var ErrMissingMarkerDataKey error
var ErrMissingMarkerDetails error
var ErrMissingWorkflowID error
var ErrMockStartChildWorkflowFailed error
var ErrNoData error
var ErrScheduleAlreadyRunning error
var ErrSessionFailed error
var ErrSkipScheduleUpdate error
var ErrTooManyArg error
var ErrUnknownHistoryEvent error
var ErrUnknownMarkerName error
var ErrWorkerShutdown error

type ErrorDetailsValues []interface{}

func (ErrorDetailsValues) Get(valuePtr ...interface{}) error
func (ErrorDetailsValues) HasValues() bool

type EventLevelResetter func(int64)

func ExecuteActivity(ctx Context, activity interface{}, args ...interface{}) Future

type ExecuteActivityInput struct{ Args []interface{} }
type ExecuteActivityOptions struct {
	ActivityID             string
	TaskQueueName          string
	ScheduleToCloseTimeout p3.Duration
	ScheduleToStartTimeout p3.Duration
	StartToCloseTimeout    p3.Duration
	HeartbeatTimeout       p3.Duration
	WaitForCancellation    bool
	OriginalTaskQueueName  string
	RetryPolicy            *p0.RetryPolicy
	DisableEagerExecution  bool
	VersioningIntent       VersioningIntent
	Summary                string
	Priority               *p0.Priority
}
type ExecuteActivityParams struct {
	ExecuteActivityOptions
	ActivityType  ActivityType
	Input         *p0.Payloads
	DataConverter p10.DataConverter
	Header        *p0.Header
}

func ExecuteChildWorkflow(ctx Context, childWorkflow interface{}, args ...interface{}) ChildWorkflowFuture
func ExecuteLocalActivity(ctx Context, activity interface{}, args ...interface{}) Future

type ExecuteLocalActivityOptions struct {
	ScheduleToCloseTimeout p3.Duration
	StartToCloseTimeout    p3.Duration
	RetryPolicy            *RetryPolicy
	Summary                string
}
type ExecuteLocalActivityParams struct {
	ExecuteLocalActivityOptions
	ActivityFn    interface{}
	ActivityType  string
	InputArgs     []interface{}
	WorkflowInfo  *WorkflowInfo
	DataConverter p10.DataConverter
	Attempt       int32
	ScheduledTime p3.Time
	Header        *p0.Header
}
type ExecuteNexusOperationInput struct {
	Client      NexusClient
	Operation   any
	Input       any
	Options     NexusOperationOptions
	NexusHeader p9.Header
}
type ExecuteWorkflowInput struct{ Args []interface{} }
type ExecuteWorkflowParams struct {
	WorkflowOptions
	WorkflowType         *WorkflowType
	Input                *p0.Payloads
	Header               *p0.Header
	attempt              int32
	scheduledTime        p3.Time
	lastCompletionResult *p0.Payloads
}

const FailWorkflow WorkflowPanicPolicy = 1

type FixedSizeSlotSupplier struct {
	numSlots int
	sem      *p17.Weighted
}

func (*FixedSizeSlotSupplier) ReserveSlot(ctx p2.Context, _ SlotReservationInfo) (*SlotPermit, error)
func (*FixedSizeSlotSupplier) TryReserveSlot(SlotReservationInfo) *SlotPermit
func (*FixedSizeSlotSupplier) MarkSlotUsed(SlotMarkUsedInfo)
func (*FixedSizeSlotSupplier) ReleaseSlot(SlotReleaseInfo)
func (*FixedSizeSlotSupplier) MaxSlots() int

type FixedSizeTunerOptions struct {
	NumWorkflowSlots      int
	NumActivitySlots      int
	NumLocalActivitySlots int
	NumNexusSlots         int
}
type Future interface {
	Get(ctx Context, valuePtr interface{}) error
	IsReady() bool
}

func GetActivityInfo(ctx p2.Context) ActivityInfo
func GetActivityLogger(ctx p2.Context) p4.Logger
func GetActivityMetricsHandler(ctx p2.Context) p5.Handler
func GetActivityOptions(ctx Context) ActivityOptions
func GetChildWorkflowOptions(ctx Context) ChildWorkflowOptions
func GetClient(ctx p2.Context) Client
func GetCurrentDetails(ctx Context) string
func GetCurrentUpdateInfo(ctx Context) *UpdateInfo
func GetDefaultFailureConverter() p10.FailureConverter
func GetHeartbeatDetails(ctx p2.Context, d ...interface{}) error
func GetLastCompletionResult(ctx Context, d ...interface{}) error
func GetLastCompletionResultFromWorkflowInfo(info *WorkflowInfo) *p0.Payloads
func GetLastError(ctx Context) error
func GetLocalActivityOptions(ctx Context) LocalActivityOptions
func GetLogger(ctx Context) p4.Logger
func GetMetricsHandler(ctx Context) p5.Handler
func GetNexusOperationClient(ctx p2.Context) Client
func GetNexusOperationInfo(ctx p2.Context) NexusOperationInfo
func GetNexusOperationLogger(ctx p2.Context) p4.Logger
func GetNexusOperationMetricsHandler(ctx p2.Context) p5.Handler
func GetSessionInfo(ctx Context) *SessionInfo
func GetSignalChannel(ctx Context, signalName string) ReceiveChannel
func GetSignalChannelWithOptions(ctx Context, signalName string, options SignalChannelOptions) ReceiveChannel
func GetTypedSearchAttributes(ctx Context) SearchAttributes
func GetUnhandledSignalNames(ctx Context) []string
func GetVersion(ctx Context, changeID string, minSupported Version, maxSupported Version) Version

type GetWorkerBuildIdCompatibilityOptions struct {
	TaskQueue string
	MaxSets   int
}

func GetWorkerStopChannel(ctx p2.Context) <-chan struct{}

type GetWorkerTaskReachabilityOptions struct {
	BuildIDs     []string
	TaskQueues   []string
	Reachability TaskReachability
}
type GetWorkerVersioningOptions struct{ TaskQueue string }

func (*GetWorkerVersioningOptions) validateAndConvertToProto(namespace string) (*p6.GetWorkerVersioningRulesRequest, error)
func GetWorkflowInfo(ctx Context) *WorkflowInfo

type GetWorkflowUpdateHandleOptions struct {
	WorkflowID string
	RunID      string
	UpdateID   string
}

func Go(ctx Context, f func(ctx Context))
func GoNamed(ctx Context, name string, f func(ctx Context))

type HandleQueryInput struct {
	QueryType string
	Args      []interface{}
}
type HandleSignalInput struct {
	SignalName string
	Arg        *p0.Payloads
}
type HandlerUnfinishedPolicy int

const HandlerUnfinishedPolicyAbandon HandlerUnfinishedPolicy = 1
const HandlerUnfinishedPolicyWarnAndAbandon HandlerUnfinishedPolicy = 0

func HasHeartbeatDetails(ctx p2.Context) bool
func HasLastCompletionResult(ctx Context) bool
func Header(ctx p2.Context) map[string]*p0.Payload

type HeaderReader interface {
	ForEachKey(handler func(string, *p0.Payload) error) error
	Get(string) (*p0.Payload, bool)
}
type HeaderWriter interface{ Set(string, *p0.Payload) }
type HeadersProvider interface {
	GetHeaders(ctx p2.Context) (map[string]string, error)
}
type HistoryEventIterator interface {
	HasNext() bool
	Next() (*p18.HistoryEvent, error)
}

func HistoryFromJSON(r p19.Reader, lastEventID int64) (*p18.History, error)

type HistoryIterator interface {
	GetNextPage() (*p18.History, error)
	HasNextPage() bool
	Reset()
}
type HistoryJSONOptions struct{ LastEventID int64 }
type Interceptor interface {
	ClientInterceptor
	WorkerInterceptor
}
type InterceptorBase struct {
	ClientInterceptorBase
	WorkerInterceptorBase
}

func InterruptCh() <-chan interface{}
func IsActivity(ctx p2.Context) bool
func IsCanceledError(err error) bool
func IsNexusOperation(ctx p2.Context) bool
func IsReplayNamespace(dn string) bool
func IsReplaying(ctx Context) bool
func IsRetryable(err error, nonRetryableTypes []string) bool

var IsWorkflowRunOpContextKey isWorkflowRunOpContextKeyType

type LoadDynamicRuntimeOptionsDetails struct{ WorkflowType WorkflowType }
type LocalActivityClient interface {
	ExecuteLocalActivity(params ExecuteLocalActivityParams, callback LocalActivityResultHandler) LocalActivityID
	RequestCancelLocalActivity(activityID LocalActivityID)
}
type LocalActivityID struct{ id string }

func (LocalActivityID) String() string

type LocalActivityMarkerParams struct{ Summary string }
type LocalActivityOptions struct {
	ScheduleToCloseTimeout p3.Duration
	StartToCloseTimeout    p3.Duration
	RetryPolicy            *RetryPolicy
	Summary                string
}
type LocalActivityResultHandler func(lar *LocalActivityResultWrapper)
type LocalActivityResultWrapper struct {
	Err     error
	Result  *p0.Payloads
	Attempt int32
	Backoff p3.Duration
}

const LocalHostPort = "localhost:7233"
const Mixed workflowTaskPollerMode = 0

type MockCallWrapper struct {
	call         *p20.Call
	env          *TestWorkflowEnvironment
	runFn        func(args p20.Arguments)
	waitDuration func() p3.Duration
}

func (*MockCallWrapper) Once() *MockCallWrapper
func (*MockCallWrapper) Twice() *MockCallWrapper
func (*MockCallWrapper) Times(i int) *MockCallWrapper
func (*MockCallWrapper) Never() *MockCallWrapper
func (*MockCallWrapper) Maybe() *MockCallWrapper
func (*MockCallWrapper) Run(fn func(args p20.Arguments)) *MockCallWrapper
func (*MockCallWrapper) After(d p3.Duration) *MockCallWrapper
func (*MockCallWrapper) AfterFn(fn func() p3.Duration) *MockCallWrapper
func (*MockCallWrapper) Return(returnArguments ...interface{}) *MockCallWrapper
func (*MockCallWrapper) Panic(msg string) *MockCallWrapper
func (*MockCallWrapper) NotBefore(calls ...*MockCallWrapper) *MockCallWrapper
func MutableSideEffect(ctx Context, id string, f func(ctx Context) interface{}, equals func(a interface{}, b interface{}) bool) p10.EncodedValue

type MutableSideEffectOptions struct{ Summary string }

func MutableSideEffectWithOptions(ctx Context, id string, options MutableSideEffectOptions, f func(ctx Context) interface{}, equals func(a interface{}, b interface{}) bool) p10.EncodedValue

type Mutex interface {
	IsLocked() bool
	Lock(ctx Context) error
	TryLock(ctx Context) bool
	Unlock()
}
type NamespaceClient interface {
	Close()
	Describe(ctx p2.Context, name string) (*p6.DescribeNamespaceResponse, error)
	Register(ctx p2.Context, request *p6.RegisterNamespaceRequest) error
	Update(ctx p2.Context, request *p6.UpdateNamespaceRequest) error
}
type NamespaceNotFoundError struct{}

func (*NamespaceNotFoundError) Error() string
func NewAPIKeyDynamicCredentials(apiKeyCallback func(p2.Context) (string, error)) Credentials
func NewAPIKeyStaticCredentials(apiKey string) Credentials
func NewActivityError(scheduledEventID int64, startedEventID int64, identity string, activityType *p0.ActivityType, activityID string, retryState p1.RetryState, cause error) *ActivityError
func NewActivityNotRegisteredError(activityType string, supportedTypes []string) error
func NewAggregatedWorker(client *WorkflowClient, taskQueue string, options WorkerOptions) *AggregatedWorker
func NewApplicationError(msg string, errType string, nonRetryable bool, cause error, details ...interface{}) error
func NewApplicationErrorWithOptions(msg string, errType string, options ApplicationErrorOptions) error
func NewBufferedChannel(ctx Context, size int) Channel
func NewCanceledError(details ...interface{}) error
func NewChannel(ctx Context) Channel
func NewChildWorkflowExecutionError(namespace string, workflowID string, runID string, workflowType string, initiatedEventID int64, startedEventID int64, retryState p1.RetryState, cause error) *ChildWorkflowExecutionError
func NewClient(ctx p2.Context, options ClientOptions) (Client, error)
func NewClientFromExisting(ctx p2.Context, existingClient Client, options ClientOptions) (Client, error)
func NewCompositeTuner(options CompositeTunerOptions) (WorkerTuner, error)
func NewContinueAsNewError(ctx Context, wfn interface{}, args ...interface{}) error
func NewContinueAsNewErrorWithOptions(ctx Context, options ContinueAsNewErrorOptions, wfn interface{}, args ...interface{}) error
func NewDefaultFailureConverter(opt DefaultFailureConverterOptions) *DefaultFailureConverter
func NewDisconnectedContext(parent Context) (ctx Context, cancel CancelFunc)
func NewFixedSizeSlotSupplier(numSlots int) (*FixedSizeSlotSupplier, error)
func NewFixedSizeTuner(options FixedSizeTunerOptions) (WorkerTuner, error)
func NewFuture(ctx Context) (Future, Settable)
func NewHeaderReader(header *p0.Header) HeaderReader
func NewHeaderWriter(header *p0.Header) HeaderWriter
func NewHeartbeatTimeoutError(details ...interface{}) error
func NewLazyClient(options ClientOptions) (Client, error)
func NewMTLSCredentials(certificate p13.Certificate) Credentials
func NewMutex(ctx Context) Mutex
func NewNamedBufferedChannel(ctx Context, name string, size int) Channel
func NewNamedChannel(ctx Context, name string) Channel
func NewNamedSelector(ctx Context, name string) Selector
func NewNamespaceClient(options ClientOptions) (NamespaceClient, error)
func NewNexusClient(endpoint string, service string) NexusClient
func NewPollerBehaviorAutoscaling(options PollerBehaviorAutoscalingOptions) PollerBehavior
func NewPollerBehaviorSimpleMaximum(options PollerBehaviorSimpleMaximumOptions) PollerBehavior
func NewSearchAttributeKeyBool(name string) SearchAttributeKeyBool
func NewSearchAttributeKeyFloat64(name string) SearchAttributeKeyFloat64
func NewSearchAttributeKeyInt64(name string) SearchAttributeKeyInt64
func NewSearchAttributeKeyKeyword(name string) SearchAttributeKeyKeyword
func NewSearchAttributeKeyKeywordList(name string) SearchAttributeKeyKeywordList
func NewSearchAttributeKeyString(name string) SearchAttributeKeyString
func NewSearchAttributeKeyTime(name string) SearchAttributeKeyTime
func NewSearchAttributes(attributes ...SearchAttributeUpdate) SearchAttributes
func NewSelector(ctx Context) Selector
func NewSemaphore(ctx Context, n int64) Semaphore
func NewServerError(msg string, nonRetryable bool, cause error) error
func NewServiceClient(workflowServiceClient p6.WorkflowServiceClient, conn *p14.ClientConn, options ClientOptions) *WorkflowClient
func NewSimplePlugin(options SimplePluginOptions) (*SimplePlugin, error)
func NewTimeoutError(msg string, timeoutType p1.TimeoutType, cause error, lastHeartbeatDetails ...interface{}) error
func NewTimer(ctx Context, d p3.Duration) Future
func NewTimerWithOptions(ctx Context, d p3.Duration, options TimerOptions) Future
func NewValue(data *p0.Payloads) p10.EncodedValue
func NewValues(data *p0.Payloads) p10.EncodedValues
func NewWaitGroup(ctx Context) WaitGroup
func NewWorker(client Client, taskQueue string, options WorkerOptions) *AggregatedWorker
func NewWorkerCache() *WorkerCache
func NewWorkflowExecutionError(workflowID string, runID string, workflowType string, cause error) *WorkflowExecutionError
func NewWorkflowReplayer(options WorkflowReplayerOptions) (*WorkflowReplayer, error)
func NewWorkflowUpdateServiceTimeoutOrCanceledError(err error) *WorkflowUpdateServiceTimeoutOrCanceledError

type NexusCancelOperationInput struct {
	Token   string
	Options p9.CancelOperationOptions
}
type NexusClient interface {
	Endpoint() string
	ExecuteOperation(ctx Context, operation any, input any, options NexusOperationOptions) NexusOperationFuture
	Service() string
}
type NexusOperationCancellationType int

const NexusOperationCancellationTypeAbandon NexusOperationCancellationType = 1
const NexusOperationCancellationTypeTryCancel NexusOperationCancellationType = 2
const NexusOperationCancellationTypeUnspecified NexusOperationCancellationType = 0
const NexusOperationCancellationTypeWaitCompleted NexusOperationCancellationType = 4
const NexusOperationCancellationTypeWaitRequested NexusOperationCancellationType = 3

type NexusOperationContext struct {
	client         Client
	Namespace      string
	TaskQueue      string
	metricsHandler p5.Handler
	log            p4.Logger
	registry       *registry
}

func (*NexusOperationContext) ResolveWorkflowName(wf any) (string, error)
func NexusOperationContextFromGoContext(ctx p2.Context) (nctx *NexusOperationContext, ok bool)

type NexusOperationError struct {
	Failure          *p15.Failure
	Message          string
	ScheduledEventID int64
	Endpoint         string
	Service          string
	Operation        string
	OperationToken   string
	Cause            error
}

func (*NexusOperationError) Error() string
func (*NexusOperationError) setFailure(f *p15.Failure)
func (*NexusOperationError) failure() *p15.Failure
func (*NexusOperationError) Unwrap() error

type NexusOperationExecution struct{ OperationToken string }
type NexusOperationFuture interface {
	GetNexusOperationExecution() Future
	Future
}
type NexusOperationInboundInterceptor interface {
	CancelOperation(ctx p2.Context, input NexusCancelOperationInput) error
	Init(ctx p2.Context, outbound NexusOperationOutboundInterceptor) error
	StartOperation(ctx p2.Context, input NexusStartOperationInput) (p9.HandlerStartOperationResult[any], error)
	mustEmbedNexusOperationInboundInterceptorBase()
}
type NexusOperationInboundInterceptorBase struct {
	Next NexusOperationInboundInterceptor
}

func (*NexusOperationInboundInterceptorBase) CancelOperation(ctx p2.Context, input NexusCancelOperationInput) error
func (*NexusOperationInboundInterceptorBase) Init(ctx p2.Context, outbound NexusOperationOutboundInterceptor) error
func (*NexusOperationInboundInterceptorBase) StartOperation(ctx p2.Context, input NexusStartOperationInput) (p9.HandlerStartOperationResult[any], error)
func (*NexusOperationInboundInterceptorBase) mustEmbedNexusOperationInboundInterceptorBase()

type NexusOperationInfo struct {
	Namespace string
	TaskQueue string
}

var NexusOperationLinksKey nexusOperationLinksKeyType

type NexusOperationOptions struct {
	ScheduleToCloseTimeout p3.Duration
	CancellationType       NexusOperationCancellationType
	Summary                string
}
type NexusOperationOutboundInterceptor interface {
	GetClient(ctx p2.Context) Client
	GetLogger(ctx p2.Context) p4.Logger
	GetMetricsHandler(ctx p2.Context) p5.Handler
	GetOperationInfo(ctx p2.Context) NexusOperationInfo
	mustEmbedNexusOperationOutboundInterceptorBase()
}
type NexusOperationOutboundInterceptorBase struct {
	Next NexusOperationOutboundInterceptor
}

func (*NexusOperationOutboundInterceptorBase) GetOperationInfo(ctx p2.Context) NexusOperationInfo
func (*NexusOperationOutboundInterceptorBase) GetClient(ctx p2.Context) Client
func (*NexusOperationOutboundInterceptorBase) GetLogger(ctx p2.Context) p4.Logger
func (*NexusOperationOutboundInterceptorBase) GetMetricsHandler(ctx p2.Context) p5.Handler
func (*NexusOperationOutboundInterceptorBase) mustEmbedNexusOperationOutboundInterceptorBase()

var NexusOperationRequestIDKey nexusOperationRequestIDKeyType

type NexusStartOperationInput struct {
	Input   any
	Options p9.StartOperationOptions
}

const NonSticky workflowTaskPollerMode = 1

func Now(ctx Context) p3.Time

type OnConflictOptions struct {
	AttachRequestID           bool
	AttachCompletionCallbacks bool
	AttachLinks               bool
}

func (*OnConflictOptions) ToProto() *p21.OnConflictOptions

type PanicError struct {
	temporalError
	value      interface{}
	stackTrace string
}

func (*PanicError) Error() string
func (*PanicError) message() string
func (*PanicError) StackTrace() string
func ParseActivityID(id string) (ActivityID, error)
func ParseLocalActivityID(v string) (LocalActivityID, error)
func ParseTimerID(id string) (TimerID, error)
func PauseDeadlockDetector(ctx Context)

type PinnedVersioningOverride struct{ Version WorkerDeploymentVersion }

func (*PinnedVersioningOverride) behavior() VersioningBehavior

type PollerAutoscaleBehavior struct {
	Minimum int
	Maximum int
	Initial int
}
type PollerBehavior interface{ isPollerBehavior() }
type PollerBehaviorAutoscalingOptions struct {
	InitialNumberOfPollers int
	MinimumNumberOfPollers int
	MaximumNumberOfPollers int
}
type PollerBehaviorSimpleMaximumOptions struct{ MaximumNumberOfPollers int }
type Priority struct {
	PriorityKey    int
	FairnessKey    string
	FairnessWeight float32
}

func PurgeStickyWorkflowCache()

type QueryHandlerOptions struct{ Description string }
type QueryRejectedError struct{ queryRejected *p22.QueryRejected }

func (*QueryRejectedError) QueryRejected() *p22.QueryRejected
func (*QueryRejectedError) Error() string

const QueryTypeOpenSessions string = "__open_sessions"
const QueryTypeStackTrace string = "__stack_trace"
const QueryTypeWorkflowMetadata string = "__temporal_workflow_metadata"

type QueryWorkflowWithOptionsRequest struct {
	WorkflowID           string
	RunID                string
	QueryType            string
	Args                 []interface{}
	QueryRejectCondition p1.QueryRejectCondition
	Header               *p0.Header
}
type QueryWorkflowWithOptionsResponse struct {
	QueryResult   p10.EncodedValue
	QueryRejected *p22.QueryRejected
}
type ReceiveChannel interface {
	Len() int
	Name() string
	Receive(ctx Context, valuePtr interface{}) (more bool)
	ReceiveAsync(valuePtr interface{}) (ok bool)
	ReceiveAsyncWithMoreFlag(valuePtr interface{}) (ok bool, more bool)
	ReceiveWithTimeout(ctx Context, timeout p3.Duration, valuePtr interface{}) (ok bool, more bool)
}

func RecordActivityHeartbeat(ctx p2.Context, details ...interface{})
func RecreateSession(ctx Context, recreateToken []byte, sessionOptions *SessionOptions) (Context, error)

type RegisterActivityOptions struct {
	Name                          string
	DisableAlreadyRegisteredCheck bool
	SkipInvalidStructFunctions    bool
}
type RegisterWorkflowOptions struct {
	Name                          string
	DisableAlreadyRegisteredCheck bool
	VersioningBehavior            VersioningBehavior
}

const ReplayNamespace = "ReplayNamespace"

type ReplayWorkflowHistoryOptions struct{ OriginalExecution WorkflowExecution }

func RequestCancelExternalWorkflow(ctx Context, workflowID string, runID string) Future

type RequestCancelNexusOperationInput struct {
	Client    NexusClient
	Operation any
	Token     string
	seq       int64
}
type ResultHandler func(result *p0.Payloads, err error)

func (ResultHandler) wrap(callback ResultHandler) ResultHandler
func ResumeDeadlockDetector(ctx Context)

type RetryPolicy struct {
	InitialInterval        p3.Duration
	BackoffCoefficient     float64
	MaximumInterval        p3.Duration
	MaximumAttempts        int32
	NonRetryableErrorTypes []string
}

const SDKFlagBlockedSelectorSignalReceive = 5
const SDKFlagChildWorkflowErrorExecution = 2
const SDKFlagLimitChangeVersionSASize = 1
const SDKFlagProtocolMessageCommand = 3
const SDKFlagUnknown = 4294967295
const SDKFlagUnset sdkFlag = 0
const SDKName = "temporal-go"
const SDKPriorityUpdateHandling = 4
const SDKVersion = "1.39.0"

type Schedule struct {
	Action ScheduleAction
	Spec   *ScheduleSpec
	Policy *SchedulePolicies
	State  *ScheduleState
}
type ScheduleAction interface{ isScheduleAction() }
type ScheduleActionResult struct {
	ScheduleTime        p3.Time
	ActualTime          p3.Time
	StartWorkflowResult *ScheduleWorkflowExecution
}
type ScheduleBackfill struct {
	Start   p3.Time
	End     p3.Time
	Overlap p1.ScheduleOverlapPolicy
}
type ScheduleBackfillOptions struct{ Backfill []ScheduleBackfill }
type ScheduleCalendarSpec struct {
	Second     []ScheduleRange
	Minute     []ScheduleRange
	Hour       []ScheduleRange
	DayOfMonth []ScheduleRange
	Month      []ScheduleRange
	Year       []ScheduleRange
	DayOfWeek  []ScheduleRange
	Comment    string
}
type ScheduleClient interface {
	Create(ctx p2.Context, options ScheduleOptions) (ScheduleHandle, error)
	GetHandle(ctx p2.Context, scheduleID string) ScheduleHandle
	List(ctx p2.Context, options ScheduleListOptions) (ScheduleListIterator, error)
}
type ScheduleClientCreateInput struct{ Options *ScheduleOptions }
type ScheduleDescription struct {
	Schedule              Schedule
	Info                  ScheduleInfo
	Memo                  *p0.Memo
	SearchAttributes      *p0.SearchAttributes
	TypedSearchAttributes SearchAttributes
}
type ScheduleHandle interface {
	Backfill(ctx p2.Context, options ScheduleBackfillOptions) error
	Delete(ctx p2.Context) error
	Describe(ctx p2.Context) (*ScheduleDescription, error)
	GetID() string
	Pause(ctx p2.Context, options SchedulePauseOptions) error
	Trigger(ctx p2.Context, options ScheduleTriggerOptions) error
	Unpause(ctx p2.Context, options ScheduleUnpauseOptions) error
	Update(ctx p2.Context, options ScheduleUpdateOptions) error
}
type ScheduleInfo struct {
	NumActions                    int
	NumActionsMissedCatchupWindow int
	NumActionsSkippedOverlap      int
	RunningWorkflows              []ScheduleWorkflowExecution
	RecentActions                 []ScheduleActionResult
	NextActionTimes               []p3.Time
	CreatedAt                     p3.Time
	LastUpdateAt                  p3.Time
}
type ScheduleIntervalSpec struct {
	Every  p3.Duration
	Offset p3.Duration
}
type ScheduleListEntry struct {
	ID               string
	Spec             *ScheduleSpec
	Note             string
	Paused           bool
	WorkflowType     WorkflowType
	RecentActions    []ScheduleActionResult
	NextActionTimes  []p3.Time
	Memo             *p0.Memo
	SearchAttributes *p0.SearchAttributes
}
type ScheduleListIterator interface {
	HasNext() bool
	Next() (*ScheduleListEntry, error)
}
type ScheduleListOptions struct {
	PageSize int
	Query    string
}
type ScheduleOptions struct {
	ID                    string
	Spec                  ScheduleSpec
	Action                ScheduleAction
	Overlap               p1.ScheduleOverlapPolicy
	CatchupWindow         p3.Duration
	PauseOnFailure        bool
	Note                  string
	Paused                bool
	RemainingActions      int
	TriggerImmediately    bool
	ScheduleBackfill      []ScheduleBackfill
	Memo                  map[string]interface{}
	SearchAttributes      map[string]interface{}
	TypedSearchAttributes SearchAttributes
}
type SchedulePauseOptions struct{ Note string }
type SchedulePolicies struct {
	Overlap        p1.ScheduleOverlapPolicy
	CatchupWindow  p3.Duration
	PauseOnFailure bool
}
type ScheduleRange struct {
	Start int
	End   int
	Step  int
}
type ScheduleSpec struct {
	Calendars       []ScheduleCalendarSpec
	Intervals       []ScheduleIntervalSpec
	CronExpressions []string
	Skip            []ScheduleCalendarSpec
	StartAt         p3.Time
	EndAt           p3.Time
	Jitter          p3.Duration
	TimeZoneName    string
}
type ScheduleState struct {
	Note             string
	Paused           bool
	LimitedActions   bool
	RemainingActions int
}
type ScheduleTriggerOptions struct{ Overlap p1.ScheduleOverlapPolicy }
type ScheduleUnpauseOptions struct{ Note string }
type ScheduleUpdate struct {
	Schedule              *Schedule
	TypedSearchAttributes *SearchAttributes
}
type ScheduleUpdateInput struct{ Description ScheduleDescription }
type ScheduleUpdateOptions struct {
	DoUpdate func(ScheduleUpdateInput) (*ScheduleUpdate, error)
}
type ScheduleWorkflowAction struct {
	ID                       string
	Workflow                 interface{}
	Args                     []interface{}
	TaskQueue                string
	WorkflowExecutionTimeout p3.Duration
	WorkflowRunTimeout       p3.Duration
	WorkflowTaskTimeout      p3.Duration
	RetryPolicy              *RetryPolicy
	Memo                     map[string]interface{}
	TypedSearchAttributes    SearchAttributes
	UntypedSearchAttributes  map[string]*p0.Payload
	VersioningOverride       VersioningOverride
	StaticSummary            string
	StaticDetails            string
	Priority                 Priority
}

func (*ScheduleWorkflowAction) isScheduleAction()

type ScheduleWorkflowExecution struct {
	WorkflowID          string
	FirstExecutionRunID string
}
type SearchAttributeKey interface {
	GetName() string
	GetReflectType() p23.Type
	GetValueType() p1.IndexedValueType
}
type SearchAttributeKeyBool struct{ baseSearchAttributeKey }

func (SearchAttributeKeyBool) ValueSet(value bool) SearchAttributeUpdate
func (SearchAttributeKeyBool) ValueUnset() SearchAttributeUpdate

type SearchAttributeKeyFloat64 struct{ baseSearchAttributeKey }

func (SearchAttributeKeyFloat64) ValueSet(value float64) SearchAttributeUpdate
func (SearchAttributeKeyFloat64) ValueUnset() SearchAttributeUpdate

type SearchAttributeKeyInt64 struct{ baseSearchAttributeKey }

func (SearchAttributeKeyInt64) ValueSet(value int64) SearchAttributeUpdate
func (SearchAttributeKeyInt64) ValueUnset() SearchAttributeUpdate

type SearchAttributeKeyKeyword struct{ baseSearchAttributeKey }

func (SearchAttributeKeyKeyword) ValueSet(value string) SearchAttributeUpdate
func (SearchAttributeKeyKeyword) ValueUnset() SearchAttributeUpdate

type SearchAttributeKeyKeywordList struct{ baseSearchAttributeKey }

func (SearchAttributeKeyKeywordList) ValueSet(values []string) SearchAttributeUpdate
func (SearchAttributeKeyKeywordList) ValueUnset() SearchAttributeUpdate

type SearchAttributeKeyString struct{ baseSearchAttributeKey }

func (SearchAttributeKeyString) ValueSet(value string) SearchAttributeUpdate
func (SearchAttributeKeyString) ValueUnset() SearchAttributeUpdate

type SearchAttributeKeyTime struct{ baseSearchAttributeKey }

func (SearchAttributeKeyTime) ValueSet(value p3.Time) SearchAttributeUpdate
func (SearchAttributeKeyTime) ValueUnset() SearchAttributeUpdate

type SearchAttributeUpdate func(*SearchAttributes)
type SearchAttributes struct {
	untypedValue map[SearchAttributeKey]interface{}
}

func (SearchAttributes) GetString(key SearchAttributeKeyString) (string, bool)
func (SearchAttributes) GetKeyword(key SearchAttributeKeyKeyword) (string, bool)
func (SearchAttributes) GetBool(key SearchAttributeKeyBool) (bool, bool)
func (SearchAttributes) GetInt64(key SearchAttributeKeyInt64) (int64, bool)
func (SearchAttributes) GetFloat64(key SearchAttributeKeyFloat64) (float64, bool)
func (SearchAttributes) GetTime(key SearchAttributeKeyTime) (p3.Time, bool)
func (SearchAttributes) GetKeywordList(key SearchAttributeKeyKeywordList) ([]string, bool)
func (SearchAttributes) ContainsKey(key SearchAttributeKey) bool
func (SearchAttributes) Size() int
func (SearchAttributes) GetUntypedValues() map[SearchAttributeKey]interface{}
func (SearchAttributes) Copy() SearchAttributeUpdate

type Selector interface {
	AddDefault(f func())
	AddFuture(future Future, f func(f Future)) Selector
	AddReceive(c ReceiveChannel, f func(c ReceiveChannel, more bool)) Selector
	AddSend(c SendChannel, v interface{}, f func()) Selector
	HasPending() bool
	Select(ctx Context)
}
type Semaphore interface {
	Acquire(ctx Context, n int64) error
	Release(n int64)
	TryAcquire(ctx Context, n int64) bool
}
type SendChannel interface {
	Close()
	Name() string
	Send(ctx Context, v interface{})
	SendAsync(v interface{}) (ok bool)
}
type ServerError struct {
	temporalError
	msg          string
	nonRetryable bool
	cause        error
}

func (*ServerError) Error() string
func (*ServerError) message() string
func (*ServerError) Message() string
func (*ServerError) Unwrap() error

type ServiceInvoker interface {
	Close(ctx p2.Context, flushBufferedHeartbeat bool)
	GetClient(options ClientOptions) Client
	Heartbeat(ctx p2.Context, details *p0.Payloads, skipBatching bool) error
}
type SessionInfo struct {
	SessionID         string
	HostName          string
	SessionState      SessionState
	resourceID        string
	taskqueue         string
	sessionCancelFunc CancelFunc
	completionCtx     Context
}

func (*SessionInfo) GetRecreateToken() []byte

type SessionOptions struct {
	ExecutionTimeout p3.Duration
	CreationTimeout  p3.Duration
	HeartbeatTimeout p3.Duration
}
type SessionState int

const SessionStateClosed SessionState = 2
const SessionStateFailed SessionState = 1
const SessionStateOpen SessionState = 0

func SetBinaryChecksum(checksum string)
func SetCallbacksOnStartWorkflowOptions(opts *StartWorkflowOptions, callbacks []*p0.Callback)
func SetCurrentDetails(ctx Context, details string)
func SetLinksOnStartWorkflowOptions(opts *StartWorkflowOptions, links []*p0.Link)
func SetOnConflictOptionsOnStartWorkflowOptions(opts *StartWorkflowOptions)
func SetQueryHandler(ctx Context, queryType string, handler interface{}) error
func SetQueryHandlerWithOptions(ctx Context, queryType string, handler interface{}, options QueryHandlerOptions) error
func SetRequestIDOnStartWorkflowOptions(opts *StartWorkflowOptions, requestID string)
func SetResponseInfoOnStartWorkflowOptions(opts *StartWorkflowOptions) *startWorkflowResponseInfo
func SetRetryLongPollGracePeriod(period p3.Duration)
func SetStickyWorkflowCacheSize(cacheSize int)
func SetUnblockSelectorSignal(unblockSignal bool)
func SetUpdateHandler(ctx Context, updateName string, handler interface{}, opts UpdateHandlerOptions) error

type Settable interface {
	Chain(future Future)
	Set(value interface{}, err error)
	SetError(err error)
	SetValue(value interface{})
}

func SideEffect(ctx Context, f func(ctx Context) interface{}) p10.EncodedValue

type SideEffectOptions struct{ Summary string }

func SideEffectWithOptions(ctx Context, options SideEffectOptions, f func(ctx Context) interface{}) p10.EncodedValue

type SignalChannelOptions struct{ Description string }

func SignalExternalWorkflow(ctx Context, workflowID string, runID string, signalName string, arg interface{}) Future

type SimplePlugin struct{ options SimplePluginOptions }

func (*SimplePlugin) mustEmbedClientPluginBase()
func (*SimplePlugin) mustEmbedWorkerPluginBase()
func (*SimplePlugin) Name() string
func (*SimplePlugin) ConfigureClient(ctx p2.Context, options ClientPluginConfigureClientOptions) error
func (*SimplePlugin) NewClient(ctx p2.Context, options ClientPluginNewClientOptions, next func(p2.Context, ClientPluginNewClientOptions) error) error
func (*SimplePlugin) ConfigureWorker(ctx p2.Context, options WorkerPluginConfigureWorkerOptions) error
func (*SimplePlugin) StartWorker(ctx p2.Context, options WorkerPluginStartWorkerOptions, next func(p2.Context, WorkerPluginStartWorkerOptions) error) error
func (*SimplePlugin) StopWorker(ctx p2.Context, options WorkerPluginStopWorkerOptions, next func(p2.Context, WorkerPluginStopWorkerOptions))
func (*SimplePlugin) ConfigureWorkflowReplayer(ctx p2.Context, options WorkerPluginConfigureWorkflowReplayerOptions) error
func (*SimplePlugin) ReplayWorkflow(ctx p2.Context, options WorkerPluginReplayWorkflowOptions, next func(p2.Context, WorkerPluginReplayWorkflowOptions) error) error

type SimplePluginOptions struct {
	Name                      string
	DataConverter             p10.DataConverter
	FailureConverter          p10.FailureConverter
	ContextPropagators        []ContextPropagator
	ClientInterceptors        []ClientInterceptor
	WorkerInterceptors        []WorkerInterceptor
	ConfigureClient           func(p2.Context, ClientPluginConfigureClientOptions) error
	ConfigureWorker           func(p2.Context, WorkerPluginConfigureWorkerOptions) error
	ConfigureWorkflowReplayer func(p2.Context, WorkerPluginConfigureWorkflowReplayerOptions) error
	RunContextBefore          func(p2.Context, SimplePluginRunContextBeforeOptions) error
	RunContextAfter           func(p2.Context, SimplePluginRunContextAfterOptions)
}
type SimplePluginRunContextAfterOptions struct{ InstanceKey string }
type SimplePluginRunContextBeforeOptions struct {
	InstanceKey      string
	WorkflowReplayer bool
	Registry         interface {
		RegisterActivityWithOptions(any, RegisterActivityOptions)
		RegisterDynamicActivity(any, DynamicRegisterActivityOptions)
		RegisterDynamicWorkflow(any, DynamicRegisterWorkflowOptions)
		RegisterNexusService(*p9.Service)
		RegisterWorkflowWithOptions(any, RegisterWorkflowOptions)
	}
}

func Sleep(ctx Context, d p3.Duration) (err error)

type SlotMarkUsedInfo interface {
	Logger() p4.Logger
	MetricsHandler() p5.Handler
	Permit() *SlotPermit
}
type SlotPermit struct {
	UserData             any
	extraReleaseCallback func()
}
type SlotReleaseInfo interface {
	Logger() p4.Logger
	MetricsHandler() p5.Handler
	Permit() *SlotPermit
	Reason() SlotReleaseReason
}
type SlotReleaseReason int

const SlotReleaseReasonTaskProcessed SlotReleaseReason = 0
const SlotReleaseReasonUnused SlotReleaseReason = 1

type SlotReservationInfo interface {
	Logger() p4.Logger
	MetricsHandler() p5.Handler
	NumIssuedSlots() int
	TaskQueue() string
	WorkerBuildId() string
	WorkerIdentity() string
}
type SlotSupplier interface {
	MarkSlotUsed(info SlotMarkUsedInfo)
	MaxSlots() int
	ReleaseSlot(info SlotReleaseInfo)
	ReserveSlot(ctx p2.Context, info SlotReservationInfo) (*SlotPermit, error)
	TryReserveSlot(info SlotReservationInfo) *SlotPermit
}
type StartWorkflowOptions struct {
	ID                                       string
	TaskQueue                                string
	WorkflowExecutionTimeout                 p3.Duration
	WorkflowRunTimeout                       p3.Duration
	WorkflowTaskTimeout                      p3.Duration
	WorkflowIDConflictPolicy                 p1.WorkflowIdConflictPolicy
	WorkflowIDReusePolicy                    p1.WorkflowIdReusePolicy
	WorkflowExecutionErrorWhenAlreadyStarted bool
	RetryPolicy                              *RetryPolicy
	CronSchedule                             string
	Memo                                     map[string]interface{}
	SearchAttributes                         map[string]interface{}
	TypedSearchAttributes                    SearchAttributes
	EnableEagerStart                         bool
	StartDelay                               p3.Duration
	StaticSummary                            string
	StaticDetails                            string
	VersioningOverride                       VersioningOverride
	Priority                                 Priority
	responseInfo                             *startWorkflowResponseInfo
	requestID                                string
	callbacks                                []*p0.Callback
	links                                    []*p0.Link
	onConflictOptions                        *OnConflictOptions
}

const Sticky workflowTaskPollerMode = 2
const SupportedServerVersions = ">=1.0.0 <2.0.0"

type TaskQueueDescription struct {
	VersionsInfo   map[string]TaskQueueVersionInfo
	VersioningInfo *TaskQueueVersioningInfo
}
type TaskQueuePollerInfo struct {
	LastAccessTime                p3.Time
	Identity                      string
	RatePerSecond                 float64
	WorkerVersionCapabilities     *WorkerVersionCapabilities
	WorkerDeploymentPollerOptions *WorkerDeploymentPollerOptions
}
type TaskQueueReachability struct{ TaskQueueReachability []TaskReachability }
type TaskQueueStats struct {
	ApproximateBacklogCount int64
	ApproximateBacklogAge   p3.Duration
	BacklogIncreaseRate     float32
	TasksAddRate            float32
	TasksDispatchRate       float32
}
type TaskQueueType int

const TaskQueueTypeActivity = 2

type TaskQueueTypeInfo struct {
	Pollers []TaskQueuePollerInfo
	Stats   *TaskQueueStats
}

const TaskQueueTypeNexus = 3
const TaskQueueTypeUnspecified = 0
const TaskQueueTypeWorkflow = 1

type TaskQueueVersionInfo struct {
	TypesInfo        map[TaskQueueType]TaskQueueTypeInfo
	TaskReachability BuildIDTaskReachability
}
type TaskQueueVersionSelection struct {
	BuildIDs    []string
	Unversioned bool
	AllActive   bool
}
type TaskQueueVersioningInfo struct {
	CurrentVersion           *WorkerDeploymentVersion
	RampingVersion           *WorkerDeploymentVersion
	RampingVersionPercentage float32
	UpdateTime               p3.Time
}
type TaskReachability int

const TaskReachabilityClosedWorkflows = 4
const TaskReachabilityExistingWorkflows = 2
const TaskReachabilityNewWorkflows = 1
const TaskReachabilityOpenWorkflows = 3
const TaskReachabilityUnspecified = 0
const TemporalChangeVersion = "TemporalChangeVersion"

type TerminatedError struct{ temporalError }

func (*TerminatedError) Error() string
func (*TerminatedError) message() string

type TestActivityEnvironment struct{ impl *testWorkflowEnvironmentImpl }

func (*TestActivityEnvironment) RegisterActivity(a interface{})
func (*TestActivityEnvironment) RegisterActivityWithOptions(a interface{}, options RegisterActivityOptions)
func (*TestActivityEnvironment) ExecuteActivity(activityFn interface{}, args ...interface{}) (p10.EncodedValue, error)
func (*TestActivityEnvironment) ExecuteLocalActivity(activityFn interface{}, args ...interface{}) (val p10.EncodedValue, err error)
func (*TestActivityEnvironment) SetWorkerOptions(options WorkerOptions) *TestActivityEnvironment
func (*TestActivityEnvironment) SetDataConverter(dataConverter p10.DataConverter) *TestActivityEnvironment
func (*TestActivityEnvironment) SetFailureConverter(failureConverter p10.FailureConverter) *TestActivityEnvironment
func (*TestActivityEnvironment) SetIdentity(identity string) *TestActivityEnvironment
func (*TestActivityEnvironment) SetContextPropagators(contextPropagators []ContextPropagator) *TestActivityEnvironment
func (*TestActivityEnvironment) SetHeader(header *p0.Header)
func (*TestActivityEnvironment) SetTestTimeout(idleTimeout p3.Duration) *TestActivityEnvironment
func (*TestActivityEnvironment) SetHeartbeatDetails(details interface{})
func (*TestActivityEnvironment) SetWorkerStopChannel(c chan struct{})
func (*TestActivityEnvironment) SetOnActivityHeartbeatListener(listener func(activityInfo *ActivityInfo, details p10.EncodedValues)) *TestActivityEnvironment

type TestUpdateCallback struct {
	OnAccept   func()
	OnReject   func(error)
	OnComplete func(interface{}, error)
}

func (*TestUpdateCallback) Accept()
func (*TestUpdateCallback) Reject(err error)
func (*TestUpdateCallback) Complete(success interface{}, err error)

type TestWorkflowEnvironment struct {
	workflowMock p20.Mock
	activityMock p20.Mock
	nexusMock    p20.Mock
	impl         *testWorkflowEnvironmentImpl
}

func (*TestWorkflowEnvironment) RegisterWorkflow(w interface{})
func (*TestWorkflowEnvironment) RegisterWorkflowWithOptions(w interface{}, options RegisterWorkflowOptions)
func (*TestWorkflowEnvironment) RegisterDynamicWorkflow(w interface{}, options DynamicRegisterWorkflowOptions)
func (*TestWorkflowEnvironment) RegisterActivity(a interface{})
func (*TestWorkflowEnvironment) RegisterActivityWithOptions(a interface{}, options RegisterActivityOptions)
func (*TestWorkflowEnvironment) RegisterDynamicActivity(a interface{}, options DynamicRegisterActivityOptions)
func (*TestWorkflowEnvironment) RegisterNexusService(s *p9.Service)
func (*TestWorkflowEnvironment) SetStartTime(startTime p3.Time)
func (*TestWorkflowEnvironment) SetCurrentHistoryLength(length int)
func (*TestWorkflowEnvironment) SetCurrentHistorySize(length int)
func (*TestWorkflowEnvironment) SetContinueAsNewSuggested(suggest bool)
func (*TestWorkflowEnvironment) SetContinuedExecutionRunID(rid string)
func (*TestWorkflowEnvironment) InOrderMockCalls(calls ...*MockCallWrapper)
func (*TestWorkflowEnvironment) OnActivity(activity interface{}, args ...interface{}) *MockCallWrapper
func (*TestWorkflowEnvironment) OnWorkflow(workflow interface{}, args ...interface{}) *MockCallWrapper
func (*TestWorkflowEnvironment) OnSignalExternalWorkflow(namespace interface{}, workflowID interface{}, runID interface{}, signalName interface{}, arg interface{}) *MockCallWrapper
func (*TestWorkflowEnvironment) OnRequestCancelExternalWorkflow(namespace string, workflowID string, runID string) *MockCallWrapper
func (*TestWorkflowEnvironment) OnGetVersion(changeID string, minSupported Version, maxSupported Version) *MockCallWrapper
func (*TestWorkflowEnvironment) OnSideEffect() *MockCallWrapper
func (*TestWorkflowEnvironment) OnMutableSideEffect(id string) *MockCallWrapper
func (*TestWorkflowEnvironment) OnUpsertSearchAttributes(attributes interface{}) *MockCallWrapper
func (*TestWorkflowEnvironment) OnUpsertTypedSearchAttributes(attributes interface{}) *MockCallWrapper
func (*TestWorkflowEnvironment) OnUpsertMemo(attributes interface{}) *MockCallWrapper
func (*TestWorkflowEnvironment) OnNexusOperation(service any, operation any, input any, options any) *MockCallWrapper
func (*TestWorkflowEnvironment) RegisterNexusAsyncOperationCompletion(service string, operation string, token string, result any, err error, delay p3.Duration) error
func (*TestWorkflowEnvironment) wrapWorkflowCall(call *p20.Call) *MockCallWrapper
func (*TestWorkflowEnvironment) wrapActivityCall(call *p20.Call) *MockCallWrapper
func (*TestWorkflowEnvironment) wrapNexusOperationCall(call *p20.Call) *MockCallWrapper
func (*TestWorkflowEnvironment) ExecuteWorkflow(workflowFn interface{}, args ...interface{})
func (*TestWorkflowEnvironment) Now() p3.Time
func (*TestWorkflowEnvironment) SetWorkerOptions(options WorkerOptions) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetStartWorkflowOptions(options StartWorkflowOptions) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetDataConverter(dataConverter p10.DataConverter) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetFailureConverter(failureConverter p10.FailureConverter) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetContextPropagators(contextPropagators []ContextPropagator) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetHeader(header *p0.Header)
func (*TestWorkflowEnvironment) SetIdentity(identity string) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetDetachedChildWait(detachedChildWait bool) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetWorkerStopChannel(c chan struct{})
func (*TestWorkflowEnvironment) SetTestTimeout(idleTimeout p3.Duration) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetWorkflowRunTimeout(runTimeout p3.Duration) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnActivityStartedListener(listener func(activityInfo *ActivityInfo, ctx p2.Context, args p10.EncodedValues)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnActivityCompletedListener(listener func(activityInfo *ActivityInfo, result p10.EncodedValue, err error)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnActivityCanceledListener(listener func(activityInfo *ActivityInfo)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnActivityHeartbeatListener(listener func(activityInfo *ActivityInfo, details p10.EncodedValues)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnChildWorkflowStartedListener(listener func(workflowInfo *WorkflowInfo, ctx Context, args p10.EncodedValues)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnChildWorkflowCompletedListener(listener func(workflowInfo *WorkflowInfo, result p10.EncodedValue, err error)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnChildWorkflowCanceledListener(listener func(workflowInfo *WorkflowInfo)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnTimerScheduledListener(listener func(timerID string, duration p3.Duration)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnTimerFiredListener(listener func(timerID string)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnTimerCanceledListener(listener func(timerID string)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnLocalActivityStartedListener(listener func(activityInfo *ActivityInfo, ctx p2.Context, args []interface{})) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnLocalActivityCompletedListener(listener func(activityInfo *ActivityInfo, result p10.EncodedValue, err error)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnLocalActivityCanceledListener(listener func(activityInfo *ActivityInfo)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnNexusOperationStartedListener(listener func(service string, operation string, input p10.EncodedValue)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnNexusOperationCompletedListener(listener func(service string, operation string, result p10.EncodedValue, err error)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) SetOnNexusOperationCanceledListener(listener func(service string, operation string)) *TestWorkflowEnvironment
func (*TestWorkflowEnvironment) IsWorkflowCompleted() bool
func (*TestWorkflowEnvironment) GetWorkflowResult(valuePtr interface{}) error
func (*TestWorkflowEnvironment) GetWorkflowResultByID(workflowID string, valuePtr interface{}) error
func (*TestWorkflowEnvironment) GetWorkflowError() error
func (*TestWorkflowEnvironment) GetWorkflowErrorByID(workflowID string) error
func (*TestWorkflowEnvironment) CompleteActivity(taskToken []byte, result interface{}, err error) error
func (*TestWorkflowEnvironment) CancelWorkflow()
func (*TestWorkflowEnvironment) CancelWorkflowByID(workflowID string, runID string)
func (*TestWorkflowEnvironment) SignalWorkflow(name string, input interface{})
func (*TestWorkflowEnvironment) SignalWorkflowSkippingWorkflowTask(name string, input interface{})
func (*TestWorkflowEnvironment) SignalWorkflowByID(workflowID string, signalName string, input interface{}) error
func (*TestWorkflowEnvironment) QueryWorkflow(queryType string, args ...interface{}) (p10.EncodedValue, error)
func (*TestWorkflowEnvironment) UpdateWorkflow(updateName string, updateID string, uc UpdateCallbacks, args ...interface{})
func (*TestWorkflowEnvironment) UpdateWorkflowByID(workflowID string, updateName string, updateID string, uc UpdateCallbacks, args ...interface{}) error
func (*TestWorkflowEnvironment) UpdateWorkflowNoRejection(updateName string, updateID string, t p20.TestingT, args ...interface{})
func (*TestWorkflowEnvironment) QueryWorkflowByID(workflowID string, queryType string, args ...interface{}) (p10.EncodedValue, error)
func (*TestWorkflowEnvironment) RegisterDelayedCallback(callback func(), delayDuration p3.Duration)
func (*TestWorkflowEnvironment) SetActivityTaskQueue(taskqueue string, activityFn ...interface{})
func (*TestWorkflowEnvironment) SetLastCompletionResult(result interface{})
func (*TestWorkflowEnvironment) SetLastError(err error)
func (*TestWorkflowEnvironment) SetMemoOnStart(memo map[string]interface{}) error
func (*TestWorkflowEnvironment) SetSearchAttributesOnStart(searchAttributes map[string]interface{}) error
func (*TestWorkflowEnvironment) SetTypedSearchAttributesOnStart(searchAttributes SearchAttributes) error
func (*TestWorkflowEnvironment) AssertExpectations(t p20.TestingT) bool
func (*TestWorkflowEnvironment) AssertCalled(t p20.TestingT, methodName string, arguments ...interface{}) bool
func (*TestWorkflowEnvironment) AssertWorkflowCalled(t p20.TestingT, methodName string, arguments ...interface{}) bool
func (*TestWorkflowEnvironment) AssertActivityCalled(t p20.TestingT, methodName string, arguments ...interface{}) bool
func (*TestWorkflowEnvironment) AssertNotCalled(t p20.TestingT, methodName string, arguments ...interface{}) bool
func (*TestWorkflowEnvironment) AssertWorkflowNotCalled(t p20.TestingT, methodName string, arguments ...interface{}) bool
func (*TestWorkflowEnvironment) AssertActivityNotCalled(t p20.TestingT, methodName string, arguments ...interface{}) bool
func (*TestWorkflowEnvironment) AssertNumberOfCalls(t p20.TestingT, methodName string, expectedCalls int) bool
func (*TestWorkflowEnvironment) AssertWorkflowNumberOfCalls(t p20.TestingT, methodName string, expectedCalls int) bool
func (*TestWorkflowEnvironment) AssertActivityNumberOfCalls(t p20.TestingT, methodName string, expectedCalls int) bool
func (*TestWorkflowEnvironment) AssertNexusOperationCalled(t p20.TestingT, service string, operation string, input any, options any) bool
func (*TestWorkflowEnvironment) AssertNexusOperationNotCalled(t p20.TestingT, service string, operation string, input any, options any) bool
func (*TestWorkflowEnvironment) AssertNexusOperationNumberOfCalls(t p20.TestingT, service string, expectedCalls int) bool

type TimeoutError struct {
	temporalError
	msg                  string
	timeoutType          p1.TimeoutType
	lastHeartbeatDetails p10.EncodedValues
	cause                error
}

func (*TimeoutError) Error() string
func (*TimeoutError) message() string
func (*TimeoutError) Message() string
func (*TimeoutError) Unwrap() error
func (*TimeoutError) TimeoutType() p1.TimeoutType
func (*TimeoutError) HasLastHeartbeatDetails() bool
func (*TimeoutError) LastHeartbeatDetails(d ...interface{}) error

type TimerID struct{ id string }

func (TimerID) String() string

type TimerOptions struct{ Summary string }
type TrafficController interface {
	CheckCallAllowed(ctx p2.Context, method string, req interface{}, reply interface{}) error
}
type UnknownExternalWorkflowExecutionError struct{}

func (*UnknownExternalWorkflowExecutionError) Error() string

const UnversionedBuildID = ""

type UpdateBuildIDOp interface{ targetedBuildId() string }
type UpdateCallbacks interface {
	Accept()
	Complete(success interface{}, err error)
	Reject(err error)
}
type UpdateHandlerOptions struct {
	Validator        interface{}
	UnfinishedPolicy HandlerUnfinishedPolicy
	Description      string
}
type UpdateInfo struct {
	ID   string
	Name string
}
type UpdateInput struct {
	Name string
	Args []interface{}
}
type UpdateScheduler interface {
	Spawn(ctx Context, name string, highPriority bool, f func(ctx Context)) Context
	Yield(ctx Context, status string)
}
type UpdateWithStartWorkflowOptions struct {
	StartWorkflowOperation WithStartWorkflowOperation
	UpdateOptions          UpdateWorkflowOptions
}
type UpdateWorkerBuildIdCompatibilityOptions struct {
	TaskQueue string
	Operation UpdateBuildIDOp
}

func (*UpdateWorkerBuildIdCompatibilityOptions) validateAndConvertToProto() (*p6.UpdateWorkerBuildIdCompatibilityRequest, error)

type UpdateWorkerVersioningRulesOptions struct {
	TaskQueue     string
	ConflictToken VersioningConflictToken
	Operation     VersioningOperation
}

func (*UpdateWorkerVersioningRulesOptions) validateAndConvertToProto(namespace string) (*p6.UpdateWorkerVersioningRulesRequest, error)

type UpdateWorkflowExecutionOptionsRequest struct {
	WorkflowId                      string
	RunId                           string
	WorkflowExecutionOptionsChanges WorkflowExecutionOptionsChanges
}

func (*UpdateWorkflowExecutionOptionsRequest) validateAndConvertToProto(namespace string) (*p6.UpdateWorkflowExecutionOptionsRequest, error)

type UpdateWorkflowOptions struct {
	UpdateID            string
	WorkflowID          string
	RunID               string
	UpdateName          string
	Args                []interface{}
	WaitForStage        WorkflowUpdateStage
	FirstExecutionRunID string
}

func UpsertMemo(ctx Context, memo map[string]interface{}) error
func UpsertSearchAttributes(ctx Context, attributes map[string]interface{}) error
func UpsertTypedSearchAttributes(ctx Context, attributes ...SearchAttributeUpdate) error

type Version int
type VersioningAssignmentRule struct {
	TargetBuildID string
	Ramp          VersioningRamp
}

func (*VersioningAssignmentRule) validateRule() error

type VersioningAssignmentRuleWithTimestamp struct {
	Rule       VersioningAssignmentRule
	CreateTime p3.Time
}
type VersioningBehavior int

const VersioningBehaviorAutoUpgrade VersioningBehavior = 2
const VersioningBehaviorPinned VersioningBehavior = 1
const VersioningBehaviorUnspecified VersioningBehavior = 0

type VersioningConflictToken struct{ token []byte }

func (*VersioningConflictToken) Token() []byte

type VersioningIntent int

const VersioningIntentCompatible VersioningIntent = 1
const VersioningIntentDefault VersioningIntent = 2
const VersioningIntentInheritBuildID VersioningIntent = 3
const VersioningIntentUnspecified VersioningIntent = 0
const VersioningIntentUseAssignmentRules VersioningIntent = 4

type VersioningOperation interface{ validateOp() error }
type VersioningOperationAddRedirectRule struct{ Rule VersioningRedirectRule }

func (*VersioningOperationAddRedirectRule) validateOp() error

type VersioningOperationCommitBuildID struct {
	TargetBuildID string
	Force         bool
}

func (*VersioningOperationCommitBuildID) validateOp() error

type VersioningOperationDeleteAssignmentRule struct {
	RuleIndex int32
	Force     bool
}

func (*VersioningOperationDeleteAssignmentRule) validateOp() error

type VersioningOperationDeleteRedirectRule struct{ SourceBuildID string }

func (*VersioningOperationDeleteRedirectRule) validateOp() error

type VersioningOperationInsertAssignmentRule struct {
	RuleIndex int32
	Rule      VersioningAssignmentRule
}

func (*VersioningOperationInsertAssignmentRule) validateOp() error

type VersioningOperationReplaceAssignmentRule struct {
	RuleIndex int32
	Rule      VersioningAssignmentRule
	Force     bool
}

func (*VersioningOperationReplaceAssignmentRule) validateOp() error

type VersioningOperationReplaceRedirectRule struct{ Rule VersioningRedirectRule }

func (*VersioningOperationReplaceRedirectRule) validateOp() error

type VersioningOverride interface{ behavior() VersioningBehavior }
type VersioningOverrideChange struct{ Value VersioningOverride }
type VersioningRamp interface{ validateRamp() error }
type VersioningRampByPercentage struct{ Percentage float32 }

func (*VersioningRampByPercentage) validateRamp() error

type VersioningRedirectRule struct {
	SourceBuildID string
	TargetBuildID string
}

func (*VersioningRedirectRule) validateRule() error

type VersioningRedirectRuleWithTimestamp struct {
	Rule       VersioningRedirectRule
	CreateTime p3.Time
}
type WaitGroup interface {
	Add(delta int)
	Done()
	Go(ctx Context, f func(Context))
	Wait(ctx Context)
}

func WithActivityOptions(ctx Context, options ActivityOptions) Context
func WithActivityTask(ctx p2.Context, task *p6.PollActivityTaskQueueResponse, taskQueue string, invoker ServiceInvoker, logger p4.Logger, metricsHandler p5.Handler, dataConverter p10.DataConverter, workerStopChannel <-chan struct{}, contextPropagators []ContextPropagator, interceptors []WorkerInterceptor, client *WorkflowClient) (p2.Context, error)
func WithCancel(parent Context) (ctx Context, cancel CancelFunc)
func WithChildWorkflowOptions(ctx Context, cwo ChildWorkflowOptions) Context
func WithContext(ctx p2.Context, dc p10.DataConverter) p10.DataConverter
func WithDataConverter(ctx Context, dc p10.DataConverter) Context
func WithHeartbeatTimeout(ctx Context, d p3.Duration) Context
func WithLocalActivityOptions(ctx Context, options LocalActivityOptions) Context
func WithLocalActivityTask(ctx p2.Context, task *localActivityTask, logger p4.Logger, metricsHandler p5.Handler, dataConverter p10.DataConverter, interceptors []WorkerInterceptor, client *WorkflowClient, workerStopChannel <-chan struct{}) (p2.Context, error)
func WithPriority(ctx Context, priority Priority) Context
func WithRetryPolicy(ctx Context, retryPolicy RetryPolicy) Context
func WithScheduleToCloseTimeout(ctx Context, d p3.Duration) Context
func WithScheduleToStartTimeout(ctx Context, d p3.Duration) Context
func WithStartToCloseTimeout(ctx Context, d p3.Duration) Context

type WithStartWorkflowOperation interface {
	Get(ctx p2.Context) (WorkflowRun, error)
}

func WithTaskQueue(ctx Context, name string) Context
func WithTypedSearchAttributes(ctx Context, searchAttributes SearchAttributes) Context
func WithValue(parent Context, key interface{}, val interface{}) Context
func WithWaitForCancellation(ctx Context, wait bool) Context
func WithWorkflowContext(ctx Context, dc p10.DataConverter) p10.DataConverter
func WithWorkflowID(ctx Context, workflowID string) Context
func WithWorkflowNamespace(ctx Context, name string) Context
func WithWorkflowPriority(ctx Context, priority Priority) Context
func WithWorkflowRunTimeout(ctx Context, d p3.Duration) Context
func WithWorkflowTaskQueue(ctx Context, name string) Context
func WithWorkflowTaskTimeout(ctx Context, d p3.Duration) Context
func WithWorkflowVersioningIntent(ctx Context, intent VersioningIntent) Context

type WorkerBuildIDVersionSets struct{ Sets []*CompatibleVersionSet }

func (*WorkerBuildIDVersionSets) Default() string

type WorkerCache struct{ sharedCache *sharedWorkerCache }

func (*WorkerCache) getWorkflowCache() p24.Cache
func (*WorkerCache) close(lock *p8.Mutex)
func (*WorkerCache) getWorkflowContext(runID string) *workflowExecutionContextImpl
func (*WorkerCache) putWorkflowContext(runID string, wec *workflowExecutionContextImpl) (*workflowExecutionContextImpl, error)
func (*WorkerCache) removeWorkflowContext(runID string)
func (*WorkerCache) MaxWorkflowCacheSize() int

type WorkerDeploymentClient interface {
	Delete(ctx p2.Context, options WorkerDeploymentDeleteOptions) (WorkerDeploymentDeleteResponse, error)
	GetHandle(name string) WorkerDeploymentHandle
	List(ctx p2.Context, options WorkerDeploymentListOptions) (WorkerDeploymentListIterator, error)
}
type WorkerDeploymentDeleteOptions struct {
	Name     string
	Identity string
}
type WorkerDeploymentDeleteResponse struct{}
type WorkerDeploymentDeleteVersionOptions struct {
	BuildID      string
	SkipDrainage bool
	Identity     string
}
type WorkerDeploymentDeleteVersionResponse struct{}
type WorkerDeploymentDescribeOptions struct{}
type WorkerDeploymentDescribeResponse struct {
	ConflictToken []byte
	Info          WorkerDeploymentInfo
}
type WorkerDeploymentDescribeVersionOptions struct{ BuildID string }
type WorkerDeploymentHandle interface {
	DeleteVersion(ctx p2.Context, options WorkerDeploymentDeleteVersionOptions) (WorkerDeploymentDeleteVersionResponse, error)
	Describe(ctx p2.Context, options WorkerDeploymentDescribeOptions) (WorkerDeploymentDescribeResponse, error)
	DescribeVersion(ctx p2.Context, options WorkerDeploymentDescribeVersionOptions) (WorkerDeploymentVersionDescription, error)
	SetCurrentVersion(ctx p2.Context, options WorkerDeploymentSetCurrentVersionOptions) (WorkerDeploymentSetCurrentVersionResponse, error)
	SetManagerIdentity(ctx p2.Context, options WorkerDeploymentSetManagerIdentityOptions) (WorkerDeploymentSetManagerIdentityResponse, error)
	SetRampingVersion(ctx p2.Context, options WorkerDeploymentSetRampingVersionOptions) (WorkerDeploymentSetRampingVersionResponse, error)
	UpdateVersionMetadata(ctx p2.Context, options WorkerDeploymentUpdateVersionMetadataOptions) (WorkerDeploymentUpdateVersionMetadataResponse, error)
}
type WorkerDeploymentInfo struct {
	Name                 string
	CreateTime           p3.Time
	VersionSummaries     []WorkerDeploymentVersionSummary
	RoutingConfig        WorkerDeploymentRoutingConfig
	LastModifierIdentity string
	ManagerIdentity      string
}
type WorkerDeploymentListEntry struct {
	Name          string
	CreateTime    p3.Time
	RoutingConfig WorkerDeploymentRoutingConfig
}
type WorkerDeploymentListIterator interface {
	HasNext() bool
	Next() (*WorkerDeploymentListEntry, error)
}
type WorkerDeploymentListOptions struct{ PageSize int }
type WorkerDeploymentMetadataUpdate struct {
	UpsertEntries map[string]interface{}
	RemoveEntries []string
}
type WorkerDeploymentOptions struct {
	UseVersioning             bool
	Version                   WorkerDeploymentVersion
	DefaultVersioningBehavior VersioningBehavior
}
type WorkerDeploymentPollerOptions struct {
	DeploymentName       string
	BuildID              string
	WorkerVersioningMode WorkerVersioningMode
}
type WorkerDeploymentRoutingConfig struct {
	CurrentVersion                      *WorkerDeploymentVersion
	RampingVersion                      *WorkerDeploymentVersion
	RampingVersionPercentage            float32
	CurrentVersionChangedTime           p3.Time
	RampingVersionChangedTime           p3.Time
	RampingVersionPercentageChangedTime p3.Time
}
type WorkerDeploymentSetCurrentVersionOptions struct {
	BuildID                 string
	ConflictToken           []byte
	Identity                string
	IgnoreMissingTaskQueues bool
	AllowNoPollers          bool
}
type WorkerDeploymentSetCurrentVersionResponse struct {
	ConflictToken   []byte
	PreviousVersion *WorkerDeploymentVersion
}
type WorkerDeploymentSetManagerIdentityOptions struct {
	ManagerIdentity string
	Self            bool
	ConflictToken   []byte
	Identity        string
}
type WorkerDeploymentSetManagerIdentityResponse struct {
	ConflictToken           []byte
	PreviousManagerIdentity string
}
type WorkerDeploymentSetRampingVersionOptions struct {
	BuildID                 string
	Percentage              float32
	ConflictToken           []byte
	Identity                string
	IgnoreMissingTaskQueues bool
	AllowNoPollers          bool
}
type WorkerDeploymentSetRampingVersionResponse struct {
	ConflictToken      []byte
	PreviousVersion    *WorkerDeploymentVersion
	PreviousPercentage float32
}
type WorkerDeploymentTaskQueueInfo struct {
	Name string
	Type TaskQueueType
}

const WorkerDeploymentUnversioned = "__unversioned__"

type WorkerDeploymentUpdateVersionMetadataOptions struct {
	Version        WorkerDeploymentVersion
	MetadataUpdate WorkerDeploymentMetadataUpdate
}
type WorkerDeploymentUpdateVersionMetadataResponse struct{ Metadata map[string]*p0.Payload }
type WorkerDeploymentVersion struct {
	DeploymentName string
	BuildID        string
}

func (*WorkerDeploymentVersion) toProto() *p25.WorkerDeploymentVersion
func (*WorkerDeploymentVersion) toCanonicalString() string

type WorkerDeploymentVersionDescription struct{ Info WorkerDeploymentVersionInfo }
type WorkerDeploymentVersionDrainageInfo struct {
	DrainageStatus  WorkerDeploymentVersionDrainageStatus
	LastChangedTime p3.Time
	LastCheckedTime p3.Time
}
type WorkerDeploymentVersionDrainageStatus int

const WorkerDeploymentVersionDrainageStatusDrained = 2
const WorkerDeploymentVersionDrainageStatusDraining = 1
const WorkerDeploymentVersionDrainageStatusUnspecified = 0

type WorkerDeploymentVersionInfo struct {
	Version            WorkerDeploymentVersion
	CreateTime         p3.Time
	RoutingChangedTime p3.Time
	CurrentSinceTime   p3.Time
	RampingSinceTime   p3.Time
	RampPercentage     float32
	TaskQueuesInfos    []WorkerDeploymentTaskQueueInfo
	DrainageInfo       *WorkerDeploymentVersionDrainageInfo
	Metadata           map[string]*p0.Payload
}

const WorkerDeploymentVersionSeparator = "."

type WorkerDeploymentVersionSummary struct {
	Version        WorkerDeploymentVersion
	CreateTime     p3.Time
	DrainageStatus WorkerDeploymentVersionDrainageStatus
}
type WorkerInterceptor interface {
	InterceptActivity(ctx p2.Context, next ActivityInboundInterceptor) ActivityInboundInterceptor
	InterceptNexusOperation(ctx p2.Context, next NexusOperationInboundInterceptor) NexusOperationInboundInterceptor
	InterceptWorkflow(ctx Context, next WorkflowInboundInterceptor) WorkflowInboundInterceptor
	mustEmbedWorkerInterceptorBase()
}
type WorkerInterceptorBase struct{}

func (*WorkerInterceptorBase) InterceptActivity(ctx p2.Context, next ActivityInboundInterceptor) ActivityInboundInterceptor
func (*WorkerInterceptorBase) InterceptWorkflow(ctx Context, next WorkflowInboundInterceptor) WorkflowInboundInterceptor
func (*WorkerInterceptorBase) InterceptNexusOperation(ctx p2.Context, next NexusOperationInboundInterceptor) NexusOperationInboundInterceptor
func (*WorkerInterceptorBase) mustEmbedWorkerInterceptorBase()

type WorkerOptions struct {
	MaxConcurrentActivityExecutionSize      int
	WorkerActivitiesPerSecond               float64
	MaxConcurrentLocalActivityExecutionSize int
	WorkerLocalActivitiesPerSecond          float64
	TaskQueueActivitiesPerSecond            float64
	MaxConcurrentActivityTaskPollers        int
	MaxConcurrentWorkflowTaskExecutionSize  int
	MaxConcurrentWorkflowTaskPollers        int
	MaxConcurrentNexusTaskExecutionSize     int
	MaxConcurrentNexusTaskPollers           int
	EnableLoggingInReplay                   bool
	StickyScheduleToStartTimeout            p3.Duration
	BackgroundActivityContext               p2.Context
	WorkflowPanicPolicy                     WorkflowPanicPolicy
	WorkerStopTimeout                       p3.Duration
	EnableSessionWorker                     bool
	MaxConcurrentSessionExecutionSize       int
	DisableWorkflowWorker                   bool
	LocalActivityWorkerOnly                 bool
	Identity                                string
	DeadlockDetectionTimeout                p3.Duration
	MaxHeartbeatThrottleInterval            p3.Duration
	DefaultHeartbeatThrottleInterval        p3.Duration
	Interceptors                            []WorkerInterceptor
	OnFatalError                            func(error)
	DisableEagerActivities                  bool
	MaxConcurrentEagerActivityExecutionSize int
	DisableRegistrationAliasing             bool
	BuildID                                 string
	UseBuildIDForVersioning                 bool
	DeploymentOptions                       WorkerDeploymentOptions
	Tuner                                   WorkerTuner
	WorkflowTaskPollerBehavior              PollerBehavior
	ActivityTaskPollerBehavior              PollerBehavior
	NexusTaskPollerBehavior                 PollerBehavior
	Plugins                                 []WorkerPlugin
}
type WorkerPlugin interface {
	ConfigureWorker(p2.Context, WorkerPluginConfigureWorkerOptions) error
	ConfigureWorkflowReplayer(p2.Context, WorkerPluginConfigureWorkflowReplayerOptions) error
	Name() string
	ReplayWorkflow(ctx p2.Context, options WorkerPluginReplayWorkflowOptions, next func(p2.Context, WorkerPluginReplayWorkflowOptions) error) error
	StartWorker(ctx p2.Context, options WorkerPluginStartWorkerOptions, next func(p2.Context, WorkerPluginStartWorkerOptions) error) error
	StopWorker(ctx p2.Context, options WorkerPluginStopWorkerOptions, next func(p2.Context, WorkerPluginStopWorkerOptions))
	mustEmbedWorkerPluginBase()
}
type WorkerPluginBase struct{}

func (WorkerPluginBase) ConfigureWorker(p2.Context, WorkerPluginConfigureWorkerOptions) error
func (WorkerPluginBase) StartWorker(ctx p2.Context, options WorkerPluginStartWorkerOptions, next func(p2.Context, WorkerPluginStartWorkerOptions) error) error
func (WorkerPluginBase) StopWorker(ctx p2.Context, options WorkerPluginStopWorkerOptions, next func(p2.Context, WorkerPluginStopWorkerOptions))
func (WorkerPluginBase) ConfigureWorkflowReplayer(p2.Context, WorkerPluginConfigureWorkflowReplayerOptions) error
func (WorkerPluginBase) ReplayWorkflow(ctx p2.Context, options WorkerPluginReplayWorkflowOptions, next func(p2.Context, WorkerPluginReplayWorkflowOptions) error) error
func (WorkerPluginBase) mustEmbedWorkerPluginBase()

type WorkerPluginConfigureWorkerOptions struct {
	WorkerInstanceKey     string
	TaskQueue             string
	WorkerOptions         *WorkerOptions
	WorkerRegistryOptions *WorkerPluginConfigureWorkerRegistryOptions
}
type WorkerPluginConfigureWorkerRegistryOptions struct {
	OnRegisterWorkflow        func(any, RegisterWorkflowOptions)
	OnRegisterDynamicWorkflow func(any, DynamicRegisterWorkflowOptions)
	OnRegisterActivity        func(any, RegisterActivityOptions)
	OnRegisterDynamicActivity func(any, DynamicRegisterActivityOptions)
	OnRegisterNexusService    func(*p9.Service)
}
type WorkerPluginConfigureWorkflowReplayerOptions struct {
	WorkflowReplayerInstanceKey     string
	WorkflowReplayerOptions         *WorkflowReplayerOptions
	WorkflowReplayerRegistryOptions *WorkerPluginConfigureWorkflowReplayerRegistryOptions
}
type WorkerPluginConfigureWorkflowReplayerRegistryOptions struct {
	OnRegisterWorkflow        func(any, RegisterWorkflowOptions)
	OnRegisterDynamicWorkflow func(any, DynamicRegisterWorkflowOptions)
}
type WorkerPluginReplayWorkflowOptions struct {
	WorkflowReplayerInstanceKey string
	WorkflowReplayRegistry      interface {
		RegisterDynamicWorkflow(any, DynamicRegisterWorkflowOptions)
		RegisterWorkflowWithOptions(any, RegisterWorkflowOptions)
	}
	History               *p18.History
	Logger                p4.Logger
	WorkflowServiceClient p6.WorkflowServiceClient
	Namespace             string
	OriginalExecution     WorkflowExecution
}
type WorkerPluginStartWorkerOptions struct {
	WorkerInstanceKey string
	WorkerRegistry    interface {
		RegisterActivityWithOptions(any, RegisterActivityOptions)
		RegisterDynamicActivity(any, DynamicRegisterActivityOptions)
		RegisterDynamicWorkflow(any, DynamicRegisterWorkflowOptions)
		RegisterNexusService(*p9.Service)
		RegisterWorkflowWithOptions(any, RegisterWorkflowOptions)
	}
}
type WorkerPluginStopWorkerOptions struct{ WorkerInstanceKey string }
type WorkerTaskReachability struct {
	BuildIDReachability map[string]*BuildIDReachability
}
type WorkerTuner interface {
	GetActivityTaskSlotSupplier() SlotSupplier
	GetLocalActivitySlotSupplier() SlotSupplier
	GetNexusSlotSupplier() SlotSupplier
	GetSessionActivitySlotSupplier() SlotSupplier
	GetWorkflowTaskSlotSupplier() SlotSupplier
}
type WorkerVersionCapabilities struct {
	BuildID              string
	UseVersioning        bool
	DeploymentSeriesName string
}
type WorkerVersioningMode int

const WorkerVersioningModeUnspecified = 0
const WorkerVersioningModeUnversioned = 1
const WorkerVersioningModeVersioned = 2

type WorkerVersioningRules struct {
	AssignmentRules []*VersioningAssignmentRuleWithTimestamp
	RedirectRules   []*VersioningRedirectRuleWithTimestamp
	ConflictToken   VersioningConflictToken
}
type WorkflowClient struct {
	workflowService          p6.WorkflowServiceClient
	conn                     *p14.ClientConn
	namespace                string
	registry                 *registry
	logger                   p4.Logger
	metricsHandler           p5.Handler
	identity                 string
	dataConverter            p10.DataConverter
	failureConverter         p10.FailureConverter
	contextPropagators       []ContextPropagator
	workerPlugins            []WorkerPlugin
	workerInterceptors       []WorkerInterceptor
	interceptor              ClientOutboundInterceptor
	excludeInternalFromRetry *p7.Bool
	capabilities             *p6.GetSystemInfoResponse_Capabilities
	capabilitiesLock         p8.RWMutex
	eagerDispatcher          *eagerWorkflowDispatcher
	getSystemInfoTimeout     p3.Duration
	unclosedClients          *int32
}

func (*WorkflowClient) ExecuteWorkflow(ctx p2.Context, options StartWorkflowOptions, workflow interface{}, args ...interface{}) (WorkflowRun, error)
func (*WorkflowClient) GetWorkflow(ctx p2.Context, workflowID string, runID string) WorkflowRun
func (*WorkflowClient) SignalWorkflow(ctx p2.Context, workflowID string, runID string, signalName string, arg interface{}) error
func (*WorkflowClient) SignalWithStartWorkflow(ctx p2.Context, workflowID string, signalName string, signalArg interface{}, options StartWorkflowOptions, workflowFunc interface{}, workflowArgs ...interface{}) (WorkflowRun, error)
func (*WorkflowClient) NewWithStartWorkflowOperation(options StartWorkflowOptions, workflow interface{}, args ...interface{}) WithStartWorkflowOperation
func (*WorkflowClient) CancelWorkflow(ctx p2.Context, workflowID string, runID string) error
func (*WorkflowClient) TerminateWorkflow(ctx p2.Context, workflowID string, runID string, reason string, details ...interface{}) error
func (*WorkflowClient) GetWorkflowHistory(ctx p2.Context, workflowID string, runID string, isLongPoll bool, filterType p1.HistoryEventFilterType) HistoryEventIterator
func (*WorkflowClient) getWorkflowHistory(ctx p2.Context, workflowID string, runID string, isLongPoll bool, filterType p1.HistoryEventFilterType, rpcMetricsHandler p5.Handler) HistoryEventIterator
func (*WorkflowClient) getWorkflowExecutionHistory(ctx p2.Context, rpcMetricsHandler p5.Handler, isLongPoll bool, request *p6.GetWorkflowExecutionHistoryRequest, filterType p1.HistoryEventFilterType) (*p6.GetWorkflowExecutionHistoryResponse, error)
func (*WorkflowClient) CompleteActivity(ctx p2.Context, taskToken []byte, result interface{}, err error) error
func (*WorkflowClient) CompleteActivityByID(ctx p2.Context, namespace string, workflowID string, runID string, activityID string, result interface{}, err error) error
func (*WorkflowClient) RecordActivityHeartbeat(ctx p2.Context, taskToken []byte, details ...interface{}) error
func (*WorkflowClient) RecordActivityHeartbeatByID(ctx p2.Context, namespace string, workflowID string, runID string, activityID string, details ...interface{}) error
func (*WorkflowClient) ListClosedWorkflow(ctx p2.Context, request *p6.ListClosedWorkflowExecutionsRequest) (*p6.ListClosedWorkflowExecutionsResponse, error)
func (*WorkflowClient) ListOpenWorkflow(ctx p2.Context, request *p6.ListOpenWorkflowExecutionsRequest) (*p6.ListOpenWorkflowExecutionsResponse, error)
func (*WorkflowClient) ListWorkflow(ctx p2.Context, request *p6.ListWorkflowExecutionsRequest) (*p6.ListWorkflowExecutionsResponse, error)
func (*WorkflowClient) ListArchivedWorkflow(ctx p2.Context, request *p6.ListArchivedWorkflowExecutionsRequest) (*p6.ListArchivedWorkflowExecutionsResponse, error)
func (*WorkflowClient) ScanWorkflow(ctx p2.Context, request *p6.ScanWorkflowExecutionsRequest) (*p6.ScanWorkflowExecutionsResponse, error)
func (*WorkflowClient) CountWorkflow(ctx p2.Context, request *p6.CountWorkflowExecutionsRequest) (*p6.CountWorkflowExecutionsResponse, error)
func (*WorkflowClient) GetSearchAttributes(ctx p2.Context) (*p6.GetSearchAttributesResponse, error)
func (*WorkflowClient) DescribeWorkflowExecution(ctx p2.Context, workflowID string, runID string) (*p6.DescribeWorkflowExecutionResponse, error)
func (*WorkflowClient) DescribeWorkflow(ctx p2.Context, workflowID string, runID string) (*WorkflowExecutionDescription, error)
func (*WorkflowClient) QueryWorkflow(ctx p2.Context, workflowID string, runID string, queryType string, args ...interface{}) (p10.EncodedValue, error)
func (*WorkflowClient) QueryWorkflowWithOptions(ctx p2.Context, request *QueryWorkflowWithOptionsRequest) (*QueryWorkflowWithOptionsResponse, error)
func (*WorkflowClient) DescribeTaskQueue(ctx p2.Context, taskQueue string, taskQueueType p1.TaskQueueType) (*p6.DescribeTaskQueueResponse, error)
func (*WorkflowClient) ResetWorkflowExecution(ctx p2.Context, request *p6.ResetWorkflowExecutionRequest) (*p6.ResetWorkflowExecutionResponse, error)
func (*WorkflowClient) UpdateWorkerBuildIdCompatibility(ctx p2.Context, options *UpdateWorkerBuildIdCompatibilityOptions) error
func (*WorkflowClient) GetWorkerBuildIdCompatibility(ctx p2.Context, options *GetWorkerBuildIdCompatibilityOptions) (*WorkerBuildIDVersionSets, error)
func (*WorkflowClient) GetWorkerTaskReachability(ctx p2.Context, options *GetWorkerTaskReachabilityOptions) (*WorkerTaskReachability, error)
func (*WorkflowClient) UpdateWorkflowExecutionOptions(ctx p2.Context, request UpdateWorkflowExecutionOptionsRequest) (WorkflowExecutionOptions, error)
func (*WorkflowClient) DescribeTaskQueueEnhanced(ctx p2.Context, options DescribeTaskQueueEnhancedOptions) (TaskQueueDescription, error)
func (*WorkflowClient) UpdateWorkerVersioningRules(ctx p2.Context, options UpdateWorkerVersioningRulesOptions) (*WorkerVersioningRules, error)
func (*WorkflowClient) GetWorkerVersioningRules(ctx p2.Context, options GetWorkerVersioningOptions) (*WorkerVersioningRules, error)
func (*WorkflowClient) GetWorkflowUpdateHandle(ref GetWorkflowUpdateHandleOptions) WorkflowUpdateHandle
func (*WorkflowClient) PollWorkflowUpdate(ctx p2.Context, ref *p12.UpdateRef) (*ClientPollWorkflowUpdateOutput, error)
func (*WorkflowClient) UpdateWorkflow(ctx p2.Context, options UpdateWorkflowOptions) (WorkflowUpdateHandle, error)
func (*WorkflowClient) UpdateWithStartWorkflow(ctx p2.Context, options UpdateWithStartWorkflowOptions) (WorkflowUpdateHandle, error)
func (*WorkflowClient) CheckHealth(ctx p2.Context, request *CheckHealthRequest) (*CheckHealthResponse, error)
func (*WorkflowClient) WorkflowService() p6.WorkflowServiceClient
func (*WorkflowClient) OperatorService() p11.OperatorServiceClient
func (*WorkflowClient) loadCapabilities(ctx p2.Context) (*p6.GetSystemInfoResponse_Capabilities, error)
func (*WorkflowClient) ensureInitialized(ctx p2.Context) error
func (*WorkflowClient) ScheduleClient() ScheduleClient
func (*WorkflowClient) DeploymentClient() DeploymentClient
func (*WorkflowClient) WorkerDeploymentClient() WorkerDeploymentClient
func (*WorkflowClient) Close()

type WorkflowContextManager interface {
	GetOrCreateWorkflowContext(task *p6.PollWorkflowTaskQueueResponse, historyIterator HistoryIterator) (*workflowExecutionContextImpl, error)
}
type WorkflowDefinition interface {
	Close()
	Execute(env WorkflowEnvironment, header *p0.Header, input *p0.Payloads)
	OnWorkflowTaskStarted(deadlockDetectionTimeout p3.Duration)
	StackTrace() string
}
type WorkflowDefinitionFactory interface{ NewWorkflowDefinition() WorkflowDefinition }
type WorkflowEnvironment interface {
	AddSession(sessionInfo *SessionInfo)
	Complete(result *p0.Payloads, err error)
	DrainUnhandledUpdates() bool
	ExecuteChildWorkflow(params ExecuteWorkflowParams, callback ResultHandler, startedHandler func(r WorkflowExecution, e error))
	ExecuteNexusOperation(params executeNexusOperationParams, callback func(*p0.Payload, error), startedHandler func(token string, e error)) int64
	GetContextPropagators() []ContextPropagator
	GetDataConverter() p10.DataConverter
	GetFailureConverter() p10.FailureConverter
	GetFlag(flag sdkFlag) bool
	GetLogger() p4.Logger
	GetMetricsHandler() p5.Handler
	GetRegistry() *registry
	GetVersion(changeID string, minSupported Version, maxSupported Version) Version
	HandleQueuedUpdates(name string)
	IsReplaying() bool
	MutableSideEffect(id string, f func() interface{}, equals func(a interface{}, b interface{}) bool, summary string) p10.EncodedValue
	QueueUpdate(name string, f func())
	RegisterCancelHandler(handler func())
	RegisterQueryHandler(handler func(queryType string, queryArgs *p0.Payloads, header *p0.Header) (*p0.Payloads, error))
	RegisterSignalHandler(handler func(name string, input *p0.Payloads, header *p0.Header) error)
	RegisterUpdateHandler(handler func(string, string, *p0.Payloads, *p0.Header, UpdateCallbacks))
	RemoveSession(sessionID string)
	RequestCancelChildWorkflow(namespace string, workflowID string)
	RequestCancelExternalWorkflow(namespace string, workflowID string, runID string, callback ResultHandler)
	RequestCancelNexusOperation(seq int64)
	SideEffect(f func() (*p0.Payloads, error), callback ResultHandler, summary string)
	SignalExternalWorkflow(namespace string, workflowID string, runID string, signalName string, input *p0.Payloads, arg interface{}, header *p0.Header, childWorkflowOnly bool, callback ResultHandler)
	TryUse(flag sdkFlag) bool
	TypedSearchAttributes() SearchAttributes
	UpsertMemo(memoMap map[string]interface{}) error
	UpsertSearchAttributes(attributes map[string]interface{}) error
	UpsertTypedSearchAttributes(attributes SearchAttributes) error
	WorkflowInfo() *WorkflowInfo
	AsyncActivityClient
	LocalActivityClient
	WorkflowTimerClient
}
type WorkflowExecution struct {
	ID    string
	RunID string
}
type WorkflowExecutionContext interface {
	CompleteWorkflowTask(workflowTask *workflowTask, waitLocalActivity bool) workflowTaskCompletion
	GetCurrentWorkflowTask() *p6.PollWorkflowTaskQueueResponse
	GetWorkflowTaskTimeout() p3.Duration
	IsDestroyed() bool
	Lock()
	ProcessLocalActivityResult(workflowTask *workflowTask, lar *localActivityResult) (*workflowTaskCompletion, error)
	ProcessWorkflowTask(workflowTask *workflowTask) (taskCompletion *workflowTaskCompletion, err error)
	StackTrace() string
	Unlock(err error)
}
type WorkflowExecutionDescription struct {
	WorkflowExecutionMetadata
	dc                   p10.DataConverter
	staticSummaryPayload *p0.Payload
	staticDetailsPayload *p0.Payload
}

func (*WorkflowExecutionDescription) GetStaticSummary() (string, error)
func (*WorkflowExecutionDescription) GetStaticDetails() (string, error)

type WorkflowExecutionError struct {
	workflowID   string
	runID        string
	workflowType string
	cause        error
}

func (*WorkflowExecutionError) Error() string
func (*WorkflowExecutionError) Unwrap() error

type WorkflowExecutionMetadata struct {
	WorkflowExecution       WorkflowExecution
	WorkflowType            WorkflowType
	TaskQueueName           string
	Status                  p1.WorkflowExecutionStatus
	Memo                    *p0.Memo
	TypedSearchAttributes   SearchAttributes
	ParentWorkflowExecution *WorkflowExecution
	RootWorkflowExecution   *WorkflowExecution
	WorkflowStartTime       p3.Time
	WorkflowCloseTime       *p3.Time
	ExecutionTime           *p3.Time
	HistoryLength           int
}
type WorkflowExecutionOptions struct{ VersioningOverride VersioningOverride }
type WorkflowExecutionOptionsChanges struct{ VersioningOverride *VersioningOverrideChange }

func WorkflowHeader(ctx Context) map[string]*p0.Payload

type WorkflowInboundInterceptor interface {
	ExecuteUpdate(ctx Context, in *UpdateInput) (interface{}, error)
	ExecuteWorkflow(ctx Context, in *ExecuteWorkflowInput) (interface{}, error)
	HandleQuery(ctx Context, in *HandleQueryInput) (interface{}, error)
	HandleSignal(ctx Context, in *HandleSignalInput) error
	Init(outbound WorkflowOutboundInterceptor) error
	ValidateUpdate(ctx Context, in *UpdateInput) error
	mustEmbedWorkflowInboundInterceptorBase()
}
type WorkflowInboundInterceptorBase struct{ Next WorkflowInboundInterceptor }

func (*WorkflowInboundInterceptorBase) Init(outbound WorkflowOutboundInterceptor) error
func (*WorkflowInboundInterceptorBase) ExecuteWorkflow(ctx Context, in *ExecuteWorkflowInput) (interface{}, error)
func (*WorkflowInboundInterceptorBase) HandleSignal(ctx Context, in *HandleSignalInput) error
func (*WorkflowInboundInterceptorBase) ExecuteUpdate(ctx Context, in *UpdateInput) (interface{}, error)
func (*WorkflowInboundInterceptorBase) ValidateUpdate(ctx Context, in *UpdateInput) error
func (*WorkflowInboundInterceptorBase) HandleQuery(ctx Context, in *HandleQueryInput) (interface{}, error)
func (*WorkflowInboundInterceptorBase) mustEmbedWorkflowInboundInterceptorBase()

type WorkflowInfo struct {
	WorkflowExecution        WorkflowExecution
	OriginalRunID            string
	FirstRunID               string
	WorkflowType             WorkflowType
	TaskQueueName            string
	WorkflowExecutionTimeout p3.Duration
	WorkflowRunTimeout       p3.Duration
	WorkflowTaskTimeout      p3.Duration
	Namespace                string
	Attempt                  int32
	WorkflowStartTime        p3.Time
	lastCompletionResult     *p0.Payloads
	lastFailure              *p15.Failure
	CronSchedule             string
	ContinuedExecutionRunID  string
	ParentWorkflowNamespace  string
	ParentWorkflowExecution  *WorkflowExecution
	RootWorkflowExecution    *WorkflowExecution
	Memo                     *p0.Memo
	SearchAttributes         *p0.SearchAttributes
	RetryPolicy              *RetryPolicy
	Priority                 Priority
	BinaryChecksum           string
	currentTaskBuildID       string
	continueAsNewSuggested   bool
	currentHistorySize       int
	currentHistoryLength     int
	currentRunID             string
}

func (*WorkflowInfo) GetBinaryChecksum() string
func (*WorkflowInfo) GetCurrentBuildID() string
func (*WorkflowInfo) GetCurrentHistoryLength() int
func (*WorkflowInfo) GetCurrentHistorySize() int
func (*WorkflowInfo) GetContinueAsNewSuggested() bool

type WorkflowOptions struct {
	TaskQueueName            string
	WorkflowExecutionTimeout p3.Duration
	WorkflowRunTimeout       p3.Duration
	WorkflowTaskTimeout      p3.Duration
	Namespace                string
	WorkflowID               string
	WaitForCancellation      bool
	WorkflowIDReusePolicy    p1.WorkflowIdReusePolicy
	WorkflowIDConflictPolicy p1.WorkflowIdConflictPolicy
	OnConflictOptions        *OnConflictOptions
	DataConverter            p10.DataConverter
	RetryPolicy              *p0.RetryPolicy
	Priority                 *p0.Priority
	CronSchedule             string
	ContextPropagators       []ContextPropagator
	Memo                     map[string]interface{}
	SearchAttributes         map[string]interface{}
	TypedSearchAttributes    SearchAttributes
	ParentClosePolicy        p1.ParentClosePolicy
	StaticSummary            string
	StaticDetails            string
	signalChannels           map[string]Channel
	requestedSignalChannels  map[string]*requestedSignalChannel
	queryHandlers            map[string]*queryHandler
	updateHandlers           map[string]*updateHandler
	runningUpdatesHandles    map[string]UpdateInfo
	VersioningIntent         VersioningIntent
	currentDetails           string
}

func (*WorkflowOptions) getSignalChannel(ctx Context, signalName string) ReceiveChannel
func (*WorkflowOptions) getUnhandledSignalNames() []string
func (*WorkflowOptions) getRunningUpdateHandles() map[string]UpdateInfo

type WorkflowOutboundInterceptor interface {
	Await(ctx Context, condition func() bool) error
	AwaitWithOptions(ctx Context, options AwaitOptions, condition func() bool) (bool, error)
	AwaitWithTimeout(ctx Context, timeout p3.Duration, condition func() bool) (bool, error)
	ExecuteActivity(ctx Context, activityType string, args ...interface{}) Future
	ExecuteChildWorkflow(ctx Context, childWorkflowType string, args ...interface{}) ChildWorkflowFuture
	ExecuteLocalActivity(ctx Context, activityType string, args ...interface{}) Future
	ExecuteNexusOperation(ctx Context, input ExecuteNexusOperationInput) NexusOperationFuture
	GetCurrentUpdateInfo(ctx Context) *UpdateInfo
	GetInfo(ctx Context) *WorkflowInfo
	GetLastCompletionResult(ctx Context, d ...interface{}) error
	GetLastError(ctx Context) error
	GetLogger(ctx Context) p4.Logger
	GetMetricsHandler(ctx Context) p5.Handler
	GetSignalChannel(ctx Context, signalName string) ReceiveChannel
	GetSignalChannelWithOptions(ctx Context, signalName string, options SignalChannelOptions) ReceiveChannel
	GetTypedSearchAttributes(ctx Context) SearchAttributes
	GetVersion(ctx Context, changeID string, minSupported Version, maxSupported Version) Version
	Go(ctx Context, name string, f func(ctx Context)) Context
	HasLastCompletionResult(ctx Context) bool
	IsReplaying(ctx Context) bool
	MutableSideEffect(ctx Context, id string, f func(ctx Context) interface{}, equals func(a interface{}, b interface{}) bool) p10.EncodedValue
	MutableSideEffectWithOptions(ctx Context, id string, options MutableSideEffectOptions, f func(ctx Context) interface{}, equals func(a interface{}, b interface{}) bool) p10.EncodedValue
	NewContinueAsNewError(ctx Context, wfn interface{}, args ...interface{}) error
	NewTimer(ctx Context, d p3.Duration) Future
	NewTimerWithOptions(ctx Context, d p3.Duration, options TimerOptions) Future
	Now(ctx Context) p3.Time
	RequestCancelExternalWorkflow(ctx Context, workflowID string, runID string) Future
	RequestCancelNexusOperation(ctx Context, input RequestCancelNexusOperationInput)
	SetQueryHandler(ctx Context, queryType string, handler interface{}) error
	SetQueryHandlerWithOptions(ctx Context, queryType string, handler interface{}, options QueryHandlerOptions) error
	SetUpdateHandler(ctx Context, updateName string, handler interface{}, opts UpdateHandlerOptions) error
	SideEffect(ctx Context, f func(ctx Context) interface{}) p10.EncodedValue
	SideEffectWithOptions(ctx Context, options SideEffectOptions, f func(ctx Context) interface{}) p10.EncodedValue
	SignalChildWorkflow(ctx Context, workflowID string, signalName string, arg interface{}) Future
	SignalExternalWorkflow(ctx Context, workflowID string, runID string, signalName string, arg interface{}) Future
	Sleep(ctx Context, d p3.Duration) (err error)
	UpsertMemo(ctx Context, memo map[string]interface{}) error
	UpsertSearchAttributes(ctx Context, attributes map[string]interface{}) error
	UpsertTypedSearchAttributes(ctx Context, attributes ...SearchAttributeUpdate) error
	mustEmbedWorkflowOutboundInterceptorBase()
}
type WorkflowOutboundInterceptorBase struct{ Next WorkflowOutboundInterceptor }

func (*WorkflowOutboundInterceptorBase) Go(ctx Context, name string, f func(ctx Context)) Context
func (*WorkflowOutboundInterceptorBase) ExecuteActivity(ctx Context, activityType string, args ...interface{}) Future
func (*WorkflowOutboundInterceptorBase) Await(ctx Context, condition func() bool) error
func (*WorkflowOutboundInterceptorBase) AwaitWithTimeout(ctx Context, timeout p3.Duration, condition func() bool) (bool, error)
func (*WorkflowOutboundInterceptorBase) AwaitWithOptions(ctx Context, options AwaitOptions, condition func() bool) (bool, error)
func (*WorkflowOutboundInterceptorBase) ExecuteLocalActivity(ctx Context, activityType string, args ...interface{}) Future
func (*WorkflowOutboundInterceptorBase) ExecuteChildWorkflow(ctx Context, childWorkflowType string, args ...interface{}) ChildWorkflowFuture
func (*WorkflowOutboundInterceptorBase) GetInfo(ctx Context) *WorkflowInfo
func (*WorkflowOutboundInterceptorBase) GetTypedSearchAttributes(ctx Context) SearchAttributes
func (*WorkflowOutboundInterceptorBase) GetCurrentUpdateInfo(ctx Context) *UpdateInfo
func (*WorkflowOutboundInterceptorBase) GetLogger(ctx Context) p4.Logger
func (*WorkflowOutboundInterceptorBase) GetMetricsHandler(ctx Context) p5.Handler
func (*WorkflowOutboundInterceptorBase) Now(ctx Context) p3.Time
func (*WorkflowOutboundInterceptorBase) NewTimer(ctx Context, d p3.Duration) Future
func (*WorkflowOutboundInterceptorBase) NewTimerWithOptions(ctx Context, d p3.Duration, options TimerOptions) Future
func (*WorkflowOutboundInterceptorBase) Sleep(ctx Context, d p3.Duration) (err error)
func (*WorkflowOutboundInterceptorBase) RequestCancelExternalWorkflow(ctx Context, workflowID string, runID string) Future
func (*WorkflowOutboundInterceptorBase) SignalExternalWorkflow(ctx Context, workflowID string, runID string, signalName string, arg interface{}) Future
func (*WorkflowOutboundInterceptorBase) SignalChildWorkflow(ctx Context, workflowID string, signalName string, arg interface{}) Future
func (*WorkflowOutboundInterceptorBase) UpsertSearchAttributes(ctx Context, attributes map[string]interface{}) error
func (*WorkflowOutboundInterceptorBase) UpsertTypedSearchAttributes(ctx Context, attributes ...SearchAttributeUpdate) error
func (*WorkflowOutboundInterceptorBase) UpsertMemo(ctx Context, memo map[string]interface{}) error
func (*WorkflowOutboundInterceptorBase) GetSignalChannel(ctx Context, signalName string) ReceiveChannel
func (*WorkflowOutboundInterceptorBase) GetSignalChannelWithOptions(ctx Context, signalName string, options SignalChannelOptions) ReceiveChannel
func (*WorkflowOutboundInterceptorBase) SideEffect(ctx Context, f func(ctx Context) interface{}) p10.EncodedValue
func (*WorkflowOutboundInterceptorBase) SideEffectWithOptions(ctx Context, options SideEffectOptions, f func(ctx Context) interface{}) p10.EncodedValue
func (*WorkflowOutboundInterceptorBase) MutableSideEffect(ctx Context, id string, f func(ctx Context) interface{}, equals func(a interface{}, b interface{}) bool) p10.EncodedValue
func (*WorkflowOutboundInterceptorBase) MutableSideEffectWithOptions(ctx Context, id string, options MutableSideEffectOptions, f func(ctx Context) interface{}, equals func(a interface{}, b interface{}) bool) p10.EncodedValue
func (*WorkflowOutboundInterceptorBase) GetVersion(ctx Context, changeID string, minSupported Version, maxSupported Version) Version
func (*WorkflowOutboundInterceptorBase) SetQueryHandler(ctx Context, queryType string, handler interface{}) error
func (*WorkflowOutboundInterceptorBase) SetQueryHandlerWithOptions(ctx Context, queryType string, handler interface{}, options QueryHandlerOptions) error
func (*WorkflowOutboundInterceptorBase) SetUpdateHandler(ctx Context, updateName string, handler interface{}, opts UpdateHandlerOptions) error
func (*WorkflowOutboundInterceptorBase) IsReplaying(ctx Context) bool
func (*WorkflowOutboundInterceptorBase) HasLastCompletionResult(ctx Context) bool
func (*WorkflowOutboundInterceptorBase) GetLastCompletionResult(ctx Context, d ...interface{}) error
func (*WorkflowOutboundInterceptorBase) GetLastError(ctx Context) error
func (*WorkflowOutboundInterceptorBase) NewContinueAsNewError(ctx Context, wfn interface{}, args ...interface{}) error
func (*WorkflowOutboundInterceptorBase) ExecuteNexusOperation(ctx Context, input ExecuteNexusOperationInput) NexusOperationFuture
func (*WorkflowOutboundInterceptorBase) RequestCancelNexusOperation(ctx Context, input RequestCancelNexusOperationInput)
func (*WorkflowOutboundInterceptorBase) mustEmbedWorkflowOutboundInterceptorBase()

type WorkflowPanicPolicy int
type WorkflowReplayer struct {
	registry                    *registry
	dataConverter               p10.DataConverter
	failureConverter            p10.FailureConverter
	contextPropagators          []ContextPropagator
	enableLoggingInReplay       bool
	disableDeadlockDetection    bool
	mu                          p8.Mutex
	workflowExecutionResults    map[string]*p0.Payloads
	workflowReplayerInstanceKey string
	plugins                     []WorkerPlugin
	pluginRegistryOptions       *WorkerPluginConfigureWorkflowReplayerRegistryOptions
}

func (*WorkflowReplayer) RegisterWorkflow(w interface{})
func (*WorkflowReplayer) RegisterWorkflowWithOptions(w interface{}, options RegisterWorkflowOptions)
func (*WorkflowReplayer) RegisterDynamicWorkflow(w interface{}, options DynamicRegisterWorkflowOptions)
func (*WorkflowReplayer) ReplayWorkflowHistoryWithOptions(logger p4.Logger, history *p18.History, options ReplayWorkflowHistoryOptions) error
func (*WorkflowReplayer) ReplayWorkflowHistory(logger p4.Logger, history *p18.History) error
func (*WorkflowReplayer) ReplayWorkflowHistoryFromJSONFile(logger p4.Logger, jsonfileName string) error
func (*WorkflowReplayer) ReplayPartialWorkflowHistoryFromJSONFile(logger p4.Logger, jsonfileName string, lastEventID int64) error
func (*WorkflowReplayer) ReplayWorkflowExecution(ctx p2.Context, service p6.WorkflowServiceClient, logger p4.Logger, namespace string, execution WorkflowExecution) error
func (*WorkflowReplayer) GetWorkflowResult(workflowID string, valuePtr interface{}) error
func (*WorkflowReplayer) replayWorkflowHistory(logger p4.Logger, service p6.WorkflowServiceClient, namespace string, originalExecution WorkflowExecution, history *p18.History) error
func (*WorkflowReplayer) replayWorkflowHistoryRoot(logger p4.Logger, service p6.WorkflowServiceClient, namespace string, originalExecution WorkflowExecution, history *p18.History) error

type WorkflowReplayerOptions struct {
	DataConverter               p10.DataConverter
	FailureConverter            p10.FailureConverter
	ContextPropagators          []ContextPropagator
	Interceptors                []WorkerInterceptor
	DisableRegistrationAliasing bool
	EnableLoggingInReplay       bool
	DisableDeadlockDetection    bool
	Plugins                     []WorkerPlugin
}
type WorkflowRun interface {
	Get(ctx p2.Context, valuePtr interface{}) error
	GetID() string
	GetRunID() string
	GetWithOptions(ctx p2.Context, valuePtr interface{}, options WorkflowRunGetOptions) error
}
type WorkflowRunGetOptions struct{ DisableFollowingRuns bool }
type WorkflowTaskHandler interface {
	ProcessWorkflowTask(task *workflowTask, ctx *workflowExecutionContextImpl, f workflowTaskHeartbeatFunc) (taskCompletion *workflowTaskCompletion, err error)
	WorkflowContextManager
}
type WorkflowTestSuite struct {
	logger                      p4.Logger
	metricsHandler              p5.Handler
	contextPropagators          []ContextPropagator
	header                      *p0.Header
	disableRegistrationAliasing bool
}

func (*WorkflowTestSuite) NewTestWorkflowEnvironment() *TestWorkflowEnvironment
func (*WorkflowTestSuite) NewTestActivityEnvironment() *TestActivityEnvironment
func (*WorkflowTestSuite) SetLogger(logger p4.Logger)
func (*WorkflowTestSuite) GetLogger() p4.Logger
func (*WorkflowTestSuite) SetMetricsHandler(metricsHandler p5.Handler)
func (*WorkflowTestSuite) SetContextPropagators(ctxProps []ContextPropagator)
func (*WorkflowTestSuite) SetHeader(header *p0.Header)
func (*WorkflowTestSuite) SetDisableRegistrationAliasing(disableRegistrationAliasing bool)

type WorkflowTimerClient interface {
	NewTimer(d p3.Duration, options TimerOptions, callback ResultHandler) *TimerID
	Now() p3.Time
	RequestCancelTimer(timerID TimerID)
}
type WorkflowType struct{ Name string }
type WorkflowUpdateHandle interface {
	Get(ctx p2.Context, valuePtr interface{}) error
	RunID() string
	UpdateID() string
	WorkflowID() string
}
type WorkflowUpdateServiceTimeoutOrCanceledError struct{ cause error }

func (*WorkflowUpdateServiceTimeoutOrCanceledError) Error() string
func (*WorkflowUpdateServiceTimeoutOrCanceledError) Unwrap() error

type WorkflowUpdateStage int

const WorkflowUpdateStageAccepted WorkflowUpdateStage = 2
const WorkflowUpdateStageAdmitted WorkflowUpdateStage = 1
const WorkflowUpdateStageCompleted WorkflowUpdateStage = 3
const WorkflowUpdateStageUnspecified WorkflowUpdateStage = 0

type activity interface {
	ActivityType() ActivityType
	Execute(ctx p2.Context, input *p0.Payloads) (*p0.Payloads, error)
	GetFunction() interface{}
}
type activityCommandStateMachine struct {
	*commandStateMachineBase
	scheduleID    int64
	attributes    *p26.ScheduleActivityTaskCommandAttributes
	startMetadata *p27.UserMetadata
}

func (*activityCommandStateMachine) getCommand() *p26.Command
func (*activityCommandStateMachine) handleCommandSent()
func (*activityCommandStateMachine) handleCancelFailedEvent()
func (*activityCommandStateMachine) cancel()

type activityWorker struct {
	executionParameters workerExecutionParameters
	workflowService     p6.WorkflowServiceClient
	poller              taskPoller
	worker              *baseWorker
	identity            string
	stopC               chan struct{}
}

func (*activityWorker) Start() error
func (*activityWorker) Stop()

type barrier chan struct{}
type baseSearchAttributeKey struct {
	name        string
	valueType   p1.IndexedValueType
	reflectType p23.Type
}

func (baseSearchAttributeKey) GetName() string
func (baseSearchAttributeKey) GetValueType() p1.IndexedValueType
func (baseSearchAttributeKey) GetReflectType() p23.Type

type baseWorker struct {
	options                baseWorkerOptions
	isWorkerStarted        bool
	stopCh                 chan struct{}
	stopWG                 p8.WaitGroup
	pollLimiter            *p28.Limiter
	taskLimiter            *p28.Limiter
	limiterContext         p2.Context
	limiterContextCancel   func()
	retrier                *p29.ConcurrentRetrier
	logger                 p4.Logger
	metricsHandler         p5.Handler
	slotSupplier           *trackingSlotSupplier
	taskQueueCh            chan eagerOrPolledTask
	eagerTaskQueueCh       chan eagerTask
	fatalErrCb             func(error)
	sessionTokenBucket     *sessionTokenBucket
	pollerBalancer         *pollerBalancer
	lastPollTaskErrMessage string
	lastPollTaskErrStarted p3.Time
	lastPollTaskErrLock    p8.Mutex
}

func (*baseWorker) Start()
func (*baseWorker) isStop() bool
func (*baseWorker) runPoller(taskWorker scalableTaskPoller)
func (*baseWorker) tryReserveSlot() *SlotPermit
func (*baseWorker) releaseSlot(permit *SlotPermit, reason SlotReleaseReason)
func (*baseWorker) pushEagerTask(task eagerTask)
func (*baseWorker) getDeploymentOptions() WorkerDeploymentOptions
func (*baseWorker) processTaskAsync(eagerOrPolled eagerOrPolledTask)
func (*baseWorker) runTaskDispatcher()
func (*baseWorker) runEagerTaskDispatcher()
func (*baseWorker) pollTask(taskWorker scalableTaskPoller, slotPermit *SlotPermit)
func (*baseWorker) logPollTaskError(err error)
func (*baseWorker) Stop()

type baseWorkerOptions struct {
	pollerRate              int
	slotSupplier            SlotSupplier
	maxTaskPerSecond        float64
	taskPollers             []scalableTaskPoller
	taskProcessor           taskProcessor
	workerType              string
	identity                string
	buildId                 string
	deploymentOptions       WorkerDeploymentOptions
	logger                  p4.Logger
	stopTimeout             p3.Duration
	fatalErrCb              func(error)
	backgroundContextCancel p2.CancelCauseFunc
	metricsHandler          p5.Handler
	sessionTokenBucket      *sessionTokenBucket
	slotReservationData     slotReservationData
	isInternalWorker        bool
}
type cancelActivityStateMachine struct {
	*commandStateMachineBase
	attributes *p26.RequestCancelActivityTaskCommandAttributes
}

func (*cancelActivityStateMachine) getCommand() *p26.Command

type cancelExternalWorkflowCommandStateMachine struct{ *naiveCommandStateMachine }

func (*cancelExternalWorkflowCommandStateMachine) handleInitiatedEvent()
func (*cancelExternalWorkflowCommandStateMachine) handleCompletionEvent()

type cancelTimerCommandStateMachine struct {
	*commandStateMachineBase
	attributes *p26.CancelTimerCommandAttributes
}

func (*cancelTimerCommandStateMachine) getCommand() *p26.Command

type childWorkflowCommandStateMachine struct {
	*commandStateMachineBase
	attributes    *p26.StartChildWorkflowExecutionCommandAttributes
	startMetadata *p27.UserMetadata
}

func (*childWorkflowCommandStateMachine) getCommand() *p26.Command
func (*childWorkflowCommandStateMachine) handleCommandSent()
func (*childWorkflowCommandStateMachine) handleStartedEvent()
func (*childWorkflowCommandStateMachine) handleInitiatedEvent()
func (*childWorkflowCommandStateMachine) handleCancelFailedEvent()
func (*childWorkflowCommandStateMachine) cancel()
func (*childWorkflowCommandStateMachine) handleCanceledEvent()
func (*childWorkflowCommandStateMachine) handleCompletionEvent()
func (*childWorkflowCommandStateMachine) handleExternalWorkflowExecutionCancelRequested()

type commandID struct {
	commandType commandType
	id          string
}

func (commandID) String() string

type commandState int32

func (commandState) String() string

type commandStateMachine interface {
	cancel()
	getCommand() *p26.Command
	getData() interface{}
	getID() commandID
	getState() commandState
	handleCancelFailedEvent()
	handleCancelInitiatedEvent()
	handleCanceledEvent()
	handleCommandSent()
	handleCompletionEvent()
	handleInitiatedEvent()
	handleInitiationFailedEvent()
	handleStartedEvent()
	isDone() bool
	setData(data interface{})
}
type commandStateMachineBase struct {
	id      commandID
	state   commandState
	history []string
	data    interface{}
	helper  *commandsHelper
}

func (*commandStateMachineBase) getState() commandState
func (*commandStateMachineBase) getID() commandID
func (*commandStateMachineBase) isDone() bool
func (*commandStateMachineBase) setData(data interface{})
func (*commandStateMachineBase) getData() interface{}
func (*commandStateMachineBase) moveState(newState commandState, event string)
func (*commandStateMachineBase) failStateTransition(event string)
func (*commandStateMachineBase) handleCommandSent()
func (*commandStateMachineBase) cancel()
func (*commandStateMachineBase) handleInitiatedEvent()
func (*commandStateMachineBase) handleInitiationFailedEvent()
func (*commandStateMachineBase) handleStartedEvent()
func (*commandStateMachineBase) handleCompletionEvent()
func (*commandStateMachineBase) handleCancelInitiatedEvent()
func (*commandStateMachineBase) handleCancelFailedEvent()
func (*commandStateMachineBase) handleCanceledEvent()
func (*commandStateMachineBase) String() string

type commandType int32

func (commandType) String() string

type commandsHelper struct {
	nextCommandEventID                int64
	orderedCommands                   *p30.List
	commands                          map[commandID]*p30.Element
	scheduledEventIDToActivityID      map[int64]string
	scheduledEventIDToCancellationID  map[int64]string
	scheduledEventIDToSignalID        map[int64]string
	versionMarkerLookup               map[int64]versionMarker
	scheduledEventIDToNexusSeq        map[int64]int64
	nexusOperationsWithoutScheduledID *p30.List
}

func (*commandsHelper) newCommandStateMachineBase(commandType commandType, id string) *commandStateMachineBase
func (*commandsHelper) newActivityCommandStateMachine(scheduleID int64, attributes *p26.ScheduleActivityTaskCommandAttributes, startMetadata *p27.UserMetadata) *activityCommandStateMachine
func (*commandsHelper) newCancelActivityStateMachine(attributes *p26.RequestCancelActivityTaskCommandAttributes) *cancelActivityStateMachine
func (*commandsHelper) newNexusOperationStateMachine(seq int64, attributes *p26.ScheduleNexusOperationCommandAttributes, startMetadata *p27.UserMetadata) *nexusOperationStateMachine
func (*commandsHelper) newRequestCancelNexusOperationStateMachine(attributes *p26.RequestCancelNexusOperationCommandAttributes) *requestCancelNexusOperationStateMachine
func (*commandsHelper) newTimerCommandStateMachine(attributes *p26.StartTimerCommandAttributes, startMetadata *p27.UserMetadata) *timerCommandStateMachine
func (*commandsHelper) newCancelTimerCommandStateMachine(attributes *p26.CancelTimerCommandAttributes) *cancelTimerCommandStateMachine
func (*commandsHelper) newChildWorkflowCommandStateMachine(attributes *p26.StartChildWorkflowExecutionCommandAttributes, startMetadata *p27.UserMetadata) *childWorkflowCommandStateMachine
func (*commandsHelper) newNaiveCommandStateMachine(commandType commandType, id string, command *p26.Command) *naiveCommandStateMachine
func (*commandsHelper) newMarkerCommandStateMachine(id string, attributes *p26.RecordMarkerCommandAttributes, userMetadata *p27.UserMetadata) *markerCommandStateMachine
func (*commandsHelper) newCancelExternalWorkflowStateMachine(attributes *p26.RequestCancelExternalWorkflowExecutionCommandAttributes, cancellationID string) *cancelExternalWorkflowCommandStateMachine
func (*commandsHelper) newSignalExternalWorkflowStateMachine(attributes *p26.SignalExternalWorkflowExecutionCommandAttributes, signalID string) *signalExternalWorkflowCommandStateMachine
func (*commandsHelper) newUpsertSearchAttributesStateMachine(attributes *p26.UpsertWorkflowSearchAttributesCommandAttributes, upsertID string) *completeOnSendStateMachine
func (*commandsHelper) newModifyPropertiesStateMachine(attributes *p26.ModifyWorkflowPropertiesCommandAttributes, changeID string) *modifyPropertiesCommandStateMachine
func (*commandsHelper) incrementNextCommandEventID()
func (*commandsHelper) setCurrentWorkflowTaskStartedEventID(workflowTaskStartedEventID int64)
func (*commandsHelper) getNextID() int64
func (*commandsHelper) incrementNextCommandEventIDIfVersionMarker()
func (*commandsHelper) getCommand(id commandID) commandStateMachine
func (*commandsHelper) addCommand(command commandStateMachine)
func (*commandsHelper) removeCancelOfResolvedCommand(commandID commandID)
func (*commandsHelper) moveCommandToBack(command commandStateMachine)
func (*commandsHelper) scheduleActivityTask(scheduleID int64, attributes *p26.ScheduleActivityTaskCommandAttributes, metadata *p27.UserMetadata) commandStateMachine
func (*commandsHelper) requestCancelActivityTask(activityID string) commandStateMachine
func (*commandsHelper) handleActivityTaskClosed(activityID string, scheduledEventID int64) commandStateMachine
func (*commandsHelper) handleActivityTaskScheduled(activityID string, scheduledEventID int64)
func (*commandsHelper) handleActivityTaskCancelRequested(scheduledEventID int64)
func (*commandsHelper) handleActivityTaskCanceled(activityID string, scheduledEventID int64) commandStateMachine
func (*commandsHelper) getActivityAndScheduledEventIDs(event *p18.HistoryEvent) (string, int64)
func (*commandsHelper) scheduleNexusOperation(seq int64, attributes *p26.ScheduleNexusOperationCommandAttributes, startMetadata *p27.UserMetadata) *nexusOperationStateMachine
func (*commandsHelper) handleNexusOperationScheduled(event *p18.HistoryEvent)
func (*commandsHelper) handleNexusOperationStarted(scheduledEventID int64) commandStateMachine
func (*commandsHelper) handleNexusOperationCompleted(scheduledEventID int64) commandStateMachine
func (*commandsHelper) handleNexusOperationCancelRequested(scheduledEventID int64) commandStateMachine
func (*commandsHelper) handleNexusOperationCancelRequestDelivered(scheduledEventID int64) commandStateMachine
func (*commandsHelper) requestCancelNexusOperation(seq int64) commandStateMachine
func (*commandsHelper) recordVersionMarker(changeID string, version Version, dc p10.DataConverter, searchAttributeWasUpdated bool) commandStateMachine
func (*commandsHelper) handleVersionMarker(eventID int64, changeID string, searchAttrUpdated bool)
func (*commandsHelper) recordSideEffectMarker(sideEffectID int64, data *p0.Payloads, dc p10.DataConverter, userMetadata *p27.UserMetadata) commandStateMachine
func (*commandsHelper) recordLocalActivityMarker(activityID string, details map[string]*p0.Payloads, failure *p15.Failure, metadata *p27.UserMetadata) commandStateMachine
func (*commandsHelper) recordMutableSideEffectMarker(mutableSideEffectID string, callCountHint int, data *p0.Payloads, dc p10.DataConverter, userMetadata *p27.UserMetadata) commandStateMachine
func (*commandsHelper) startChildWorkflowExecution(attributes *p26.StartChildWorkflowExecutionCommandAttributes, startMetadata *p27.UserMetadata) (commandStateMachine, error)
func (*commandsHelper) handleStartChildWorkflowExecutionInitiated(workflowID string)
func (*commandsHelper) handleStartChildWorkflowExecutionFailed(workflowID string) commandStateMachine
func (*commandsHelper) requestCancelExternalWorkflowExecution(namespace string, workflowID string, runID string, cancellationID string, childWorkflowOnly bool) commandStateMachine
func (*commandsHelper) handleRequestCancelExternalWorkflowExecutionInitiated(initiatedeventID int64, workflowID string, cancellationID string)
func (*commandsHelper) handleExternalWorkflowExecutionCancelRequested(initiatedeventID int64, workflowID string) (bool, commandStateMachine)
func (*commandsHelper) handleRequestCancelExternalWorkflowExecutionFailed(initiatedeventID int64, workflowID string) (bool, commandStateMachine)
func (*commandsHelper) signalExternalWorkflowExecution(namespace string, workflowID string, runID string, signalName string, input *p0.Payloads, header *p0.Header, signalID string, childWorkflowOnly bool) commandStateMachine
func (*commandsHelper) addProtocolMessage(msgID string) commandStateMachine
func (*commandsHelper) upsertSearchAttributes(upsertID string, searchAttr *p0.SearchAttributes) commandStateMachine
func (*commandsHelper) modifyProperties(changeID string, memo *p0.Memo) commandStateMachine
func (*commandsHelper) handleSignalExternalWorkflowExecutionInitiated(initiatedEventID int64, signalID string)
func (*commandsHelper) handleSignalExternalWorkflowExecutionCompleted(initiatedEventID int64) commandStateMachine
func (*commandsHelper) handleSignalExternalWorkflowExecutionFailed(initiatedEventID int64) commandStateMachine
func (*commandsHelper) getSignalID(initiatedEventID int64) string
func (*commandsHelper) startTimer(attributes *p26.StartTimerCommandAttributes, options TimerOptions, dc p10.DataConverter) commandStateMachine
func (*commandsHelper) cancelTimer(timerID TimerID) commandStateMachine
func (*commandsHelper) handleTimerClosed(timerID string) commandStateMachine
func (*commandsHelper) handleTimerStarted(timerID string)
func (*commandsHelper) handleTimerCanceled(timerID string)
func (*commandsHelper) handleChildWorkflowExecutionStarted(workflowID string) commandStateMachine
func (*commandsHelper) handleChildWorkflowExecutionClosed(workflowID string) commandStateMachine
func (*commandsHelper) handleChildWorkflowExecutionCanceled(workflowID string) commandStateMachine
func (*commandsHelper) getCommands(markAsSent bool) []*p26.Command
func (*commandsHelper) isCancelExternalWorkflowEventForChildWorkflow(cancellationID string) bool

type completeOnSendStateMachine struct{ *naiveCommandStateMachine }

func (*completeOnSendStateMachine) handleCommandSent()

type completionHandler func(result *p0.Payloads, err error)
type eagerActivityExecutor struct {
	eagerActivityExecutorOptions
	activityWorker eagerWorker
	heldSlotCount  int
	countLock      p8.Mutex
}

func (*eagerActivityExecutor) applyToRequest(req *p6.RespondWorkflowTaskCompletedRequest) []*SlotPermit
func (*eagerActivityExecutor) reserveOnePendingSlot() *SlotPermit
func (*eagerActivityExecutor) handleResponse(resp *p6.RespondWorkflowTaskCompletedResponse, reservedPermits []*SlotPermit)

type eagerActivityExecutorOptions struct {
	disabled      bool
	taskQueue     string
	maxConcurrent int
}
type eagerOrPolledTask interface {
	getPermit() *SlotPermit
	getTask() taskForWorker
}
type eagerTask struct {
	task   taskForWorker
	permit *SlotPermit
}

func (*eagerTask) getTask() taskForWorker
func (*eagerTask) getPermit() *SlotPermit

type eagerWorker interface {
	getDeploymentOptions() WorkerDeploymentOptions
	pushEagerTask(task eagerTask)
	releaseSlot(permit *SlotPermit, reason SlotReleaseReason)
	tryReserveSlot() *SlotPermit
}
type eagerWorkflowDispatcher struct {
	lock               p8.RWMutex
	workersByTaskQueue map[string]map[eagerWorker]struct{}
}

func (*eagerWorkflowDispatcher) registerWorker(worker *workflowWorker)
func (*eagerWorkflowDispatcher) deregisterWorker(worker *workflowWorker)
func (*eagerWorkflowDispatcher) applyToRequest(request *p6.StartWorkflowExecutionRequest) *eagerWorkflowExecutor

type eagerWorkflowExecutor struct {
	handledResponse p7.Bool
	worker          eagerWorker
	permit          *SlotPermit
}

func (*eagerWorkflowExecutor) handleResponse(response *p6.PollWorkflowTaskQueueResponse)
func (*eagerWorkflowExecutor) releaseUnused()

type executeNexusOperationParams struct {
	client      NexusClient
	operation   string
	input       *p0.Payload
	options     NexusOperationOptions
	nexusHeader map[string]string
}
type isWorkflowRunOpContextKeyType struct{}
type localActivityResult struct {
	result  *p0.Payloads
	err     error
	task    *localActivityTask
	backoff p3.Duration
}
type localActivityTask struct {
	p8.Mutex
	workflowTask    *workflowTask
	activityID      string
	params          *ExecuteLocalActivityParams
	callback        LocalActivityResultHandler
	wc              *workflowExecutionContextImpl
	canceled        bool
	cancelFunc      func()
	attempt         int32
	attemptsThisWFT uint32
	pastFirstWFT    bool
	retryPolicy     *RetryPolicy
	expireTime      p3.Time
	scheduledTime   p3.Time
	header          *p0.Header
}

func (*localActivityTask) cancel()
func (*localActivityTask) isEmpty() bool
func (*localActivityTask) scaleDecision() (pollerScaleDecision, bool)

type localActivityTunnel struct {
	taskCh   chan *localActivityTask
	resultCh chan eagerOrPolledTask
	stopCh   <-chan struct{}
}

func (*localActivityTunnel) getTask() *localActivityTask
func (*localActivityTunnel) sendTask(task *localActivityTask) bool

type markerCommandStateMachine struct{ *naiveCommandStateMachine }

func (*markerCommandStateMachine) handleCommandSent()

type messenger interface{ message() string }
type modifyPropertiesCommandStateMachine struct{ *naiveCommandStateMachine }

func (*modifyPropertiesCommandStateMachine) handleCommandSent()

type msgSendOpt func(so *sendCfg)
type naiveCommandStateMachine struct {
	*commandStateMachineBase
	command *p26.Command
}

func (*naiveCommandStateMachine) getCommand() *p26.Command
func (*naiveCommandStateMachine) cancel()
func (*naiveCommandStateMachine) handleCompletionEvent()
func (*naiveCommandStateMachine) handleInitiatedEvent()
func (*naiveCommandStateMachine) handleInitiationFailedEvent()
func (*naiveCommandStateMachine) handleStartedEvent()
func (*naiveCommandStateMachine) handleCanceledEvent()
func (*naiveCommandStateMachine) handleCancelFailedEvent()
func (*naiveCommandStateMachine) handleCancelInitiatedEvent()

type nexusOperationLinksKeyType struct{}
type nexusOperationRequestIDKeyType struct{}
type nexusOperationStateMachine struct {
	*commandStateMachineBase
	seq              int64
	scheduledEventID int64
	attributes       *p26.ScheduleNexusOperationCommandAttributes
	cancelation      *requestCancelNexusOperationStateMachine
	startMetadata    *p27.UserMetadata
}

func (*nexusOperationStateMachine) getCommand() *p26.Command
func (*nexusOperationStateMachine) handleStartedEvent()
func (*nexusOperationStateMachine) handleCompletionEvent()
func (*nexusOperationStateMachine) cancel()

type nexusTaskHandler struct {
	nexusHandler     p9.Handler
	identity         string
	namespace        string
	taskQueueName    string
	client           Client
	dataConverter    p10.DataConverter
	failureConverter p10.FailureConverter
	logger           p4.Logger
	metricsHandler   p5.Handler
	registry         *registry
}

func (*nexusTaskHandler) Execute(task *p6.PollNexusTaskQueueResponse) (*p6.RespondNexusTaskCompletedRequest, *p6.RespondNexusTaskFailedRequest, error)
func (*nexusTaskHandler) ExecuteContext(nctx *NexusOperationContext, task *p6.PollNexusTaskQueueResponse) (*p6.RespondNexusTaskCompletedRequest, *p6.RespondNexusTaskFailedRequest, error)
func (*nexusTaskHandler) execute(nctx *NexusOperationContext, task *p6.PollNexusTaskQueueResponse) (*p31.Response, *p31.HandlerError, error)
func (*nexusTaskHandler) handleStartOperation(ctx p2.Context, nctx *NexusOperationContext, req *p31.StartOperationRequest, header p9.Header) (*p31.Response, *p31.HandlerError, error)
func (*nexusTaskHandler) handleCancelOperation(ctx p2.Context, nctx *NexusOperationContext, req *p31.CancelOperationRequest, header p9.Header) (*p31.Response, *p31.HandlerError, error)
func (*nexusTaskHandler) internalError(err error) (*p31.HandlerError, error)
func (*nexusTaskHandler) goContextForTask(nctx *NexusOperationContext, header p9.Header) (p2.Context, p2.CancelFunc, *p31.HandlerError)
func (*nexusTaskHandler) newNexusOperationContext(response *p6.PollNexusTaskQueueResponse) (*NexusOperationContext, *p31.HandlerError)
func (*nexusTaskHandler) fillInCompletion(taskToken []byte, res *p31.Response) *p6.RespondNexusTaskCompletedRequest
func (*nexusTaskHandler) fillInFailure(taskToken []byte, err *p31.HandlerError) *p6.RespondNexusTaskFailedRequest
func (*nexusTaskHandler) errorToFailure(err error) (*p31.Failure, error)
func (*nexusTaskHandler) nexusHandlerErrorToProto(handlerErr *p9.HandlerError) (*p31.HandlerError, error)

type nexusWorker struct {
	executionParameters workerExecutionParameters
	workflowService     p6.WorkflowServiceClient
	worker              *baseWorker
	stopC               chan struct{}
}

func (*nexusWorker) Start() error
func (*nexusWorker) Stop()

type outboxEntry struct {
	eventPredicate func(*p18.HistoryEvent) bool
	msg            *p32.Message
}
type pollScalerReportHandle struct {
	minPollerCount         int
	maxPollerCount         int
	logger                 p4.Logger
	target                 p7.Int64
	scaleCallback          func(int)
	everSawScalingDecision p7.Bool
	ingestedThisPeriod     p7.Int64
	ingestedLastPeriod     p7.Int64
	scaleUpAllowed         p7.Bool
}

func (*pollScalerReportHandle) handleTask(task taskForWorker)
func (*pollScalerReportHandle) updateTarget(f func(int64) int64)
func (*pollScalerReportHandle) handleError(err error)
func (*pollScalerReportHandle) run(stopCh <-chan struct{})
func (*pollScalerReportHandle) newPeriod()

type pollerBalancer struct {
	pollerCount   map[string]int
	pollerBarrier map[string]barrier
	mu            p8.Mutex
}

func (*pollerBalancer) balance(ctx p2.Context, pollerType string) error
func (*pollerBalancer) registerPollerType(pollerType string)
func (*pollerBalancer) incrementPoller(pollerType string)
func (*pollerBalancer) decrementPoller(pollerType string)

type pollerScaleDecision struct{ pollRequestDeltaSuggestion int }
type pollerSemaphore struct {
	maxPermits int
	permits    int
	bs         chan barrier
}

func (*pollerSemaphore) acquire(ctx p2.Context) error
func (*pollerSemaphore) release()
func (*pollerSemaphore) updatePermits(maxPermits int)

type pressurePointMgr interface {
	Execute(pressurePointName string) error
}
type queryHandler struct {
	fn            interface{}
	queryType     string
	dataConverter p10.DataConverter
	options       QueryHandlerOptions
}

func (*queryHandler) execute(input []interface{}) (result interface{}, err error)

type registry struct {
	p8.Mutex
	nexusServices                 map[string]*p9.Service
	workflowFuncMap               map[string]interface{}
	workflowAliasMap              map[string]string
	workflowVersioningBehaviorMap map[string]VersioningBehavior
	activityFuncMap               map[string]activity
	activityAliasMap              map[string]string
	dynamicWorkflow               interface{}
	dynamicWorkflowOptions        DynamicRegisterWorkflowOptions
	dynamicActivity               activity
	_                             DynamicRegisterActivityOptions
	interceptors                  []WorkerInterceptor
}

func (*registry) RegisterWorkflow(af interface{})
func (*registry) RegisterWorkflowWithOptions(wf interface{}, options RegisterWorkflowOptions)
func (*registry) RegisterDynamicWorkflow(wf interface{}, options DynamicRegisterWorkflowOptions)
func (*registry) RegisterActivity(af interface{})
func (*registry) RegisterActivityWithOptions(af interface{}, options RegisterActivityOptions)
func (*registry) registerActivityStructWithOptions(aStruct interface{}, options RegisterActivityOptions) error
func (*registry) RegisterDynamicActivity(af interface{}, options DynamicRegisterActivityOptions)
func (*registry) RegisterNexusService(service *p9.Service)
func (*registry) getWorkflowAlias(fnName string) (string, bool)
func (*registry) getWorkflowFn(fnName string) (interface{}, bool)
func (*registry) getRegisteredWorkflowTypes() []string
func (*registry) getActivityAlias(fnName string) (string, bool)
func (*registry) addActivityWithLock(fnName string, a activity)
func (*registry) GetActivity(fnName string) (activity, bool)
func (*registry) getActivityNoLock(fnName string) (activity, bool)
func (*registry) getRegisteredActivities() []activity
func (*registry) getRegisteredActivityTypes() []string
func (*registry) getWorkflowDefinition(wt WorkflowType) (WorkflowDefinition, error)
func (*registry) getWorkflowVersioningBehavior(wt WorkflowType) (VersioningBehavior, bool)
func (*registry) getNexusService(service string) *p9.Service
func (*registry) getRegisteredNexusServices() []*p9.Service

type requestCancelNexusOperationStateMachine struct {
	*commandStateMachineBase
	attributes *p26.RequestCancelNexusOperationCommandAttributes
}

func (*requestCancelNexusOperationStateMachine) getCommand() *p26.Command
func (*requestCancelNexusOperationStateMachine) handleInitiatedEvent()
func (*requestCancelNexusOperationStateMachine) handleCompletionEvent()

type requestedSignalChannel struct{ options SignalChannelOptions }
type scalableTaskPoller struct {
	taskPollerType               string
	pollerCount                  int
	taskPoller                   taskPoller
	pollerAutoscalerReportHandle *pollScalerReportHandle
	pollerSemaphore              *pollerSemaphore
}
type sdkFlag uint32

func (sdkFlag) isValid() bool

type sdkFlags struct {
	capabilities *p6.GetSystemInfoResponse_Capabilities
	currentFlags map[sdkFlag]bool
	newFlags     map[sdkFlag]bool
}

func (*sdkFlags) tryUse(flag sdkFlag, record bool) bool
func (*sdkFlags) getFlag(flag sdkFlag) bool
func (*sdkFlags) set(flags ...sdkFlag)
func (*sdkFlags) markSDKFlagsSent()
func (*sdkFlags) gatherNewSDKFlags() []sdkFlag

type sendCfg struct {
	addCmd bool
	pred   func(*p18.HistoryEvent) bool
}
type sessionCreationResponse struct {
	Taskqueue  string
	HostName   string
	ResourceID string
}
type sessionEnvironmentImpl struct {
	*p8.Mutex
	doneChanMap               map[string]chan struct{}
	resourceID                string
	resourceSpecificTaskqueue string
	sessionTokenBucket        *sessionTokenBucket
}

func (*sessionEnvironmentImpl) CreateSession(_ p2.Context, sessionID string) (<-chan struct{}, error)
func (*sessionEnvironmentImpl) AddSessionToken()
func (*sessionEnvironmentImpl) SignalCreationResponse(ctx p2.Context, sessionID string) error
func (*sessionEnvironmentImpl) getCreationResponse() *sessionCreationResponse
func (*sessionEnvironmentImpl) CompleteSession(sessionID string)
func (*sessionEnvironmentImpl) GetResourceSpecificTaskqueue() string
func (*sessionEnvironmentImpl) GetTokenBucket() *sessionTokenBucket

type sessionTokenBucket struct {
	*p8.Cond
	availableToken int
}

func (*sessionTokenBucket) waitForAvailableToken()
func (*sessionTokenBucket) addToken()
func (*sessionTokenBucket) getToken() bool

type sessionWorker struct {
	creationWorker *activityWorker
	activityWorker *activityWorker
}

func (*sessionWorker) Start() error
func (*sessionWorker) Stop()

type sharedWorkerCache struct {
	workerRefcount       int
	workflowCache        *p24.Cache
	maxWorkflowCacheSize int
}
type signalExternalWorkflowCommandStateMachine struct{ *naiveCommandStateMachine }

func (*signalExternalWorkflowCommandStateMachine) handleInitiatedEvent()
func (*signalExternalWorkflowCommandStateMachine) handleCompletionEvent()

type slotReservationData struct{ taskQueue string }
type startWorkflowResponseInfo struct{ Link *p0.Link }
type taskForWorker interface {
	isEmpty() bool
	scaleDecision() (pollerScaleDecision, bool)
}
type taskPoller interface {
	Cleanup() error
	PollTask() (taskForWorker, error)
}
type taskProcessor interface{ ProcessTask(interface{}) error }
type taskQueueSpecificActivity struct {
	fn         interface{}
	taskQueues map[string]struct{}
}
type temporalError struct {
	messenger
	originalFailure *p15.Failure
}

func (*temporalError) setFailure(f *p15.Failure)
func (*temporalError) failure() *p15.Failure

type testActivityHandle struct {
	callback         ResultHandler
	activityType     string
	heartbeatDetails *p0.Payloads
}
type testCallbackHandle struct {
	callback          func()
	startWorkflowTask bool
	env               *testWorkflowEnvironmentImpl
}

func (*testCallbackHandle) processCallback()

type testNexusAsyncOperationHandle struct {
	result *p0.Payload
	err    error
	delay  p3.Duration
}
type testNexusOperationHandle struct {
	env             *testWorkflowEnvironmentImpl
	seq             int64
	params          executeNexusOperationParams
	operationToken  string
	cancelRequested bool
	started         bool
	done            bool
	onCompleted     func(*p0.Payload, error)
	onStarted       func(opID string, e error)
	isMocked        bool
}

func (*testNexusOperationHandle) newStartTask() *p6.PollNexusTaskQueueResponse
func (*testNexusOperationHandle) newCancelTask() *p6.PollNexusTaskQueueResponse
func (*testNexusOperationHandle) completedCallback(result *p0.Payload, err error)
func (*testNexusOperationHandle) startedCallback(token string, e error)
func (*testNexusOperationHandle) cancel()

type testNexusOperationReference interface {
	InputType() p23.Type
	Name() string
	OutputType() p23.Type
}
type testSessionEnvironmentImpl struct {
	*sessionEnvironmentImpl
	testWorkflowEnvironment *testWorkflowEnvironmentImpl
}

func (*testSessionEnvironmentImpl) SignalCreationResponse(_ p2.Context, sessionID string) error

type testTimerHandle struct {
	env            *testWorkflowEnvironmentImpl
	callback       ResultHandler
	timer          *p33.Timer
	wallTimer      *p33.Timer
	duration       p3.Duration
	mockTimeToFire p3.Time
	wallTimeToFire p3.Time
	timerID        int64
}
type testWorkflowEnvironmentImpl struct {
	*testWorkflowEnvironmentShared
	parentEnv                 *testWorkflowEnvironmentImpl
	registry                  *registry
	workflowInfo              *WorkflowInfo
	workflowDef               WorkflowDefinition
	changeVersions            map[string]Version
	openSessions              map[string]*SessionInfo
	workflowCancelHandler     func()
	signalHandler             func(name string, input *p0.Payloads, header *p0.Header) error
	queryHandler              func(string, *p0.Payloads, *p0.Header) (*p0.Payloads, error)
	updateHandler             func(name string, id string, input *p0.Payloads, header *p0.Header, resp UpdateCallbacks)
	updateMap                 map[string]*updateResult
	startedHandler            func(r WorkflowExecution, e error)
	isWorkflowCompleted       bool
	testResult                p10.EncodedValue
	testError                 error
	doneChannel               chan struct{}
	workerOptions             WorkerOptions
	dataConverter             p10.DataConverter
	failureConverter          p10.FailureConverter
	runTimeout                p3.Duration
	heartbeatDetails          *p0.Payloads
	workerStopChannel         chan struct{}
	sessionEnvironment        *testSessionEnvironmentImpl
	activityEnvOnly           bool
	workflowFunctionExecuting bool
	bufferedUpdateRequests    map[string][]func()
	sdkFlags                  *sdkFlags
}

func (*testWorkflowEnvironmentImpl) setStartTime(startTime p3.Time)
func (*testWorkflowEnvironmentImpl) setCurrentHistoryLength(length int)
func (*testWorkflowEnvironmentImpl) setCurrentHistorySize(size int)
func (*testWorkflowEnvironmentImpl) setContinueAsNewSuggested(suggest bool)
func (*testWorkflowEnvironmentImpl) setContinuedExecutionRunID(rid string)
func (*testWorkflowEnvironmentImpl) newTestWorkflowEnvironmentForChild(params *ExecuteWorkflowParams, callback ResultHandler, startedHandler func(r WorkflowExecution, e error)) (*testWorkflowEnvironmentImpl, error)
func (*testWorkflowEnvironmentImpl) setWorkerOptions(options WorkerOptions)
func (*testWorkflowEnvironmentImpl) setIdentity(identity string)
func (*testWorkflowEnvironmentImpl) setDataConverter(dataConverter p10.DataConverter)
func (*testWorkflowEnvironmentImpl) setFailureConverter(failureConverter p10.FailureConverter)
func (*testWorkflowEnvironmentImpl) setContextPropagators(contextPropagators []ContextPropagator)
func (*testWorkflowEnvironmentImpl) setWorkerStopChannel(c chan struct{})
func (*testWorkflowEnvironmentImpl) setDetachedChildWaitDisabled(detachedChildWaitDisabled bool)
func (*testWorkflowEnvironmentImpl) setActivityTaskQueue(taskqueue string, activityFns ...interface{})
func (*testWorkflowEnvironmentImpl) executeWorkflow(workflowFn interface{}, args ...interface{})
func (*testWorkflowEnvironmentImpl) executeWorkflowInternal(delayStart p3.Duration, workflowType string, input *p0.Payloads)
func (*testWorkflowEnvironmentImpl) getWorkflowDefinition(wt WorkflowType) (WorkflowDefinition, error)
func (*testWorkflowEnvironmentImpl) TryUse(flag sdkFlag) bool
func (*testWorkflowEnvironmentImpl) GetFlag(flag sdkFlag) bool
func (*testWorkflowEnvironmentImpl) QueueUpdate(name string, f func())
func (*testWorkflowEnvironmentImpl) HandleQueuedUpdates(name string)
func (*testWorkflowEnvironmentImpl) DrainUnhandledUpdates() bool
func (*testWorkflowEnvironmentImpl) executeActivity(activityFn interface{}, args ...interface{}) (p10.EncodedValue, error)
func (*testWorkflowEnvironmentImpl) executeLocalActivity(activityFn interface{}, args ...interface{}) (val p10.EncodedValue, err error)
func (*testWorkflowEnvironmentImpl) startWorkflowTask()
func (*testWorkflowEnvironmentImpl) isChildWorkflow() bool
func (*testWorkflowEnvironmentImpl) startMainLoop()
func (*testWorkflowEnvironmentImpl) shouldStopEventLoop() bool
func (*testWorkflowEnvironmentImpl) registerDelayedCallback(f func(), delayDuration p3.Duration)
func (*testWorkflowEnvironmentImpl) autoFireNextTimer() bool
func (*testWorkflowEnvironmentImpl) postCallback(cb func(), startWorkflowTask bool)
func (*testWorkflowEnvironmentImpl) RequestCancelActivity(activityID ActivityID)
func (*testWorkflowEnvironmentImpl) RequestCancelTimer(timerID TimerID)
func (*testWorkflowEnvironmentImpl) Complete(result *p0.Payloads, err error)
func (*testWorkflowEnvironmentImpl) handleParentClosePolicy()
func (*testWorkflowEnvironmentImpl) CompleteActivity(taskToken []byte, result interface{}, err error) error
func (*testWorkflowEnvironmentImpl) GetLogger() p4.Logger
func (*testWorkflowEnvironmentImpl) GetMetricsHandler() p5.Handler
func (*testWorkflowEnvironmentImpl) GetDataConverter() p10.DataConverter
func (*testWorkflowEnvironmentImpl) GetFailureConverter() p10.FailureConverter
func (*testWorkflowEnvironmentImpl) GetContextPropagators() []ContextPropagator
func (*testWorkflowEnvironmentImpl) ExecuteActivity(parameters ExecuteActivityParams, callback ResultHandler) ActivityID
func (*testWorkflowEnvironmentImpl) validateActivityScheduleAttributes(attributes *p26.ScheduleActivityTaskCommandAttributes, runTimeout p3.Duration) error
func (*testWorkflowEnvironmentImpl) validatedTaskQueue(taskQueue *p34.TaskQueue, defaultVal string) (*p34.TaskQueue, error)
func (*testWorkflowEnvironmentImpl) validateRetryPolicy(policy *p0.RetryPolicy) error
func (*testWorkflowEnvironmentImpl) getActivityHandle(activityID string, runID string) (*testActivityHandle, bool)
func (*testWorkflowEnvironmentImpl) setActivityHandle(activityID string, runID string, handle *testActivityHandle)
func (*testWorkflowEnvironmentImpl) deleteHandle(activityID string, runID string)
func (*testWorkflowEnvironmentImpl) makeUniqueActivityID(activityID string, runID string) string
func (*testWorkflowEnvironmentImpl) executeActivityWithRetryForTest(taskHandler ActivityTaskHandler, parameters ExecuteActivityParams, task *p6.PollActivityTaskQueueResponse) (result interface{})
func (*testWorkflowEnvironmentImpl) ExecuteLocalActivity(params ExecuteLocalActivityParams, callback LocalActivityResultHandler) LocalActivityID
func (*testWorkflowEnvironmentImpl) RequestCancelLocalActivity(activityID LocalActivityID)
func (*testWorkflowEnvironmentImpl) handleActivityResult(activityID ActivityID, result interface{}, activityType string, dataConverter p10.DataConverter)
func (*testWorkflowEnvironmentImpl) wrapActivityError(activityID ActivityID, activityType string, retryState p1.RetryState, activityErr error) error
func (*testWorkflowEnvironmentImpl) handleLocalActivityResult(result *localActivityResult)
func (*testWorkflowEnvironmentImpl) runBeforeMockCallReturns(call *MockCallWrapper, args p20.Arguments)
func (*testWorkflowEnvironmentImpl) newTestActivityTaskHandler(taskQueue string, dataConverter p10.DataConverter) ActivityTaskHandler
func (*testWorkflowEnvironmentImpl) newTimer(d p3.Duration, options TimerOptions, callback ResultHandler, notifyListener bool) *TimerID
func (*testWorkflowEnvironmentImpl) NewTimer(d p3.Duration, options TimerOptions, callback ResultHandler) *TimerID
func (*testWorkflowEnvironmentImpl) Now() p3.Time
func (*testWorkflowEnvironmentImpl) WorkflowInfo() *WorkflowInfo
func (*testWorkflowEnvironmentImpl) TypedSearchAttributes() SearchAttributes
func (*testWorkflowEnvironmentImpl) RegisterWorkflow(w interface{})
func (*testWorkflowEnvironmentImpl) RegisterWorkflowWithOptions(w interface{}, options RegisterWorkflowOptions)
func (*testWorkflowEnvironmentImpl) RegisterDynamicWorkflow(w interface{}, options DynamicRegisterWorkflowOptions)
func (*testWorkflowEnvironmentImpl) RegisterActivity(a interface{})
func (*testWorkflowEnvironmentImpl) RegisterActivityWithOptions(a interface{}, options RegisterActivityOptions)
func (*testWorkflowEnvironmentImpl) RegisterDynamicActivity(w interface{}, options DynamicRegisterActivityOptions)
func (*testWorkflowEnvironmentImpl) RegisterNexusService(s *p9.Service)
func (*testWorkflowEnvironmentImpl) RegisterCancelHandler(handler func())
func (*testWorkflowEnvironmentImpl) RegisterSignalHandler(handler func(name string, input *p0.Payloads, header *p0.Header) error)
func (*testWorkflowEnvironmentImpl) RegisterUpdateHandler(handler func(name string, id string, input *p0.Payloads, header *p0.Header, resp UpdateCallbacks))
func (*testWorkflowEnvironmentImpl) RegisterQueryHandler(handler func(string, *p0.Payloads, *p0.Header) (*p0.Payloads, error))
func (*testWorkflowEnvironmentImpl) RequestCancelChildWorkflow(_ string, workflowID string)
func (*testWorkflowEnvironmentImpl) RequestCancelExternalWorkflow(namespace string, workflowID string, runID string, callback ResultHandler)
func (*testWorkflowEnvironmentImpl) IsReplaying() bool
func (*testWorkflowEnvironmentImpl) SignalExternalWorkflow(namespace string, workflowID string, runID string, signalName string, input *p0.Payloads, arg interface{}, header *p0.Header, childWorkflowOnly bool, callback ResultHandler)
func (*testWorkflowEnvironmentImpl) ExecuteChildWorkflow(params ExecuteWorkflowParams, callback ResultHandler, startedHandler func(r WorkflowExecution, e error))
func (*testWorkflowEnvironmentImpl) executeChildWorkflowWithDelay(delayStart p3.Duration, params ExecuteWorkflowParams, callback ResultHandler, startedHandler func(r WorkflowExecution, e error))
func (*testWorkflowEnvironmentImpl) newTestNexusTaskHandler(opHandle *testNexusOperationHandle) *nexusTaskHandler
func (*testWorkflowEnvironmentImpl) ExecuteNexusOperation(params executeNexusOperationParams, callback func(*p0.Payload, error), startedHandler func(opID string, e error)) int64
func (*testWorkflowEnvironmentImpl) RequestCancelNexusOperation(seq int64)
func (*testWorkflowEnvironmentImpl) RegisterNexusAsyncOperationCompletion(service string, operation string, token string, result any, err error, delay p3.Duration) error
func (*testWorkflowEnvironmentImpl) getNexusAsyncOperationCompletionHandle(service string, operation string, token string) *testNexusAsyncOperationHandle
func (*testWorkflowEnvironmentImpl) setNexusAsyncOperationCompletionHandle(service string, operation string, token string, handle *testNexusAsyncOperationHandle)
func (*testWorkflowEnvironmentImpl) deleteNexusAsyncOperationCompletionHandle(service string, operation string, token string)
func (*testWorkflowEnvironmentImpl) scheduleNexusAsyncOperationCompletion(handle *testNexusOperationHandle)
func (*testWorkflowEnvironmentImpl) resolveNexusOperation(seq int64, token string, result *p0.Payload, err error)
func (*testWorkflowEnvironmentImpl) getNexusOperationHandle(seqID int64) (*testNexusOperationHandle, bool)
func (*testWorkflowEnvironmentImpl) setNexusOperationHandle(seqID int64, handle *testNexusOperationHandle)
func (*testWorkflowEnvironmentImpl) deleteNexusOperationHandle(seqID int64)
func (*testWorkflowEnvironmentImpl) makeUniqueNexusOperationToken(service string, operation string, token string) string
func (*testWorkflowEnvironmentImpl) SideEffect(f func() (*p0.Payloads, error), callback ResultHandler, _ string)
func (*testWorkflowEnvironmentImpl) GetVersion(changeID string, minSupported Version, maxSupported Version) (retVersion Version)
func (*testWorkflowEnvironmentImpl) getMockedVersion(mockedChangeID string, changeID string, minSupported Version, maxSupported Version) (Version, bool)
func (*testWorkflowEnvironmentImpl) UpsertSearchAttributes(attributes map[string]interface{}) error
func (*testWorkflowEnvironmentImpl) UpsertTypedSearchAttributes(attributes SearchAttributes) error
func (*testWorkflowEnvironmentImpl) UpsertMemo(memoMap map[string]interface{}) error
func (*testWorkflowEnvironmentImpl) MutableSideEffect(id string, f func() interface{}, _ func(a interface{}, b interface{}) bool, _ string) p10.EncodedValue
func (*testWorkflowEnvironmentImpl) AddSession(sessionInfo *SessionInfo)
func (*testWorkflowEnvironmentImpl) RemoveSession(sessionID string)
func (*testWorkflowEnvironmentImpl) encodeValue(value interface{}) *p0.Payloads
func (*testWorkflowEnvironmentImpl) nextID() int64
func (*testWorkflowEnvironmentImpl) getActivityInfo(activityID ActivityID, activityType string) *ActivityInfo
func (*testWorkflowEnvironmentImpl) cancelWorkflow(callback ResultHandler)
func (*testWorkflowEnvironmentImpl) cancelWorkflowByID(workflowID string, runID string, callback ResultHandler)
func (*testWorkflowEnvironmentImpl) signalWorkflow(name string, input interface{}, startWorkflowTask bool)
func (*testWorkflowEnvironmentImpl) signalWorkflowByID(workflowID string, signalName string, input interface{}) error
func (*testWorkflowEnvironmentImpl) queryWorkflow(queryType string, args ...interface{}) (p10.EncodedValue, error)
func (*testWorkflowEnvironmentImpl) updateWorkflow(name string, id string, uc UpdateCallbacks, args ...interface{})
func (*testWorkflowEnvironmentImpl) updateWorkflowByID(workflowID string, name string, id string, uc UpdateCallbacks, args ...interface{}) error
func (*testWorkflowEnvironmentImpl) queryWorkflowByID(workflowID string, queryType string, args ...interface{}) (p10.EncodedValue, error)
func (*testWorkflowEnvironmentImpl) getWorkflowMockRunFn(callWrapper *MockCallWrapper) func(args p20.Arguments)
func (*testWorkflowEnvironmentImpl) getActivityMockRunFn(callWrapper *MockCallWrapper) func(args p20.Arguments)
func (*testWorkflowEnvironmentImpl) getNexusOperationMockRunFn(callWrapper *MockCallWrapper) func(args p20.Arguments)
func (*testWorkflowEnvironmentImpl) setLastCompletionResult(result interface{})
func (*testWorkflowEnvironmentImpl) setLastError(err error)
func (*testWorkflowEnvironmentImpl) setHeartbeatDetails(details interface{})
func (*testWorkflowEnvironmentImpl) GetRegistry() *registry
func (*testWorkflowEnvironmentImpl) setStartWorkflowOptions(options StartWorkflowOptions)
func (*testWorkflowEnvironmentImpl) registerNexusOperationReference(service string, opRef testNexusOperationReference)

type testWorkflowEnvironmentShared struct {
	locker                            p8.Mutex
	testSuite                         *WorkflowTestSuite
	taskQueueSpecificActivities       map[string]*taskQueueSpecificActivity
	workflowMock                      *p20.Mock
	activityMock                      *p20.Mock
	nexusMock                         *p20.Mock
	service                           p6.WorkflowServiceClient
	logger                            p4.Logger
	metricsHandler                    p5.Handler
	contextPropagators                []ContextPropagator
	identity                          string
	detachedChildWaitDisabled         bool
	mockClock                         *p33.Mock
	wallClock                         p33.Clock
	callbackChannel                   chan testCallbackHandle
	testTimeout                       p3.Duration
	header                            *p0.Header
	counterID                         int64
	activities                        map[string]*testActivityHandle
	localActivities                   map[string]*localActivityTask
	timers                            map[string]*testTimerHandle
	runningWorkflows                  map[string]*testWorkflowHandle
	runningNexusOperations            map[int64]*testNexusOperationHandle
	nexusAsyncOpHandle                map[string]*testNexusAsyncOperationHandle
	nexusOperationRefs                map[string]map[string]testNexusOperationReference
	runningCount                      int
	expectedWorkflowMockCalls         map[string]struct{}
	expectedActivityMockCalls         map[string]struct{}
	expectedNexusMockCalls            map[string]struct{}
	onActivityStartedListener         func(activityInfo *ActivityInfo, ctx p2.Context, args p10.EncodedValues)
	onActivityCompletedListener       func(activityInfo *ActivityInfo, result p10.EncodedValue, err error)
	onActivityCanceledListener        func(activityInfo *ActivityInfo)
	onLocalActivityStartedListener    func(activityInfo *ActivityInfo, ctx p2.Context, args []interface{})
	onLocalActivityCompletedListener  func(activityInfo *ActivityInfo, result p10.EncodedValue, err error)
	onLocalActivityCanceledListener   func(activityInfo *ActivityInfo)
	onActivityHeartbeatListener       func(activityInfo *ActivityInfo, details p10.EncodedValues)
	onChildWorkflowStartedListener    func(workflowInfo *WorkflowInfo, ctx Context, args p10.EncodedValues)
	onChildWorkflowCompletedListener  func(workflowInfo *WorkflowInfo, result p10.EncodedValue, err error)
	onChildWorkflowCanceledListener   func(workflowInfo *WorkflowInfo)
	onTimerScheduledListener          func(timerID string, duration p3.Duration)
	onTimerFiredListener              func(timerID string)
	onTimerCanceledListener           func(timerID string)
	onNexusOperationStartedListener   func(service string, operation string, args p10.EncodedValue)
	onNexusOperationCompletedListener func(service string, operation string, result p10.EncodedValue, err error)
	onNexusOperationCanceledListener  func(service string, operation string)
}
type testWorkflowHandle struct {
	env      *testWorkflowEnvironmentImpl
	callback ResultHandler
	handled  bool
	params   *ExecuteWorkflowParams
	err      error
}

func (*testWorkflowHandle) rerunAsChild() bool

type timerCommandStateMachine struct {
	*commandStateMachineBase
	attributes    *p26.StartTimerCommandAttributes
	startMetadata *p27.UserMetadata
}

func (*timerCommandStateMachine) cancel()
func (*timerCommandStateMachine) isDone() bool
func (*timerCommandStateMachine) handleCommandSent()
func (*timerCommandStateMachine) getCommand() *p26.Command

type trackingSlotSupplier struct {
	inner                   SlotSupplier
	logger                  p4.Logger
	metrics                 p5.Handler
	workerBuildId           string
	workerIdentity          string
	issuedSlotsAtomic       p7.Int32
	slotsMutex              p8.Mutex
	usedSlots               map[*SlotPermit]struct{}
	taskSlotsAvailableGauge p5.Gauge
	taskSlotsUsedGauge      p5.Gauge
}

func (*trackingSlotSupplier) ReserveSlot(ctx p2.Context, data *slotReservationData) (*SlotPermit, error)
func (*trackingSlotSupplier) TryReserveSlot(data *slotReservationData) *SlotPermit
func (*trackingSlotSupplier) MarkSlotUsed(permit *SlotPermit)
func (*trackingSlotSupplier) ReleaseSlot(permit *SlotPermit, reason SlotReleaseReason)
func (*trackingSlotSupplier) publishMetrics(usedSlots int)

type updateCallbacksWrapper struct {
	uc       UpdateCallbacks
	env      *testWorkflowEnvironmentImpl
	updateID string
}

func (updateCallbacksWrapper) Accept()
func (updateCallbacksWrapper) Reject(err error)
func (updateCallbacksWrapper) Complete(success interface{}, err error)

type updateHandler struct {
	fn               interface{}
	validateFn       interface{}
	name             string
	unfinishedPolicy HandlerUnfinishedPolicy
	description      string
}

func (*updateHandler) validate(ctx Context, input []interface{}) (err error)
func (*updateHandler) execute(ctx Context, input []interface{}) (result interface{}, err error)

type updateResult struct {
	success   interface{}
	err       error
	update_id string
	callbacks []updateCallbacksWrapper
	completed bool
}

func (*updateResult) post_callbacks(env *testWorkflowEnvironmentImpl)

type versionMarker struct {
	changeID          string
	searchAttrUpdated bool
}
type workerExecutionParameters struct {
	Namespace                        string
	TaskQueue                        string
	Tuner                            WorkerTuner
	WorkerActivitiesPerSecond        float64
	WorkerLocalActivitiesPerSecond   float64
	TaskQueueActivitiesPerSecond     float64
	Identity                         string
	WorkerBuildID                    string
	UseBuildIDForVersioning          bool
	DeploymentOptions                WorkerDeploymentOptions
	MetricsHandler                   p5.Handler
	Logger                           p4.Logger
	EnableLoggingInReplay            bool
	BackgroundContext                p2.Context
	BackgroundContextCancel          p2.CancelCauseFunc
	StickyScheduleToStartTimeout     p3.Duration
	WorkflowPanicPolicy              WorkflowPanicPolicy
	DataConverter                    p10.DataConverter
	FailureConverter                 p10.FailureConverter
	WorkerStopTimeout                p3.Duration
	WorkerStopChannel                <-chan struct{}
	WorkerFatalErrorCallback         func(error)
	SessionResourceID                string
	ContextPropagators               []ContextPropagator
	DeadlockDetectionTimeout         p3.Duration
	DefaultHeartbeatThrottleInterval p3.Duration
	MaxHeartbeatThrottleInterval     p3.Duration
	WorkflowTaskPollerBehavior       PollerBehavior
	ActivityTaskPollerBehavior       PollerBehavior
	NexusTaskPollerBehavior          PollerBehavior
	cache                            *WorkerCache
	eagerActivityExecutor            *eagerActivityExecutor
	capabilities                     *p6.GetSystemInfoResponse_Capabilities
}

func (*workerExecutionParameters) getBuildID() string
func (*workerExecutionParameters) isInternalWorker() bool

type workflowEnvironmentImpl struct {
	workflowInfo                 *WorkflowInfo
	commandsHelper               *commandsHelper
	outbox                       []outboxEntry
	sideEffectResult             map[int64]*p0.Payloads
	changeVersions               map[string]Version
	pendingLaTasks               map[string]*localActivityTask
	completedLaAttemptsThisWFT   uint32
	mutableSideEffect            map[string]map[int]*p0.Payloads
	unstartedLaTasks             map[string]struct{}
	openSessions                 map[string]*SessionInfo
	mutableSideEffectsRecorded   map[string]bool
	mutableSideEffectCallCounter map[string]int
	localActivityCounterID       int64
	sideEffectCounterID          int64
	currentReplayTime            p3.Time
	currentLocalTime             p3.Time
	completeHandler              completionHandler
	cancelHandler                func()
	signalHandler                func(name string, input *p0.Payloads, header *p0.Header) error
	queryHandler                 func(queryType string, queryArgs *p0.Payloads, header *p0.Header) (*p0.Payloads, error)
	updateHandler                func(name string, id string, args *p0.Payloads, header *p0.Header, callbacks UpdateCallbacks)
	logger                       p4.Logger
	isReplay                     bool
	enableLoggingInReplay        bool
	metricsHandler               p5.Handler
	registry                     *registry
	dataConverter                p10.DataConverter
	failureConverter             p10.FailureConverter
	contextPropagators           []ContextPropagator
	deadlockDetectionTimeout     p3.Duration
	sdkFlags                     *sdkFlags
	sdkVersionUpdated            bool
	sdkVersion                   string
	sdkNameUpdated               bool
	sdkName                      string
	bufferedUpdateRequests       map[string][]func()
	protocols                    *p35.Registry
}

func (*workflowEnvironmentImpl) takeOutgoingMessages() []*p32.Message
func (*workflowEnvironmentImpl) ScheduleUpdate(name string, id string, args *p0.Payloads, hdr *p0.Header, callbacks UpdateCallbacks)
func (*workflowEnvironmentImpl) Send(msg *p32.Message, opts ...msgSendOpt)
func (*workflowEnvironmentImpl) getNewSdkNameAndReset() string
func (*workflowEnvironmentImpl) getNewSdkVersionAndReset() string
func (*workflowEnvironmentImpl) getNextLocalActivityID() string
func (*workflowEnvironmentImpl) getNextSideEffectID() int64
func (*workflowEnvironmentImpl) WorkflowInfo() *WorkflowInfo
func (*workflowEnvironmentImpl) TypedSearchAttributes() SearchAttributes
func (*workflowEnvironmentImpl) Complete(result *p0.Payloads, err error)
func (*workflowEnvironmentImpl) RequestCancelChildWorkflow(namespace string, workflowID string)
func (*workflowEnvironmentImpl) RequestCancelExternalWorkflow(namespace string, workflowID string, runID string, callback ResultHandler)
func (*workflowEnvironmentImpl) SignalExternalWorkflow(namespace string, workflowID string, runID string, signalName string, input *p0.Payloads, _ interface{}, header *p0.Header, childWorkflowOnly bool, callback ResultHandler)
func (*workflowEnvironmentImpl) UpsertSearchAttributes(attributes map[string]interface{}) error
func (*workflowEnvironmentImpl) UpsertTypedSearchAttributes(attributes SearchAttributes) error
func (*workflowEnvironmentImpl) updateWorkflowInfoWithSearchAttributes(attributes *p0.SearchAttributes)
func (*workflowEnvironmentImpl) UpsertMemo(memoMap map[string]interface{}) error
func (*workflowEnvironmentImpl) updateWorkflowInfoWithMemo(memo *p0.Memo)
func (*workflowEnvironmentImpl) RegisterCancelHandler(handler func())
func (*workflowEnvironmentImpl) ExecuteChildWorkflow(params ExecuteWorkflowParams, callback ResultHandler, startedHandler func(r WorkflowExecution, e error))
func (*workflowEnvironmentImpl) ExecuteNexusOperation(params executeNexusOperationParams, callback func(*p0.Payload, error), startedHandler func(token string, e error)) int64
func (*workflowEnvironmentImpl) RequestCancelNexusOperation(seq int64)
func (*workflowEnvironmentImpl) RegisterSignalHandler(handler func(name string, input *p0.Payloads, header *p0.Header) error)
func (*workflowEnvironmentImpl) RegisterQueryHandler(handler func(string, *p0.Payloads, *p0.Header) (*p0.Payloads, error))
func (*workflowEnvironmentImpl) RegisterUpdateHandler(handler func(string, string, *p0.Payloads, *p0.Header, UpdateCallbacks))
func (*workflowEnvironmentImpl) GetLogger() p4.Logger
func (*workflowEnvironmentImpl) GetMetricsHandler() p5.Handler
func (*workflowEnvironmentImpl) GetDataConverter() p10.DataConverter
func (*workflowEnvironmentImpl) GetFailureConverter() p10.FailureConverter
func (*workflowEnvironmentImpl) GetContextPropagators() []ContextPropagator
func (*workflowEnvironmentImpl) IsReplaying() bool
func (*workflowEnvironmentImpl) GenerateSequenceID() string
func (*workflowEnvironmentImpl) GenerateSequence() int64
func (*workflowEnvironmentImpl) CreateNewCommand(commandType p1.CommandType) *p26.Command
func (*workflowEnvironmentImpl) ExecuteActivity(parameters ExecuteActivityParams, callback ResultHandler) ActivityID
func (*workflowEnvironmentImpl) RequestCancelActivity(activityID ActivityID)
func (*workflowEnvironmentImpl) ExecuteLocalActivity(params ExecuteLocalActivityParams, callback LocalActivityResultHandler) LocalActivityID
func (*workflowEnvironmentImpl) RequestCancelLocalActivity(activityID LocalActivityID)
func (*workflowEnvironmentImpl) SetCurrentReplayTime(replayTime p3.Time)
func (*workflowEnvironmentImpl) Now() p3.Time
func (*workflowEnvironmentImpl) NewTimer(d p3.Duration, options TimerOptions, callback ResultHandler) *TimerID
func (*workflowEnvironmentImpl) RequestCancelTimer(timerID TimerID)
func (*workflowEnvironmentImpl) GetVersion(changeID string, minSupported Version, maxSupported Version) Version
func (*workflowEnvironmentImpl) SideEffect(f func() (*p0.Payloads, error), callback ResultHandler, summary string)
func (*workflowEnvironmentImpl) TryUse(flag sdkFlag) bool
func (*workflowEnvironmentImpl) GetFlag(flag sdkFlag) bool
func (*workflowEnvironmentImpl) QueueUpdate(name string, f func())
func (*workflowEnvironmentImpl) HandleQueuedUpdates(name string)
func (*workflowEnvironmentImpl) DrainUnhandledUpdates() bool
func (*workflowEnvironmentImpl) lookupMutableSideEffect(id string) *p0.Payloads
func (*workflowEnvironmentImpl) MutableSideEffect(id string, f func() interface{}, equals func(a interface{}, b interface{}) bool, summary string) p10.EncodedValue
func (*workflowEnvironmentImpl) isEqualValue(newValue interface{}, encodedOldValue *p0.Payloads, equals func(a interface{}, b interface{}) bool) bool
func (*workflowEnvironmentImpl) encodeValue(value interface{}) *p0.Payloads
func (*workflowEnvironmentImpl) encodeArg(arg interface{}) (*p0.Payloads, error)
func (*workflowEnvironmentImpl) recordMutableSideEffect(id string, callCountHint int, data *p0.Payloads, summary string) p10.EncodedValue
func (*workflowEnvironmentImpl) AddSession(sessionInfo *SessionInfo)
func (*workflowEnvironmentImpl) RemoveSession(sessionID string)
func (*workflowEnvironmentImpl) getOpenSessions() []*SessionInfo
func (*workflowEnvironmentImpl) GetRegistry() *registry
func (*workflowEnvironmentImpl) ResetLAWFTAttemptCounts()
func (*workflowEnvironmentImpl) GatherLAAttemptsThisWFT() uint32

type workflowExecutionContextImpl struct {
	mutex                  p8.Mutex
	workflowInfo           *WorkflowInfo
	wth                    *workflowTaskHandlerImpl
	eventHandler           *workflowExecutionEventHandler
	isWorkflowCompleted    bool
	result                 *p0.Payloads
	err                    error
	previousStartedEventID int64
	lastHandledEventID     int64
	newCommands            []*p26.Command
	newMessages            []*p32.Message
	currentWorkflowTask    *p6.PollWorkflowTaskQueueResponse
	laTunnel               *localActivityTunnel
	cached                 bool
}

func (*workflowExecutionContextImpl) Lock()
func (*workflowExecutionContextImpl) Unlock(err error)
func (*workflowExecutionContextImpl) getEventHandler() *workflowExecutionEventHandlerImpl
func (*workflowExecutionContextImpl) completeWorkflow(result *p0.Payloads, err error)
func (*workflowExecutionContextImpl) onEviction()
func (*workflowExecutionContextImpl) IsDestroyed() bool
func (*workflowExecutionContextImpl) clearState()
func (*workflowExecutionContextImpl) createEventHandler()
func (*workflowExecutionContextImpl) resetStateIfDestroyed(task *p6.PollWorkflowTaskQueueResponse, historyIterator HistoryIterator) error
func (*workflowExecutionContextImpl) ProcessWorkflowTask(workflowTask *workflowTask) (*workflowTaskCompletion, error)
func (*workflowExecutionContextImpl) ProcessLocalActivityResult(workflowTask *workflowTask, lar *localActivityResult) (*workflowTaskCompletion, error)
func (*workflowExecutionContextImpl) applyWorkflowPanicPolicy(workflowTask *workflowTask, workflowError error) (*workflowTaskCompletion, error)
func (*workflowExecutionContextImpl) retryLocalActivity(lar *localActivityResult) bool
func (*workflowExecutionContextImpl) CompleteWorkflowTask(workflowTask *workflowTask, waitLocalActivities bool) *workflowTaskCompletion
func (*workflowExecutionContextImpl) hasPendingLocalActivityWork() bool
func (*workflowExecutionContextImpl) clearCurrentTask()
func (*workflowExecutionContextImpl) skipReplayCheck() bool
func (*workflowExecutionContextImpl) SetCurrentTask(task *p6.PollWorkflowTaskQueueResponse)
func (*workflowExecutionContextImpl) SetPreviousStartedEventID(eventID int64)
func (*workflowExecutionContextImpl) ResetIfStale(task *p6.PollWorkflowTaskQueueResponse, historyIterator HistoryIterator) error

type workflowExecutionEventHandler interface {
	Close()
	ProcessEvent(event *p18.HistoryEvent, isReplay bool, isLast bool) error
	ProcessMessage(msg *p32.Message, isReplay bool, isLast bool) error
	ProcessQuery(queryType string, queryArgs *p0.Payloads, header *p0.Header) (*p0.Payloads, error)
	StackTrace() string
}
type workflowExecutionEventHandlerImpl struct {
	*workflowEnvironmentImpl
	workflowDefinition WorkflowDefinition
}

func (*workflowExecutionEventHandlerImpl) ProcessEvent(event *p18.HistoryEvent, isReplay bool, isLast bool) (err error)
func (*workflowExecutionEventHandlerImpl) ProcessMessage(msg *p32.Message, isReplay bool, isLast bool) error
func (*workflowExecutionEventHandlerImpl) ProcessQuery(queryType string, queryArgs *p0.Payloads, header *p0.Header) (*p0.Payloads, error)
func (*workflowExecutionEventHandlerImpl) StackTrace() string
func (*workflowExecutionEventHandlerImpl) Close()
func (*workflowExecutionEventHandlerImpl) handleWorkflowExecutionStarted(attributes *p18.WorkflowExecutionStartedEventAttributes) (err error)
func (*workflowExecutionEventHandlerImpl) handleActivityTaskCompleted(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleActivityTaskFailed(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleActivityTaskTimedOut(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleActivityTaskCanceled(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleTimerFired(event *p18.HistoryEvent)
func (*workflowExecutionEventHandlerImpl) handleWorkflowExecutionCancelRequested()
func (*workflowExecutionEventHandlerImpl) handleMarkerRecorded(eventID int64, attributes *p18.MarkerRecordedEventAttributes) error
func (*workflowExecutionEventHandlerImpl) handleLocalActivityMarker(details map[string]*p0.Payloads, failure *p15.Failure, params LocalActivityMarkerParams) error
func (*workflowExecutionEventHandlerImpl) ProcessLocalActivityResult(lar *localActivityResult) error
func (*workflowExecutionEventHandlerImpl) handleWorkflowExecutionSignaled(attributes *p18.WorkflowExecutionSignaledEventAttributes) error
func (*workflowExecutionEventHandlerImpl) handleStartChildWorkflowExecutionFailed(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleChildWorkflowExecutionStarted(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleChildWorkflowExecutionCompleted(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleChildWorkflowExecutionFailed(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleChildWorkflowExecutionCanceled(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleChildWorkflowExecutionTimedOut(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleChildWorkflowExecutionTerminated(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleNexusOperationStarted(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleNexusOperationCompleted(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleNexusOperationCancelRequested(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleNexusOperationCancelRequestDelivered(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleUpsertWorkflowSearchAttributes(event *p18.HistoryEvent)
func (*workflowExecutionEventHandlerImpl) handleWorkflowPropertiesModified(event *p18.HistoryEvent)
func (*workflowExecutionEventHandlerImpl) handleRequestCancelExternalWorkflowExecutionInitiated(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleExternalWorkflowExecutionCancelRequested(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleRequestCancelExternalWorkflowExecutionFailed(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleSignalExternalWorkflowExecutionCompleted(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) handleSignalExternalWorkflowExecutionFailed(event *p18.HistoryEvent) error
func (*workflowExecutionEventHandlerImpl) protocolConstructorForMessage(msg *p32.Message) (func() p35.Instance, error)

type workflowTask struct {
	task            *p6.PollWorkflowTaskQueueResponse
	historyIterator HistoryIterator
	doneCh          chan struct{}
	laResultCh      chan *localActivityResult
	laRetryCh       chan *localActivityTask
}

func (*workflowTask) isEmpty() bool
func (*workflowTask) scaleDecision() (pollerScaleDecision, bool)

type workflowTaskCompletion struct {
	rawRequest             p36.Message
	applyCompletionMetrics func()
}
type workflowTaskHandlerImpl struct {
	namespace                 string
	metricsHandler            p5.Handler
	ppMgr                     pressurePointMgr
	logger                    p4.Logger
	identity                  string
	workerBuildID             string
	useBuildIDForVersioning   bool
	workerDeploymentVersion   WorkerDeploymentVersion
	defaultVersioningBehavior VersioningBehavior
	enableLoggingInReplay     bool
	registry                  *registry
	laTunnel                  *localActivityTunnel
	workflowPanicPolicy       WorkflowPanicPolicy
	dataConverter             p10.DataConverter
	failureConverter          p10.FailureConverter
	contextPropagators        []ContextPropagator
	cache                     *WorkerCache
	deadlockDetectionTimeout  p3.Duration
	capabilities              *p6.GetSystemInfoResponse_Capabilities
}

func (*workflowTaskHandlerImpl) createWorkflowContext(task *p6.PollWorkflowTaskQueueResponse) (*workflowExecutionContextImpl, error)
func (*workflowTaskHandlerImpl) GetOrCreateWorkflowContext(task *p6.PollWorkflowTaskQueueResponse, historyIterator HistoryIterator) (workflowContext *workflowExecutionContextImpl, err error)
func (*workflowTaskHandlerImpl) ProcessWorkflowTask(workflowTask *workflowTask, workflowContext *workflowExecutionContextImpl, heartbeatFunc workflowTaskHeartbeatFunc) (taskCompletion *workflowTaskCompletion, errRet error)
func (*workflowTaskHandlerImpl) completeWorkflow(eventHandler *workflowExecutionEventHandlerImpl, task *p6.PollWorkflowTaskQueueResponse, workflowContext *workflowExecutionContextImpl, commands []*p26.Command, messages []*p32.Message, forceNewWorkflowTask bool) workflowTaskCompletion
func (*workflowTaskHandlerImpl) executeAnyPressurePoints(event *p18.HistoryEvent, isInReplay bool) error

type workflowTaskHeartbeatFunc func(taskCompletion *workflowTaskCompletion, startTime p3.Time) (*workflowTask, error)
type workflowTaskPollerMode int
type workflowWorker struct {
	executionParameters workerExecutionParameters
	workflowService     p6.WorkflowServiceClient
	worker              *baseWorker
	localActivityWorker *baseWorker
	identity            string
	stopC               chan struct{}
	localActivityStopC  chan struct{}
}

func (*workflowWorker) Start() error
func (*workflowWorker) Stop()
