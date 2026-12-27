// Declarations of github.com/labstack/echo/v4 at v4.11.4 (declarations only, no body).

package echo

import (
	p13 "bufio"
	p10 "context"
	p15 "encoding"
	p14 "encoding/json"
	p5 "github.com/labstack/gommon/color"
	p12 "github.com/labstack/gommon/log"
	p8 "golang.org/x/crypto/acme/autocert"
	p9 "golang.org/x/net/http2"
	p3 "io"
	p11 "io/fs"
	p6 "log"
	p1 "mime/multipart"
	p7 "net"
	p0 "net/http"
	p2 "net/url"
	p4 "sync"
	p16 "time"
)

type BindUnmarshaler interface{ UnmarshalParam(param string) error }
type Binder interface {
	Bind(i interface{}, c Context) error
}
type BindingError struct {
	Field  string   "json:\"field\""
	Values []string "json:\"-\""
	*HTTPError
}

func (*BindingError) Error() string

const CONNECT = "CONNECT"

type Context interface {
	Attachment(file string, name string) error
	Bind(i interface{}) error
	Blob(code int, contentType string, b []byte) error
	Cookie(name string) (*p0.Cookie, error)
	Cookies() []*p0.Cookie
	Echo() *Echo
	Error(err error)
	File(file string) error
	FormFile(name string) (*p1.FileHeader, error)
	FormParams() (p2.Values, error)
	FormValue(name string) string
	Get(key string) interface{}
	HTML(code int, html string) error
	HTMLBlob(code int, b []byte) error
	Handler() HandlerFunc
	Inline(file string, name string) error
	IsTLS() bool
	IsWebSocket() bool
	JSON(code int, i interface{}) error
	JSONBlob(code int, b []byte) error
	JSONP(code int, callback string, i interface{}) error
	JSONPBlob(code int, callback string, b []byte) error
	JSONPretty(code int, i interface{}, indent string) error
	Logger() Logger
	MultipartForm() (*p1.Form, error)
	NoContent(code int) error
	Param(name string) string
	ParamNames() []string
	ParamValues() []string
	Path() string
	QueryParam(name string) string
	QueryParams() p2.Values
	QueryString() string
	RealIP() string
	Redirect(code int, url string) error
	Render(code int, name string, data interface{}) error
	Request() *p0.Request
	Reset(r *p0.Request, w p0.ResponseWriter)
	Response() *Response
	Scheme() string
	Set(key string, val interface{})
	SetCookie(cookie *p0.Cookie)
	SetHandler(h HandlerFunc)
	SetLogger(l Logger)
	SetParamNames(names ...string)
	SetParamValues(values ...string)
	SetPath(p string)
	SetRequest(r *p0.Request)
	SetResponse(r *Response)
	Stream(code int, contentType string, r p3.Reader) error
	String(code int, s string) error
	Validate(i interface{}) error
	XML(code int, i interface{}) error
	XMLBlob(code int, b []byte) error
	XMLPretty(code int, i interface{}, indent string) error
}

const ContextKeyHeaderAllow = "echo_header_allow"
const DELETE = "DELETE"

type DefaultBinder struct{}

func (*DefaultBinder) BindPathParams(c Context, i interface{}) error
func (*DefaultBinder) BindQueryParams(c Context, i interface{}) error
func (*DefaultBinder) BindBody(c Context, i interface{}) (err error)
func (*DefaultBinder) BindHeaders(c Context, i interface{}) error
func (*DefaultBinder) Bind(i interface{}, c Context) (err error)
func (*DefaultBinder) bindData(destination interface{}, data map[string][]string, tag string) error

type DefaultJSONSerializer struct{}

func (DefaultJSONSerializer) Serialize(c Context, i interface{}, indent string) error
func (DefaultJSONSerializer) Deserialize(c Context, i interface{}) error

