package vitest

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// test(name, fn) registers fn (the last argument) as a test entry; hooks are setup and teardown, expect and its
// matchers assertions, vi.fn a double. Another module's test or a local it() is none of these.
func TestRules(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	suite := one(c.Fn(runner, "describe"))
	require.Empty(t, suite.Wiring, "a suite's factory is no test: the tests it registers are")
	require.Equal(t, c.LastFunc(), suite.Summary.Callbacks[0].Function, "the runner calls the factory")
	for _, name := range []string{"test", "it"} {
		w := one(c.Fn(runner, name)).Wiring[0]
		require.Equal(t, c.WireRegister, w.Kind)
		require.Equal(t, model.EntryTest, w.Entry)
		require.Equal(t, c.LastFunc(), *w.Handler)
	}
	require.Equal(t, model.EntryTest, one(c.M(runner, "TestAPI", "only")).Wiring[0].Entry)
	require.Empty(t, one(c.M(runner, "TestAPI", "skip")).Wiring, "a skipped test is no entry")
	require.Contains(t, one(c.Fn(runner, "beforeEach")).Labels, model.LabelTestSetup)
	require.Contains(t, one(c.Fn(runner, "afterAll")).Labels, model.LabelTestTeardown)
	require.Contains(t, one(c.Fn(pkg, "expect")).Labels, model.LabelAssert)
	require.Contains(t, one(c.M(expect, "JestAssertion", "toEqual")).Labels, model.LabelAssert)
	fn := one(c.M(pkg, "VitestUtils", "fn"))
	require.Contains(t, fn.Labels, model.LabelTestDouble)
	require.Equal(t, s.A0, fn.Summary.Callbacks[0].Function, "the implementation is what calling the mock calls")
	for _, miss := range []c.Callee{c.Fn("npm:mocha", "it"), c.Fn("src/util.test.ts", "test"), c.Fn(s.Global, "test"), c.M(pkg, "Assertion", "toEqual")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
