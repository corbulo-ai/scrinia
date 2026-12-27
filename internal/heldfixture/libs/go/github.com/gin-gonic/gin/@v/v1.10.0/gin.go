// Declarations of github.com/gin-gonic/gin at v1.10.0 (declarations only, no body).

package gin

import (
	p11 "bufio"
	p10 "encoding/xml"
	p5 "github.com/gin-gonic/gin/binding"
	p6 "github.com/gin-gonic/gin/render"
	p8 "html/template"
	p7 "io"
	p4 "mime/multipart"
	p9 "net"
	p0 "net/http"
	p2 "net/url"
	p1 "sync"
	p3 "time"
)

type Accounts map[string]string

const AuthProxyUserKey = "proxy_user"
const AuthUserKey = "user"

func BasicAuth(accounts Accounts) HandlerFunc
func BasicAuthForProxy(accounts Accounts, realm string) HandlerFunc
func BasicAuthForRealm(accounts Accounts, realm string) HandlerFunc
func Bind(val any) HandlerFunc

const BindKey = "_gin-gonic/gin/bindkey"
const BodyBytesKey = "_gin-gonic/gin/bodybyteskey"

type Context struct {
	writermem    responseWriter
	Request      *p0.Request
	Writer       ResponseWriter
	Params       Params
	handlers     HandlersChain
	index        int8
	fullPath     string
	engine       *Engine
	params       *Params
	skippedNodes *[]skippedNode
	mu           p1.RWMutex
	Keys         map[string]any
	Errors       errorMsgs
	Accepted     []string
	queryCache   p2.Values
	formCache    p2.Values
	sameSite     p0.SameSite
}

