// Declarations of google.golang.org/grpc/credentials at v1.78.0 (declarations only, no body).

package credentials

import (
	p1 "context"
	p3 "crypto/tls"
	p2 "crypto/x509"
	p0 "google.golang.org/grpc/attributes"
	p4 "google.golang.org/protobuf/proto"
	p6 "net"
	p5 "net/url"
)

type AuthInfo interface{ AuthType() string }
type AuthorityValidator interface{ ValidateAuthority(authority string) error }
type Bundle interface {
	NewWithMode(mode string) (Bundle, error)
	PerRPCCredentials() PerRPCCredentials
	TransportCredentials() TransportCredentials
}
type ChannelzSecurityInfo interface{ GetSecurityValue() ChannelzSecurityValue }
type ChannelzSecurityValue interface{ isChannelzSecurityValue() }

func CheckSecurityLevel(ai AuthInfo, level SecurityLevel) error

type ClientHandshakeInfo struct{ Attributes *p0.Attributes }

func ClientHandshakeInfoFromContext(ctx p1.Context) ClientHandshakeInfo

type CommonAuthInfo struct{ SecurityLevel SecurityLevel }

func (CommonAuthInfo) GetCommonAuthInfo() CommonAuthInfo

var ErrConnDispatched error

const IntegrityOnly SecurityLevel = 2
const InvalidSecurityLevel SecurityLevel = 0

func NewClientTLSFromCert(cp *p2.CertPool, serverNameOverride string) TransportCredentials
func NewClientTLSFromFile(certFile string, serverNameOverride string) (TransportCredentials, error)
func NewContextWithRequestInfo(ctx p1.Context, ri RequestInfo) p1.Context
func NewServerTLSFromCert(cert *p3.Certificate) TransportCredentials
func NewServerTLSFromFile(certFile string, keyFile string) (TransportCredentials, error)
func NewTLS(c *p3.Config) TransportCredentials

const NoSecurity SecurityLevel = 1

type OtherChannelzSecurityValue struct {
	ChannelzSecurityValue
	Name  string
	Value p4.Message
}
type PerRPCCredentials interface {
	GetRequestMetadata(ctx p1.Context, uri ...string) (map[string]string, error)
	RequireTransportSecurity() bool
}

const PrivacyAndIntegrity SecurityLevel = 3

type ProtocolInfo struct {
	ProtocolVersion  string
	SecurityProtocol string
	SecurityVersion  string
	ServerName       string
}
type RequestInfo struct {
	Method   string
	AuthInfo AuthInfo
}

func RequestInfoFromContext(ctx p1.Context) (ri RequestInfo, ok bool)

type SecurityLevel int

func (SecurityLevel) String() string

type TLSChannelzSecurityValue struct {
	ChannelzSecurityValue
	StandardName      string
	LocalCertificate  []byte
	RemoteCertificate []byte
}
type TLSInfo struct {
	State p3.ConnectionState
	CommonAuthInfo
	SPIFFEID *p5.URL
}

func (TLSInfo) AuthType() string
func (TLSInfo) ValidateAuthority(authority string) error
func (TLSInfo) GetSecurityValue() ChannelzSecurityValue

type TransportCredentials interface {
	ClientHandshake(p1.Context, string, p6.Conn) (p6.Conn, AuthInfo, error)
	Clone() TransportCredentials
	Info() ProtocolInfo
	OverrideServerName(string) error
	ServerHandshake(p6.Conn) (p6.Conn, AuthInfo, error)
}
