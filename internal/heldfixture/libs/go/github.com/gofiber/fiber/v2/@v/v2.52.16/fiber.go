// Declarations of github.com/gofiber/fiber/v2 at v2.52.16 (declarations only, no body).

package fiber

import (
	p6 "context"
	p4 "crypto/tls"
	p9 "crypto/x509"
	p13 "encoding/json"
	p11 "github.com/gofiber/fiber/v2/internal/schema"
	p3 "github.com/gofiber/fiber/v2/utils"
	p0 "github.com/valyala/fasthttp"
	p2 "io"
	p12 "mime/multipart"
	p8 "net"
	p7 "net/http"
	p14 "reflect"
	p10 "regexp"
	p5 "sync"
	p1 "time"
)

func AcquireAgent() *Agent
func AcquireArgs() *Args
func AcquireClient() *Client
func AcquireFormFile() *FormFile
func AcquireResponse() *Response

type Agent struct {
	Name                     string
	NoDefaultUserAgentHeader bool
	*p0.HostClient
	req               *Request
	resp              *Response
	dest              []byte
	args              *Args
	timeout           p1.Duration
	errs              []error
	formFiles         []*FormFile
	debugWriter       p2.Writer
	mw                multipartWriter
	jsonEncoder       p3.JSONMarshal
	jsonDecoder       p3.JSONUnmarshal
	maxRedirectsCount int
	boundary          string
	reuse             bool
	parsed            bool
}

func (*Agent) Parse() error
func (*Agent) Set(k string, v string) *Agent
func (*Agent) SetBytesK(k []byte, v string) *Agent
func (*Agent) SetBytesV(k string, v []byte) *Agent
func (*Agent) SetBytesKV(k []byte, v []byte) *Agent
func (*Agent) Add(k string, v string) *Agent
func (*Agent) AddBytesK(k []byte, v string) *Agent
func (*Agent) AddBytesV(k string, v []byte) *Agent
func (*Agent) AddBytesKV(k []byte, v []byte) *Agent
func (*Agent) ConnectionClose() *Agent
func (*Agent) UserAgent(userAgent string) *Agent
func (*Agent) UserAgentBytes(userAgent []byte) *Agent
func (*Agent) Cookie(key string, value string) *Agent
func (*Agent) CookieBytesK(key []byte, value string) *Agent
func (*Agent) CookieBytesKV(key []byte, value []byte) *Agent
func (*Agent) Cookies(kv ...string) *Agent
func (*Agent) CookiesBytesKV(kv ...[]byte) *Agent
func (*Agent) Referer(referer string) *Agent
func (*Agent) RefererBytes(referer []byte) *Agent
func (*Agent) ContentType(contentType string) *Agent
func (*Agent) ContentTypeBytes(contentType []byte) *Agent
func (*Agent) Host(host string) *Agent
func (*Agent) HostBytes(host []byte) *Agent
func (*Agent) QueryString(queryString string) *Agent
func (*Agent) QueryStringBytes(queryString []byte) *Agent
func (*Agent) BasicAuth(username string, password string) *Agent
func (*Agent) BasicAuthBytes(username []byte, password []byte) *Agent
func (*Agent) BodyString(bodyString string) *Agent
func (*Agent) Body(body []byte) *Agent
func (*Agent) BodyStream(bodyStream p2.Reader, bodySize int) *Agent
func (*Agent) JSON(v interface{}, ctype ...string) *Agent
func (*Agent) XML(v interface{}) *Agent
func (*Agent) Form(args *Args) *Agent
func (*Agent) FileData(formFiles ...*FormFile) *Agent
func (*Agent) SendFile(filename string, fieldname ...string) *Agent
func (*Agent) SendFiles(filenamesAndFieldnames ...string) *Agent
func (*Agent) Boundary(boundary string) *Agent
func (*Agent) MultipartForm(args *Args) *Agent
func (*Agent) Debug(w ...p2.Writer) *Agent
func (*Agent) Timeout(timeout p1.Duration) *Agent
func (*Agent) Reuse() *Agent
func (*Agent) InsecureSkipVerify() *Agent
func (*Agent) TLSConfig(config *p4.Config) *Agent
func (*Agent) MaxRedirectsCount(count int) *Agent
func (*Agent) JSONEncoder(jsonEncoder p3.JSONMarshal) *Agent
func (*Agent) JSONDecoder(jsonDecoder p3.JSONUnmarshal) *Agent
func (*Agent) Request() *Request
func (*Agent) SetResponse(customResp *Response) *Agent
func (*Agent) Dest(dest []byte) *Agent
func (*Agent) RetryIf(retryIf RetryIfFunc) *Agent
func (*Agent) Bytes() (int, []byte, []error)
func (*Agent) bytes() (code int, body []byte, errs []error)
func (*Agent) String() (int, string, []error)
func (*Agent) Struct(v interface{}) (int, []byte, []error)
func (*Agent) release()
func (*Agent) reset()

type App struct {
	mutex           p5.Mutex
	stack           [][]*Route
	treeStack       []map[string][]*Route
	routesRefreshed bool
	handlersCount   uint32
	pool            p5.Pool
	server          *p0.Server
	config          Config
	getBytes        func(s string) (b []byte)
	getString       func(b []byte) string
	hooks           *Hooks
	latestRoute     *Route
	tlsHandler      *TLSHandler
	mountFields     *mountFields
	configured      Config
}

