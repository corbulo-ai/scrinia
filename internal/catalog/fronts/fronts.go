// Package fronts is what the frameworks whose routes are read put in front of them, as data: how a function in front refuses a
// request, the calls by which one lets it through, and the lists, class attributes and base classes that put one there without a
// call a rule could read (Django's MIDDLEWARE, permission_classes, LoginRequiredMixin, NestJS's APP_GUARD). What reads it is the
// wiring run (memgraph), over the held graph.
package fronts

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/nextjs"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"loginrequired", "app_guard", "permission_classes"}

// Form is how a function in front of a route refuses a request.
type Form uint8

// Forms.
const (
	Next     Form = iota // it ends without calling what comes next, or raises (net/http, Express, axum, ASGI)
	Abort                // it calls one of the framework's aborts, or raises; returning goes on (gin)
	Returns              // it returns something other than nothing, or raises (Flask's before_request, Django's process_request)
	Truth                // it returns something other than true, or raises (a guard, a permission)
	Raises               // it raises (FastAPI's dependencies)
	Answers              // it answers through the reply, or raises (Fastify's hooks)
	Responds             // it returns an answer other than nothing and than the one that lets the request through (Lets), or raises
)

// Callee names a library's function or method: its package or a prefix of it, and its name.
type Callee struct{ Pkg, Name string }

// Passes are the methods by which a middleware lets the request through, called on what it was given: beside a call of a function
// it was given (next(), h(w, r)).
var Passes = []Callee{{"java:jakarta.servlet", "doFilter"}, {"java:javax.servlet", "doFilter"}, {"java:org.springframework.web.server", "filter"}, {"net/http", "ServeHTTP"}, {"axum", "run"}, {"actix-web", "call"}, {"npm:@nestjs/common", "handle"},
	{"github.com/gofiber/fiber", "Next"}, {"tower", "call"}, {"tower-service", "call"}}

// PassFields are the attributes a middleware class keeps what comes next in (Django's convention, Starlette's).
var PassFields = []string{"get_response", "app"}

// Plain are methods of texts, lists and tables, and of a request that is read: called on a value of no known type they refuse nothing.
var Plain = []string{"get", "getlist", "getheader", "get_host", "header", "headers", "lower", "upper", "strip", "lstrip", "rstrip", "split", "rsplit",
	"partition", "startswith", "endswith", "startsWith", "endsWith", "encode", "decode", "replace", "join", "format", "items", "keys", "values", "copy",
	"append", "extend", "add", "update", "setdefault", "set", "has", "includes", "indexOf", "slice", "substring", "trim", "toLowerCase",
	"toUpperCase", "toString", "match", "test", "map", "filter", "find", "some", "every", "forEach", "push", "concat", "count", "index", "pop",
	"is_secure", "is_ajax", "get_full_path", "build_absolute_uri", "get_port", "isdigit", "isoformat", "timestamp", "total_seconds", "setHeader", "getHeader",
	"set_cookie", "delete_cookie", "on", "once"}

// Widest are the classes a handler names to catch whatever is raised.
var Widest = []string{"Exception", "BaseException", "StandardError", "Throwable"}

