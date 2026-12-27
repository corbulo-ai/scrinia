package api

import "example.com/disp/routing"

// HTTPServer holds the route register.
type HTTPServer struct {
	RouteRegister routing.RouteRegister
}

// Register registers the API's routes through the interface.
func (hs *HTTPServer) Register() {
	r := hs.RouteRegister
	r.Get("/health")
	r.Group("/api", func(apiRoute routing.RouteRegister) {
		apiRoute.Group("/org", func(orgRoute routing.RouteRegister) {
			orgRoute.Get("/quotas")
		})
	})
}

// New makes a server.
func New() *HTTPServer {
	return &HTTPServer{RouteRegister: routing.NewRouteRegister()}
}
