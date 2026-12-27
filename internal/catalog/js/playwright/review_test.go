package playwright

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// Playwright's TestType: test.skip(title, body) registers the body, test.skip(condition, description) and
// test.skip(callback, description) register nothing (the registration needs a title at argument 0); hooks take
// an optional title before the body; page.route resolves a promise.
func TestPlaywrightContracts(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	for _, name := range []string{"skip", "fixme", "fail"} {
		w := one(c.M(pkg, "TestType", name)).Wiring[0]
		require.Equal(t, c.LastFunc(), *w.Handler, name)
		require.Equal(t, c.Arity(c.Arg(0), c.FormNotFunction), w.If, name)
	}
	for _, name := range []string{"beforeEach", "afterAll"} {
		require.Equal(t, c.LastFunc(), one(c.M(pkg, "TestType", name)).Summary.Callbacks[0].Function, name)
	}
	route := one(c.M(core, "Page", "route"))
	require.True(t, route.Summary.Results[0].Fresh)
	require.Equal(t, c.NilNever, route.Summary.Results[0].Nil)
	require.Equal(t, c.LastFunc(), one(c.Fn(pkg, "default")).Summary.Callbacks[0].Function)
}
