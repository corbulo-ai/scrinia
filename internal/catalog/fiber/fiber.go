// Package fiber is the catalogue of github.com/gofiber/fiber/v2: construction, method registrations, groups and
// middleware. The route stack's construction was read only as far as the registration order (router.go:225-302
// register, 103-156 next): the rules are not complete. Mount, Static, a prefix given to Use and route names are not
// stated.
//
// A handler runs concurrently with itself: an App serves with fasthttp (listen.go:57 app.server.Serve), whose
// worker pool runs each connection on a goroutine (github.com/valyala/fasthttp@v1.51.0 workerpool.go:195-197).
package fiber

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/gofiber/fiber/v2"

// Package is the fiber catalogue package.
var Package = &c.Package{ID: 27, Name: "fiber", Entries: entries(), Cells: []c.Cell{{Name: body,
	Source: "fiber@v2.52.16 ctx.go: the context's fasthttp request holds the body; Body returns it (decompressed), BodyParser decodes it"}}}

// body is a context's request body, as Body and BodyParser read it.
const body = pkg + ".Ctx#body"

var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"Get", model.MethodGet}, {"Head", model.MethodHead}, {"Post", model.MethodPost}, {"Put", model.MethodPut},
	{"Delete", model.MethodDelete}, {"Connect", model.MethodConnect}, {"Options", model.MethodOptions},
	{"Trace", model.MethodTrace}, {"Patch", model.MethodPatch}, {"All", model.MethodAny}}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	at := func(e c.Entry, s *c.Summary) c.Entry {
		e.Summary, e.Module, e.Versions = s, pkg, c.Versions{Min: "v2.52.16", Max: "v2.52.16"}
		return e
	}
	fresh := []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}
	// A handler (func(*Ctx) error) runs later, per request, with the context fiber fills from the client's request
	// (router.go:158-181 handler, 103-156 next: the route stack is walked in registration order and the first
	// matching route's handlers run; ctx.go:1033-1046 Next continues with the route's next handler, then the stack).
	invoked := func(fn c.Endpoint) []c.Callback {
		return []c.Callback{{Function: fn, When: c.WhenRepeated, Params: []c.Passed{{Kind: c.PassExternal, Source: model.InputRequest, Body: body}}}}
	}
	registered := func(path, handlers c.Endpoint) *c.Summary {
		return &c.Summary{Params: handlers.Index + 1, Variadic: true, NResults: 1, Panics: true,
			Flows: []c.Flow{{From: path, To: c.Recv(), How: c.HowDerived}, {From: handlers, To: c.Recv(), How: c.HowCopy},
				{From: c.Recv(), To: c.Res(0), How: c.HowCopy}},
			Callbacks: invoked(handlers)}
	}
	out := []c.Entry{
		// app.go:497-590 New: a new App.
		at(c.Rule(c.Fn(pkg, "New"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRouter}}}), &c.Summary{Params: 1, Variadic: true, NResults: 1, Results: fresh}),
	}
	// A group's path is its prefix without trailing slashes, then the path with a leading slash added when it has
	// none (helpers.go:218-228 getGroupPath); an App registers the path as written (it has no prefix).
	for _, recv := range []string{"App", "Group", "Router"} {
		made := func(e c.Entry) c.Entry { return e }
		if recv == "Router" { // the interface
			made = c.OfInterface
		}
		for _, v := range verbs {
			out = append(out, at(c.Rule(c.M(pkg, recv, v.name), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: v.method, Path: &a0,
				Handler: &a1, Chain: true, Join: c.JoinSlashTrimmed}}}), registered(a0, a1)))
		}
		a2 := c.Arg(2)
		out = append(out,
			at(c.Rule(c.M(pkg, recv, "Add"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: model.MethodAny, MethodArg: &a0, Path: &a1,
				Handler: &a2, Chain: true, Join: c.JoinSlashTrimmed}}}), registered(a1, a2)),
			// Use takes handlers and, optionally, prefix strings (app.go:685-712, group.go:62-93: it panics on any other
			// argument); each handler is registered as a route of every method at this place of the stack, so it is in
			// front of the routes registered after it.
			at(c.Rule(c.M(pkg, recv, "Use"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireUse, Path: &a0, OptionalPath: true, Join: c.JoinSlashTrimmed, Handler: &a1, Rest: true, Scope: c.UseLater, Alias: true}}}),
				&c.Summary{Params: 1, Variadic: true, NResults: 1, Panics: true,
					Flows:     []c.Flow{{From: a0, To: c.Recv(), How: c.HowCopy}, {From: c.Recv(), To: c.Res(0), How: c.HowCopy}},
					Callbacks: invoked(a0)}),
			// app.go:793-803, group.go:181-194 Group: a new group under the joined prefix; its handlers are registered
			// as Use handlers at that prefix.
			made(at(c.Rule(c.M(pkg, recv, "Group"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireSub, Path: &a0, Join: c.JoinSlashTrimmed},
				{Kind: c.WireUse, Handler: &a1, Rest: true, Scope: c.UseMade}}}),
				&c.Summary{Params: 2, Variadic: true, NResults: 1, Panics: true, Results: fresh,
					Flows:     []c.Flow{{From: a0, To: c.Res(0), How: c.HowDerived}, {From: a1, To: c.Recv(), How: c.HowCopy}},
					Callbacks: invoked(a1)})),
			// app.go:807-818, group.go:198-209 Route: a new group under the prefix, fn called with it before
			// returning, the group returned.
			made(at(c.Rule(c.M(pkg, recv, "Route"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireGroup, Path: &a0, Handler: &a1, Join: c.JoinSlashTrimmed, Returns: true}}}),
				&c.Summary{Params: 3, Variadic: true, NResults: 1, Panics: true, Results: fresh,
					Flows:     []c.Flow{{From: a0, To: c.Res(0), How: c.HowDerived}},
					Callbacks: []c.Callback{{Function: a1, When: c.WhenNow, Params: []c.Passed{c.Made()}}}})),
		)
	}
	// the body reads: BodyParser decodes the body into what its argument points at; Body returns its bytes
	into := c.Arg(0)
	into.Below = true
	out = append(out,
		at(c.Rule(c.M(pkg, "Ctx", "BodyParser"), c.Entry{}), &c.Summary{Params: 1, NResults: 1,
			Flows: []c.Flow{{From: c.CellOf(c.Recv(), body), To: into, How: c.HowDerived}}}),
		at(c.Rule(c.M(pkg, "Ctx", "Body"), c.Entry{}), &c.Summary{NResults: 1,
			Flows: []c.Flow{{From: c.CellOf(c.Recv(), body), To: c.Res(0), How: c.HowCopy}}}))
	return out
}
