// Declarations of go.temporal.io/sdk/client at v1.39.0 (declarations only, no body).

package client

import (
	p1 "context"
	p9 "crypto/tls"
	p10 "go.temporal.io/api/common/v1"
	p3 "go.temporal.io/api/enums/v1"
	p7 "go.temporal.io/api/history/v1"
	p4 "go.temporal.io/api/operatorservice/v1"
	p2 "go.temporal.io/api/workflowservice/v1"
	p5 "go.temporal.io/sdk/converter"
	p0 "go.temporal.io/sdk/internal"
	p8 "go.temporal.io/sdk/internal/common/metrics"
	p6 "io"
)

type AutoUpgradeVersioningOverride = p0.AutoUpgradeVersioningOverride
type BuildIDOpAddNewCompatibleVersion = p0.BuildIDOpAddNewCompatibleVersion
type BuildIDOpAddNewIDInNewDefaultSet = p0.BuildIDOpAddNewIDInNewDefaultSet
type BuildIDOpPromoteIDWithinSet = p0.BuildIDOpPromoteIDWithinSet
type BuildIDOpPromoteSet = p0.BuildIDOpPromoteSet
type BuildIDReachability = p0.BuildIDReachability
type BuildIDTaskReachability = p0.BuildIDTaskReachability

const BuildIDTaskReachabilityClosedWorkflowsOnly = 2
const BuildIDTaskReachabilityReachable = 1
const BuildIDTaskReachabilityUnreachable = 3
const BuildIDTaskReachabilityUnspecified = 0