// Framework is one framework, by the catalogue package its routes' rules are of.
type Framework struct {
	ID model.FrameworkID
	// Use is the form of what its middleware calls register, Decorated of what a decorator registers in front of all routes, Here
	// of what is written in a route or a parameter (model.UseScopeHere).
	Use, Decorated, Here Form
	Aborts               []string // Form Abort: the methods
	// Lets, with the form Responds, is the call whose result lets the request through.
	Lets Callee
	// NextMember is the member of what a middleware is given by which the request goes on, called on it or taken out of it first.
	NextMember string
	// Inside: what a function in front was made with is what comes next, or holds it: wrap({ GET: handler }), authed({ fn }).
	Inside bool
	// ErrorNext: next(x) with an argument refuses (Express: an error, for the error handler)
	ErrorNext bool
	// Options are the keyword arguments by which a registration is given lists of what runs in front.
	Options []string
	// Apart are the registrations that put a whole application below a router: what is written in the router is not in front of its
	// routes (FastAPI(dependencies=…) and a mounted one), its middleware is.
	Apart []string
	// Copies are the library functions by which a function around a handler takes over the handler's parameters, so that what stands
	// in those is in front of the route though it is the function around it that serves it.
	Copies []string
	// Askers are a library's classes whose object, put in front, refuses a request without what it reads, but where Quiet is given false.
	Askers []string
	Quiet  string
	// Stack is the library type whose calls of one method put together several in one value, the first called the outermost.
	Stack Stack
	// Object is the method by which an object given in a handler's place serves the request, or lets it through to what it is around.
	Object string
	// Rules is how a program states by paths what is asked before a route, and which of its filters run.
	Rules *Rules
	// Unwinds: what a function raises is a fault of the program that unwinds it, no way to answer (a panic of Rust or Go). One that
	// goes on refuses nothing then, whatever it hands the request to.
	Unwinds bool
	// Lists are module globals that list what is in front of every route.
	Lists []List
	// Attributes are class attributes that list what is in front of the class's routes.
	Attributes []Attribute
	// Decorators list classes for the function they decorate, as Attributes do for a class.
	Decorators []Decorator
	// Own are the packages whose classes a route's class extends to be one: what they put in front is stated here.
	Own []string
	// ClassMethods are the methods of a route's class (its own or a mixin's of the repository) that run before the one that serves
	// it, by calling that at their end.
	ClassMethods []Method
	// ClassWrappers put the decorator they are given around a class's routes (method_decorator(login_required, name="dispatch")).
	ClassWrappers []Callee
	// ClassMakers are the methods called on a class that make the handler of a route of it (as_view).
	ClassMakers []string
	// OptionHooks are the members of a route's options that name what runs before the handler.
	OptionHooks []string
	// Classes are the methods that run of a class, or an object of one, given to a middleware call.
	Classes []Method
	// Modules are how the program puts an application together, for Tokens.
	Modules Modules
	// Tokens are provided under a token for every route.
	Tokens []Token
}

// Rules are the names by which a program's configuration states what is asked before a route: a chain of calls, a matcher of paths and
// then what is asked of them, the first that matches a request deciding.
type Rules struct {
	// Callbacks are the types whose method runs in front of routes (registered as an entry of a module), by name; Inside those that run
	// only for the paths a registration gives them.
	Callbacks map[string]Form
	Inside    map[string]Form
	// Beside are registered types whose method may run in front of routes too, and where is not read: another library's, or one that adds
	// what runs by its own code
	Beside []string
	Passes []string // the methods that let the request through, where the type they are of is not known
	Made   string   // the argument of such a registration that says that the framework makes the object by itself
	// Matchers name paths, All every path. Lets and Asks are what follows: nothing is asked, or something.
	Matchers, All, Lets, Asks []string
	// For are the calls that state the paths the chain as a whole is for; Ignore starts matchers no filter of the chain runs for.
	For    []string
	Ignore string
	Filter []string // the calls that put a filter, their first argument, into the chain
	// Inner registers a callback of Inside, With and Without the paths it runs for and not for
	Inner, With, Without string
	// Checks are the annotations a method carries that are asked only where one of TurnedOn is on a class
	Checks, TurnedOn []string
}

// Stack is a value built by a chain of calls: ServiceBuilder::new().layer(a).layer(b).
type Stack struct {
	Maker  Callee // the call the chain starts with; Name is what its name starts with
	Method string
}

// Modules are an application made of classes that a decorator's options list the parts of.
type Modules struct {
	Declares                        Callee // the decorator
	Makes                           Callee // makes an application of a module class
	Controllers, Providers, Imports string // its options
}

// List is a module's global that lists classes or functions by their dotted names.
type List struct {
	Global  string // its name
	Setting string // of a dictionary: the key
	Only    string // of the routes of classes below this library package alone ("": of all)
	Methods []Method
}

// Method is a method of a listed class that runs, and its form.
type Method struct {
	Name string
	Form Form
}

// Attribute is a class attribute that lists classes.
type Attribute struct {
	Name    string
	Methods []Method
	// Default is the List whose setting stands in where no class of the ancestry sets the attribute.
	Default string
	// Overrides is the method that, written in the program, decides in the attribute's place.
	Overrides string
	Base      string // the library package below which a class reads the attribute
}