type Echo struct {
	filesystem
	common
	startupMutex      p4.RWMutex
	colorer           *p5.Color
	premiddleware     []MiddlewareFunc
	middleware        []MiddlewareFunc
	maxParam          *int
	router            *Router
	routers           map[string]*Router
	pool              p4.Pool
	StdLogger         *p6.Logger
	Server            *p0.Server
	TLSServer         *p0.Server
	Listener          p7.Listener
	TLSListener       p7.Listener
	AutoTLSManager    p8.Manager
	DisableHTTP2      bool
	Debug             bool
	HideBanner        bool
	HidePort          bool
	HTTPErrorHandler  HTTPErrorHandler
	Binder            Binder
	JSONSerializer    JSONSerializer
	Validator         Validator
	Renderer          Renderer
	Logger            Logger
	IPExtractor       IPExtractor
	ListenerNetwork   string
	OnAddRouteHandler func(host string, route Route, handler HandlerFunc, middleware []MiddlewareFunc)
}

func (*Echo) NewContext(r *p0.Request, w p0.ResponseWriter) Context
func (*Echo) Router() *Router
func (*Echo) Routers() map[string]*Router
func (*Echo) DefaultHTTPErrorHandler(err error, c Context)
func (*Echo) Pre(middleware ...MiddlewareFunc)
func (*Echo) Use(middleware ...MiddlewareFunc)
func (*Echo) CONNECT(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) DELETE(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) GET(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) HEAD(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) OPTIONS(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) PATCH(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) POST(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) PUT(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) TRACE(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) RouteNotFound(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Echo) Any(path string, handler HandlerFunc, middleware ...MiddlewareFunc) []*Route
func (*Echo) Match(methods []string, path string, handler HandlerFunc, middleware ...MiddlewareFunc) []*Route
func (*Echo) File(path string, file string, m ...MiddlewareFunc) *Route
func (*Echo) add(host string, method string, path string, handler HandlerFunc, middlewares ...MiddlewareFunc) *Route
func (*Echo) Add(method string, path string, handler HandlerFunc, middleware ...MiddlewareFunc) *Route
func (*Echo) Host(name string, m ...MiddlewareFunc) (g *Group)
func (*Echo) Group(prefix string, m ...MiddlewareFunc) (g *Group)
func (*Echo) URI(handler HandlerFunc, params ...interface{}) string
func (*Echo) URL(h HandlerFunc, params ...interface{}) string
func (*Echo) Reverse(name string, params ...interface{}) string
func (*Echo) Routes() []*Route
func (*Echo) AcquireContext() Context
func (*Echo) ReleaseContext(c Context)
func (*Echo) ServeHTTP(w p0.ResponseWriter, r *p0.Request)
func (*Echo) Start(address string) error
func (*Echo) StartTLS(address string, certFile interface{}, keyFile interface{}) (err error)
func (*Echo) StartAutoTLS(address string) error
func (*Echo) configureTLS(address string)
func (*Echo) StartServer(s *p0.Server) (err error)
func (*Echo) configureServer(s *p0.Server) error
func (*Echo) ListenerAddr() p7.Addr
func (*Echo) TLSListenerAddr() p7.Addr
func (*Echo) StartH2CServer(address string, h2s *p9.Server) error
func (*Echo) Close() error
func (*Echo) Shutdown(ctx p10.Context) error
func (*Echo) findRouter(host string) *Router
func (*Echo) Static(pathPrefix string, fsRoot string) *Route
func (*Echo) StaticFS(pathPrefix string, filesystem p11.FS) *Route
func (*Echo) FileFS(path string, file string, filesystem p11.FS, m ...MiddlewareFunc) *Route