func (*Context) reset()
func (*Context) Copy() *Context
func (*Context) HandlerName() string
func (*Context) HandlerNames() []string
func (*Context) Handler() HandlerFunc
func (*Context) FullPath() string
func (*Context) Next()
func (*Context) IsAborted() bool
func (*Context) Abort()
func (*Context) AbortWithStatus(code int)
func (*Context) AbortWithStatusJSON(code int, jsonObj any)
func (*Context) AbortWithError(code int, err error) *Error
func (*Context) Error(err error) *Error
func (*Context) Set(key string, value any)
func (*Context) Get(key string) (value any, exists bool)
func (*Context) MustGet(key string) any
func (*Context) GetString(key string) (s string)
func (*Context) GetBool(key string) (b bool)
func (*Context) GetInt(key string) (i int)
func (*Context) GetInt64(key string) (i64 int64)
func (*Context) GetUint(key string) (ui uint)
func (*Context) GetUint64(key string) (ui64 uint64)
func (*Context) GetFloat64(key string) (f64 float64)
func (*Context) GetTime(key string) (t p3.Time)
func (*Context) GetDuration(key string) (d p3.Duration)
func (*Context) GetStringSlice(key string) (ss []string)
func (*Context) GetStringMap(key string) (sm map[string]any)
func (*Context) GetStringMapString(key string) (sms map[string]string)
func (*Context) GetStringMapStringSlice(key string) (smss map[string][]string)
func (*Context) Param(key string) string
func (*Context) AddParam(key string, value string)
func (*Context) Query(key string) (value string)
func (*Context) DefaultQuery(key string, defaultValue string) string
func (*Context) GetQuery(key string) (string, bool)
func (*Context) QueryArray(key string) (values []string)
func (*Context) initQueryCache()
func (*Context) GetQueryArray(key string) (values []string, ok bool)
func (*Context) QueryMap(key string) (dicts map[string]string)
func (*Context) GetQueryMap(key string) (map[string]string, bool)
func (*Context) PostForm(key string) (value string)
func (*Context) DefaultPostForm(key string, defaultValue string) string
func (*Context) GetPostForm(key string) (string, bool)
func (*Context) PostFormArray(key string) (values []string)
func (*Context) initFormCache()
func (*Context) GetPostFormArray(key string) (values []string, ok bool)
func (*Context) PostFormMap(key string) (dicts map[string]string)
func (*Context) GetPostFormMap(key string) (map[string]string, bool)
func (*Context) get(m map[string][]string, key string) (map[string]string, bool)
func (*Context) FormFile(name string) (*p4.FileHeader, error)
func (*Context) MultipartForm() (*p4.Form, error)
func (*Context) SaveUploadedFile(file *p4.FileHeader, dst string) error
func (*Context) Bind(obj any) error
func (*Context) BindJSON(obj any) error
func (*Context) BindXML(obj any) error
func (*Context) BindQuery(obj any) error
func (*Context) BindYAML(obj any) error
func (*Context) BindTOML(obj any) error
func (*Context) BindHeader(obj any) error
func (*Context) BindUri(obj any) error
func (*Context) MustBindWith(obj any, b p5.Binding) error
func (*Context) ShouldBind(obj any) error
func (*Context) ShouldBindJSON(obj any) error
func (*Context) ShouldBindXML(obj any) error
func (*Context) ShouldBindQuery(obj any) error
func (*Context) ShouldBindYAML(obj any) error
func (*Context) ShouldBindTOML(obj any) error
func (*Context) ShouldBindHeader(obj any) error
func (*Context) ShouldBindUri(obj any) error
func (*Context) ShouldBindWith(obj any, b p5.Binding) error
func (*Context) ShouldBindBodyWith(obj any, bb p5.BindingBody) (err error)
func (*Context) ShouldBindBodyWithJSON(obj any) error
func (*Context) ShouldBindBodyWithXML(obj any) error
func (*Context) ShouldBindBodyWithYAML(obj any) error
func (*Context) ShouldBindBodyWithTOML(obj any) error
func (*Context) ClientIP() string
func (*Context) RemoteIP() string
func (*Context) ContentType() string
func (*Context) IsWebsocket() bool
func (*Context) requestHeader(key string) string
func (*Context) Status(code int)
func (*Context) Header(key string, value string)
func (*Context) GetHeader(key string) string
func (*Context) GetRawData() ([]byte, error)
func (*Context) SetSameSite(samesite p0.SameSite)
func (*Context) SetCookie(name string, value string, maxAge int, path string, domain string, secure bool, httpOnly bool)
func (*Context) Cookie(name string) (string, error)
func (*Context) Render(code int, r p6.Render)
func (*Context) HTML(code int, name string, obj any)
func (*Context) IndentedJSON(code int, obj any)
func (*Context) SecureJSON(code int, obj any)
func (*Context) JSONP(code int, obj any)
func (*Context) JSON(code int, obj any)
func (*Context) AsciiJSON(code int, obj any)
func (*Context) PureJSON(code int, obj any)
func (*Context) XML(code int, obj any)
func (*Context) YAML(code int, obj any)
func (*Context) TOML(code int, obj any)
func (*Context) ProtoBuf(code int, obj any)
func (*Context) String(code int, format string, values ...any)
func (*Context) Redirect(code int, location string)
func (*Context) Data(code int, contentType string, data []byte)
func (*Context) DataFromReader(code int, contentLength int64, contentType string, reader p7.Reader, extraHeaders map[string]string)
func (*Context) File(filepath string)
func (*Context) FileFromFS(filepath string, fs p0.FileSystem)
func (*Context) FileAttachment(filepath string, filename string)
func (*Context) SSEvent(name string, message any)
func (*Context) Stream(step func(w p7.Writer) bool) bool
func (*Context) Negotiate(code int, config Negotiate)
func (*Context) NegotiateFormat(offered ...string) string
func (*Context) SetAccepted(formats ...string)
func (*Context) hasRequestContext() bool
func (*Context) Deadline() (deadline p3.Time, ok bool)
func (*Context) Done() <-chan struct{}
func (*Context) Err() error
func (*Context) Value(key any) any
func (*Context) BindWith(obj any, b p5.Binding) error

const ContextKey = "_gin-gonic/gin/contextkey"

type ContextKeyType int

const ContextRequestKey ContextKeyType = 0

func CreateTestContext(w p0.ResponseWriter) (c *Context, r *Engine)
func CreateTestContextOnly(w p0.ResponseWriter, r *Engine) (c *Context)
func CustomRecovery(handle RecoveryFunc) HandlerFunc
func CustomRecoveryWithWriter(out p7.Writer, handle RecoveryFunc) HandlerFunc

