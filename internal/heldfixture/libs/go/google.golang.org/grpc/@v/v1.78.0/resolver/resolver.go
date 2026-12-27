// Declarations of google.golang.org/grpc/resolver at v1.78.0 (declarations only, no body).

package resolver

import (
	p2 "context"
	p0 "google.golang.org/grpc/attributes"
	p1 "google.golang.org/grpc/credentials"
	p4 "google.golang.org/grpc/experimental/stats"
	p5 "google.golang.org/grpc/serviceconfig"
	p3 "net"
	p6 "net/url"
)

type Address struct {
	Addr               string
	ServerName         string
	Attributes         *p0.Attributes
	BalancerAttributes *p0.Attributes
	Metadata           any
}

func (Address) Equal(o Address) bool
func (Address) String() string

type AddressMap = AddressMapV2[any]
type AddressMapV2[T any] struct {
	m map[Address]addressMapEntryList[T]
}

func (*AddressMapV2[T]) Get(addr Address) (value T, ok bool)
func (*AddressMapV2[T]) Set(addr Address, value T)
func (*AddressMapV2[T]) Delete(addr Address)
func (*AddressMapV2[T]) Len() int
func (*AddressMapV2[T]) Keys() []Address
func (*AddressMapV2[T]) Values() []T

type AuthorityOverrider interface{ OverrideAuthority(Target) string }
type BuildOptions struct {
	DisableServiceConfig bool
	DialCreds            p1.TransportCredentials
	CredsBundle          p1.Bundle
	Dialer               func(p2.Context, string) (p3.Conn, error)
	Authority            string
	MetricsRecorder      p4.MetricsRecorder
}
type Builder interface {
	Build(target Target, cc ClientConn, opts BuildOptions) (Resolver, error)
	Scheme() string
}
type ClientConn interface {
	NewAddress(addresses []Address)
	ParseServiceConfig(serviceConfigJSON string) *p5.ParseResult
	ReportError(error)
	UpdateState(State) error
}
type Endpoint struct {
	Addresses  []Address
	Attributes *p0.Attributes
}
type EndpointMap[T any] struct {
	endpoints map[endpointMapKey]endpointData[T]
}

func (*EndpointMap[T]) Get(e Endpoint) (value T, ok bool)
func (*EndpointMap[T]) Set(e Endpoint, value T)
func (*EndpointMap[T]) Len() int
func (*EndpointMap[T]) Keys() []Endpoint
func (*EndpointMap[T]) Values() []T
func (*EndpointMap[T]) Delete(e Endpoint)
func Get(scheme string) Builder
func GetDefaultScheme() string
func NewAddressMap() *AddressMap
func NewAddressMapV2[T any]() *AddressMapV2[T]
func NewEndpointMap[T any]() *EndpointMap[T]
func Register(b Builder)

type ResolveNowOptions struct{}
type Resolver interface {
	Close()
	ResolveNow(ResolveNowOptions)
}

func SetDefaultScheme(scheme string)

type State struct {
	Addresses     []Address
	Endpoints     []Endpoint
	ServiceConfig *p5.ParseResult
	Attributes    *p0.Attributes
}
type Target struct{ URL p6.URL }

func (Target) Endpoint() string
func (Target) String() string
func ValidateEndpoints(endpoints []Endpoint) error

type addressMapEntry[T any] struct {
	addr  Address
	value T
}
type addressMapEntryList[T any] []*addressMapEntry[T]

func (addressMapEntryList[T]) find(addr Address) int

type endpointData[T any] struct {
	decodedKey Endpoint
	value      T
}
type endpointMapKey string