type CheckHealthRequest = p0.CheckHealthRequest
type CheckHealthResponse = p0.CheckHealthResponse
type Client interface {
	CancelWorkflow(ctx p1.Context, workflowID string, runID string) error
	CheckHealth(ctx p1.Context, request *CheckHealthRequest) (*CheckHealthResponse, error)
	Close()
	CompleteActivity(ctx p1.Context, taskToken []byte, result interface{}, err error) error
	CompleteActivityByID(ctx p1.Context, namespace string, workflowID string, runID string, activityID string, result interface{}, err error) error
	CountWorkflow(ctx p1.Context, request *p2.CountWorkflowExecutionsRequest) (*p2.CountWorkflowExecutionsResponse, error)
	DeploymentClient() DeploymentClient
	DescribeTaskQueue(ctx p1.Context, taskqueue string, taskqueueType p3.TaskQueueType) (*p2.DescribeTaskQueueResponse, error)
	DescribeTaskQueueEnhanced(ctx p1.Context, options DescribeTaskQueueEnhancedOptions) (TaskQueueDescription, error)
	DescribeWorkflow(ctx p1.Context, workflowID string, runID string) (*WorkflowExecutionDescription, error)
	DescribeWorkflowExecution(ctx p1.Context, workflowID string, runID string) (*p2.DescribeWorkflowExecutionResponse, error)
	ExecuteWorkflow(ctx p1.Context, options StartWorkflowOptions, workflow interface{}, args ...interface{}) (WorkflowRun, error)
	GetSearchAttributes(ctx p1.Context) (*p2.GetSearchAttributesResponse, error)
	GetWorkerBuildIdCompatibility(ctx p1.Context, options *GetWorkerBuildIdCompatibilityOptions) (*WorkerBuildIDVersionSets, error)
	GetWorkerTaskReachability(ctx p1.Context, options *GetWorkerTaskReachabilityOptions) (*WorkerTaskReachability, error)
	GetWorkerVersioningRules(ctx p1.Context, options GetWorkerVersioningOptions) (*WorkerVersioningRules, error)
	GetWorkflow(ctx p1.Context, workflowID string, runID string) WorkflowRun
	GetWorkflowHistory(ctx p1.Context, workflowID string, runID string, isLongPoll bool, filterType p3.HistoryEventFilterType) HistoryEventIterator
	GetWorkflowUpdateHandle(ref GetWorkflowUpdateHandleOptions) WorkflowUpdateHandle
	ListArchivedWorkflow(ctx p1.Context, request *p2.ListArchivedWorkflowExecutionsRequest) (*p2.ListArchivedWorkflowExecutionsResponse, error)
	ListClosedWorkflow(ctx p1.Context, request *p2.ListClosedWorkflowExecutionsRequest) (*p2.ListClosedWorkflowExecutionsResponse, error)
	ListOpenWorkflow(ctx p1.Context, request *p2.ListOpenWorkflowExecutionsRequest) (*p2.ListOpenWorkflowExecutionsResponse, error)
	ListWorkflow(ctx p1.Context, request *p2.ListWorkflowExecutionsRequest) (*p2.ListWorkflowExecutionsResponse, error)
	NewWithStartWorkflowOperation(options StartWorkflowOptions, workflow interface{}, args ...interface{}) WithStartWorkflowOperation
	OperatorService() p4.OperatorServiceClient
	QueryWorkflow(ctx p1.Context, workflowID string, runID string, queryType string, args ...interface{}) (p5.EncodedValue, error)
	QueryWorkflowWithOptions(ctx p1.Context, request *QueryWorkflowWithOptionsRequest) (*QueryWorkflowWithOptionsResponse, error)
	RecordActivityHeartbeat(ctx p1.Context, taskToken []byte, details ...interface{}) error
	RecordActivityHeartbeatByID(ctx p1.Context, namespace string, workflowID string, runID string, activityID string, details ...interface{}) error
	ResetWorkflowExecution(ctx p1.Context, request *p2.ResetWorkflowExecutionRequest) (*p2.ResetWorkflowExecutionResponse, error)
	ScanWorkflow(ctx p1.Context, request *p2.ScanWorkflowExecutionsRequest) (*p2.ScanWorkflowExecutionsResponse, error)
	ScheduleClient() ScheduleClient
	SignalWithStartWorkflow(ctx p1.Context, workflowID string, signalName string, signalArg interface{}, options StartWorkflowOptions, workflow interface{}, workflowArgs ...interface{}) (WorkflowRun, error)
	SignalWorkflow(ctx p1.Context, workflowID string, runID string, signalName string, arg interface{}) error
	TerminateWorkflow(ctx p1.Context, workflowID string, runID string, reason string, details ...interface{}) error
	UpdateWithStartWorkflow(ctx p1.Context, options UpdateWithStartWorkflowOptions) (WorkflowUpdateHandle, error)
	UpdateWorkerBuildIdCompatibility(ctx p1.Context, options *UpdateWorkerBuildIdCompatibilityOptions) error
	UpdateWorkerVersioningRules(ctx p1.Context, options UpdateWorkerVersioningRulesOptions) (*WorkerVersioningRules, error)
	UpdateWorkflow(ctx p1.Context, options UpdateWorkflowOptions) (WorkflowUpdateHandle, error)
	UpdateWorkflowExecutionOptions(ctx p1.Context, options UpdateWorkflowExecutionOptionsRequest) (WorkflowExecutionOptions, error)
	WorkerDeploymentClient() WorkerDeploymentClient
	WorkflowService() p2.WorkflowServiceClient
}
type ConnectionOptions = p0.ConnectionOptions
type Credentials = p0.Credentials

const DefaultHostPort = "localhost:7233"
const DefaultNamespace = "default"

type Deployment = p0.Deployment
type DeploymentClient = p0.DeploymentClient
type DeploymentDescribeOptions = p0.DeploymentDescribeOptions
type DeploymentDescription = p0.DeploymentDescription
type DeploymentGetCurrentOptions = p0.DeploymentGetCurrentOptions
type DeploymentGetCurrentResponse = p0.DeploymentGetCurrentResponse
type DeploymentGetReachabilityOptions = p0.DeploymentGetReachabilityOptions
type DeploymentInfo = p0.DeploymentInfo
type DeploymentListEntry = p0.DeploymentListEntry
type DeploymentListIterator = p0.DeploymentListIterator
type DeploymentListOptions = p0.DeploymentListOptions
type DeploymentMetadataUpdate = p0.DeploymentMetadataUpdate
type DeploymentReachability = p0.DeploymentReachability

const DeploymentReachabilityClosedWorkflows = 2

type DeploymentReachabilityInfo = p0.DeploymentReachabilityInfo

const DeploymentReachabilityReachable = 1
const DeploymentReachabilityUnreachable = 3
const DeploymentReachabilityUnspecified = 0