func (*App) handleTrustedProxy(ipAddress string)
func (*App) SetTLSHandler(tlsHandler *TLSHandler)
func (*App) Name(name string) Router
func (*App) GetRoute(name string) Route
func (*App) GetRoutes(filterUseOption ...bool) []Route
func (*App) Use(args ...interface{}) Router
func (*App) Get(path string, handlers ...Handler) Router
func (*App) Head(path string, handlers ...Handler) Router
func (*App) Post(path string, handlers ...Handler) Router
func (*App) Put(path string, handlers ...Handler) Router
func (*App) Delete(path string, handlers ...Handler) Router
func (*App) Connect(path string, handlers ...Handler) Router
func (*App) Options(path string, handlers ...Handler) Router
func (*App) Trace(path string, handlers ...Handler) Router
func (*App) Patch(path string, handlers ...Handler) Router
func (*App) Add(method string, path string, handlers ...Handler) Router
func (*App) Static(prefix string, root string, config ...Static) Router
func (*App) All(path string, handlers ...Handler) Router
func (*App) Group(prefix string, handlers ...Handler) Router
func (*App) Route(prefix string, fn func(router Router), name ...string) Router
func (*App) Config() Config
func (*App) Handler() p0.RequestHandler
func (*App) Stack() [][]*Route
func (*App) HandlersCount() uint32
func (*App) Shutdown() error
func (*App) ShutdownWithTimeout(timeout p1.Duration) error
func (*App) ShutdownWithContext(ctx p6.Context) error
func (*App) Server() *p0.Server
func (*App) Hooks() *Hooks
func (*App) Test(req *p7.Request, msTimeout ...int) (*p7.Response, error)
func (*App) init() *App
func (*App) ErrorHandler(ctx *Ctx, err error) error
func (*App) serverErrorHandler(fctx *p0.RequestCtx, err error)
func (*App) startupProcess() *App
func (*App) runOnListenHooks(listenData ListenData)
func (*App) AcquireCtx(fctx *p0.RequestCtx) *Ctx
func (*App) ReleaseCtx(c *Ctx)
func (*App) quoteString(raw string) string
func (*App) methodExist(ctx *Ctx) bool
func (*App) isEtagStale(etag string, noneMatchBytes []byte) bool
func (*App) methodInt(s string) int
func (*App) Listener(ln p8.Listener) error
func (*App) Listen(addr string) error
func (*App) ListenTLS(addr string, certFile string, keyFile string) error
func (*App) ListenTLSWithCertificate(addr string, cert p4.Certificate) error
func (*App) ListenMutualTLS(addr string, certFile string, keyFile string, clientCertFile string) error
func (*App) ListenMutualTLSWithCertificate(addr string, cert p4.Certificate, clientCertPool *p9.CertPool) error
func (*App) prepareListenData(addr string, isTLS bool) ListenData
func (*App) startupMessage(addr string, isTLS bool, pids string)
func (*App) printRoutesMessage()
func (*App) Mount(prefix string, subApp *App) Router
func (*App) MountPath() string
func (*App) hasMountedApps() bool
func (*App) mountStartupProcess()
func (*App) generateAppListKeys()
func (*App) appendSubAppLists(appList map[string]*App, parent ...string)
func (*App) processSubAppsRoutes()
func (*App) prefork(network string, addr string, tlsConfig *p4.Config) error
func (*App) next(c *Ctx) (bool, error)
func (*App) handler(rctx *p0.RequestCtx)
func (*App) addPrefixToRoute(prefix string, route *Route) *Route
func (*App) copyRoute(route *Route) *Route
func (*App) register(method string, pathRaw string, group *Group, handlers ...Handler)
func (*App) registerStatic(prefix string, root string, config ...Static)
func (*App) addRoute(method string, route *Route)
func (*App) buildTree() *App

type Args = p0.Args
type Client struct {
	mutex                    p5.RWMutex
	UserAgent                string
	NoDefaultUserAgentHeader bool
	JSONEncoder              p3.JSONMarshal
	JSONDecoder              p3.JSONUnmarshal
}

func (*Client) Get(url string) *Agent
func (*Client) Head(url string) *Agent
func (*Client) Post(url string) *Agent
func (*Client) Put(url string) *Agent
func (*Client) Patch(url string) *Agent
func (*Client) Delete(url string) *Agent
func (*Client) createAgent(method string, url string) *Agent

