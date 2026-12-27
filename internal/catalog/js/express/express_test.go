package express

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func assembled(t *testing.T) *c.Catalog {
	t.Helper()
	cat, err := c.New(Package)
	require.NoError(t, err)
	return cat
}

// router.get('/u', auth, h): a GET route of the chain from argument 1 (auth route middleware, h the
// handler, by position), on IRouter and on Application's own get (its other verbs are IRouter's); an IRoute's verbs
// take no path: their route is at the route(p) prefix itself.
func TestRoutes(t *testing.T) {
	cat := assembled(t)
	for _, recv := range []string{"IRouter", "Application"} {
		for _, v := range Verbs {
			if recv == "Application" && v.Name != "get" {
				require.Empty(t, cat.Lookup(c.M(core, recv, v.Name)), "Application inherits "+v.Name)
				continue
			}
			es := cat.Lookup(c.M(core, recv, v.Name))
			require.Len(t, es, 1, recv+"."+v.Name)
			want := []c.Wiring{{Kind: c.WireRoute, Method: v.Method, Path: s.P(s.A0), Join: c.JoinConcat, Handler: s.P(s.A1), Chain: true,
				ErrorParams: errorParams}}
			if recv == "Application" && v.Name == "get" {
				want[0].If = c.Arity(s.A1, c.FormPassed) // app.get(name) reads a setting
			}
			require.Equal(t, want, es[0].Wiring)
			if want[0].If == nil {
				require.False(t, want[0].Deferred(true), "a chain has its stored form")
			}
		}
	}
	w := cat.Lookup(c.M(core, "IRoute", "post"))[0].Wiring
	require.Len(t, w, 1)
	require.Nil(t, w[0].Path)
	require.Equal(t, c.JoinConcat, w[0].Join)
	require.Equal(t, s.A0, *w[0].Handler)
	require.True(t, w[0].Chain)
	require.Equal(t, c.WireSub, cat.Lookup(c.M(core, "IRouter", "route"))[0].Wiring[0].Kind)
}

// use(prefix?, ...handlers): the prefix is optional, a four-parameter handler is an error handler.
func TestUse(t *testing.T) {
	cat := assembled(t)
	w := cat.Lookup(c.M(core, "Application", "use"))[0].Wiring[0]
	require.Equal(t, c.WireUse, w.Kind)
	require.True(t, w.OptionalPath)
	require.Equal(t, c.UseLater, w.Scope)
	require.Equal(t, uint8(4), w.ErrorParams)
	require.False(t, w.Deferred(true), "an optional prefix has its stored form")
	require.Equal(t, c.WireRouter, cat.Lookup(c.Fn(pkg, "Router"))[0].Wiring[0].Kind)
	require.Equal(t, c.WireRouter, cat.Lookup(c.Fn(pkg, "default"))[0].Wiring[0].Kind)
	require.Equal(t, c.WireServe, cat.Lookup(c.M(core, "Application", "listen"))[0].Wiring[0].Kind)
}

// A verb on any other receiver is no route: a Map's get, a cache client's get, axios.get, a local get function, a
// fastify instance's get.
func TestNoMatch(t *testing.T) {
	cat := assembled(t)
	for _, miss := range []c.Callee{c.M(s.Global, "Map", "get"), c.M("npm:ioredis", "Redis", "get"), c.M("npm:axios", "Axios", "get"),
		c.Fn("src/routes.ts", "get"), c.M("npm:fastify", "FastifyInstance", "get"), c.Fn(core, "get"), c.Fn(pkg, "get")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}

// Every function of a route's chain and every middleware is called per request with the client's request as its
// first parameter, whose member body is the request's body, and the response as its second: instances of
// express-serve-static-core's Request and Response (the registration's wiring says which are error handlers: they
// get none, see derive/across and link's parameter classes).
func TestHandlersAreCalledWithTheRequest(t *testing.T) {
	cat := assembled(t)
	res := c.Made()
	res.Class = &c.ClassName{Pkg: core, Name: "Response"}
	req := []c.Passed{{Kind: c.PassExternal, Source: model.InputRequest, Body: "body", Class: &c.ClassName{Pkg: core, Name: "Request"}}, res}
	for _, v := range Verbs {
		cb := cat.Lookup(c.M(core, "IRouter", v.Name))[0].Summary.Callbacks
		require.Equal(t, []c.Callback{{Function: s.A1, When: c.WhenRepeated, Params: req}}, cb, v.Name)
		cb = cat.Lookup(c.M(core, "IRoute", v.Name))[0].Summary.Callbacks
		require.Equal(t, []c.Callback{{Function: s.A0, When: c.WhenRepeated, Params: req}}, cb, "route."+v.Name)
	}
	use := cat.Lookup(c.M(core, "IRouter", "use"))[0].Summary.Callbacks
	require.Equal(t, []c.Callback{{Function: s.A0, When: c.WhenRepeated, If: c.Arity(s.A0, c.FormFunction), Params: req},
		{Function: s.A1, When: c.WhenRepeated, Params: req}}, use)
}

// The request's input maps are request values of their source.
func TestRequestMembers(t *testing.T) {
	cat := assembled(t)
	r := cat.Member(c.Member{Pkg: core, Type: "Request", Name: "query"})
	require.NotNil(t, r)
	require.Equal(t, model.InputQuery, r.Wiring[0].Source)
	require.Nil(t, cat.Member(c.Member{Pkg: core, Type: "Request", Name: "method"}))
	require.Nil(t, cat.Member(c.Member{Pkg: "src/types.ts", Type: "Request", Name: "query"}))
}
