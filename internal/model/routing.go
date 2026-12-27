package model

// MiddlewareScope is where a middleware applies (primitive W4).
type MiddlewareScope uint8

// Middleware scopes.
const (
	ScopeInvalid MiddlewareScope = iota // zero value; never stored
	ScopeGlobal                         // every route of the router
	ScopeGroup                          // the routes of one group or mounted child
	ScopeRoute                          // one route
)