type Colors struct {
	Black   string
	Red     string
	Green   string
	Yellow  string
	Blue    string
	Magenta string
	Cyan    string
	White   string
	Reset   string
}
type Config struct {
	Prefork                      bool         "json:\"prefork\""
	ServerHeader                 string       "json:\"server_header\""
	StrictRouting                bool         "json:\"strict_routing\""
	CaseSensitive                bool         "json:\"case_sensitive\""
	Immutable                    bool         "json:\"immutable\""
	UnescapePath                 bool         "json:\"unescape_path\""
	ETag                         bool         "json:\"etag\""
	BodyLimit                    int          "json:\"body_limit\""
	Concurrency                  int          "json:\"concurrency\""
	Views                        Views        "json:\"-\""
	ViewsLayout                  string       "json:\"views_layout\""
	PassLocalsToViews            bool         "json:\"pass_locals_to_views\""
	ReadTimeout                  p1.Duration  "json:\"read_timeout\""
	WriteTimeout                 p1.Duration  "json:\"write_timeout\""
	IdleTimeout                  p1.Duration  "json:\"idle_timeout\""
	ReadBufferSize               int          "json:\"read_buffer_size\""
	WriteBufferSize              int          "json:\"write_buffer_size\""
	CompressedFileSuffix         string       "json:\"compressed_file_suffix\""
	ProxyHeader                  string       "json:\"proxy_header\""
	GETOnly                      bool         "json:\"get_only\""
	ErrorHandler                 ErrorHandler "json:\"-\""
	DisableKeepalive             bool         "json:\"disable_keepalive\""
	DisableDefaultDate           bool         "json:\"disable_default_date\""
	DisableDefaultContentType    bool         "json:\"disable_default_content_type\""
	DisableHeaderNormalizing     bool         "json:\"disable_header_normalizing\""
	DisableStartupMessage        bool         "json:\"disable_startup_message\""
	AppName                      string       "json:\"app_name\""
	StreamRequestBody            bool
	DisablePreParseMultipartForm bool
	ReduceMemoryUsage            bool             "json:\"reduce_memory_usage\""
	JSONEncoder                  p3.JSONMarshal   "json:\"-\""
	JSONDecoder                  p3.JSONUnmarshal "json:\"-\""
	XMLEncoder                   p3.XMLMarshal    "json:\"-\""
	Network                      string
	EnableTrustedProxyCheck      bool     "json:\"enable_trusted_proxy_check\""
	TrustedProxies               []string "json:\"trusted_proxies\""
	trustedProxiesMap            map[string]struct{}
	trustedProxyRanges           []*p8.IPNet
	EnableIPValidation           bool   "json:\"enable_ip_validation\""
	EnablePrintRoutes            bool   "json:\"enable_print_routes\""
	ColorScheme                  Colors "json:\"color_scheme\""
	RequestMethods               []string
	EnableSplittingOnParsers     bool "json:\"enable_splitting_on_parsers\""
}
type Constraint struct {
	ID            TypeConstraint
	RegexCompiler *p10.Regexp
	Data          []string
}

func (*Constraint) CheckConstraint(param string) bool

const ConstraintAlpha = "alpha"
const ConstraintBetweenLen = "betweenLen"
const ConstraintBetweenLenLower = "betweenlen"
const ConstraintBool = "bool"
const ConstraintDatetime = "datetime"
const ConstraintFloat = "float"
const ConstraintGuid = "guid"
const ConstraintInt = "int"
const ConstraintLen = "len"
const ConstraintMax = "max"
const ConstraintMaxLen = "maxLen"
const ConstraintMaxLenLower = "maxlen"
const ConstraintMin = "min"
const ConstraintMinLen = "minLen"
const ConstraintMinLenLower = "minlen"
const ConstraintRange = "range"
const ConstraintRegex = "regex"

type ConversionError = p11.ConversionError
type Cookie struct {
	Name        string  "json:\"name\""
	Value       string  "json:\"value\""
	Path        string  "json:\"path\""
	Domain      string  "json:\"domain\""
	MaxAge      int     "json:\"max_age\""
	Expires     p1.Time "json:\"expires\""
	Secure      bool    "json:\"secure\""
	HTTPOnly    bool    "json:\"http_only\""
	SameSite    string  "json:\"same_site\""
	SessionOnly bool    "json:\"session_only\""
}

const CookieSameSiteDisabled = "disabled"
const CookieSameSiteLaxMode = "lax"
const CookieSameSiteNoneMode = "none"
const CookieSameSiteStrictMode = "strict"

type Ctx struct {
	app                 *App
	route               *Route
	indexRoute          int
	indexHandler        int
	method              string
	methodINT           int
	baseURI             string
	path                string
	pathBuffer          []byte
	detectionPath       string
	detectionPathBuffer []byte
	treePath            string
	pathOriginal        string
	values              [30]string
	fasthttp            *p0.RequestCtx
	matched             bool
	viewBindMap         p5.Map
}

