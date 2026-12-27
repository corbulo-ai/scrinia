// Declarations of go.temporal.io/sdk/worker at v1.39.0 (declarations only, no body).

package worker

import (
	p6 "context"
	p3 "github.com/nexus-rpc/sdk-go/nexus"
	p8 "go.temporal.io/api/history/v1"
	p7 "go.temporal.io/api/workflowservice/v1"
	p0 "go.temporal.io/sdk/activity"
	p2 "go.temporal.io/sdk/client"
	p1 "go.temporal.io/sdk/internal"
	p5 "go.temporal.io/sdk/log"
	p4 "go.temporal.io/sdk/workflow"
)

type ActivityRegistry interface {
	RegisterActivity(a interface{})
	RegisterActivityWithOptions(a interface{}, options p0.RegisterOptions)
	RegisterDynamicActivity(a interface{}, options p0.DynamicRegisterOptions)
}

const BlockWorkflow p1.WorkflowPanicPolicy = 0

type CompositeTunerOptions = p1.CompositeTunerOptions
type DeploymentOptions = p1.WorkerDeploymentOptions

func EnableVerboseLogging(enable bool)

var ErrWorkerShutdown error

const FailWorkflow p1.WorkflowPanicPolicy = 1

type FixedSizeTunerOptions = p1.FixedSizeTunerOptions

func InterruptCh() <-chan interface{}
func New(client p2.Client, taskQueue string, options Options) Worker
func NewCompositeTuner(options CompositeTunerOptions) (WorkerTuner, error)
func NewFixedSizeSlotSupplier(numSlots int) (SlotSupplier, error)
func NewFixedSizeTuner(options FixedSizeTunerOptions) (WorkerTuner, error)
func NewPollerBehaviorAutoscaling(options PollerBehaviorAutoscalingOptions) PollerBehavior
func NewPollerBehaviorSimpleMaximum(options PollerBehaviorSimpleMaximumOptions) PollerBehavior
func NewWorkflowReplayer() WorkflowReplayer
func NewWorkflowReplayerWithOptions(options WorkflowReplayerOptions) (WorkflowReplayer, error)

type NexusServiceRegistry interface{ RegisterNexusService(*p3.Service) }
type Options = p1.WorkerOptions
type Plugin = p1.WorkerPlugin
type PluginBase = p1.WorkerPluginBase
type PluginConfigureWorkerOptions = p1.WorkerPluginConfigureWorkerOptions
type PluginConfigureWorkerRegistryOptions = p1.WorkerPluginConfigureWorkerRegistryOptions
type PluginConfigureWorkflowReplayerOptions = p1.WorkerPluginConfigureWorkflowReplayerOptions
type PluginConfigureWorkflowReplayerRegistryOptions = p1.WorkerPluginConfigureWorkflowReplayerRegistryOptions
type PluginReplayWorkflowOptions = p1.WorkerPluginReplayWorkflowOptions
type PluginStartWorkerOptions = p1.WorkerPluginStartWorkerOptions
type PluginStopWorkerOptions = p1.WorkerPluginStopWorkerOptions
type PollerBehavior = p1.PollerBehavior
type PollerBehaviorAutoscalingOptions = p1.PollerBehaviorAutoscalingOptions
type PollerBehaviorSimpleMaximumOptions = p1.PollerBehaviorSimpleMaximumOptions

func PurgeStickyWorkflowCache()

type Registry interface {
	WorkflowRegistry
	ActivityRegistry
	NexusServiceRegistry
}
type ReplayWorkflowHistoryOptions = p1.ReplayWorkflowHistoryOptions

func SetBinaryChecksum(checksum string)
func SetStickyWorkflowCacheSize(cacheSize int)

type SlotMarkUsedInfo = p1.SlotMarkUsedInfo
type SlotPermit = p1.SlotPermit
type SlotReleaseInfo = p1.SlotReleaseInfo
type SlotReservationInfo = p1.SlotReservationInfo
type SlotSupplier = p1.SlotSupplier
type Worker interface {
	Run(interruptCh <-chan interface{}) error
	Start() error
	Stop()
	Registry
}
type WorkerDeploymentVersion = p1.WorkerDeploymentVersion
type WorkerTuner = p1.WorkerTuner
type WorkflowPanicPolicy = p1.WorkflowPanicPolicy
type WorkflowRegistry interface {
	RegisterDynamicWorkflow(w interface{}, options p4.DynamicRegisterOptions)
	RegisterWorkflow(w interface{})
	RegisterWorkflowWithOptions(w interface{}, options p4.RegisterOptions)
}
type WorkflowReplayer interface {
	RegisterDynamicWorkflow(w interface{}, options p4.DynamicRegisterOptions)
	RegisterWorkflow(w interface{})
	RegisterWorkflowWithOptions(w interface{}, options p4.RegisterOptions)
	ReplayPartialWorkflowHistoryFromJSONFile(logger p5.Logger, jsonfileName string, lastEventID int64) error
	ReplayWorkflowExecution(ctx p6.Context, service p7.WorkflowServiceClient, logger p5.Logger, namespace string, execution p4.Execution) error
	ReplayWorkflowHistory(logger p5.Logger, history *p8.History) error
	ReplayWorkflowHistoryFromJSONFile(logger p5.Logger, jsonfileName string) error
	ReplayWorkflowHistoryWithOptions(logger p5.Logger, history *p8.History, options ReplayWorkflowHistoryOptions) error
}
type WorkflowReplayerOptions = p1.WorkflowReplayerOptions
