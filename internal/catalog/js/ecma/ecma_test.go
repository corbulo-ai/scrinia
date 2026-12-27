package ecma

import (
	"strings"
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

func summaryOf(t *testing.T, cat *c.Catalog, callee c.Callee) *c.Entry {
	t.Helper()
	es := cat.Lookup(callee)
	require.Len(t, es, 1, "%s has one rule", callee)
	return es[0]
}

// Every rule is keyed under the globals module, sourced at its own line in this package, and the package is the
// Standard tier for that module (a callee without a contract is a Runtime gap).
func TestPackageShape(t *testing.T) {
	cat := assembled(t)
	require.True(t, cat.Standard(s.Global))
	seen := map[c.Callee]bool{}
	for _, e := range Package.Entries {
		require.Equal(t, s.Global, e.Callee.Pkg)
		require.True(t, strings.HasPrefix(e.Source, "internal/catalog/js/ecma/"), "%s source %s", e.Callee, e.Source)
		require.False(t, seen[e.Callee], "%s stated twice", e.Callee)
		seen[e.Callee] = true
	}
	t.Logf("ecmascript contracts: %d", len(Package.Entries))
}

// The contracts state the true relations of the members (read from the ECMAScript specification).
func TestContracts(t *testing.T) {
	cat := assembled(t)
	elem, made := c.Pass(s.Self.Elem()), c.Made()
	tests := []struct {
		name   string
		callee c.Callee
		check  func(t *testing.T, e *c.Entry)
	}{
		{"map calls its callback per element with (element, index, array) and collects the results", m("Array", "map"), func(t *testing.T, e *c.Entry) {
			cb := e.Summary.Callbacks[0]
			require.Equal(t, c.WhenEach, cb.When)
			require.Equal(t, []c.Passed{elem, made, c.Pass(s.Self)}, cb.Params)
			require.Equal(t, s.R0.Elem(), *cb.Results[0].To)
			require.True(t, e.Summary.Results[0].Fresh)
		}},
		{"a readonly array has map too", m("ReadonlyArray", "map"), func(t *testing.T, e *c.Entry) { require.Len(t, e.Summary.Callbacks, 1) }},
		{"push writes its arguments into the elements and returns the length, not the array", m("Array", "push"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []c.Flow{{From: s.A0, To: s.Self.Elem(), How: c.HowCopy}}, e.Summary.Flows)
			require.Nil(t, e.Summary.Results[0].Alias)
			require.True(t, e.Summary.Variadic)
		}},
		{"sort returns the receiver", m("Array", "sort"), func(t *testing.T, e *c.Entry) { require.Equal(t, s.Self, *e.Summary.Results[0].Alias) }},
		{"filter keeps receiver elements; its callback's result is not content", m("Array", "filter"), func(t *testing.T, e *c.Entry) {
			require.Empty(t, e.Summary.Callbacks[0].Results)
			require.Contains(t, e.Summary.Flows, c.Flow{From: s.Self.Elem(), To: s.R0.Elem(), How: c.HowCopy})
		}},
		{"find may find nothing", m("Array", "find"), func(t *testing.T, e *c.Entry) { require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil) }},
		{"reduce's first accumulator is the initial value and the last callback result is the result", m("Array", "reduce"), func(t *testing.T, e *c.Entry) {
			cb := e.Summary.Callbacks[0]
			require.Equal(t, c.Pass(s.A1), cb.Params[0])
			require.Equal(t, elem, cb.Params[1])
			require.Equal(t, s.R0, *cb.Results[0].To)
		}},
		{"Array.from maps each element of its iterable", m("ArrayConstructor", "from"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, s.A1, e.Summary.Callbacks[0].Function)
			require.Equal(t, c.Pass(s.A0.Elem()), e.Summary.Callbacks[0].Params[0])
		}},
		{"then runs both callbacks later and adopts their awaited results", m("Promise", "then"), func(t *testing.T, e *c.Entry) {
			require.Len(t, e.Summary.Callbacks, 2)
			for _, cb := range e.Summary.Callbacks {
				require.Equal(t, c.WhenLater, cb.When)
				require.True(t, cb.Awaited)
				require.Equal(t, s.R0.Elem(), *cb.Results[0].To)
			}
			rej := rejected(s.Self)
			require.Equal(t, c.Passed{Kind: c.PassBelow, From: &rej}, e.Summary.Callbacks[1].Params[0], "onRejected receives the rejection cell")
			require.Contains(t, e.Labels, model.LabelSchedule)
		}},
		{"catch passes a fulfilled value through", m("Promise", "catch"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, c.Flow{From: s.Self.Elem(), To: s.R0.Elem(), How: c.HowCopy})
			require.False(t, e.Summary.Panics)
		}},
		{"Promise.all joins its promises", m("PromiseConstructor", "all"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []c.Event{{Kind: c.EventJoin, Object: s.A0}}, e.Events)
			require.Contains(t, e.Labels, model.LabelJoin)
		}},
		{"allSettled never rejects", m("PromiseConstructor", "allSettled"), func(t *testing.T, e *c.Entry) {
			for _, f := range e.Summary.Flows {
				require.NotEqual(t, c.PartRejected, f.To.Part)
			}
		}},
		{"withResolvers is not a promise", m("PromiseConstructor", "withResolvers"), func(t *testing.T, e *c.Entry) { require.Empty(t, e.Summary.Flows) }},
		{"the executor runs now and its throw rejects", ctor("Promise"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, c.WhenNow, e.Summary.Callbacks[0].When)
			require.False(t, e.Summary.Panics)
			require.Equal(t, rejected(s.Self), *e.Summary.Callbacks[0].Rejects, "the executor's throw rejects the promise it makes")
			require.False(t, e.Summary.Callbacks[0].Unwinds)
		}},
		{"JSON.parse decodes and throws", m("JSON", "parse"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Labels, model.LabelCodec)
			require.True(t, e.Summary.Panics)
		}},
		{"Map.set stores the value and returns the map", m("Map", "set"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, c.Flow{From: s.A1, To: s.Self.Elem(), How: c.HowCopy})
			require.Equal(t, s.Self, *e.Summary.Results[0].Alias)
		}},
		{"Math.random reads randomness", m("Math", "random"), func(t *testing.T, e *c.Entry) { require.Equal(t, []model.LabelKind{model.LabelRandomRead}, e.Labels) }},
		{"Date.now reads the clock", m("DateConstructor", "now"), func(t *testing.T, e *c.Entry) { require.Equal(t, []model.LabelKind{model.LabelTimeRead}, e.Labels) }},
		{"replace's replacement is content, the pattern is not", m("String", "replace"), func(t *testing.T, e *c.Entry) {
			for _, f := range e.Summary.Flows {
				require.NotEqual(t, s.A0, f.From)
			}
			require.Equal(t, s.A1, e.Summary.Callbacks[0].Function)
		}},
		{"Function.call calls the receiver with this and the rest", m("Function", "call"), func(t *testing.T, e *c.Entry) {
			cb := e.Summary.Callbacks[0]
			require.Equal(t, s.Self, cb.Function)
			require.Equal(t, s.A1, *cb.Rest)
		}},
		{"an Error keeps its message", ctor("Error"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, c.Flow{From: s.A0, To: s.Self.At("message"), How: c.HowCopy})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.check(t, summaryOf(t, cat, tt.callee)) })
	}
}

// Near misses are not matched: a static is not an instance member, another module's same-named function is not
// the global, an instance member of one type is not another's.
func TestNoMatch(t *testing.T) {
	cat := assembled(t)
	for _, callee := range []c.Callee{
		g("map"), m("Array", "from"), m("ReadonlyArray", "push"), c.M("src/util.ts", "Array", "map"),
		c.Fn("npm:lodash", "map"), m("Map", "push"), c.Fn("src/json.ts", "parse"), m("Promise", "all"),
	} {
		require.Empty(t, cat.Lookup(callee), callee.String())
	}
}