func (*Ctx) Accepts(offers ...string) string
func (*Ctx) AcceptsCharsets(offers ...string) string
func (*Ctx) AcceptsEncodings(offers ...string) string
func (*Ctx) AcceptsLanguages(offers ...string) string
func (*Ctx) App() *App
func (*Ctx) Append(field string, values ...string)
func (*Ctx) Attachment(filename ...string)
func (*Ctx) BaseURL() string
func (*Ctx) BodyRaw() []byte
func (*Ctx) tryDecodeBodyInOrder(originalBody *[]byte, encodings []string) ([]byte, uint8, error)
func (*Ctx) Body() []byte
func (*Ctx) BodyParser(out interface{}) error
func (*Ctx) ClearCookie(key ...string)
func (*Ctx) Context() *p0.RequestCtx
func (*Ctx) UserContext() p6.Context
func (*Ctx) SetUserContext(ctx p6.Context)
func (*Ctx) Cookie(cookie *Cookie)
func (*Ctx) Cookies(key string, defaultValue ...string) string
func (*Ctx) CookieParser(out interface{}) error
func (*Ctx) Download(file string, filename ...string) error
func (*Ctx) Request() *p0.Request
func (*Ctx) Response() *p0.Response
func (*Ctx) Format(body interface{}) error
func (*Ctx) FormFile(key string) (*p12.FileHeader, error)
func (*Ctx) FormValue(key string, defaultValue ...string) string
func (*Ctx) Fresh() bool
func (*Ctx) Get(key string, defaultValue ...string) string
func (*Ctx) GetRespHeader(key string, defaultValue ...string) string
func (*Ctx) GetReqHeaders() map[string][]string
func (*Ctx) GetRespHeaders() map[string][]string
func (*Ctx) Hostname() string
func (*Ctx) Port() string
func (*Ctx) IP() string
func (*Ctx) extractIPsFromHeader(header string) []string
func (*Ctx) extractIPFromHeader(header string) string
func (*Ctx) IPs() []string
func (*Ctx) Is(extension string) bool
func (*Ctx) JSON(data interface{}, ctype ...string) error
func (*Ctx) JSONP(data interface{}, callback ...string) error
func (*Ctx) XML(data interface{}) error
func (*Ctx) Links(link ...string)
func (*Ctx) Locals(key interface{}, value ...interface{}) interface{}
func (*Ctx) Location(path string)
func (*Ctx) Method(override ...string) string
func (*Ctx) MultipartForm() (*p12.Form, error)
func (*Ctx) ClientHelloInfo() *p4.ClientHelloInfo
func (*Ctx) Next() error
func (*Ctx) RestartRouting() error
func (*Ctx) OriginalURL() string
func (*Ctx) Params(key string, defaultValue ...string) string
func (*Ctx) AllParams() map[string]string
func (*Ctx) ParamsParser(out interface{}) error
func (*Ctx) ParamsInt(key string, defaultValue ...int) (int, error)
func (*Ctx) Path(override ...string) string
func (*Ctx) Protocol() string
func (*Ctx) Query(key string, defaultValue ...string) string
func (*Ctx) Queries() map[string]string
func (*Ctx) QueryInt(key string, defaultValue ...int) int
func (*Ctx) QueryBool(key string, defaultValue ...bool) bool
func (*Ctx) QueryFloat(key string, defaultValue ...float64) float64
func (*Ctx) QueryParser(out interface{}) error
func (*Ctx) ReqHeaderParser(out interface{}) error
func (*Ctx) parseToStruct(aliasTag string, out interface{}, data map[string][]string) error
func (*Ctx) Range(size int) (Range, error)
func (*Ctx) Redirect(location string, status ...int) error
func (*Ctx) Bind(vars Map) error
func (*Ctx) getLocationFromRoute(route Route, params Map) (string, error)
func (*Ctx) GetRouteURL(routeName string, params Map) (string, error)
func (*Ctx) RedirectToRoute(routeName string, params Map, status ...int) error
func (*Ctx) RedirectBack(fallback string, status ...int) error
func (*Ctx) Render(name string, bind interface{}, layouts ...string) error
func (*Ctx) renderExtensions(bind interface{})
func (*Ctx) Route() *Route
func (*Ctx) SaveFile(fileheader *p12.FileHeader, path string) error
func (*Ctx) SaveFileToStorage(fileheader *p12.FileHeader, path string, storage Storage) error
func (*Ctx) Secure() bool
func (*Ctx) Send(body []byte) error
func (*Ctx) SendFile(file string, compress ...bool) error
func (*Ctx) SendStatus(status int) error
func (*Ctx) SendString(body string) error
func (*Ctx) SendStream(stream p2.Reader, size ...int) error
func (*Ctx) Set(key string, val string)
func (*Ctx) setCanonical(key string, val string)
func (*Ctx) Subdomains(offset ...int) []string
func (*Ctx) Stale() bool
func (*Ctx) Status(status int) *Ctx
func (*Ctx) String() string
func (*Ctx) Type(extension string, charset ...string) *Ctx
func (*Ctx) Vary(fields ...string)
func (*Ctx) Write(p []byte) (int, error)
func (*Ctx) Writef(f string, a ...interface{}) (int, error)
func (*Ctx) WriteString(s string) (int, error)
func (*Ctx) XHR() bool
func (*Ctx) configDependentPaths()
func (*Ctx) IsProxyTrusted() bool
func (*Ctx) isLocalHost(address string) bool
func (*Ctx) IsFromLocal() bool
func (*Ctx) getBody() []byte

const DefaultBodyLimit = 4194304

var DefaultColors Colors

const DefaultCompressedFileSuffix = ".fiber.gz"
const DefaultConcurrency = 262144

func DefaultErrorHandler(c *Ctx, err error) error

var DefaultMethods []string

const DefaultReadBufferSize = 4096
const DefaultWriteBufferSize = 4096

func Delete(url string) *Agent

type EmptyFieldError = p11.EmptyFieldError

