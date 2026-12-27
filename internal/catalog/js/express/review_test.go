package express

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// Express 4/5 (express-serve-static-core): app.get(name) with one argument reads a setting and registers no
// route; render, sendFile and download call their trailing callback (render then does not send the html); listen
// calls only a function callback; the response's writers send a body computed from their argument (res.json sends
// JSON text), the same body node's res.write writes (the response's Elem part); req.headers is node:http's.
func TestExpressContracts(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	get := one(c.M(core, "Application", "get"))
	require.Equal(t, c.Arity(s.A1, c.FormPassed), get.Wiring[0].If, "a route needs a handler after the path")
	require.Nil(t, get.Summary.Results[0].Alias)
	require.Contains(t, get.Summary.Conditional, c.Conditional{Result: &c.Result{Alias: s.P(s.Self), Nil: c.NilNever}, Cond: *c.Arity(s.A1, c.FormPassed)})
	require.Nil(t, one(c.M(core, "IRouter", "get")).Wiring[0].If, "a router's get is always a route")
	for _, name := range []string{"render", "sendFile", "download"} {
		e := one(c.M(core, "Response", name))
		require.Equal(t, c.LastFunc(), e.Summary.Callbacks[0].Function, name)
	}
	require.Equal(t, c.LastFunc(), one(c.M(core, "Application", "listen")).Summary.Callbacks[0].Function)
	for _, name := range []string{"json", "send"} {
		require.Equal(t, []c.Flow{{From: s.A0, To: s.Self.Elem(), How: c.HowDerived}, {From: s.Self, To: s.R0, How: c.HowCopy}},
			one(c.M(core, "Response", name)).Summary.Flows, name)
	}
	require.Nil(t, cat.Member(c.Member{Pkg: core, Type: "Request", Name: "headers"}), "headers is declared on IncomingMessage")
}