var ErrBadGateway *HTTPError
var ErrBadRequest *HTTPError
var ErrConflict *HTTPError
var ErrCookieNotFound error
var ErrExpectationFailed *HTTPError
var ErrFailedDependency *HTTPError
var ErrForbidden *HTTPError
var ErrGatewayTimeout *HTTPError
var ErrGone *HTTPError
var ErrHTTPVersionNotSupported *HTTPError
var ErrInsufficientStorage *HTTPError
var ErrInternalServerError *HTTPError
var ErrInvalidCertOrKeyType error
var ErrInvalidListenerNetwork error
var ErrInvalidRedirectCode error
var ErrLengthRequired *HTTPError
var ErrLocked *HTTPError
var ErrLoopDetected *HTTPError
var ErrMethodNotAllowed *HTTPError
var ErrMisdirectedRequest *HTTPError
var ErrNetworkAuthenticationRequired *HTTPError
var ErrNotAcceptable *HTTPError
var ErrNotExtended *HTTPError
var ErrNotFound *HTTPError
var ErrNotImplemented *HTTPError
var ErrPaymentRequired *HTTPError
var ErrPreconditionFailed *HTTPError
var ErrPreconditionRequired *HTTPError
var ErrProxyAuthRequired *HTTPError
var ErrRendererNotRegistered error
var ErrRequestHeaderFieldsTooLarge *HTTPError
var ErrRequestTimeout *HTTPError
var ErrRequestURITooLong *HTTPError
var ErrRequestedRangeNotSatisfiable *HTTPError
var ErrServiceUnavailable *HTTPError
var ErrStatusRequestEntityTooLarge *HTTPError
var ErrTeapot *HTTPError
var ErrTooEarly *HTTPError
var ErrTooManyRequests *HTTPError
var ErrUnauthorized *HTTPError
var ErrUnavailableForLegalReasons *HTTPError
var ErrUnprocessableEntity *HTTPError
var ErrUnsupportedMediaType *HTTPError
var ErrUpgradeRequired *HTTPError
var ErrValidatorNotRegistered error
var ErrVariantAlsoNegotiates *HTTPError

func ExtractIPDirect() IPExtractor
func ExtractIPFromRealIPHeader(options ...TrustOption) IPExtractor
func ExtractIPFromXFFHeader(options ...TrustOption) IPExtractor
func FormFieldBinder(c Context) *ValueBinder

const GET = "GET"

func GetPath(r *p0.Request) string

type Group struct {
	common
	host       string
	prefix     string
	middleware []MiddlewareFunc
	echo       *Echo
}

func (*Group) Use(middleware ...MiddlewareFunc)
func (*Group) CONNECT(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) DELETE(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) GET(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) HEAD(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) OPTIONS(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) PATCH(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) POST(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) PUT(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) TRACE(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) Any(path string, handler HandlerFunc, middleware ...MiddlewareFunc) []*Route
func (*Group) Match(methods []string, path string, handler HandlerFunc, middleware ...MiddlewareFunc) []*Route
func (*Group) Group(prefix string, middleware ...MiddlewareFunc) (sg *Group)
func (*Group) File(path string, file string)
func (*Group) RouteNotFound(path string, h HandlerFunc, m ...MiddlewareFunc) *Route
func (*Group) Add(method string, path string, handler HandlerFunc, middleware ...MiddlewareFunc) *Route
func (*Group) Static(pathPrefix string, fsRoot string)
func (*Group) StaticFS(pathPrefix string, filesystem p11.FS)
func (*Group) FileFS(path string, file string, filesystem p11.FS, m ...MiddlewareFunc) *Route

const HEAD = "HEAD"

type HTTPError struct {
	Code     int         "json:\"-\""
	Message  interface{} "json:\"message\""
	Internal error       "json:\"-\""
}

func (*HTTPError) Error() string
func (*HTTPError) SetInternal(err error) *HTTPError
func (*HTTPError) WithInternal(err error) *HTTPError
func (*HTTPError) Unwrap() error

type HTTPErrorHandler func(err error, c Context)
type HandlerFunc func(c Context) error