var ErrBadGateway *Error
var ErrBadRequest *Error
var ErrConflict *Error
var ErrExpectationFailed *Error
var ErrFailedDependency *Error
var ErrForbidden *Error
var ErrGatewayTimeout *Error
var ErrGone *Error
var ErrHTTPVersionNotSupported *Error
var ErrInsufficientStorage *Error
var ErrInternalServerError *Error
var ErrLengthRequired *Error
var ErrLocked *Error
var ErrLoopDetected *Error
var ErrMethodNotAllowed *Error
var ErrMisdirectedRequest *Error
var ErrNetworkAuthenticationRequired *Error
var ErrNotAcceptable *Error
var ErrNotExtended *Error
var ErrNotFound *Error
var ErrNotImplemented *Error
var ErrPaymentRequired *Error
var ErrPreconditionFailed *Error
var ErrPreconditionRequired *Error
var ErrProxyAuthRequired *Error
var ErrRangeMalformed error
var ErrRangeUnsatisfiable error
var ErrRequestEntityTooLarge *Error
var ErrRequestHeaderFieldsTooLarge *Error
var ErrRequestTimeout *Error
var ErrRequestURITooLong *Error
var ErrRequestedRangeNotSatisfiable *Error
var ErrServiceUnavailable *Error
var ErrTeapot *Error
var ErrTooEarly *Error
var ErrTooManyRequests *Error
var ErrUnauthorized *Error
var ErrUnavailableForLegalReasons *Error
var ErrUnprocessableEntity *Error
var ErrUnsupportedMediaType *Error
var ErrUpgradeRequired *Error
var ErrVariantAlsoNegotiates *Error

type Error struct {
	Code    int    "json:\"code\""
	Message string "json:\"message\""
}

func (*Error) Error() string

type ErrorHandler = func(*Ctx, error) error
type FormFile struct {
	Fieldname   string
	Name        string
	Content     []byte
	autoRelease bool
}

func Get(url string) *Agent
func GetTrimmedParam(param string) string

type Group struct {
	app             *App
	parentGroup     *Group
	name            string
	anyRouteDefined bool
	Prefix          string
}

func (*Group) Name(name string) Router
func (*Group) Use(args ...interface{}) Router
func (*Group) Get(path string, handlers ...Handler) Router
func (*Group) Head(path string, handlers ...Handler) Router
func (*Group) Post(path string, handlers ...Handler) Router
func (*Group) Put(path string, handlers ...Handler) Router
func (*Group) Delete(path string, handlers ...Handler) Router
func (*Group) Connect(path string, handlers ...Handler) Router
func (*Group) Options(path string, handlers ...Handler) Router
func (*Group) Trace(path string, handlers ...Handler) Router
func (*Group) Patch(path string, handlers ...Handler) Router
func (*Group) Add(method string, path string, handlers ...Handler) Router
func (*Group) Static(prefix string, root string, config ...Static) Router
func (*Group) All(path string, handlers ...Handler) Router
func (*Group) Group(prefix string, handlers ...Handler) Router
func (*Group) Route(prefix string, fn func(router Router), name ...string) Router
func (*Group) Mount(prefix string, subApp *App) Router

type Handler = func(*Ctx) error

func Head(url string) *Agent

