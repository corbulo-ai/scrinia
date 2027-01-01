// Package unreadroutes names the web frameworks whose route registrations no rule of the catalogue reads. A program
// importing one has routes the index does not list: the answer to "which routes" says so (gql routes), and is never
// "none, complete". A framework that gets a rule leaves this table in the same change.
//
// An import is spelled as File.imports has it: "java:<package>.<class>", "npm:<package>", "py:<module>", a Go import
// path, a Ruby require as written, a Rust crate.
package unreadroutes

import "strings"

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"springframework", "micronaut", "aiohttp", "litestar", "restify", "elysia"}

// imports are regular expressions, each over a whole import.
var imports = []string{
	// Java: the functional routes of Spring, JAX-RS, Micronaut
	`java:org\.springframework\.web\.(reactive|servlet)\.function(\.server)?(\.RouterFunctions?)?`,
	`java:(jakarta|javax)\.ws\.rs(\.(Path|GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS))?`,
	`java:io\.micronaut\.http\.annotation(\.(Controller|Get|Post|Put|Delete|Patch))?`,
	// Python
	`py:(aiohttp\.web|tornado\.web|bottle|falcon|sanic|litestar|pyramid\.config)(\..*)?`,
	// JavaScript and TypeScript
	`npm:(hono|@hapi/hapi|restify|polka|elysia)(\..*)?`,
	// Go
	`github\.com/(beego/beego/v2/server/web|emicklei/go-restful(/v[0-9]+)?|fasthttp/router|kataras/iris(/v[0-9]+)?)`,
	// Ruby: a classic application (its top-level verbs), and the routing libraries
	`sinatra|roda|hanami/router`,
	// Rust
	// Rust: the path in the crate where the import resolves, else the path written, below the module that imports it
	`([^:]*\.)?(rocket|warp|poem|utoipa[-_]axum)([.:].*)?`,
}

// Imports is the regular expression of an import that brings a framework whose routes are not read.
func Imports() string { return "^(" + strings.Join(imports, "|") + ")$" }

// Check is something that may stand in front of a framework's routes and that no rule reads, known by what files import.
type Check struct {
	Routes string // the imports of a file that registers routes of the framework
	With   string // the import that says it is used; "": it always may be
	Any    bool   // With may be in any file of the program, not only in that of the route
	Note   string // for a reader: what it is and where to look
}

// Checks are those of the frameworks whose routes are read.
var Checks = []Check{
	{Routes: `npm:@nestjs/common(\..*)?`, With: `npm:@nestjs/common\.(MiddlewareConsumer|NestModule)`, Any: true,
		Note: "what a module's configure applies (consumer.apply(f).forRoutes(...)) is not read"},
}
