// Declarations of google.golang.org/grpc/internal at v1.78.0 (declarations only, no body).

package internal

import (
	p1 "context"
	p2 "google.golang.org/grpc/connectivity"
	p0 "google.golang.org/grpc/serviceconfig"
	p4 "net"
	p3 "time"
)

var AcceptCompressors any
var AddGlobalDialOptions any
var AddGlobalPerTargetDialOptions any
var AddGlobalServerOptions any
var AddressToTelemetryLabels any
var BalancerUnregister func(name string)
var BinaryLogger any
var BufferPool any
var CanonicalString any
var ChannelzTurnOffForTesting func()
var ClearGlobalDialOptions func()
var ClearGlobalPerTargetDialOptions func()
var ClearGlobalServerOptions func()
var ConnectedAddress any

const CredsBundleModeBackendFromBalancer = "backend-from-balancer"
const CredsBundleModeBalancer = "balancer"
const CredsBundleModeFallback = "fallback"

var DisableGlobalDialOptions any

type EnforceClientConnEmbedding interface{ enforceClientConnEmbedding() }
type EnforceSubConnEmbedding interface{ enforceSubConnEmbedding() }

var EnterIdleModeForTesting any
var EqualServiceConfigForTesting func(a p0.Config, b p0.Config) bool
var ExitIdleModeForTesting any
var FromOutgoingContextRaw any
var GRPCResolverSchemeExtraMetadata string
var GetCertificateProviderBuilder any
var GetServerCredentials any
var GetXDSHandshakeInfoForTesting any
var HealthCheckFunc HealthChecker

type HealthChecker func(ctx p1.Context, newStream func(string) (any, error), setConnectivityState func(p2.State, error), serviceName string) error

var IsRegisteredMethod any
var JoinDialOptions any
var JoinServerOptions any
var KeepaliveMinPingTime p3.Duration
var KeepaliveMinServerPingTime p3.Duration
var MetricsRecorderForServer any

func NetDialerWithTCPKeepalive() *p4.Dialer

var NewStreamWaitingForResolver func()
var NewXDSResolverWithClientForTesting any
var NewXDSResolverWithConfigForTesting any
var NewXDSResolverWithPoolForTesting any
var ORCAAllowAnyMinReportingInterval any
var ParseServiceConfig any

const RLSLoadBalancingPolicyName = "rls_experimental"

var RegisterClientHealthCheckListener any
var ServerFromContext any
var SetBufferPoolingThresholdForTesting any
var SetConnectedAddress any
var SetDefaultBufferPoolForTesting any
var SnapshotMetricRegistryForTesting func() func()
var SubscribeToConnectivityStateChanges any
var TimeAfterFunc func(d p3.Duration, f func()) Timer

type Timer interface{ Stop() bool }

var TriggerXDSResourceNotFoundForTesting any
var UserSetDefaultScheme bool
var WithBinaryLogger any
var WithBufferPool any
