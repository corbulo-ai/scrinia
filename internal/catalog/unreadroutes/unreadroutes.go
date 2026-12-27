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
	// Java: Spring MVC and WebFlux, JAX-RS, Micronaut
	`java:org\.springframework\.web\.bind\.annotation(\.(RequestMapping|(Get|Post|Put|Delete|Patch)Mapping|RestController))?`,
	`java:org\.springframework\.web\.(reactive|servlet)\.function(\.server)?(\.RouterFunctions?)?`,
	`java:(jakarta|javax)\.ws\.rs(\.(Path|GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS))?`,
	`java:io\.micronaut\.http\.annotation(\.(Controller|Get|Post|Put|Delete|Patch))?`,
	// Python
	`py:(aiohttp\.web|tornado\.web|bottle|falcon|sanic|litestar|pyramid\.config|starlette\.routing)(\..*)?`,
	// JavaScript and TypeScript
	`npm:(hono|@hapi/hapi|restify|polka|elysia)(\..*)?`,
	// Go
	`github\.com/(beego/beego/v2/server/web|emicklei/go-restful(/v[0-9]+)?|fasthttp/router|kataras/iris(/v[0-9]+)?)`,
	// Ruby: a classic application (its top-level verbs), and the routing libraries
	`sinatra|grape|roda|hanami/router`,
	// Rust
	`(rocket|warp|poem)(::.*)?`,
}

// Imports is the regular expression of an import that brings a framework whose routes are not read.
func Imports() string { return "^(" + strings.Join(imports, "|") + ")$" }

// Files is the regular expression of the path of a file that is a route table by its framework's convention and
// imports nothing: a Rails application's config/routes.rb and the files under config/routes/.
func Files() string { return `(^|/)config/routes(\.rb|/.*\.rb)$` }
