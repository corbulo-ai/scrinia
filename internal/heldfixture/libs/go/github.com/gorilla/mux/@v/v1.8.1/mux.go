// Declarations of github.com/gorilla/mux at v1.8.1 (declarations only, no body).

package mux

import (
	p0 "net/http"
	p1 "net/url"
	p2 "regexp"
)

type BuildVarsFunc func(map[string]string) map[string]string

func CORSMethodMiddleware(r *Router) MiddlewareFunc
func CurrentRoute(r *p0.Request) *Route

var ErrMethodMismatch error
var ErrNotFound error

type MatcherFunc func(*p0.Request, *RouteMatch) bool

func (MatcherFunc) Match(r *p0.Request, match *RouteMatch) bool

type MiddlewareFunc func(p0.Handler) p0.Handler

func (MiddlewareFunc) Middleware(handler p0.Handler) p0.Handler
func NewRouter() *Router

type Route struct {
	handler     p0.Handler
	buildOnly   bool
	name        string
	err         error
	namedRoutes map[string]*Route
	routeConf
}

func (*Route) SkipClean() bool
func (*Route) Match(req *p0.Request, match *RouteMatch) bool
func (*Route) GetError() error
func (*Route) BuildOnly() *Route
func (*Route) Handler(handler p0.Handler) *Route
func (*Route) HandlerFunc(f func(p0.ResponseWriter, *p0.Request)) *Route
func (*Route) GetHandler() p0.Handler
func (*Route) Name(name string) *Route
func (*Route) GetName() string
func (*Route) addMatcher(m matcher) *Route
func (*Route) addRegexpMatcher(tpl string, typ regexpType) error
func (*Route) Headers(pairs ...string) *Route
func (*Route) HeadersRegexp(pairs ...string) *Route
func (*Route) Host(tpl string) *Route
func (*Route) MatcherFunc(f MatcherFunc) *Route
func (*Route) Methods(methods ...string) *Route
func (*Route) Path(tpl string) *Route
func (*Route) PathPrefix(tpl string) *Route
func (*Route) Queries(pairs ...string) *Route
func (*Route) Schemes(schemes ...string) *Route
func (*Route) BuildVarsFunc(f BuildVarsFunc) *Route
func (*Route) Subrouter() *Router
func (*Route) URL(pairs ...string) (*p1.URL, error)
func (*Route) URLHost(pairs ...string) (*p1.URL, error)
func (*Route) URLPath(pairs ...string) (*p1.URL, error)
func (*Route) GetPathTemplate() (string, error)
func (*Route) GetPathRegexp() (string, error)
func (*Route) GetQueriesRegexp() ([]string, error)
func (*Route) GetQueriesTemplates() ([]string, error)
func (*Route) GetMethods() ([]string, error)
func (*Route) GetHostTemplate() (string, error)
func (*Route) GetVarNames() ([]string, error)
func (*Route) prepareVars(pairs ...string) (map[string]string, error)
func (*Route) buildVars(m map[string]string) map[string]string

type RouteMatch struct {
	Route    *Route
	Handler  p0.Handler
	Vars     map[string]string
	MatchErr error
}
type Router struct {
	NotFoundHandler         p0.Handler
	MethodNotAllowedHandler p0.Handler
	routes                  []*Route
	namedRoutes             map[string]*Route
	KeepContext             bool
	middlewares             []middleware
	routeConf
}

func (*Router) Use(mwf ...MiddlewareFunc)
func (*Router) useInterface(mw middleware)
func (*Router) Match(req *p0.Request, match *RouteMatch) bool
func (*Router) ServeHTTP(w p0.ResponseWriter, req *p0.Request)
func (*Router) Get(name string) *Route
func (*Router) GetRoute(name string) *Route
func (*Router) StrictSlash(value bool) *Router
func (*Router) SkipClean(value bool) *Router
func (*Router) UseEncodedPath() *Router
func (*Router) NewRoute() *Route
func (*Router) Name(name string) *Route
func (*Router) Handle(path string, handler p0.Handler) *Route
func (*Router) HandleFunc(path string, f func(p0.ResponseWriter, *p0.Request)) *Route
func (*Router) Headers(pairs ...string) *Route
func (*Router) Host(tpl string) *Route
func (*Router) MatcherFunc(f MatcherFunc) *Route
func (*Router) Methods(methods ...string) *Route
func (*Router) Path(tpl string) *Route
func (*Router) PathPrefix(tpl string) *Route
func (*Router) Queries(pairs ...string) *Route
func (*Router) Schemes(schemes ...string) *Route
func (*Router) BuildVarsFunc(f BuildVarsFunc) *Route
func (*Router) Walk(walkFn WalkFunc) error
func (*Router) walk(walkFn WalkFunc, ancestors []*Route) error
func SetURLVars(r *p0.Request, val map[string]string) *p0.Request

var SkipRouter error

func Vars(r *p0.Request) map[string]string

type WalkFunc func(route *Route, router *Router, ancestors []*Route) error
type matcher interface {
	Match(*p0.Request, *RouteMatch) bool
}
type middleware interface {
	Middleware(handler p0.Handler) p0.Handler
}
type regexpType int
type routeConf struct {
	useEncodedPath bool
	strictSlash    bool
	skipClean      bool
	regexp         routeRegexpGroup
	matchers       []matcher
	buildScheme    string
	buildVarsFunc  BuildVarsFunc
}
type routeRegexp struct {
	template         string
	regexpType       regexpType
	options          routeRegexpOptions
	regexp           *p2.Regexp
	reverse          string
	varsN            []string
	varsR            []*p2.Regexp
	wildcardHostPort bool
}

func (*routeRegexp) Match(req *p0.Request, match *RouteMatch) bool
func (*routeRegexp) url(values map[string]string) (string, error)
func (*routeRegexp) getURLQuery(req *p0.Request) string
func (*routeRegexp) matchQueryString(req *p0.Request) bool

type routeRegexpGroup struct {
	host    *routeRegexp
	path    *routeRegexp
	queries []*routeRegexp
}

func (routeRegexpGroup) setMatch(req *p0.Request, m *RouteMatch, r *Route)

type routeRegexpOptions struct {
	strictSlash    bool
	useEncodedPath bool
}