const DebugMode = "debug"

var DebugPrintFunc func(format string, values ...interface{})
var DebugPrintRouteFunc func(httpMethod string, absolutePath string, handlerName string, nuHandlers int)

func Default(opts ...OptionFunc) *Engine

var DefaultErrorWriter p7.Writer
var DefaultWriter p7.Writer

func Dir(root string, listDirectory bool) p0.FileSystem
func DisableBindValidation()
func DisableConsoleColor()
func EnableJsonDecoderDisallowUnknownFields()
func EnableJsonDecoderUseNumber()

type Engine struct {
	RouterGroup
	RedirectTrailingSlash  bool
	RedirectFixedPath      bool
	HandleMethodNotAllowed bool
	ForwardedByClientIP    bool
	AppEngine              bool
	UseRawPath             bool
	UnescapePathValues     bool
	RemoveExtraSlash       bool
	RemoteIPHeaders        []string
	TrustedPlatform        string
	MaxMultipartMemory     int64
	UseH2C                 bool
	ContextWithFallback    bool
	delims                 p6.Delims
	secureJSONPrefix       string
	HTMLRender             p6.HTMLRender
	FuncMap                p8.FuncMap
	allNoRoute             HandlersChain
	allNoMethod            HandlersChain
	noRoute                HandlersChain
	noMethod               HandlersChain
	pool                   p1.Pool
	trees                  methodTrees
	maxParams              uint16
	maxSections            uint16
	trustedProxies         []string
	trustedCIDRs           []*p9.IPNet
}

func (*Engine) Handler() p0.Handler
func (*Engine) allocateContext(maxParams uint16) *Context
func (*Engine) Delims(left string, right string) *Engine
func (*Engine) SecureJsonPrefix(prefix string) *Engine
func (*Engine) LoadHTMLGlob(pattern string)
func (*Engine) LoadHTMLFiles(files ...string)
func (*Engine) SetHTMLTemplate(templ *p8.Template)
func (*Engine) SetFuncMap(funcMap p8.FuncMap)
func (*Engine) NoRoute(handlers ...HandlerFunc)
func (*Engine) NoMethod(handlers ...HandlerFunc)
func (*Engine) Use(middleware ...HandlerFunc) IRoutes
func (*Engine) With(opts ...OptionFunc) *Engine
func (*Engine) rebuild404Handlers()
func (*Engine) rebuild405Handlers()
func (*Engine) addRoute(method string, path string, handlers HandlersChain)
func (*Engine) Routes() (routes RoutesInfo)
func (*Engine) Run(addr ...string) (err error)
func (*Engine) prepareTrustedCIDRs() ([]*p9.IPNet, error)
func (*Engine) SetTrustedProxies(trustedProxies []string) error
func (*Engine) isUnsafeTrustedProxies() bool
func (*Engine) parseTrustedProxies() error
func (*Engine) isTrustedProxy(ip p9.IP) bool
func (*Engine) validateHeader(header string) (clientIP string, valid bool)
func (*Engine) RunTLS(addr string, certFile string, keyFile string) (err error)
func (*Engine) RunUnix(file string) (err error)
func (*Engine) RunFd(fd int) (err error)
func (*Engine) RunListener(listener p9.Listener) (err error)
func (*Engine) ServeHTTP(w p0.ResponseWriter, req *p0.Request)
func (*Engine) HandleContext(c *Context)
func (*Engine) handleHTTPRequest(c *Context)

const EnvGinMode = "GIN_MODE"

type Error struct {
	Err  error
	Type ErrorType
	Meta any
}

func (*Error) SetType(flags ErrorType) *Error
func (*Error) SetMeta(data any) *Error
func (*Error) JSON() any
func (*Error) MarshalJSON() ([]byte, error)
func (Error) Error() string
func (*Error) IsType(flags ErrorType) bool
func (*Error) Unwrap() error
func ErrorLogger() HandlerFunc
func ErrorLoggerT(typ ErrorType) HandlerFunc

type ErrorType uint64

