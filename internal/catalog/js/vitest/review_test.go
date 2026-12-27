package vitest

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// Vitest 4.0.18's declarations (@vitest/runner TestCollectorCallable, vitest VitestUtils): the test body is the
// last function argument, test(name, fn, timeout) and test(name, options, fn) alike; vi.mock returns undefined
// and its factory's result is the module importers get; spyOn replaces obj[name]; stubGlobal, stubEnv and
// useFakeTimers return vi; toThrow calls the actual.
func TestVitestContracts(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	for _, callee := range []c.Callee{c.Fn(runner, "test"), c.Fn(runner, "it"), c.Fn(runner, "describe"), c.M(runner, "TestAPI", "only"),
		c.M(runner, "SuiteAPI", "only"), c.Fn(runner, "beforeEach")} {
		e := one(callee)
		require.Equal(t, c.LastFunc(), e.Summary.Callbacks[0].Function, "%s: never the timeout or options", callee)
		if len(e.Wiring) > 0 {
			require.Equal(t, c.LastFunc(), *e.Wiring[0].Handler, callee.String())
		}
	}
	require.Empty(t, one(c.M(runner, "SuiteAPI", "only")).Wiring, "a suite's factory is no test entry")
	require.Len(t, cat.Lookup(c.M(runner, "SuiteAPI", "shuffle")), 1)
	// A skipped test's body is never called. A skipped suite's factory is: @vitest/runner's collectTask runs every
	// suite's factory to collect its tests, which the mode "skip" then reports skipped (packages/runner/src/suite.ts
	// createSuiteCollector, collect.ts), so describe.skip calls its last function argument, as describe does.
	skip := one(c.M(runner, "TestAPI", "skip")).Summary
	require.Empty(t, skip.Callbacks, "a skipped test's body is never called")
	require.True(t, skip.Complete)
	suite := one(c.M(runner, "SuiteAPI", "skip"))
	require.Equal(t, one(c.Fn(runner, "describe")).Summary.Callbacks, suite.Summary.Callbacks, "a skipped suite's factory runs, as describe's")
	require.Empty(t, suite.Wiring, "a suite's factory is no test entry")
	require.Empty(t, cat.Lookup(c.M(runner, "SuiteAPI", "fails")), "fails is a test modifier only")
	vi := func(name string) *c.Entry { return one(c.M(pkg, "VitestUtils", name)) }
	mock := vi("mock")
	require.Equal(t, c.NilAlways, mock.Summary.Results[0].Nil)
	require.False(t, mock.Summary.Complete)
	require.Empty(t, mock.Summary.Callbacks[0].Results, "the factory's result is the mocked module's exports, not mock's result")
	spy := vi("spyOn")
	require.Equal(t, []c.Endpoint{s.A0.Elem()}, spy.Summary.Writes)
	require.False(t, spy.Summary.Complete)
	for _, name := range []string{"stubGlobal", "stubEnv", "useFakeTimers"} {
		e := vi(name)
		require.Equal(t, s.Self, *e.Summary.Results[0].Alias, name)
		require.False(t, e.Summary.Complete, "%s writes a global no endpoint names", name)
	}
	require.False(t, vi("fn").Summary.Complete, "the mock passes its own arguments to the implementation")
	throw := one(c.M(expect, "JestAssertion", "toThrow"))
	require.Equal(t, s.Self.At("actual"), throw.Summary.Callbacks[0].Function)
	require.Empty(t, cat.Lookup(c.M(expect, "JestAssertion", "resolves")), "resolves is a property")
}