const HeaderAccept = "Accept"
const HeaderAcceptEncoding = "Accept-Encoding"
const HeaderAccessControlAllowCredentials = "Access-Control-Allow-Credentials"
const HeaderAccessControlAllowHeaders = "Access-Control-Allow-Headers"
const HeaderAccessControlAllowMethods = "Access-Control-Allow-Methods"
const HeaderAccessControlAllowOrigin = "Access-Control-Allow-Origin"
const HeaderAccessControlExposeHeaders = "Access-Control-Expose-Headers"
const HeaderAccessControlMaxAge = "Access-Control-Max-Age"
const HeaderAccessControlRequestHeaders = "Access-Control-Request-Headers"
const HeaderAccessControlRequestMethod = "Access-Control-Request-Method"
const HeaderAllow = "Allow"
const HeaderAuthorization = "Authorization"
const HeaderCacheControl = "Cache-Control"
const HeaderConnection = "Connection"
const HeaderContentDisposition = "Content-Disposition"
const HeaderContentEncoding = "Content-Encoding"
const HeaderContentLength = "Content-Length"
const HeaderContentSecurityPolicy = "Content-Security-Policy"
const HeaderContentSecurityPolicyReportOnly = "Content-Security-Policy-Report-Only"
const HeaderContentType = "Content-Type"
const HeaderCookie = "Cookie"
const HeaderIfModifiedSince = "If-Modified-Since"
const HeaderLastModified = "Last-Modified"
const HeaderLocation = "Location"
const HeaderOrigin = "Origin"
const HeaderReferrerPolicy = "Referrer-Policy"
const HeaderRetryAfter = "Retry-After"
const HeaderServer = "Server"
const HeaderSetCookie = "Set-Cookie"
const HeaderStrictTransportSecurity = "Strict-Transport-Security"
const HeaderUpgrade = "Upgrade"
const HeaderVary = "Vary"
const HeaderWWWAuthenticate = "WWW-Authenticate"
const HeaderXCSRFToken = "X-CSRF-Token"
const HeaderXContentTypeOptions = "X-Content-Type-Options"
const HeaderXCorrelationID = "X-Correlation-Id"
const HeaderXForwardedFor = "X-Forwarded-For"
const HeaderXForwardedProto = "X-Forwarded-Proto"
const HeaderXForwardedProtocol = "X-Forwarded-Protocol"
const HeaderXForwardedSsl = "X-Forwarded-Ssl"
const HeaderXFrameOptions = "X-Frame-Options"
const HeaderXHTTPMethodOverride = "X-HTTP-Method-Override"
const HeaderXRealIP = "X-Real-Ip"
const HeaderXRequestID = "X-Request-Id"
const HeaderXRequestedWith = "X-Requested-With"
const HeaderXUrlScheme = "X-Url-Scheme"
const HeaderXXSSProtection = "X-XSS-Protection"

type IPExtractor func(*p0.Request) string
type JSONSerializer interface {
	Deserialize(c Context, i interface{}) error
	Serialize(c Context, i interface{}, indent string) error
}
type Logger interface {
	Debug(i ...interface{})
	Debugf(format string, args ...interface{})
	Debugj(j p12.JSON)
	Error(i ...interface{})
	Errorf(format string, args ...interface{})
	Errorj(j p12.JSON)
	Fatal(i ...interface{})
	Fatalf(format string, args ...interface{})
	Fatalj(j p12.JSON)
	Info(i ...interface{})
	Infof(format string, args ...interface{})
	Infoj(j p12.JSON)
	Level() p12.Lvl
	Output() p3.Writer
	Panic(i ...interface{})
	Panicf(format string, args ...interface{})
	Panicj(j p12.JSON)
	Prefix() string
	Print(i ...interface{})
	Printf(format string, args ...interface{})
	Printj(j p12.JSON)
	SetHeader(h string)
	SetLevel(v p12.Lvl)
	SetOutput(w p3.Writer)
	SetPrefix(p string)
	Warn(i ...interface{})
	Warnf(format string, args ...interface{})
	Warnj(j p12.JSON)
}

const MIMEApplicationForm = "application/x-www-form-urlencoded"
const MIMEApplicationJSON = "application/json"
const MIMEApplicationJSONCharsetUTF8 = "application/json; charset=UTF-8"
const MIMEApplicationJavaScript = "application/javascript"
const MIMEApplicationJavaScriptCharsetUTF8 = "application/javascript; charset=UTF-8"
const MIMEApplicationMsgpack = "application/msgpack"
const MIMEApplicationProtobuf = "application/protobuf"
const MIMEApplicationXML = "application/xml"
const MIMEApplicationXMLCharsetUTF8 = "application/xml; charset=UTF-8"
const MIMEMultipartForm = "multipart/form-data"
const MIMEOctetStream = "application/octet-stream"
const MIMETextHTML = "text/html"
const MIMETextHTMLCharsetUTF8 = "text/html; charset=UTF-8"
const MIMETextPlain = "text/plain"
const MIMETextPlainCharsetUTF8 = "text/plain; charset=UTF-8"
const MIMETextXML = "text/xml"
const MIMETextXMLCharsetUTF8 = "text/xml; charset=UTF-8"