// Decorator lists classes for the function decorated.
type Decorator struct {
	Callee  Callee
	Methods []Method
}

// Token is a provider's token whose class is in front of every route.
type Token struct {
	Name    string
	Methods []Method
}

// Known says of a library's middleware, permission or mixin whether it can refuse a request for who sends it or what it holds. One
// that only filters the method (require_POST) does not.
type Known struct {
	Name    string // the library's name for it, or the end of it
	Refuses bool
}

// Library is what is known of the libraries' own.
var Library = []Known{
	// Django
	{"django.middleware.security.SecurityMiddleware", false}, {"django.contrib.sessions.middleware.SessionMiddleware", false},
	{"django.middleware.common.CommonMiddleware", false}, {"django.middleware.csrf.CsrfViewMiddleware", true},
	{"django.contrib.auth.middleware.AuthenticationMiddleware", false}, {"django.contrib.auth.middleware.LoginRequiredMiddleware", true},
	{"django.contrib.messages.middleware.MessageMiddleware", false}, {"django.middleware.clickjacking.XFrameOptionsMiddleware", false},
	{"django.middleware.locale.LocaleMiddleware", false}, {"django.middleware.gzip.GZipMiddleware", false},
	{"django.middleware.http.ConditionalGetMiddleware", false}, {"whitenoise.middleware.WhiteNoiseMiddleware", false},
	{"corsheaders.middleware.CorsMiddleware", false},
	{"django.contrib.auth.mixins.LoginRequiredMixin", true}, {"django.contrib.auth.mixins.PermissionRequiredMixin", true},
	{"django.contrib.auth.mixins.UserPassesTestMixin", true}, {"django.contrib.auth.mixins.AccessMixin", false},
	{"django.contrib.auth.decorators.login_required", true}, {"django.contrib.auth.decorators.permission_required", true},
	{"django.contrib.auth.decorators.user_passes_test", true}, {"django.contrib.admin.views.decorators.staff_member_required", true},
	{"django.views.decorators.csrf.csrf_exempt", false}, {"django.views.decorators.csrf.csrf_protect", true},
	{"django.views.decorators.cache.never_cache", false}, {"django.views.decorators.debug.sensitive_post_parameters", false},
	{"allauth.account.middleware.AccountMiddleware", false}, {"django.views.decorators.cache.cache_control", false},
	{"django.views.decorators.cache.cache_page", false}, {"django.views.decorators.http.require_POST", false},
	{"django.views.decorators.http.require_GET", false}, {"django.views.decorators.http.require_http_methods", false},
	{"django.views.decorators.http.require_safe", false}, {"django.views.decorators.clickjacking.xframe_options_exempt", false},
	// Django REST framework
	{"rest_framework.permissions.AllowAny", false}, {"rest_framework.permissions.IsAuthenticated", true},
	{"rest_framework.permissions.IsAdminUser", true}, {"rest_framework.permissions.IsAuthenticatedOrReadOnly", true},
	{"rest_framework.permissions.DjangoModelPermissions", true}, {"rest_framework.permissions.DjangoObjectPermissions", true},
	{"rest_framework.decorators.api_view", false}, {"drf_spectacular.utils.extend_schema_view", false}, {"drf_spectacular.utils.extend_schema", false},
	// Starlette, FastAPI
	{"starlette.authentication.requires", true}, {"starlette.middleware.cors.CORSMiddleware", false}, {"starlette.middleware.gzip.GZipMiddleware", false},
	{"starlette.middleware.sessions.SessionMiddleware", false}, {"starlette.middleware.trustedhost.TrustedHostMiddleware", true},
	{"starlette.middleware.httpsredirect.HTTPSRedirectMiddleware", false}, {"starlette.middleware.authentication.AuthenticationMiddleware", true},
	{"fastapi.middleware.cors.CORSMiddleware", false}, {"fastapi.middleware.gzip.GZipMiddleware", false},
	{"fastapi.middleware.trustedhost.TrustedHostMiddleware", true},
	// Go
	{"github.com/gin-gonic/gin.Logger", false}, {"github.com/gin-gonic/gin.LoggerWithConfig", false}, {"github.com/gin-gonic/gin.Recovery", false},
	{"github.com/gin-gonic/gin.RecoveryWithWriter", false}, {"github.com/gin-gonic/gin.BasicAuth", true}, {"github.com/gin-gonic/gin.BasicAuthForRealm", true},
	{"github.com/go-chi/chi/v5/middleware.Logger", false}, {"github.com/go-chi/chi/v5/middleware.Recoverer", false},
	{"github.com/go-chi/chi/v5/middleware.RequestID", false}, {"github.com/go-chi/chi/v5/middleware.RealIP", false},
	{"github.com/go-chi/chi/v5/middleware.BasicAuth", true}, {"github.com/go-chi/chi/v5/middleware.Compress", false},
	{"github.com/labstack/echo/v4/middleware.Logger", false}, {"github.com/labstack/echo/v4/middleware.Recover", false},
	{"github.com/labstack/echo/v4/middleware.RequestID", false}, {"github.com/labstack/echo/v4/middleware.BasicAuth", true},
	{"github.com/labstack/echo/v4/middleware.KeyAuth", true},
	// axum, tower-http
	{"axum.extension::Extension", false}, {"axum.middleware::map_response::map_response", false}, {"tower-http.trace::TraceLayer", false},
	{"tower-http.cors::CorsLayer", false}, {"tower-http.compression::CompressionLayer", false}, {"tower-http.request_id::SetRequestIdLayer", false},
	{"tower-http.request_id::PropagateRequestIdLayer", false}, {"tower-http.set_header::SetResponseHeaderLayer", false},
	{"tower-http.validate_request::ValidateRequestHeaderLayer", true}, {"tower-http.auth::AsyncRequireAuthorizationLayer", true},
	// Spring, Jakarta
	{"org.springframework.security.access.prepost.PreAuthorize", true}, {"org.springframework.security.access.annotation.Secured", true},
	{"jakarta.annotation.security.RolesAllowed", true}, {"javax.annotation.security.RolesAllowed", true},
	{"jakarta.annotation.security.DenyAll", true}, {"javax.annotation.security.DenyAll", true},
	{"jakarta.annotation.security.PermitAll", false}, {"javax.annotation.security.PermitAll", false},
	// Express
	{"npm:express.json", false}, {"npm:express.urlencoded", false}, {"npm:express.static", false}, {"npm:express.default.json", false},
}