const ErrorTypeAny ErrorType = 18446744073709551615
const ErrorTypeBind ErrorType = 9223372036854775808
const ErrorTypeNu = 2
const ErrorTypePrivate ErrorType = 1
const ErrorTypePublic ErrorType = 2
const ErrorTypeRender ErrorType = 4611686018427387904

func ForceConsoleColor()

type H map[string]any

func (H) MarshalXML(e *p10.Encoder, start p10.StartElement) error

type HandlerFunc func(*Context)
type HandlersChain []HandlerFunc

func (HandlersChain) Last() HandlerFunc

type IRouter interface {
	Group(string, ...HandlerFunc) *RouterGroup
	IRoutes
}
type IRoutes interface {
	Any(string, ...HandlerFunc) IRoutes
	DELETE(string, ...HandlerFunc) IRoutes
	GET(string, ...HandlerFunc) IRoutes
	HEAD(string, ...HandlerFunc) IRoutes
	Handle(string, string, ...HandlerFunc) IRoutes
	Match([]string, string, ...HandlerFunc) IRoutes
	OPTIONS(string, ...HandlerFunc) IRoutes
	PATCH(string, ...HandlerFunc) IRoutes
	POST(string, ...HandlerFunc) IRoutes
	PUT(string, ...HandlerFunc) IRoutes
	Static(string, string) IRoutes
	StaticFS(string, p0.FileSystem) IRoutes
	StaticFile(string, string) IRoutes
	StaticFileFS(string, string, p0.FileSystem) IRoutes
	Use(...HandlerFunc) IRoutes
}

func IsDebugging() bool

type LogFormatter func(params LogFormatterParams) string
type LogFormatterParams struct {
	Request      *p0.Request
	TimeStamp    p3.Time
	StatusCode   int
	Latency      p3.Duration
	ClientIP     string
	Method       string
	Path         string
	ErrorMessage string
	isTerm       bool
	BodySize     int
	Keys         map[string]any
}

func (*LogFormatterParams) StatusCodeColor() string
func (*LogFormatterParams) MethodColor() string
func (*LogFormatterParams) ResetColor() string
func (*LogFormatterParams) IsOutputColor() bool
func Logger() HandlerFunc

type LoggerConfig struct {
	Formatter LogFormatter
	Output    p7.Writer
	SkipPaths []string
	Skip      Skipper
}

func LoggerWithConfig(conf LoggerConfig) HandlerFunc
func LoggerWithFormatter(f LogFormatter) HandlerFunc
func LoggerWithWriter(out p7.Writer, notlogged ...string) HandlerFunc

const MIMEHTML = "text/html"
const MIMEJSON = "application/json"
const MIMEMultipartPOSTForm = "multipart/form-data"
const MIMEPOSTForm = "application/x-www-form-urlencoded"
const MIMEPlain = "text/plain"
const MIMETOML = "application/toml"
const MIMEXML = "application/xml"
const MIMEXML2 = "text/xml"
const MIMEYAML = "application/x-yaml"

func Mode() string

type Negotiate struct {
	Offered  []string
	HTMLName string
	HTMLData any
	JSONData any
	XMLData  any
	YAMLData any
	Data     any
	TOMLData any
}

func New(opts ...OptionFunc) *Engine

type OptionFunc func(*Engine)
type Param struct {
	Key   string
	Value string
}
type Params []Param

func (Params) Get(name string) (string, bool)
func (Params) ByName(name string) (va string)

const PlatformCloudflare = "CF-Connecting-IP"
const PlatformFlyIO = "Fly-Client-IP"
const PlatformGoogleAppEngine = "X-Appengine-Remote-Addr"

func Recovery() HandlerFunc

type RecoveryFunc func(c *Context, err any)

func RecoveryWithWriter(out p7.Writer, recovery ...RecoveryFunc) HandlerFunc

const ReleaseMode = "release"

type ResponseWriter interface {
	Pusher() p0.Pusher
	Size() int
	Status() int
	WriteHeaderNow()
	WriteString(string) (int, error)
	Written() bool
	p0.ResponseWriter
	p0.Hijacker
	p0.Flusher
	p0.CloseNotifier
}
type RouteInfo struct {
	Method      string
	Path        string
	Handler     string
	HandlerFunc HandlerFunc
}
type RouterGroup struct {
	Handlers HandlersChain
	basePath string
	engine   *Engine
	root     bool
}

