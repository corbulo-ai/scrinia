// Declarations of go.temporal.io/sdk/internal/common/metrics at v1.39.0 (declarations only, no body).

package metrics

import (
	p2 "google.golang.org/grpc"
	p3 "google.golang.org/grpc/codes"
	p0 "sync"
	p1 "time"
)

const ActivityExecutionFailedCounter = "temporal_activity_execution_failed"
const ActivityExecutionLatency = "temporal_activity_execution_latency"
const ActivityPollNoTaskCounter = "temporal_activity_poll_no_task"
const ActivityScheduleToStartLatency = "temporal_activity_schedule_to_start_latency"
const ActivitySucceedEndToEndLatency = "temporal_activity_succeed_endtoend_latency"

func ActivityTags(workflowType string, activityType string, taskQueueName string) map[string]string

const ActivityTaskErrorCounter = "temporal_activity_task_error"
const ActivityTypeNameTagName = "activity_type"

type CapturedCounter struct {
	CapturedMetricMeta
	value int64
}

func (*CapturedCounter) Inc(d int64)
func (*CapturedCounter) Value() int64

type CapturedGauge struct {
	CapturedMetricMeta
	value     float64
	valueLock p0.RWMutex
}

func (*CapturedGauge) Update(d float64)
func (*CapturedGauge) Value() float64

type CapturedMetricMeta struct {
	Name string
	Tags map[string]string
}

func (*CapturedMetricMeta) equalTags(other map[string]string) bool

type CapturedTimer struct {
	CapturedMetricMeta
	value int64
	count int64
}

func (*CapturedTimer) Record(d p1.Duration)
func (*CapturedTimer) Value() p1.Duration
func (*CapturedTimer) Count() int64

type CapturingHandler struct {
	*capturedInfo
	tags map[string]string
}

func (*CapturingHandler) Clear()
func (*CapturingHandler) WithTags(tags map[string]string) Handler
func (*CapturingHandler) Counter(name string) Counter
func (*CapturingHandler) Counters() []*CapturedCounter
func (*CapturingHandler) Gauge(name string) Gauge
func (*CapturingHandler) Gauges() []*CapturedGauge
func (*CapturingHandler) Timer(name string) Timer
func (*CapturingHandler) Timers() []*CapturedTimer

const CauseTagName = "cause"
const ClientTagName = "client_name"
const ClientTagValue = "temporal_go"
const CorruptedSignalsCounter = "temporal_corrupted_signals"

type Counter interface{ Inc(int64) }
type CounterFunc func(int64)

func (CounterFunc) Inc(d int64)

const FailureReasonTagName = "failure_reason"

type Gauge interface{ Update(float64) }
type GaugeFunc func(float64)

func (GaugeFunc) Update(d float64)

type Handler interface {
	Counter(name string) Counter
	Gauge(name string) Gauge
	Timer(name string) Timer
	WithTags(map[string]string) Handler
}
type HandlerContextKey struct{}

const LocalActivityCanceledCounter = "temporal_local_activity_canceled"
const LocalActivityErrorCounter = "temporal_local_activity_error"
const LocalActivityExecutionCanceledCounter = "temporal_local_activity_execution_cancelled"
const LocalActivityExecutionFailedCounter = "temporal_local_activity_execution_failed"
const LocalActivityExecutionLatency = "temporal_local_activity_execution_latency"
const LocalActivityFailedCounter = "temporal_local_activity_failed"
const LocalActivitySucceedEndToEndLatency = "temporal_local_activity_succeed_endtoend_latency"

func LocalActivityTags(workflowType string, activityType string) map[string]string

const LocalActivityTotalCounter = "temporal_local_activity_total"

type LongPollContextKey struct{}

const NamespaceTagName = "namespace"

func NewCapturingHandler() *CapturingHandler
func NewGRPCInterceptor(defaultHandler Handler, suffix string, disableRequestFailCodes bool) p2.UnaryClientInterceptor
func NewReplayAwareHandler(replay *bool, underlying Handler) Handler

const NexusOperationTagName = "nexus_operation"
const NexusPollNoTaskCounter = "temporal_nexus_poll_no_task"
const NexusServiceTagName = "nexus_service"

func NexusTags(service string, operation string, taskQueueName string) map[string]string