const HeaderAccept = "Accept"
const HeaderAcceptCH = "Accept-CH"
const HeaderAcceptCHLifetime = "Accept-CH-Lifetime"
const HeaderAcceptCharset = "Accept-Charset"
const HeaderAcceptEncoding = "Accept-Encoding"
const HeaderAcceptLanguage = "Accept-Language"
const HeaderAcceptPatch = "Accept-Patch"
const HeaderAcceptPushPolicy = "Accept-Push-Policy"
const HeaderAcceptRanges = "Accept-Ranges"
const HeaderAcceptSignature = "Accept-Signature"
const HeaderAccessControlAllowCredentials = "Access-Control-Allow-Credentials"
const HeaderAccessControlAllowHeaders = "Access-Control-Allow-Headers"
const HeaderAccessControlAllowMethods = "Access-Control-Allow-Methods"
const HeaderAccessControlAllowOrigin = "Access-Control-Allow-Origin"
const HeaderAccessControlExposeHeaders = "Access-Control-Expose-Headers"
const HeaderAccessControlMaxAge = "Access-Control-Max-Age"
const HeaderAccessControlRequestHeaders = "Access-Control-Request-Headers"
const HeaderAccessControlRequestMethod = "Access-Control-Request-Method"
const HeaderAge = "Age"
const HeaderAllow = "Allow"
const HeaderAltSvc = "Alt-Svc"
const HeaderAuthorization = "Authorization"
const HeaderCacheControl = "Cache-Control"
const HeaderClearSiteData = "Clear-Site-Data"
const HeaderConnection = "Connection"
const HeaderContentDPR = "Content-DPR"
const HeaderContentDisposition = "Content-Disposition"
const HeaderContentEncoding = "Content-Encoding"
const HeaderContentLanguage = "Content-Language"
const HeaderContentLength = "Content-Length"
const HeaderContentLocation = "Content-Location"
const HeaderContentRange = "Content-Range"
const HeaderContentSecurityPolicy = "Content-Security-Policy"
const HeaderContentSecurityPolicyReportOnly = "Content-Security-Policy-Report-Only"
const HeaderContentType = "Content-Type"
const HeaderCookie = "Cookie"
const HeaderCrossOriginResourcePolicy = "Cross-Origin-Resource-Policy"
const HeaderDNT = "DNT"
const HeaderDPR = "DPR"
const HeaderDate = "Date"
const HeaderETag = "ETag"
const HeaderEarlyData = "Early-Data"
const HeaderExpect = "Expect"
const HeaderExpectCT = "Expect-CT"
const HeaderExpires = "Expires"
const HeaderFeaturePolicy = "Feature-Policy"
const HeaderForwarded = "Forwarded"
const HeaderFrom = "From"
const HeaderHost = "Host"
const HeaderIfMatch = "If-Match"
const HeaderIfModifiedSince = "If-Modified-Since"
const HeaderIfNoneMatch = "If-None-Match"
const HeaderIfRange = "If-Range"
const HeaderIfUnmodifiedSince = "If-Unmodified-Since"
const HeaderIndex = "Index"
const HeaderKeepAlive = "Keep-Alive"
const HeaderLargeAllocation = "Large-Allocation"
const HeaderLastEventID = "Last-Event-ID"
const HeaderLastModified = "Last-Modified"
const HeaderLink = "Link"
const HeaderLocation = "Location"
const HeaderMaxForwards = "Max-Forwards"
const HeaderNEL = "NEL"
const HeaderOrigin = "Origin"
const HeaderPermissionsPolicy = "Permissions-Policy"
const HeaderPingFrom = "Ping-From"
const HeaderPingTo = "Ping-To"
const HeaderPragma = "Pragma"
const HeaderProxyAuthenticate = "Proxy-Authenticate"
const HeaderProxyAuthorization = "Proxy-Authorization"
const HeaderPublicKeyPins = "Public-Key-Pins"
const HeaderPublicKeyPinsReportOnly = "Public-Key-Pins-Report-Only"
const HeaderPushPolicy = "Push-Policy"
const HeaderRange = "Range"
const HeaderReferer = "Referer"
const HeaderReferrerPolicy = "Referrer-Policy"
const HeaderReportTo = "Report-To"
const HeaderRetryAfter = "Retry-After"
const HeaderSaveData = "Save-Data"
const HeaderSecWebSocketAccept = "Sec-WebSocket-Accept"
const HeaderSecWebSocketExtensions = "Sec-WebSocket-Extensions"
const HeaderSecWebSocketKey = "Sec-WebSocket-Key"
const HeaderSecWebSocketProtocol = "Sec-WebSocket-Protocol"
const HeaderSecWebSocketVersion = "Sec-WebSocket-Version"
const HeaderServer = "Server"
const HeaderServerTiming = "Server-Timing"
const HeaderSetCookie = "Set-Cookie"
const HeaderSignature = "Signature"
const HeaderSignedHeaders = "Signed-Headers"
const HeaderSourceMap = "SourceMap"
const HeaderStrictTransportSecurity = "Strict-Transport-Security"
const HeaderTE = "TE"
const HeaderTimingAllowOrigin = "Timing-Allow-Origin"
const HeaderTk = "Tk"
const HeaderTrailer = "Trailer"
const HeaderTransferEncoding = "Transfer-Encoding"
const HeaderUpgrade = "Upgrade"
const HeaderUpgradeInsecureRequests = "Upgrade-Insecure-Requests"
const HeaderUserAgent = "User-Agent"
const HeaderVary = "Vary"
const HeaderVia = "Via"
const HeaderViewportWidth = "Viewport-Width"
const HeaderWWWAuthenticate = "WWW-Authenticate"
const HeaderWarning = "Warning"
const HeaderWidth = "Width"
const HeaderXContentTypeOptions = "X-Content-Type-Options"
const HeaderXDNSPrefetchControl = "X-DNS-Prefetch-Control"
const HeaderXDownloadOptions = "X-Download-Options"
const HeaderXForwardedFor = "X-Forwarded-For"
const HeaderXForwardedHost = "X-Forwarded-Host"
const HeaderXForwardedProto = "X-Forwarded-Proto"
const HeaderXForwardedProtocol = "X-Forwarded-Protocol"
const HeaderXForwardedSsl = "X-Forwarded-Ssl"
const HeaderXFrameOptions = "X-Frame-Options"
const HeaderXPermittedCrossDomainPolicies = "X-Permitted-Cross-Domain-Policies"
const HeaderXPingback = "X-Pingback"
const HeaderXPoweredBy = "X-Powered-By"
const HeaderXRequestID = "X-Request-ID"
const HeaderXRequestedWith = "X-Requested-With"
const HeaderXRobotsTag = "X-Robots-Tag"
const HeaderXUACompatible = "X-UA-Compatible"
const HeaderXUrlScheme = "X-Url-Scheme"
const HeaderXXSSProtection = "X-XSS-Protection"

type Hooks struct {
	app         *App
	onRoute     []OnRouteHandler
	onName      []OnNameHandler
	onGroup     []OnGroupHandler
	onGroupName []OnGroupNameHandler
	onListen    []OnListenHandler
	onShutdown  []OnShutdownHandler
	onFork      []OnForkHandler
	onMount     []OnMountHandler
}