type DeploymentSetCurrentOptions = p0.DeploymentSetCurrentOptions
type DeploymentSetCurrentResponse = p0.DeploymentSetCurrentResponse
type DeploymentTaskQueueInfo = p0.DeploymentTaskQueueInfo
type DescribeTaskQueueEnhancedOptions = p0.DescribeTaskQueueEnhancedOptions

func Dial(options Options) (Client, error)
func DialContext(ctx p1.Context, options Options) (Client, error)

type GetWorkerBuildIdCompatibilityOptions = p0.GetWorkerBuildIdCompatibilityOptions
type GetWorkerTaskReachabilityOptions = p0.GetWorkerTaskReachabilityOptions
type GetWorkerVersioningOptions = p0.GetWorkerVersioningOptions
type GetWorkflowUpdateHandleOptions = p0.GetWorkflowUpdateHandleOptions
type HistoryEventIterator = p0.HistoryEventIterator

func HistoryFromJSON(r p6.Reader, options HistoryJSONOptions) (*p7.History, error)

type HistoryJSONOptions struct{ LastEventID int64 }
type MetricsCounter = p8.Counter
type MetricsGauge = p8.Gauge
type MetricsHandler = p8.Handler

var MetricsNopHandler p8.Handler

type MetricsTimer = p8.Timer
type NamespaceClient interface {
	Close()
	Describe(ctx p1.Context, name string) (*p2.DescribeNamespaceResponse, error)
	Register(ctx p1.Context, request *p2.RegisterNamespaceRequest) error
	Update(ctx p1.Context, request *p2.UpdateNamespaceRequest) error
}

func NewAPIKeyDynamicCredentials(apiKeyCallback func(p1.Context) (string, error)) Credentials
func NewAPIKeyStaticCredentials(apiKey string) Credentials
func NewClient(options Options) (Client, error)
func NewClientFromExisting(existingClient Client, options Options) (Client, error)
func NewClientFromExistingWithContext(ctx p1.Context, existingClient Client, options Options) (Client, error)
func NewLazyClient(options Options) (Client, error)
func NewMTLSCredentials(certificate p9.Certificate) Credentials
func NewNamespaceClient(options Options) (NamespaceClient, error)
func NewValue(data *p10.Payloads) p5.EncodedValue
func NewValues(data *p10.Payloads) p5.EncodedValues
func NewWorkflowServiceProxyServer(options WorkflowServiceProxyOptions) (p2.WorkflowServiceServer, error)
func NewWorkflowUpdateServiceTimeoutOrCanceledError(err error) *WorkflowUpdateServiceTimeoutOrCanceledError

type Options = p0.ClientOptions
type PinnedVersioningOverride = p0.PinnedVersioningOverride
type Plugin = p0.ClientPlugin
type PluginBase = p0.ClientPluginBase
type PluginConfigureClientOptions = p0.ClientPluginConfigureClientOptions
type PluginNewClientOptions = p0.ClientPluginNewClientOptions

const QueryTypeOpenSessions string = "__open_sessions"
const QueryTypeStackTrace string = "__stack_trace"

type QueryWorkflowWithOptionsRequest = p0.QueryWorkflowWithOptionsRequest
type QueryWorkflowWithOptionsResponse = p0.QueryWorkflowWithOptionsResponse
type Schedule = p0.Schedule
type ScheduleAction = p0.ScheduleAction
type ScheduleActionResult = p0.ScheduleActionResult
type ScheduleBackfill = p0.ScheduleBackfill
type ScheduleBackfillOptions = p0.ScheduleBackfillOptions
type ScheduleCalendarSpec = p0.ScheduleCalendarSpec
type ScheduleClient = p0.ScheduleClient
type ScheduleDescription = p0.ScheduleDescription
type ScheduleHandle = p0.ScheduleHandle
type ScheduleInfo = p0.ScheduleInfo
type ScheduleIntervalSpec = p0.ScheduleIntervalSpec
type ScheduleListEntry = p0.ScheduleListEntry
type ScheduleListIterator = p0.ScheduleListIterator
type ScheduleListOptions = p0.ScheduleListOptions
type ScheduleOptions = p0.ScheduleOptions
type SchedulePauseOptions = p0.SchedulePauseOptions
type SchedulePolicies = p0.SchedulePolicies
type ScheduleRange = p0.ScheduleRange
type ScheduleSpec = p0.ScheduleSpec
type ScheduleState = p0.ScheduleState
type ScheduleTriggerOptions = p0.ScheduleTriggerOptions
type ScheduleUnpauseOptions = p0.ScheduleUnpauseOptions
type ScheduleUpdate = p0.ScheduleUpdate
type ScheduleUpdateInput = p0.ScheduleUpdateInput
type ScheduleUpdateOptions = p0.ScheduleUpdateOptions
type ScheduleWorkflowAction = p0.ScheduleWorkflowAction
type ScheduleWorkflowExecution = p0.ScheduleWorkflowExecution
type StartWorkflowOptions = p0.StartWorkflowOptions
type TaskQueueDescription = p0.TaskQueueDescription
type TaskQueuePollerInfo = p0.TaskQueuePollerInfo
type TaskQueueReachability = p0.TaskQueueReachability
type TaskQueueStats = p0.TaskQueueStats
type TaskQueueType = p0.TaskQueueType