type Map map[string]interface{}

var MethodNotAllowedHandler func(c Context) error

type MiddlewareFunc func(next HandlerFunc) HandlerFunc

func MustSubFS(currentFs p11.FS, fsRoot string) p11.FS
func New() (e *Echo)
func NewBindingError(sourceParam string, values []string, message interface{}, internalError error) error
func NewHTTPError(code int, message ...interface{}) *HTTPError
func NewResponse(w p0.ResponseWriter, e *Echo) (r *Response)
func NewRouter(e *Echo) *Router

var NotFoundHandler func(c Context) error

const OPTIONS = "OPTIONS"
const PATCH = "PATCH"
const POST = "POST"
const PROPFIND = "PROPFIND"
const PUT = "PUT"

func PathParamsBinder(c Context) *ValueBinder
func QueryParamsBinder(c Context) *ValueBinder

const REPORT = "REPORT"

type Renderer interface {
	Render(p3.Writer, string, interface{}, Context) error
}
type Response struct {
	echo        *Echo
	beforeFuncs []func()
	afterFuncs  []func()
	Writer      p0.ResponseWriter
	Status      int
	Size        int64
	Committed   bool
}

func (*Response) Header() p0.Header
func (*Response) Before(fn func())
func (*Response) After(fn func())
func (*Response) WriteHeader(code int)
func (*Response) Write(b []byte) (n int, err error)
func (*Response) Flush()
func (*Response) Hijack() (p7.Conn, *p13.ReadWriter, error)
func (*Response) Unwrap() p0.ResponseWriter
func (*Response) reset(w p0.ResponseWriter)

type Route struct {
	Method string "json:\"method\""
	Path   string "json:\"path\""
	Name   string "json:\"name\""
}

const RouteNotFound = "echo_route_not_found"

type Router struct {
	tree   *node
	routes map[string]*Route
	echo   *Echo
}

func (*Router) Routes() []*Route
func (*Router) Reverse(name string, params ...interface{}) string
func (*Router) add(method string, path string, name string, h HandlerFunc) *Route
func (*Router) Add(method string, path string, h HandlerFunc)
func (*Router) insert(method string, path string, t kind, rm routeMethod)
func (*Router) Find(method string, path string, c Context)
func StaticDirectoryHandler(fileSystem p11.FS, disablePathUnescaping bool) HandlerFunc
func StaticFileHandler(file string, filesystem p11.FS) HandlerFunc

const TRACE = "TRACE"

func TrustIPRange(ipRange *p7.IPNet) TrustOption
func TrustLinkLocal(v bool) TrustOption
func TrustLoopback(v bool) TrustOption

type TrustOption func(*ipChecker)

func TrustPrivateNet(v bool) TrustOption

type Validator interface{ Validate(i interface{}) error }
type ValueBinder struct {
	failFast   bool
	errors     []error
	ValueFunc  func(sourceParam string) string
	ValuesFunc func(sourceParam string) []string
	ErrorFunc  func(sourceParam string, values []string, message interface{}, internalError error) error
}