func (*Hooks) OnRoute(handler ...OnRouteHandler)
func (*Hooks) OnName(handler ...OnNameHandler)
func (*Hooks) OnGroup(handler ...OnGroupHandler)
func (*Hooks) OnGroupName(handler ...OnGroupNameHandler)
func (*Hooks) OnListen(handler ...OnListenHandler)
func (*Hooks) OnShutdown(handler ...OnShutdownHandler)
func (*Hooks) OnFork(handler ...OnForkHandler)
func (*Hooks) OnMount(handler ...OnMountHandler)
func (*Hooks) executeOnRouteHooks(route Route) error
func (*Hooks) executeOnNameHooks(route Route) error
func (*Hooks) executeOnGroupHooks(group Group) error
func (*Hooks) executeOnGroupNameHooks(group Group) error
func (*Hooks) executeOnListenHooks(listenData ListenData) error
func (*Hooks) executeOnShutdownHooks()
func (*Hooks) executeOnForkHooks(pid int)
func (*Hooks) executeOnMountHooks(app *App) error
func IndexRune(str string, needle int32) bool

type InvalidUnmarshalError = p13.InvalidUnmarshalError

func IsChild() bool
func IsMethodIdempotent(m string) bool
func IsMethodSafe(m string) bool

type ListenData struct {
	Host string
	Port string
	TLS  bool
}

const MIMEApplicationForm = "application/x-www-form-urlencoded"
const MIMEApplicationJSON = "application/json"
const MIMEApplicationJSONCharsetUTF8 = "application/json; charset=utf-8"
const MIMEApplicationJavaScript = "application/javascript"
const MIMEApplicationJavaScriptCharsetUTF8 = "application/javascript; charset=utf-8"
const MIMEApplicationXML = "application/xml"
const MIMEApplicationXMLCharsetUTF8 = "application/xml; charset=utf-8"
const MIMEMultipartForm = "multipart/form-data"
const MIMEOctetStream = "application/octet-stream"
const MIMETextHTML = "text/html"
const MIMETextHTMLCharsetUTF8 = "text/html; charset=utf-8"
const MIMETextJavaScript = "text/javascript"
const MIMETextJavaScriptCharsetUTF8 = "text/javascript; charset=utf-8"
const MIMETextPlain = "text/plain"
const MIMETextPlainCharsetUTF8 = "text/plain; charset=utf-8"
const MIMETextXML = "text/xml"
const MIMETextXMLCharsetUTF8 = "text/xml; charset=utf-8"

type Map map[string]interface{}
type MarshalerError = p13.MarshalerError

const MethodConnect = "CONNECT"
const MethodDelete = "DELETE"
const MethodGet = "GET"
const MethodHead = "HEAD"
const MethodOptions = "OPTIONS"
const MethodPatch = "PATCH"
const MethodPost = "POST"
const MethodPut = "PUT"
const MethodTrace = "TRACE"

type MultiError = p11.MultiError

const NetworkTCP = "tcp"
const NetworkTCP4 = "tcp4"
const NetworkTCP6 = "tcp6"

func New(config ...Config) *App
func NewError(code int, message ...string) *Error

type OnForkHandler = func(int) error
type OnGroupHandler = func(Group) error
type OnGroupNameHandler = func(Group) error
type OnListenHandler = func(ListenData) error
type OnMountHandler = func(*App) error
type OnNameHandler = func(Route) error
type OnRouteHandler = func(Route) error
type OnShutdownHandler = func() error
type ParserConfig struct {
	IgnoreUnknownKeys bool
	SetAliasTag       string
	ParserType        []ParserType
	ZeroEmpty         bool
}
type ParserType struct {
	Customtype interface{}
	Converter  func(string) p14.Value
}

func Patch(url string) *Agent
func Post(url string) *Agent
func Put(url string) *Agent

type Range struct {
	Type   string
	Ranges []RangeSet
}
type RangeSet struct {
	Start int
	End   int
}

func ReleaseAgent(a *Agent)
func ReleaseArgs(a *Args)
func ReleaseClient(c *Client)
func ReleaseFormFile(ff *FormFile)
func ReleaseResponse(resp *Response)
func RemoveEscapeChar(word string) string

type Request = p0.Request
type Response = p0.Response
type RetryIfFunc = p0.RetryIfFunc
type Route struct {
	use         bool
	mount       bool
	star        bool
	root        bool
	path        string
	routeParser routeParser
	group       *Group
	Method      string    "json:\"method\""
	Name        string    "json:\"name\""
	Path        string    "json:\"path\""
	Params      []string  "json:\"params\""
	Handlers    []Handler "json:\"-\""
}

func (*Route) match(detectionPath string, path string, params *[30]string) bool

type RouteMessage struct {
	name     string
	method   string
	path     string
	handlers string
}

func RoutePatternMatch(path string, pattern string, cfg ...Config) bool

type Router interface {
	Add(method string, path string, handlers ...Handler) Router
	All(path string, handlers ...Handler) Router
	Connect(path string, handlers ...Handler) Router
	Delete(path string, handlers ...Handler) Router
	Get(path string, handlers ...Handler) Router
	Group(prefix string, handlers ...Handler) Router
	Head(path string, handlers ...Handler) Router
	Mount(prefix string, fiber *App) Router
	Name(name string) Router
	Options(path string, handlers ...Handler) Router
	Patch(path string, handlers ...Handler) Router
	Post(path string, handlers ...Handler) Router
	Put(path string, handlers ...Handler) Router
	Route(prefix string, fn func(router Router), name ...string) Router
	Static(prefix string, root string, config ...Static) Router
	Trace(path string, handlers ...Handler) Router
	Use(args ...interface{}) Router
}