// permission are the methods of a permission class.
var permission = []Method{{"has_permission", Truth}}

// Frameworks are the frameworks that differ from the plain form Next, or put something in front in more ways than a call.
var Frameworks = []Framework{
	{ID: 1, Unwinds: true}, {ID: 10, Unwinds: true}, {ID: 24, Unwinds: true}, {ID: 26, Unwinds: true}, {ID: 27, Unwinds: true}, {ID: 28, Unwinds: true},
	{ID: 25, Unwinds: true, Use: Abort, Aborts: []string{"Abort", "AbortWithStatus", "AbortWithStatusJSON", "AbortWithError", "AbortWithStatusPureJSON"}},
	{ID: 45, ErrorNext: true},
	{ID: 46, Use: Truth, Decorated: Truth, Classes: []Method{{"canActivate", Truth}, {"intercept", Next}, {"transform", Raises}, {"catch", Raises}, {"use", Next}}, Modules: Modules{Declares: Callee{"npm:@nestjs/common", "Module"}, Makes: Callee{"npm:@nestjs/core", "create"},
		Controllers: "controllers", Providers: "providers", Imports: "imports"}, Tokens: []Token{{"APP_GUARD", []Method{{"canActivate", Truth}}}, {"APP_INTERCEPTOR", []Method{{"intercept", Next}}},
		{"APP_PIPE", []Method{{"transform", Raises}}}}},
	{ID: 73, Use: Answers, Here: Answers, OptionHooks: []string{"onRequest", "preParsing", "preValidation", "preHandler"}},
	{ID: 111, Unwinds: true, Stack: Stack{Callee{"tower", "ServiceBuilder::new"}, "layer"}},
	{ID: 110, Unwinds: true},
	{ID: 302, Use: Returns, Decorated: Returns},
	{ID: 303, Options: []string{"middleware", "dependencies"}, Apart: []string{"mount"}, Copies: []string{"functools.wraps", "functools.update_wrapper"}, Quiet: "auto_error",
		Askers: []string{"APIKeyHeader", "APIKeyQuery", "APIKeyCookie", "HTTPBasic", "HTTPBearer", "HTTPDigest", "OAuth2", "OAuth2PasswordBearer",
			"OAuth2AuthorizationCodeBearer", "OpenIdConnect"}, Here: Raises, Classes: []Method{{"dispatch", Next}, {"__call__", Next}}},
	{ID: 305, Lists: []List{{Global: "MIDDLEWARE", Methods: []Method{{"__call__", Next}, {"process_request", Returns}, {"process_view", Returns}}},
		{Global: "REST_FRAMEWORK", Setting: "DEFAULT_PERMISSION_CLASSES", Only: "rest_framework", Methods: permission}},
		Attributes: []Attribute{{Name: "permission_classes", Methods: permission, Default: "REST_FRAMEWORK", Overrides: "get_permissions", Base: "rest_framework"}},
		Decorators: []Decorator{{Callee{"rest_framework", "permission_classes"}, permission}},
		Own:        []string{"django", "rest_framework", "builtins", "typing", "object"}, ClassMethods: []Method{{"dispatch", Next}, {"initial", Next}}, ClassMakers: []string{"as_view"},
		ClassWrappers: []Callee{{"django.utils.decorators", "method_decorator"}}},
	{ID: 381, Object: "__call__", Options: []string{"middleware"}, Classes: []Method{{"dispatch", Next}, {"__call__", Next}}},
	{ID: 391, Rules: &Rules{
		Callbacks: map[string]Form{"Filter": Next, "HttpFilter": Next, "GenericFilterBean": Next, "OncePerRequestFilter": Next, "WebFilter": Next},
		Inside:    map[string]Form{"HandlerInterceptor": Truth, "AsyncHandlerInterceptor": Truth, "HandlerInterceptorAdapter": Truth}, Made: "made",
		Passes:   []string{"doFilter", "filter"},
		Matchers: []string{"requestMatchers", "antMatchers", "mvcMatchers", "pathMatchers", "regexMatchers", "matchers"},
		All:      []string{"anyRequest", "anyExchange"}, Lets: []string{"permitAll", "anonymous"},
		Asks: []string{"authenticated", "fullyAuthenticated", "rememberMe", "denyAll", "hasRole", "hasAnyRole", "hasAuthority", "hasAnyAuthority", "hasIpAddress",
			"access", "hasAllRoles", "hasAllAuthorities"},
		For: []string{"securityMatcher", "securityMatchers", "antMatcher", "mvcMatcher", "requestMatcher"}, Ignore: "ignoring",
		Filter: []string{"addFilterBefore", "addFilterAfter", "addFilterAt", "addFilter"},
		Inner:  "addInterceptor", With: "addPathPatterns", Without: "excludePathPatterns",
		Checks:   []string{"PreAuthorize", "Secured", "RolesAllowed", "DenyAll", "PermitAll"},
		TurnedOn: []string{"EnableMethodSecurity", "EnableGlobalMethodSecurity", "EnableReactiveMethodSecurity"}}},
	// Jakarta RESTful Web Services 4.0, 6.3: a filter refuses by abortWith, or raises; 3.4.1: a locator gives the object that serves the rest,
	// and refuses by raising
	{ID: 395, Use: Abort, Aborts: []string{"abortWith"}, Rules: &Rules{Callbacks: map[string]Form{"ContainerRequestFilter": Abort}, Made: "made",
		Beside: []string{"DynamicFeature", "Filter", "HttpFilter", "WebFilter"},
		Checks: []string{"RolesAllowed", "DenyAll", "PermitAll"}}},
}