func (*ValueBinder) FailFast(value bool) *ValueBinder
func (*ValueBinder) setError(err error)
func (*ValueBinder) BindError() error
func (*ValueBinder) BindErrors() []error
func (*ValueBinder) CustomFunc(sourceParam string, customFunc func(values []string) []error) *ValueBinder
func (*ValueBinder) MustCustomFunc(sourceParam string, customFunc func(values []string) []error) *ValueBinder
func (*ValueBinder) customFunc(sourceParam string, customFunc func(values []string) []error, valueMustExist bool) *ValueBinder
func (*ValueBinder) String(sourceParam string, dest *string) *ValueBinder
func (*ValueBinder) MustString(sourceParam string, dest *string) *ValueBinder
func (*ValueBinder) Strings(sourceParam string, dest *[]string) *ValueBinder
func (*ValueBinder) MustStrings(sourceParam string, dest *[]string) *ValueBinder
func (*ValueBinder) BindUnmarshaler(sourceParam string, dest BindUnmarshaler) *ValueBinder
func (*ValueBinder) MustBindUnmarshaler(sourceParam string, dest BindUnmarshaler) *ValueBinder
func (*ValueBinder) JSONUnmarshaler(sourceParam string, dest p14.Unmarshaler) *ValueBinder
func (*ValueBinder) MustJSONUnmarshaler(sourceParam string, dest p14.Unmarshaler) *ValueBinder
func (*ValueBinder) TextUnmarshaler(sourceParam string, dest p15.TextUnmarshaler) *ValueBinder
func (*ValueBinder) MustTextUnmarshaler(sourceParam string, dest p15.TextUnmarshaler) *ValueBinder
func (*ValueBinder) BindWithDelimiter(sourceParam string, dest interface{}, delimiter string) *ValueBinder
func (*ValueBinder) MustBindWithDelimiter(sourceParam string, dest interface{}, delimiter string) *ValueBinder
func (*ValueBinder) bindWithDelimiter(sourceParam string, dest interface{}, delimiter string, valueMustExist bool) *ValueBinder
func (*ValueBinder) Int64(sourceParam string, dest *int64) *ValueBinder
func (*ValueBinder) MustInt64(sourceParam string, dest *int64) *ValueBinder
func (*ValueBinder) Int32(sourceParam string, dest *int32) *ValueBinder
func (*ValueBinder) MustInt32(sourceParam string, dest *int32) *ValueBinder
func (*ValueBinder) Int16(sourceParam string, dest *int16) *ValueBinder
func (*ValueBinder) MustInt16(sourceParam string, dest *int16) *ValueBinder
func (*ValueBinder) Int8(sourceParam string, dest *int8) *ValueBinder
func (*ValueBinder) MustInt8(sourceParam string, dest *int8) *ValueBinder
func (*ValueBinder) Int(sourceParam string, dest *int) *ValueBinder
func (*ValueBinder) MustInt(sourceParam string, dest *int) *ValueBinder
func (*ValueBinder) intValue(sourceParam string, dest interface{}, bitSize int, valueMustExist bool) *ValueBinder
func (*ValueBinder) int(sourceParam string, value string, dest interface{}, bitSize int) *ValueBinder
func (*ValueBinder) intsValue(sourceParam string, dest interface{}, valueMustExist bool) *ValueBinder
func (*ValueBinder) ints(sourceParam string, values []string, dest interface{}) *ValueBinder
func (*ValueBinder) Int64s(sourceParam string, dest *[]int64) *ValueBinder
func (*ValueBinder) MustInt64s(sourceParam string, dest *[]int64) *ValueBinder
func (*ValueBinder) Int32s(sourceParam string, dest *[]int32) *ValueBinder
func (*ValueBinder) MustInt32s(sourceParam string, dest *[]int32) *ValueBinder
func (*ValueBinder) Int16s(sourceParam string, dest *[]int16) *ValueBinder
func (*ValueBinder) MustInt16s(sourceParam string, dest *[]int16) *ValueBinder
func (*ValueBinder) Int8s(sourceParam string, dest *[]int8) *ValueBinder
func (*ValueBinder) MustInt8s(sourceParam string, dest *[]int8) *ValueBinder
func (*ValueBinder) Ints(sourceParam string, dest *[]int) *ValueBinder
func (*ValueBinder) MustInts(sourceParam string, dest *[]int) *ValueBinder
func (*ValueBinder) Uint64(sourceParam string, dest *uint64) *ValueBinder
func (*ValueBinder) MustUint64(sourceParam string, dest *uint64) *ValueBinder
func (*ValueBinder) Uint32(sourceParam string, dest *uint32) *ValueBinder
func (*ValueBinder) MustUint32(sourceParam string, dest *uint32) *ValueBinder
func (*ValueBinder) Uint16(sourceParam string, dest *uint16) *ValueBinder
func (*ValueBinder) MustUint16(sourceParam string, dest *uint16) *ValueBinder
func (*ValueBinder) Uint8(sourceParam string, dest *uint8) *ValueBinder
func (*ValueBinder) MustUint8(sourceParam string, dest *uint8) *ValueBinder
func (*ValueBinder) Byte(sourceParam string, dest *byte) *ValueBinder
func (*ValueBinder) MustByte(sourceParam string, dest *byte) *ValueBinder
func (*ValueBinder) Uint(sourceParam string, dest *uint) *ValueBinder
func (*ValueBinder) MustUint(sourceParam string, dest *uint) *ValueBinder
func (*ValueBinder) uintValue(sourceParam string, dest interface{}, bitSize int, valueMustExist bool) *ValueBinder
func (*ValueBinder) uint(sourceParam string, value string, dest interface{}, bitSize int) *ValueBinder
func (*ValueBinder) uintsValue(sourceParam string, dest interface{}, valueMustExist bool) *ValueBinder
func (*ValueBinder) uints(sourceParam string, values []string, dest interface{}) *ValueBinder
func (*ValueBinder) Uint64s(sourceParam string, dest *[]uint64) *ValueBinder
func (*ValueBinder) MustUint64s(sourceParam string, dest *[]uint64) *ValueBinder
func (*ValueBinder) Uint32s(sourceParam string, dest *[]uint32) *ValueBinder
func (*ValueBinder) MustUint32s(sourceParam string, dest *[]uint32) *ValueBinder
func (*ValueBinder) Uint16s(sourceParam string, dest *[]uint16) *ValueBinder
func (*ValueBinder) MustUint16s(sourceParam string, dest *[]uint16) *ValueBinder
func (*ValueBinder) Uint8s(sourceParam string, dest *[]uint8) *ValueBinder
func (*ValueBinder) MustUint8s(sourceParam string, dest *[]uint8) *ValueBinder
func (*ValueBinder) Uints(sourceParam string, dest *[]uint) *ValueBinder
func (*ValueBinder) MustUints(sourceParam string, dest *[]uint) *ValueBinder
func (*ValueBinder) Bool(sourceParam string, dest *bool) *ValueBinder
func (*ValueBinder) MustBool(sourceParam string, dest *bool) *ValueBinder
func (*ValueBinder) boolValue(sourceParam string, dest *bool, valueMustExist bool) *ValueBinder
func (*ValueBinder) bool(sourceParam string, value string, dest *bool) *ValueBinder
func (*ValueBinder) boolsValue(sourceParam string, dest *[]bool, valueMustExist bool) *ValueBinder
func (*ValueBinder) bools(sourceParam string, values []string, dest *[]bool) *ValueBinder
func (*ValueBinder) Bools(sourceParam string, dest *[]bool) *ValueBinder
func (*ValueBinder) MustBools(sourceParam string, dest *[]bool) *ValueBinder
func (*ValueBinder) Float64(sourceParam string, dest *float64) *ValueBinder
func (*ValueBinder) MustFloat64(sourceParam string, dest *float64) *ValueBinder
func (*ValueBinder) Float32(sourceParam string, dest *float32) *ValueBinder
func (*ValueBinder) MustFloat32(sourceParam string, dest *float32) *ValueBinder
func (*ValueBinder) floatValue(sourceParam string, dest interface{}, bitSize int, valueMustExist bool) *ValueBinder
func (*ValueBinder) float(sourceParam string, value string, dest interface{}, bitSize int) *ValueBinder
func (*ValueBinder) floatsValue(sourceParam string, dest interface{}, valueMustExist bool) *ValueBinder
func (*ValueBinder) floats(sourceParam string, values []string, dest interface{}) *ValueBinder
func (*ValueBinder) Float64s(sourceParam string, dest *[]float64) *ValueBinder
func (*ValueBinder) MustFloat64s(sourceParam string, dest *[]float64) *ValueBinder
func (*ValueBinder) Float32s(sourceParam string, dest *[]float32) *ValueBinder
func (*ValueBinder) MustFloat32s(sourceParam string, dest *[]float32) *ValueBinder
func (*ValueBinder) Time(sourceParam string, dest *p16.Time, layout string) *ValueBinder
func (*ValueBinder) MustTime(sourceParam string, dest *p16.Time, layout string) *ValueBinder
func (*ValueBinder) time(sourceParam string, dest *p16.Time, layout string, valueMustExist bool) *ValueBinder
func (*ValueBinder) Times(sourceParam string, dest *[]p16.Time, layout string) *ValueBinder
func (*ValueBinder) MustTimes(sourceParam string, dest *[]p16.Time, layout string) *ValueBinder
func (*ValueBinder) times(sourceParam string, dest *[]p16.Time, layout string, valueMustExist bool) *ValueBinder
func (*ValueBinder) Duration(sourceParam string, dest *p16.Duration) *ValueBinder
func (*ValueBinder) MustDuration(sourceParam string, dest *p16.Duration) *ValueBinder
func (*ValueBinder) duration(sourceParam string, dest *p16.Duration, valueMustExist bool) *ValueBinder
func (*ValueBinder) Durations(sourceParam string, dest *[]p16.Duration) *ValueBinder
func (*ValueBinder) MustDurations(sourceParam string, dest *[]p16.Duration) *ValueBinder
func (*ValueBinder) durationsValue(sourceParam string, dest *[]p16.Duration, valueMustExist bool) *ValueBinder
func (*ValueBinder) durations(sourceParam string, values []string, dest *[]p16.Duration) *ValueBinder
func (*ValueBinder) UnixTime(sourceParam string, dest *p16.Time) *ValueBinder
func (*ValueBinder) MustUnixTime(sourceParam string, dest *p16.Time) *ValueBinder
func (*ValueBinder) UnixTimeMilli(sourceParam string, dest *p16.Time) *ValueBinder
func (*ValueBinder) MustUnixTimeMilli(sourceParam string, dest *p16.Time) *ValueBinder
func (*ValueBinder) UnixTimeNano(sourceParam string, dest *p16.Time) *ValueBinder
func (*ValueBinder) MustUnixTimeNano(sourceParam string, dest *p16.Time) *ValueBinder
func (*ValueBinder) unixTime(sourceParam string, dest *p16.Time, valueMustExist bool, precision p16.Duration) *ValueBinder