const TaskQueueTypeActivity = 2

type TaskQueueTypeInfo = p0.TaskQueueTypeInfo

const TaskQueueTypeNexus = 3
const TaskQueueTypeUnspecified = 0
const TaskQueueTypeWorkflow = 1

type TaskQueueVersionInfo = p0.TaskQueueVersionInfo
type TaskQueueVersionSelection = p0.TaskQueueVersionSelection
type TaskQueueVersioningInfo = p0.TaskQueueVersioningInfo
type TaskReachability = p0.TaskReachability

const TaskReachabilityClosedWorkflows = 4
const TaskReachabilityExistingWorkflows = 2
const TaskReachabilityNewWorkflows = 1
const TaskReachabilityOpenWorkflows = 3
const TaskReachabilityUnspecified = 0
const UnversionedBuildID string = ""

type UpdateWithStartWorkflowOptions = p0.UpdateWithStartWorkflowOptions
type UpdateWorkerBuildIdCompatibilityOptions = p0.UpdateWorkerBuildIdCompatibilityOptions
type UpdateWorkerVersioningRulesOptions = p0.UpdateWorkerVersioningRulesOptions
type UpdateWorkflowExecutionOptionsRequest = p0.UpdateWorkflowExecutionOptionsRequest
type UpdateWorkflowOptions = p0.UpdateWorkflowOptions
type VersioningAssignmentRule = p0.VersioningAssignmentRule
type VersioningAssignmentRuleWithTimestamp = p0.VersioningAssignmentRuleWithTimestamp
type VersioningConflictToken = p0.VersioningConflictToken
type VersioningOperationAddRedirectRule = p0.VersioningOperationAddRedirectRule
type VersioningOperationCommitBuildID = p0.VersioningOperationCommitBuildID
type VersioningOperationDeleteAssignmentRule = p0.VersioningOperationDeleteAssignmentRule
type VersioningOperationDeleteRedirectRule = p0.VersioningOperationDeleteRedirectRule
type VersioningOperationInsertAssignmentRule = p0.VersioningOperationInsertAssignmentRule
type VersioningOperationReplaceAssignmentRule = p0.VersioningOperationReplaceAssignmentRule
type VersioningOperationReplaceRedirectRule = p0.VersioningOperationReplaceRedirectRule
type VersioningOverride = p0.VersioningOverride
type VersioningOverrideChange = p0.VersioningOverrideChange
type VersioningRampByPercentage = p0.VersioningRampByPercentage
type VersioningRedirectRule = p0.VersioningRedirectRule
type VersioningRedirectRuleWithTimestamp = p0.VersioningRedirectRuleWithTimestamp
type WithStartWorkflowOperation = p0.WithStartWorkflowOperation
type WorkerBuildIDVersionSets = p0.WorkerBuildIDVersionSets
type WorkerDeploymentClient = p0.WorkerDeploymentClient
type WorkerDeploymentDeleteOptions = p0.WorkerDeploymentDeleteOptions
type WorkerDeploymentDeleteResponse = p0.WorkerDeploymentDeleteResponse
type WorkerDeploymentDeleteVersionOptions = p0.WorkerDeploymentDeleteVersionOptions
type WorkerDeploymentDeleteVersionResponse = p0.WorkerDeploymentDeleteVersionResponse
type WorkerDeploymentDescribeOptions = p0.WorkerDeploymentDescribeOptions
type WorkerDeploymentDescribeResponse = p0.WorkerDeploymentDescribeResponse
type WorkerDeploymentDescribeVersionOptions = p0.WorkerDeploymentDescribeVersionOptions
type WorkerDeploymentHandle = p0.WorkerDeploymentHandle
type WorkerDeploymentInfo = p0.WorkerDeploymentInfo
type WorkerDeploymentListEntry = p0.WorkerDeploymentListEntry
type WorkerDeploymentListIterator = p0.WorkerDeploymentListIterator
type WorkerDeploymentListOptions = p0.WorkerDeploymentListOptions
type WorkerDeploymentMetadataUpdate = p0.WorkerDeploymentMetadataUpdate
type WorkerDeploymentRoutingConfig = p0.WorkerDeploymentRoutingConfig
type WorkerDeploymentSetCurrentVersionOptions = p0.WorkerDeploymentSetCurrentVersionOptions
type WorkerDeploymentSetCurrentVersionResponse = p0.WorkerDeploymentSetCurrentVersionResponse
type WorkerDeploymentSetManagerIdentityOptions = p0.WorkerDeploymentSetManagerIdentityOptions
type WorkerDeploymentSetManagerIdentityResponse = p0.WorkerDeploymentSetManagerIdentityResponse
type WorkerDeploymentSetRampingVersionOptions = p0.WorkerDeploymentSetRampingVersionOptions
type WorkerDeploymentSetRampingVersionResponse = p0.WorkerDeploymentSetRampingVersionResponse
type WorkerDeploymentTaskQueueInfo = p0.WorkerDeploymentTaskQueueInfo
type WorkerDeploymentUpdateVersionMetadataOptions = p0.WorkerDeploymentUpdateVersionMetadataOptions
type WorkerDeploymentUpdateVersionMetadataResponse = p0.WorkerDeploymentUpdateVersionMetadataResponse
type WorkerDeploymentVersionDescription = p0.WorkerDeploymentVersionDescription
type WorkerDeploymentVersionDrainageInfo = p0.WorkerDeploymentVersionDrainageInfo
type WorkerDeploymentVersionDrainageStatus = p0.WorkerDeploymentVersionDrainageStatus

