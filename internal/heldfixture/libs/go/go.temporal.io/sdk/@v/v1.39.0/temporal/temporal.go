// Declarations of go.temporal.io/sdk/temporal at v1.39.0 (declarations only, no body).

package temporal

import (
	p2 "go.temporal.io/api/enums/v1"
	p1 "go.temporal.io/sdk/converter"
	p0 "go.temporal.io/sdk/internal"
)

type ActivityError = p0.ActivityError
type ApplicationError = p0.ApplicationError
type ApplicationErrorCategory = p0.ApplicationErrorCategory

const ApplicationErrorCategoryBenign p0.ApplicationErrorCategory = 1
const ApplicationErrorCategoryUnspecified p0.ApplicationErrorCategory = 0

type ApplicationErrorOptions = p0.ApplicationErrorOptions
type CanceledError = p0.CanceledError
type ChildWorkflowExecutionAlreadyStartedError = p0.ChildWorkflowExecutionAlreadyStartedError
type ChildWorkflowExecutionError = p0.ChildWorkflowExecutionError
type DefaultFailureConverter = p0.DefaultFailureConverter
type DefaultFailureConverterOptions = p0.DefaultFailureConverterOptions

var ErrNoData error
var ErrScheduleAlreadyRunning error
var ErrSkipScheduleUpdate error

func GetDefaultFailureConverter() p1.FailureConverter
func IsApplicationError(err error) bool
func IsCanceledError(err error) bool
func IsPanicError(err error) bool
func IsTerminatedError(err error) bool
func IsTimeoutError(err error) bool
func IsWorkflowExecutionAlreadyStartedError(err error) bool

type NamespaceNotFoundError = p0.NamespaceNotFoundError

func NewApplicationError(message string, errType string, details ...interface{}) error
func NewApplicationErrorWithCause(message string, errType string, cause error, details ...interface{}) error
func NewApplicationErrorWithOptions(msg string, errType string, options ApplicationErrorOptions) error
func NewCanceledError(details ...interface{}) error
func NewDefaultFailureConverter(opt DefaultFailureConverterOptions) *DefaultFailureConverter
func NewHeartbeatTimeoutError(details ...interface{}) error
func NewNonRetryableApplicationError(message string, errType string, cause error, details ...interface{}) error
func NewSearchAttributeKeyBool(name string) SearchAttributeKeyBool
func NewSearchAttributeKeyFloat64(name string) SearchAttributeKeyFloat64
func NewSearchAttributeKeyInt64(name string) SearchAttributeKeyInt64
func NewSearchAttributeKeyKeyword(name string) SearchAttributeKeyKeyword
func NewSearchAttributeKeyKeywordList(name string) SearchAttributeKeyKeywordList
func NewSearchAttributeKeyString(name string) SearchAttributeKeyString
func NewSearchAttributeKeyTime(name string) SearchAttributeKeyTime
func NewSearchAttributes(attributes ...SearchAttributeUpdate) SearchAttributes
func NewSimplePlugin(options SimplePluginOptions) (*SimplePlugin, error)
func NewTimeoutError(timeoutType p2.TimeoutType, lastErr error, details ...interface{}) error

type NexusOperationError = p0.NexusOperationError
type PanicError = p0.PanicError
type Priority = p0.Priority
type QueryRejectedError = p0.QueryRejectedError
type RetryPolicy = p0.RetryPolicy

const SDKVersion = "1.39.0"

type SearchAttributeKey = p0.SearchAttributeKey
type SearchAttributeKeyBool = p0.SearchAttributeKeyBool
type SearchAttributeKeyFloat64 = p0.SearchAttributeKeyFloat64
type SearchAttributeKeyInt64 = p0.SearchAttributeKeyInt64
type SearchAttributeKeyKeyword = p0.SearchAttributeKeyKeyword
type SearchAttributeKeyKeywordList = p0.SearchAttributeKeyKeywordList
type SearchAttributeKeyString = p0.SearchAttributeKeyString
type SearchAttributeKeyTime = p0.SearchAttributeKeyTime
type SearchAttributeUpdate = p0.SearchAttributeUpdate
type SearchAttributes = p0.SearchAttributes
type ServerError = p0.ServerError
type SimplePlugin = p0.SimplePlugin
type SimplePluginOptions = p0.SimplePluginOptions
type SimplePluginRunContextAfterOptions = p0.SimplePluginRunContextAfterOptions
type SimplePluginRunContextBeforeOptions = p0.SimplePluginRunContextBeforeOptions
type TerminatedError = p0.TerminatedError
type TimeoutError = p0.TimeoutError
type UnknownExternalWorkflowExecutionError = p0.UnknownExternalWorkflowExecutionError
type VersioningIntent = p0.VersioningIntent

const VersioningIntentCompatible p0.VersioningIntent = 1
const VersioningIntentDefault p0.VersioningIntent = 2
const VersioningIntentInheritBuildID p0.VersioningIntent = 3
const VersioningIntentUnspecified p0.VersioningIntent = 0
const VersioningIntentUseAssignmentRules p0.VersioningIntent = 4

type WorkflowExecutionError = p0.WorkflowExecutionError
