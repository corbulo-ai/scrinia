// Declarations of github.com/go-chi/chi/v5 at v5.2.5 (declarations only, no body).

package chi

import (
	p1 "context"
	p0 "net/http"
	p3 "regexp"
	p2 "sync"
)

func Chain(middlewares ...func(p0.Handler) p0.Handler) Middlewares

type ChainHandler struct {
	Endpoint    p0.Handler
	chain       p0.Handler
	Middlewares Middlewares
}

func (*ChainHandler) ServeHTTP(w p0.ResponseWriter, r *p0.Request)

type Context struct {
	Routes           Routes
	parentCtx        p1.Context
	RoutePath        string
	RouteMethod      string
	URLParams        RouteParams
	routeParams      RouteParams
	routePattern     string
	RoutePatterns    []string
	methodsAllowed   []methodTyp
	methodNotAllowed bool
}

func (*Context) Reset()
func (*Context) URLParam(key string) string
func (*Context) RoutePattern() string

type Middlewares []func(p0.Handler) p0.Handler

func (Middlewares) Handler(h p0.Handler) p0.Handler
func (Middlewares) HandlerFunc(h p0.HandlerFunc) p0.Handler

type Mux struct {
	handler                 p0.Handler
	tree                    *node
	methodNotAllowedHandler p0.HandlerFunc
	parent                  *Mux
	pool                    *p2.Pool
	notFoundHandler         p0.HandlerFunc
	middlewares             []func(p0.Handler) p0.Handler
	inline                  bool
}

func (*Mux) ServeHTTP(w p0.ResponseWriter, r *p0.Request)
func (*Mux) Use(middlewares ...func(p0.Handler) p0.Handler)
func (*Mux) Handle(pattern string, handler p0.Handler)
func (*Mux) HandleFunc(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Method(method string, pattern string, handler p0.Handler)
func (*Mux) MethodFunc(method string, pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Connect(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Delete(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Get(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Head(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Options(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Patch(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Post(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Put(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) Trace(pattern string, handlerFn p0.HandlerFunc)
func (*Mux) NotFound(handlerFn p0.HandlerFunc)
func (*Mux) MethodNotAllowed(handlerFn p0.HandlerFunc)
func (*Mux) With(middlewares ...func(p0.Handler) p0.Handler) Router
func (*Mux) Group(fn func(r Router)) Router
func (*Mux) Route(pattern string, fn func(r Router)) Router
func (*Mux) Mount(pattern string, handler p0.Handler)
func (*Mux) Routes() []Route
func (*Mux) Middlewares() Middlewares
func (*Mux) Match(rctx *Context, method string, path string) bool
func (*Mux) Find(rctx *Context, method string, path string) string
func (*Mux) NotFoundHandler() p0.HandlerFunc
func (*Mux) MethodNotAllowedHandler(methodsAllowed ...methodTyp) p0.HandlerFunc
func (*Mux) handle(method methodTyp, pattern string, handler p0.Handler) *node
func (*Mux) routeHTTP(w p0.ResponseWriter, r *p0.Request)
func (*Mux) nextRoutePath(rctx *Context) string
func (*Mux) updateSubRoutes(fn func(subMux *Mux))
func (*Mux) updateRouteHandler()
func NewMux() *Mux
func NewRouteContext() *Context
func NewRouter() *Mux
func RegisterMethod(method string)

type Route struct {
	SubRoutes Routes
	Handlers  map[string]p0.Handler
	Pattern   string
}

func RouteContext(ctx p1.Context) *Context

var RouteCtxKey *contextKey

type RouteParams struct {
	Keys   []string
	Values []string
}

func (*RouteParams) Add(key string, value string)

type Router interface {
	Connect(pattern string, h p0.HandlerFunc)
	Delete(pattern string, h p0.HandlerFunc)
	Get(pattern string, h p0.HandlerFunc)
	Group(fn func(r Router)) Router
	Handle(pattern string, h p0.Handler)
	HandleFunc(pattern string, h p0.HandlerFunc)
	Head(pattern string, h p0.HandlerFunc)
	Method(method string, pattern string, h p0.Handler)
	MethodFunc(method string, pattern string, h p0.HandlerFunc)
	MethodNotAllowed(h p0.HandlerFunc)
	Mount(pattern string, h p0.Handler)
	NotFound(h p0.HandlerFunc)
	Options(pattern string, h p0.HandlerFunc)
	Patch(pattern string, h p0.HandlerFunc)
	Post(pattern string, h p0.HandlerFunc)
	Put(pattern string, h p0.HandlerFunc)
	Route(pattern string, fn func(r Router)) Router
	Trace(pattern string, h p0.HandlerFunc)
	Use(middlewares ...func(p0.Handler) p0.Handler)
	With(middlewares ...func(p0.Handler) p0.Handler) Router
	p0.Handler
	Routes
}
type Routes interface {
	Find(rctx *Context, method string, path string) string
	Match(rctx *Context, method string, path string) bool
	Middlewares() Middlewares
	Routes() []Route
}

func URLParam(r *p0.Request, key string) string
func URLParamFromCtx(ctx p1.Context, key string) string
func Walk(r Routes, walkFn WalkFunc) error

type WalkFunc func(method string, route string, handler p0.Handler, middlewares ...func(p0.Handler) p0.Handler) error
type contextKey struct{ name string }

func (*contextKey) String() string

type endpoint struct {
	handler   p0.Handler
	pattern   string
	paramKeys []string
}
type endpoints map[methodTyp]*endpoint

func (endpoints) Value(method methodTyp) *endpoint

type methodTyp uint
type node struct {
	subroutes Routes
	rex       *p3.Regexp
	endpoints endpoints
	prefix    string
	children  [4]nodes
	tail      byte
	typ       nodeTyp
	label     byte
}

func (*node) InsertRoute(method methodTyp, pattern string, handler p0.Handler) *node
func (*node) addChild(child *node, prefix string) *node
func (*node) replaceChild(label byte, tail byte, child *node)
func (*node) getEdge(ntyp nodeTyp, label byte, tail byte, prefix string) *node
func (*node) setEndpoint(method methodTyp, handler p0.Handler, pattern string)
func (*node) FindRoute(rctx *Context, method methodTyp, path string) (*node, endpoints, p0.Handler)
func (*node) findRoute(rctx *Context, method methodTyp, path string) *node
func (*node) findEdge(ntyp nodeTyp, label byte) *node
func (*node) isLeaf() bool
func (*node) findPattern(pattern string) bool
func (*node) routes() []Route
func (*node) walk(fn func(eps endpoints, subroutes Routes) bool) bool

type nodeTyp uint8
type nodes []*node

func (nodes) Sort()
func (nodes) Len() int
func (nodes) Swap(i int, j int)
func (nodes) Less(i int, j int) bool
func (nodes) tailSort()
func (nodes) findEdge(label byte) *node