// Procedures is a library whose routes are values built by a chain of calls on one object the library makes.
type Procedures struct {
	Library    string
	Maker      Callee // what the program imports to make the object
	Router     string // the member of it that makes an object of procedures a router, Merge one that joins routers
	Merge      string
	Use        string // the calls of a chain that put a function in front, and those that take over another chain's
	Joins      []string
	Middleware string // the member that makes a function a middleware
	Next       string
	Ends       map[string]model.RequestMethod // the calls that end a chain with the function that serves it, and the method it is asked by
}

// Procedural are those libraries.
var Procedural = []Procedures{
	// https://trpc.io/docs/server/procedures, /server/middlewares, /server/merging-routers, /rpc: a query is asked by GET, a mutation by POST
	{Library: "tRPC", Maker: Callee{"npm:@trpc/server", "initTRPC"}, Router: "router", Merge: "mergeRouters", Use: "use", Joins: []string{"concat", "unstable_concat"},
		Middleware: "middleware", Next: "next", Ends: map[string]model.RequestMethod{"query": model.MethodGet, "mutation": model.MethodPost, "subscription": model.MethodGet}},
}

// EndpointRouter is a library whose endpoints are made one by one and given to one router, which runs functions before all of them.
type EndpointRouter struct {
	Library  string
	Pkg      string
	Endpoint string // the function that makes an endpoint, or whose member does (createEndpoint.create)
	Router   string // makes the router of an object of them and of options
	Before   string // the option that lists what runs before those under a path: objects with a path in Path and a function in Function
	Path     string
	Function string
	First    string // the option that is a function which sees every request first
}

