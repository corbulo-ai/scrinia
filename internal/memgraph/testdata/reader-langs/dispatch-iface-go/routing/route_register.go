package routing

// Handler is one handler of a route.
type Handler any

// RouteRegister registers routes.
type RouteRegister interface {
	Get(string, ...Handler)
	Group(string, func(RouteRegister), ...Handler)
}

// RouteRegisterImpl is the one implementation of RouteRegister.
type RouteRegisterImpl struct {
	prefix string
	routes []string
	groups []*RouteRegisterImpl
}

// NewRouteRegister makes a register.
func NewRouteRegister() *RouteRegisterImpl {
	return &RouteRegisterImpl{}
}

// Get registers a GET route.
func (rr *RouteRegisterImpl) Get(pattern string, handlers ...Handler) {
	rr.routes = append(rr.routes, rr.prefix+pattern)
}

// Group runs fn on a register of the routes under pattern.
func (rr *RouteRegisterImpl) Group(pattern string, fn func(rr RouteRegister), handlers ...Handler) {
	group := &RouteRegisterImpl{prefix: rr.prefix + pattern}
	fn(group)
	rr.groups = append(rr.groups, group)
}

// Use calls through the interface in the file that declares it and its implementer.
func Use(r RouteRegister) {
	r.Get("/use")
}