func SetParserDecoder(parserConfig ParserConfig)

type Static struct {
	Compress       bool        "json:\"compress\""
	ByteRange      bool        "json:\"byte_range\""
	Browse         bool        "json:\"browse\""
	Download       bool        "json:\"download\""
	Index          string      "json:\"index\""
	CacheDuration  p1.Duration "json:\"cache_duration\""
	MaxAge         int         "json:\"max_age\""
	ModifyResponse Handler
	Next           func(c *Ctx) bool
}

const StatusAccepted = 202
const StatusAlreadyReported = 208
const StatusBadGateway = 502
const StatusBadRequest = 400
const StatusConflict = 409
const StatusContinue = 100
const StatusCreated = 201
const StatusEarlyHints = 103
const StatusExpectationFailed = 417
const StatusFailedDependency = 424
const StatusForbidden = 403
const StatusFound = 302
const StatusGatewayTimeout = 504
const StatusGone = 410
const StatusHTTPVersionNotSupported = 505
const StatusIMUsed = 226
const StatusInsufficientStorage = 507
const StatusInternalServerError = 500
const StatusLengthRequired = 411
const StatusLocked = 423
const StatusLoopDetected = 508
const StatusMethodNotAllowed = 405
const StatusMisdirectedRequest = 421
const StatusMovedPermanently = 301
const StatusMultiStatus = 207
const StatusMultipleChoices = 300
const StatusNetworkAuthenticationRequired = 511
const StatusNoContent = 204
const StatusNonAuthoritativeInformation = 203
const StatusNotAcceptable = 406
const StatusNotExtended = 510
const StatusNotFound = 404
const StatusNotImplemented = 501
const StatusNotModified = 304
const StatusOK = 200
const StatusPartialContent = 206
const StatusPaymentRequired = 402
const StatusPermanentRedirect = 308
const StatusPreconditionFailed = 412
const StatusPreconditionRequired = 428
const StatusProcessing = 102
const StatusProxyAuthRequired = 407
const StatusRequestEntityTooLarge = 413
const StatusRequestHeaderFieldsTooLarge = 431
const StatusRequestTimeout = 408
const StatusRequestURITooLong = 414
const StatusRequestedRangeNotSatisfiable = 416
const StatusResetContent = 205
const StatusSeeOther = 303
const StatusServiceUnavailable = 503
const StatusSwitchProxy = 306
const StatusSwitchingProtocols = 101
const StatusTeapot = 418
const StatusTemporaryRedirect = 307
const StatusTooEarly = 425
const StatusTooManyRequests = 429
const StatusUnauthorized = 401
const StatusUnavailableForLegalReasons = 451
const StatusUnprocessableEntity = 422
const StatusUnsupportedMediaType = 415
const StatusUpgradeRequired = 426
const StatusUseProxy = 305
const StatusVariantAlsoNegotiates = 506

type Storage interface {
	Close() error
	Delete(key string) error
	Get(key string) ([]byte, error)
	Reset() error
	Set(key string, val []byte, exp p1.Duration) error
}

const StrBr = "br"
const StrBrotli = "brotli"
const StrDeflate = "deflate"
const StrGzip = "gzip"

type SyntaxError = p13.SyntaxError
type TLSHandler struct{ clientHelloInfo *p4.ClientHelloInfo }

func (*TLSHandler) GetClientInfo(info *p4.ClientHelloInfo) (*p4.Certificate, error)

type TypeConstraint int16
type UnknownKeyError = p11.UnknownKeyError
type UnmarshalTypeError = p13.UnmarshalTypeError
type UnsupportedTypeError = p13.UnsupportedTypeError
type UnsupportedValueError = p13.UnsupportedValueError

const Version = "2.52.16"

type Views interface {
	Load() error
	Render(p2.Writer, string, interface{}, ...string) error
}
type mountFields struct {
	appList            map[string]*App
	appListKeys        []string
	subAppsRoutesAdded p5.Once
	subAppsProcessed   p5.Once
	mountPath          string
}
type multipartWriter interface {
	Boundary() string
	Close() error
	CreateFormFile(fieldname string, filename string) (p2.Writer, error)
	SetBoundary(boundary string) error
	WriteField(fieldname string, value string) error
}
type routeParser struct {
	segs          []*routeSegment
	params        []string
	wildCardCount int
	plusCount     int
}

func (*routeParser) analyseConstantPart(pattern string, nextParamPosition int) (string, *routeSegment)
func (*routeParser) analyseParameterPart(pattern string) (string, *routeSegment)
func (*routeParser) getMatch(detectionPath string, path string, params *[30]string, partialCheck bool) bool

type routeSegment struct {
	Const            string
	IsParam          bool
	ParamName        string
	ComparePart      string
	PartCount        int
	IsGreedy         bool
	IsOptional       bool
	IsLast           bool
	HasOptionalSlash bool
	Constraints      []*Constraint
	Length           int
}
