// Declarations of google.golang.org/grpc/serviceconfig at v1.78.0 (declarations only, no body).

package serviceconfig

type Config interface{ isServiceConfig() }
type LoadBalancingConfig interface{ isLoadBalancingConfig() }
type ParseResult struct {
	Config Config
	Err    error
}
