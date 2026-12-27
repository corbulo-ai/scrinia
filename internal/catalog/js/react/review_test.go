package react

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// React's documented behaviour: useReducer(reducer, arg, init) starts from init(arg); use(promise) throws to
// suspend and throws the rejection; cloneElement and createElement build fresh props from the members of the
// inputs, jsx may reuse the config object (React 19, no key); rendering a memo or forwardRef element renders the
// wrapped function with the element's props (and ref).
func TestReactContracts(t *testing.T) {
	reducer := one(t, c.Fn(pkg, "useReducer"))
	require.Len(t, reducer.Summary.SiteStates, 2)
	lazy, plain := reducer.Summary.SiteStates[0], reducer.Summary.SiteStates[1]
	require.Equal(t, s.A2, *lazy.Init)
	require.True(t, lazy.Lazy)
	require.Equal(t, []c.Passed{c.Pass(s.A1)}, lazy.InitArgs)
	require.Equal(t, c.Arity(s.A2, c.FormFunction), lazy.If)
	require.Equal(t, s.A1, *plain.Init)
	require.Equal(t, c.Arity(s.A2, c.FormAbsent), plain.If)

	require.True(t, one(t, c.Fn(pkg, "use")).Summary.Panics, "use throws to suspend and rethrows a rejection")

	clone := one(t, c.Fn(pkg, "cloneElement"))
	props := s.R0.At("props")
	require.Contains(t, clone.Summary.Flows, c.Flow{From: s.A0.At("props").Elem(), To: props.Elem(), How: c.HowCopy})
	require.Contains(t, clone.Summary.Flows, c.Flow{From: s.A1.Elem(), To: props.Elem(), How: c.HowCopy})
	for _, f := range clone.Summary.Flows {
		require.NotEqual(t, props, f.To, "the props object is fresh, never one of the inputs")
	}
	create := one(t, c.Fn(pkg, "createElement"))
	for _, f := range create.Summary.Flows {
		require.False(t, f.To == props && f.From == s.A1, "createElement copies the config's members")
	}
	jsx := one(t, c.Fn(runtime, "jsx"))
	require.Contains(t, jsx.Summary.Flows, c.Flow{From: s.A1, To: props, How: c.HowCopy}, "React 19 reuses a config without key")

	var fns []c.Endpoint
	for _, cb := range jsx.Summary.Callbacks {
		fns = append(fns, cb.Function)
	}
	require.Contains(t, fns, s.A0.At("type"), "a memo element renders its type")
	require.Contains(t, fns, s.A0.At("render"), "a forwardRef element renders its render function")
	require.Empty(t, one(t, c.Fn(pkg, "forwardRef")).Summary.Callbacks, "forwardRef does not call render; rendering does")
}
