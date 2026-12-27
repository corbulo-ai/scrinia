// Declarations of github.com/julienschmidt/httprouter at v1.3.0 (declarations only, no body).

package httprouter

import (
	p1 "context"
	p0 "net/http"
)

func CleanPath(p string) string

type Handle func(p0.ResponseWriter, *p0.Request, Params)

func New() *Router

type Param struct {
	Key   string
	Value string
}
type Params []Param

func (Params) ByName(name string) string
func ParamsFromContext(ctx p1.Context) Params

var ParamsKey paramsKey

type Router struct {
	trees                  map[string]*node
	RedirectTrailingSlash  bool
	RedirectFixedPath      bool
	HandleMethodNotAllowed bool
	HandleOPTIONS          bool
	GlobalOPTIONS          p0.Handler
	globalAllowed          string
	NotFound               p0.Handler
	MethodNotAllowed       p0.Handler
	PanicHandler           func(p0.ResponseWriter, *p0.Request, interface{})
}

func (*Router) GET(path string, handle Handle)
func (*Router) HEAD(path string, handle Handle)
func (*Router) OPTIONS(path string, handle Handle)
func (*Router) POST(path string, handle Handle)
func (*Router) PUT(path string, handle Handle)
func (*Router) PATCH(path string, handle Handle)
func (*Router) DELETE(path string, handle Handle)
func (*Router) Handle(method string, path string, handle Handle)
func (*Router) Handler(method string, path string, handler p0.Handler)
func (*Router) HandlerFunc(method string, path string, handler p0.HandlerFunc)
func (*Router) ServeFiles(path string, root p0.FileSystem)
func (*Router) recv(w p0.ResponseWriter, req *p0.Request)
func (*Router) Lookup(method string, path string) (Handle, Params, bool)
func (*Router) allowed(path string, reqMethod string) (allow string)
func (*Router) ServeHTTP(w p0.ResponseWriter, req *p0.Request)

type node struct {
	path      string
	wildChild bool
	nType     nodeType
	maxParams uint8
	priority  uint32
	indices   string
	children  []*node
	handle    Handle
}

func (*node) incrementChildPrio(pos int) int
func (*node) addRoute(path string, handle Handle)
func (*node) insertChild(numParams uint8, path string, fullPath string, handle Handle)
func (*node) getValue(path string) (handle Handle, p Params, tsr bool)
func (*node) findCaseInsensitivePath(path string, fixTrailingSlash bool) (ciPath []byte, found bool)
func (*node) findCaseInsensitivePathRec(path string, ciPath []byte, rb [4]byte, fixTrailingSlash bool) ([]byte, bool)

type nodeType uint8
type paramsKey struct{}