const NexusTaskEndToEndLatency = "temporal_nexus_task_endtoend_latency"
const NexusTaskExecutionFailedCounter = "temporal_nexus_task_execution_failed"
const NexusTaskExecutionLatency = "temporal_nexus_task_execution_latency"

func NexusTaskFailureTags(reason string) map[string]string

const NexusTaskScheduleToStartLatency = "temporal_nexus_task_schedule_to_start_latency"
const NoneTagValue = "none"

var NopHandler Handler

const NumPoller = "temporal_num_pollers"
const OperationTagName = "operation"
const PollerStartCounter = "temporal_poller_start"

func PollerTags(pollerType string) map[string]string

const PollerTypeActivityTask = "activity_task"
const PollerTypeNexusTask = "nexus_task"
const PollerTypeTagName = "poller_type"
const PollerTypeWorkflowStickyTask = "workflow_sticky_task"
const PollerTypeWorkflowTask = "workflow_task"

func RPCTags(workflowType string, activityType string, taskQueueName string) map[string]string

const RequestFailureCode = "status_code"

func RequestFailureCodeTags(statusCode p3.Code) map[string]string
func RootTags(namespace string) map[string]string

const StickyCacheHit = "temporal_sticky_cache_hit"
const StickyCacheMiss = "temporal_sticky_cache_miss"
const StickyCacheSize = "temporal_sticky_cache_size"
const StickyCacheTotalForcedEviction = "temporal_sticky_cache_total_forced_eviction"
const TaskQueueTagName = "task_queue"

func TaskQueueTags(taskQueue string) map[string]string

const TemporalLongRequest = "temporal_long_request"
const TemporalLongRequestFailure = "temporal_long_request_failure"
const TemporalLongRequestLatency = "temporal_long_request_latency"
const TemporalLongRequestResourceExhausted = "temporal_long_request_resource_exhausted"
const TemporalMetricsPrefix = "temporal_"
const TemporalRequest = "temporal_request"
const TemporalRequestFailure = "temporal_request_failure"
const TemporalRequestLatency = "temporal_request_latency"
const TemporalRequestResourceExhausted = "temporal_request_resource_exhausted"

type Timer interface{ Record(p1.Duration) }
type TimerFunc func(p1.Duration)

func (TimerFunc) Record(d p1.Duration)

const UnregisteredActivityInvocationCounter = "temporal_unregistered_activity_invocation"
const WorkerStartCounter = "temporal_worker_start"

func WorkerTags(workerType string) map[string]string

const WorkerTaskSlotsAvailable = "temporal_worker_task_slots_available"
const WorkerTaskSlotsUsed = "temporal_worker_task_slots_used"
const WorkerTypeTagName = "worker_type"
const WorkflowActiveThreadCount = "temporal_workflow_active_thread_count"
const WorkflowCanceledCounter = "temporal_workflow_canceled"
const WorkflowCompletedCounter = "temporal_workflow_completed"
const WorkflowContinueAsNewCounter = "temporal_workflow_continue_as_new"
const WorkflowEndToEndLatency = "temporal_workflow_endtoend_latency"
const WorkflowFailedCounter = "temporal_workflow_failed"

func WorkflowTags(workflowType string) map[string]string

const WorkflowTaskExecutionFailureCounter = "temporal_workflow_task_execution_failed"
const WorkflowTaskExecutionLatency = "temporal_workflow_task_execution_latency"

func WorkflowTaskFailedTags(reason string) map[string]string

const WorkflowTaskNoCompletionCounter = "temporal_workflow_task_no_completion"
const WorkflowTaskQueuePollEmptyCounter = "temporal_workflow_task_queue_poll_empty"
const WorkflowTaskQueuePollSucceedCounter = "temporal_workflow_task_queue_poll_succeed"
const WorkflowTaskReplayLatency = "temporal_workflow_task_replay_latency"
const WorkflowTaskScheduleToStartLatency = "temporal_workflow_task_schedule_to_start_latency"
const WorkflowTypeNameTagName = "workflow_type"

type capturedInfo struct {
	sliceLock p0.RWMutex
	counters  []*CapturedCounter
	gauges    []*CapturedGauge
	timers    []*CapturedTimer
}