func (*RouterGroup) Use(middleware ...HandlerFunc) IRoutes
func (*RouterGroup) Group(relativePath string, handlers ...HandlerFunc) *RouterGroup
func (*RouterGroup) BasePath() string
func (*RouterGroup) handle(httpMethod string, relativePath string, handlers HandlersChain) IRoutes
func (*RouterGroup) Handle(httpMethod string, relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) POST(relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) GET(relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) DELETE(relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) PATCH(relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) PUT(relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) OPTIONS(relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) HEAD(relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) Any(relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) Match(methods []string, relativePath string, handlers ...HandlerFunc) IRoutes
func (*RouterGroup) StaticFile(relativePath string, filepath string) IRoutes
func (*RouterGroup) StaticFileFS(relativePath string, filepath string, fs p0.FileSystem) IRoutes
func (*RouterGroup) staticFileHandler(relativePath string, handler HandlerFunc) IRoutes
func (*RouterGroup) Static(relativePath string, root string) IRoutes
func (*RouterGroup) StaticFS(relativePath string, fs p0.FileSystem) IRoutes
func (*RouterGroup) createStaticHandler(relativePath string, fs p0.FileSystem) HandlerFunc
func (*RouterGroup) combineHandlers(handlers HandlersChain) HandlersChain
func (*RouterGroup) calculateAbsolutePath(relativePath string) string
func (*RouterGroup) returnObj() IRoutes

type RoutesInfo []RouteInfo

func SetMode(value string)

type Skipper func(c *Context) bool

const TestMode = "test"
const Version = "v1.10.0"

func WrapF(f p0.HandlerFunc) HandlerFunc
func WrapH(h p0.Handler) HandlerFunc

type errorMsgs []*Error

func (errorMsgs) ByType(typ ErrorType) errorMsgs
func (errorMsgs) Last() *Error
func (errorMsgs) Errors() []string
func (errorMsgs) JSON() any
func (errorMsgs) MarshalJSON() ([]byte, error)
func (errorMsgs) String() string

type methodTree struct {
	method string
	root   *node
}
type methodTrees []methodTree

func (methodTrees) get(method string) *node

type node struct {
	path      string
	indices   string
	wildChild bool
	nType     nodeType
	priority  uint32
	children  []*node
	handlers  HandlersChain
	fullPath  string
}

func (*node) addChild(child *node)
func (*node) incrementChildPrio(pos int) int
func (*node) addRoute(path string, handlers HandlersChain)
func (*node) insertChild(path string, fullPath string, handlers HandlersChain)
func (*node) getValue(path string, params *Params, skippedNodes *[]skippedNode, unescape bool) (value nodeValue)
func (*node) findCaseInsensitivePath(path string, fixTrailingSlash bool) ([]byte, bool)
func (*node) findCaseInsensitivePathRec(path string, ciPath []byte, rb [4]byte, fixTrailingSlash bool) []byte

type nodeType uint8
type nodeValue struct {
	handlers HandlersChain
	params   *Params
	tsr      bool
	fullPath string
}
type responseWriter struct {
	p0.ResponseWriter
	size   int
	status int
}

func (*responseWriter) Unwrap() p0.ResponseWriter
func (*responseWriter) reset(writer p0.ResponseWriter)
func (*responseWriter) WriteHeader(code int)
func (*responseWriter) WriteHeaderNow()
func (*responseWriter) Write(data []byte) (n int, err error)
func (*responseWriter) WriteString(s string) (n int, err error)
func (*responseWriter) Status() int
func (*responseWriter) Size() int
func (*responseWriter) Written() bool
func (*responseWriter) Hijack() (p9.Conn, *p11.ReadWriter, error)
func (*responseWriter) CloseNotify() <-chan bool
func (*responseWriter) Flush()
func (*responseWriter) Pusher() (pusher p0.Pusher)

type skippedNode struct {
	path        string
	node        *node
	paramsCount int16
}