const WorkerDeploymentVersionDrainageStatusDrained = 2
const WorkerDeploymentVersionDrainageStatusDraining = 1
const WorkerDeploymentVersionDrainageStatusUnspecified = 0

type WorkerDeploymentVersionInfo = p0.WorkerDeploymentVersionInfo
type WorkerDeploymentVersionSummary = p0.WorkerDeploymentVersionSummary
type WorkerTaskReachability = p0.WorkerTaskReachability
type WorkerVersionCapabilities = p0.WorkerVersionCapabilities
type WorkerVersioningMode = p0.WorkerVersioningMode

const WorkerVersioningModeUnspecified = 0
const WorkerVersioningModeUnversioned = 1
const WorkerVersioningModeVersioned = 2

type WorkerVersioningRules = p0.WorkerVersioningRules
type WorkflowExecutionDescription = p0.WorkflowExecutionDescription
type WorkflowExecutionMetadata = p0.WorkflowExecutionMetadata
type WorkflowExecutionOptions = p0.WorkflowExecutionOptions
type WorkflowExecutionOptionsChanges = p0.WorkflowExecutionOptionsChanges
type WorkflowRun = p0.WorkflowRun
type WorkflowRunGetOptions = p0.WorkflowRunGetOptions
type WorkflowServiceProxyOptions struct {
	Client                  p2.WorkflowServiceClient
	DisableHeaderForwarding bool
}
type WorkflowUpdateHandle = p0.WorkflowUpdateHandle
type WorkflowUpdateServiceTimeoutOrCanceledError = p0.WorkflowUpdateServiceTimeoutOrCanceledError
type WorkflowUpdateStage = p0.WorkflowUpdateStage

const WorkflowUpdateStageAccepted p0.WorkflowUpdateStage = 2
const WorkflowUpdateStageAdmitted p0.WorkflowUpdateStage = 1
const WorkflowUpdateStageCompleted p0.WorkflowUpdateStage = 3
const WorkflowUpdateStageUnspecified p0.WorkflowUpdateStage = 0