// EndpointRouters are those libraries.
var EndpointRouters = []EndpointRouter{
	// https://github.com/bekacru/better-call: createRouter(endpoints, { routerMiddleware: [{ path: "/**", middleware }], onRequest })
	{Library: "better-call", Pkg: "npm:better-call", Endpoint: "createEndpoint", Router: "createRouter", Before: "routerMiddleware", Path: "path", Function: "middleware", First: "onRequest"},
}

// FileServed are the rules by which a file's place makes its exports routes, FilesOf the framework they are of.
var FileServed = func() []*catalog.FileRule {
	out := make([]*catalog.FileRule, len(nextjs.Package.Files))
	for i := range out {
		out[i] = &nextjs.Package.Files[i]
	}
	return out
}()

const FilesOf = "Next.js"

// Before is the file, beside the directory the served files are in, whose function runs before them for the paths it states
// (https://nextjs.org/docs/app/api-reference/file-conventions/proxy; middleware before version 16).
type Before struct {
	Names   []string // of the file, and of the function it exports, beside "default"
	Config  string   // its export that says for which paths, in member Paths: a pattern, an object with one in Source, or a list of these
	Paths   string
	Path    string // the member of the request's address that is its path
	Source  string
	Asks    []string // the members of such an object by which it is for some requests alone
	Ignores string   // the member that, given false, has the pattern stand for the path with its language
	Form    Framework
}

// FilesBefore is the one of FileServed.
var FilesBefore = Before{Names: []string{"middleware", "proxy"}, Config: "config", Paths: "matcher", Path: "pathname", Source: "source", Asks: []string{"has", "missing"}, Ignores: "locale",
	Form: Framework{Lets: Callee{"npm:next", "next"}}}

// Of is the framework of catalogue package id: the plain one, whose middleware refuses by not calling the next, when none is stated.
func Of(id model.FrameworkID) Framework {
	for _, f := range Frameworks {
		if f.ID == id {
			return f
		}
	}
	return Framework{ID: id}
}

// Says is what is known of a library's name: whether it can refuse; known false for one not listed.
func Says(name string) (refuses, known bool) {
	for _, k := range Library {
		if k.Name == name || sameItem(k.Name, name) {
			return k.Refuses, true
		}
	}
	return false, false
}

// sameItem reports whether name is of the item of a crate that known names, by whatever module of the crate: a crate's re-export is
// one path (trace::TraceLayer), the declaration another (trace::layer::TraceLayer::new_for_http).
func sameItem(known, name string) bool {
	crate, path, ok := strings.Cut(known, ".")
	if !ok || !strings.Contains(path, "::") || !strings.HasPrefix(name, crate+".") {
		return false
	}
	item := path[strings.LastIndex(path, "::"):]
	at := strings.Index(name, item)
	if at < 0 {
		return false
	}
	rest := name[at+len(item):]
	return rest == "" || strings.HasPrefix(rest, "::") || rest[0] == '.'
}
