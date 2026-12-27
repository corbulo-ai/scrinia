package jest

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// Jest's declarations (@types/jest It, @jest/environment Jest): test(name, fn, timeout)'s body is fn, never the
// timeout; jest.mock returns the jest object and its factory's result is the module importers get; spyOn
// replaces obj[name]; useFakeTimers returns jest.
func TestJestContracts(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	for _, callee := range []c.Callee{c.Fn(globals, "test"), c.Fn(s.Global, "it"), c.M(s.Global, "jest.It", "only"), c.Fn(globals, "afterEach")} {
		e := one(callee)
		require.Equal(t, c.LastFunc(), e.Summary.Callbacks[0].Function, callee.String())
	}
	for _, recv := range []c.Callee{c.M(environment, "Jest", "mock"), c.M(s.Global, "jest", "mock")} {
		e := one(recv)
		require.Equal(t, s.Self, *e.Summary.Results[0].Alias, recv.String())
		require.Empty(t, e.Summary.Callbacks[0].Results)
		require.False(t, e.Summary.Complete)
	}
	spy := one(c.M(environment, "Jest", "spyOn"))
	require.Equal(t, []c.Endpoint{s.A0.Elem()}, spy.Summary.Writes)
	require.Equal(t, s.Self, *one(c.M(environment, "Jest", "useFakeTimers")).Summary.Results[0].Alias)
	require.False(t, one(c.M(environment, "Jest", "fn")).Summary.Complete)
	require.Equal(t, s.Self.At("actual"), one(c.M(s.Global, "jest.Matchers", "toThrowError")).Summary.Callbacks[0].Function)
}

// describe.skip runs its factory (jest-circus's _dispatchDescribe calls blockFn() whatever the block's mode, so the
// tests it registers are reported skipped): the rule calls its last function argument, as describe.only does, and
// registers no test entry. Control: test.skip's body is never called.
func TestJestSkippedSuiteRunsItsFactory(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	suite := one(c.M(s.Global, "jest.Describe", "skip"))
	require.Equal(t, one(c.M(s.Global, "jest.Describe", "only")).Summary.Callbacks, suite.Summary.Callbacks)
	require.NotEmpty(t, suite.Summary.Callbacks)
	require.Empty(t, suite.Wiring)
	require.Empty(t, one(c.M(s.Global, "jest.It", "skip")).Summary.Callbacks, "control: a skipped test's body is not called")
}
