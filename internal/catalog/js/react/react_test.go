package react

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func one(t *testing.T, callee c.Callee) *c.Entry {
	t.Helper()
	cat, err := c.New(Package)
	require.NoError(t, err)
	es := cat.Lookup(callee)
	require.Len(t, es, 1, "%s has one rule", callee)
	return es[0]
}

// <C p={x}/> renders C later with its props: the JSX runtime's callback of argument 0 receives the element's props,
// which hold argument 1's members.
func TestRender(t *testing.T) {
	for _, callee := range []c.Callee{c.Fn(runtime, "jsx"), c.Fn(runtime, "jsxs"), c.Fn(devRT, "jsxDEV"), c.Fn(pkg, "createElement")} {
		e := one(t, callee)
		cb := e.Summary.Callbacks[0]
		require.Equal(t, s.A0, cb.Function, callee.String())
		// the component receives the config at argument 1 (the automatic runtime reuses it), or the props object
		// createElement builds from its members
		want := c.Pass(s.A1)
		if callee == c.Fn(pkg, "createElement") {
			want = c.PassDerived(s.A1)
		}
		require.Equal(t, []c.Passed{want}, cb.Params, "the component receives the element's props")
		require.Equal(t, c.WhenRepeated, cb.When)
		require.Contains(t, e.Summary.Flows, c.Flow{From: s.A1.Elem(), To: s.R0.At("props").Elem(), How: c.HowCopy})
	}
}

func TestHooks(t *testing.T) {
	tests := []struct {
		name  string
		hook  string
		check func(t *testing.T, e *c.Entry)
	}{
		{"useState is a cell: the setter writes what later renders read", "useState", func(t *testing.T, e *c.Entry) {
			cl := e.Summary.SiteStates[0]
			require.Equal(t, value, cl.Value)
			require.Equal(t, setter, *cl.Setter)
			require.True(t, cl.Lazy)
			require.Contains(t, e.Summary.Invokes, s.A0, "a function initialiser is called")
		}},
		{"useReducer's dispatch calls the reducer", "useReducer", func(t *testing.T, e *c.Entry) {
			require.Equal(t, s.A0, *e.Summary.SiteStates[0].Reducer)
		}},
		{"useRef's current is a cell written by field stores", "useRef", func(t *testing.T, e *c.Entry) {
			require.Nil(t, e.Summary.SiteStates[0].Setter)
			require.False(t, e.Summary.SiteStates[0].Lazy, "useRef does not call its initial value")
			require.Empty(t, e.Summary.Invokes)
		}},
		{"useEffect schedules its callback, whose result is the cleanup", "useEffect", func(t *testing.T, e *c.Entry) {
			require.Equal(t, []c.Event{{Kind: c.EventSchedule, Object: s.A0}}, e.Events)
			require.True(t, e.Summary.Callbacks[0].Disposer)
		}},
		{"useLayoutEffect too", "useLayoutEffect", func(t *testing.T, e *c.Entry) { require.Contains(t, e.Labels, model.LabelSchedule) }},
		{"useMemo returns its factory's result", "useMemo", func(t *testing.T, e *c.Entry) {
			require.Equal(t, s.R0, *e.Summary.Callbacks[0].Results[0].To)
			require.Equal(t, c.WhenMaybe, e.Summary.Callbacks[0].When)
		}},
		{"useCallback returns its function, not calling it", "useCallback", func(t *testing.T, e *c.Entry) {
			require.Empty(t, e.Summary.Callbacks)
			require.Equal(t, []c.Flow{{From: s.A0, To: s.R0, How: c.HowCopy}}, e.Summary.Flows)
		}},
		{"useContext injects the provided value", "useContext", func(t *testing.T, e *c.Entry) {
			require.Equal(t, []c.Wiring{{Kind: c.WireInject, Path: s.P(s.A0), Fallback: true}}, e.Wiring)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.check(t, one(t, c.Fn(pkg, tt.hook))) })
	}
	p := one(t, c.M(pkg, "Context", "Provider"))
	require.Equal(t, c.WireProvide, p.Wiring[0].Kind)
	require.Equal(t, s.A0.At("value"), *p.Wiring[0].Handler)
}

// A hook of another module, a local useState, or a member named render of another type is not React's.
func TestNoMatch(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for _, miss := range []c.Callee{c.Fn("src/hooks.ts", "useState"), c.Fn("npm:preact/hooks", "useState"),
		c.Fn("npm:react-dom", "useState"), c.M(pkg, "Component", "render"), c.Fn(runtime, "createElement"), c.Fn(pkg, "jsx")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