const Version = "4.11.4"

func WrapHandler(h p0.Handler) HandlerFunc
func WrapMiddleware(m func(p0.Handler) p0.Handler) MiddlewareFunc

type children []*node
type common struct{}

func (common) file(path string, file string, get func(string, HandlerFunc, ...MiddlewareFunc) *Route, m ...MiddlewareFunc) *Route

type filesystem struct{ Filesystem p11.FS }
type ipChecker struct {
	trustLoopback    bool
	trustLinkLocal   bool
	trustPrivateNet  bool
	trustExtraRanges []*p7.IPNet
}

func (*ipChecker) trust(ip p7.IP) bool

type kind uint8
type node struct {
	kind            kind
	label           byte
	prefix          string
	parent          *node
	staticChildren  children
	originalPath    string
	methods         *routeMethods
	paramChild      *node
	anyChild        *node
	paramsCount     int
	isLeaf          bool
	isHandler       bool
	notFoundHandler *routeMethod
}

func (*node) addStaticChild(c *node)
func (*node) findStaticChild(l byte) *node
func (*node) findChildWithLabel(l byte) *node
func (*node) addMethod(method string, h *routeMethod)
func (*node) findMethod(method string) *routeMethod

type routeMethod struct {
	ppath   string
	pnames  []string
	handler HandlerFunc
}
type routeMethods struct {
	connect     *routeMethod
	delete      *routeMethod
	get         *routeMethod
	head        *routeMethod
	options     *routeMethod
	patch       *routeMethod
	post        *routeMethod
	propfind    *routeMethod
	put         *routeMethod
	trace       *routeMethod
	report      *routeMethod
	anyOther    map[string]*routeMethod
	allowHeader string
}

func (*routeMethods) isHandler() bool
func (*routeMethods) updateAllowHeader()
