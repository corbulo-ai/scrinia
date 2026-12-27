package ecma

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

func flow(from, to c.Endpoint, how c.How) c.Flow { return c.Flow{From: from, To: to, How: how} }

// rejected is the rejection reason of endpoint e as the assembled catalogue names it: the promise's rejection cell
// below e (catalog.RejectionsAsCell).
func rejected(e c.Endpoint) c.Endpoint { return c.CellOf(e, s.Global+".Promise#rejection") }

// The promise members and statics state ECMA-262's relations (§27.2): a missing or non-callable handler passes the
// settlement through, finally drops its callback's value, resolve returns a native promise itself and adopts a
// thenable, the combinators read the fulfilled values and rejections of the promises inside the iterable.
func TestPromiseContracts(t *testing.T) {
	cat := assembled(t)
	elems := s.A0.Elem().Elem()
	tests := []struct {
		name   string
		callee c.Callee
		check  func(t *testing.T, e *c.Entry)
	}{
		{"p.then(f) passes p's rejection on and p.then(undefined, g) its value (PerformPromiseThen)", m("Promise", "then"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(rejected(s.Self), rejected(s.R0), c.HowCopy))
			require.Contains(t, e.Summary.Flows, flow(s.Self.Elem(), s.R0.Elem(), c.HowCopy))
			for _, cb := range e.Summary.Callbacks {
				require.Equal(t, c.Arity(cb.Function, c.FormFunction), cb.If, "a handler is called only when it is callable")
			}
		}},
		{"PromiseLike declares then", m("PromiseLike", "then"), func(t *testing.T, e *c.Entry) { require.Len(t, e.Summary.Callbacks, 2) }},
		{"finally drops its callback's value; only its rejection replaces (§27.2.5.3)", m("Promise", "finally"), func(t *testing.T, e *c.Entry) {
			cb := e.Summary.Callbacks[0]
			require.Empty(t, cb.Results)
			require.Equal(t, rejected(s.R0), *cb.Rejects)
			require.Contains(t, e.Summary.Flows, flow(s.Self.Elem(), s.R0.Elem(), c.HowCopy))
		}},
		{"Promise.resolve(p) is p for a native promise and adopts a thenable's settlement (§27.2.4.7)", m("PromiseConstructor", "resolve"), func(t *testing.T, e *c.Entry) {
			r := e.Summary.Results[0]
			require.False(t, r.Fresh)
			require.Contains(t, e.Summary.Flows, flow(s.A0, s.R0, c.HowCopy))
			require.Contains(t, e.Summary.Flows, flow(rejected(s.A0), rejected(s.R0), c.HowCopy))
			require.Contains(t, e.Summary.Flows, flow(s.A0.Elem(), s.R0.Elem(), c.HowCopy))
			require.Equal(t, s.A0.At("then"), e.Summary.Callbacks[0].Function)
		}},
		{"Promise.all fulfils with an array of the inner fulfilled values and rejects with an inner rejection", m("PromiseConstructor", "all"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(elems, s.R0.Elem().Elem(), c.HowCopy))
			require.Contains(t, e.Summary.Flows, flow(s.A0.Elem(), s.R0.Elem().Elem(), c.HowCopy), "a plain value is taken as fulfilled")
			require.Contains(t, e.Summary.Flows, flow(s.A0.Elem().Rejected(), rejected(s.R0), c.HowCopy))
		}},
		{"Promise.race settles with one inner value", m("PromiseConstructor", "race"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(elems, s.R0.Elem(), c.HowCopy))
		}},
		{"Promise.any rejects with an AggregateError made from the rejections", m("PromiseConstructor", "any"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(s.A0.Elem().Rejected(), rejected(s.R0), c.HowDerived))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.check(t, summaryOf(t, cat, tt.callee)) })
	}
}

// reduce without an initial value starts from the first element and returns a single element without calling the
// callback; every later call receives the previous result (§23.1.3.24).
func TestReduceForms(t *testing.T) {
	for _, name := range []string{"reduce", "reduceRight"} {
		e := summaryOf(t, assembled(t), m("Array", name))
		require.Len(t, e.Summary.Callbacks, 2)
		with, without := e.Summary.Callbacks[0], e.Summary.Callbacks[1]
		require.Equal(t, c.Pass(s.A1), with.Params[0])
		require.Equal(t, c.Arity(s.A1, c.FormPassed), with.If)
		require.Equal(t, c.Pass(s.Self.Elem()), without.Params[0])
		require.Equal(t, c.Arity(s.A1, c.FormAbsent), without.If)
		require.True(t, with.Accumulate && without.Accumulate)
		require.Contains(t, e.Summary.Flows, flow(s.Self.Elem(), s.R0, c.HowCopy))
	}
}

// Results that are not always fresh objects, never absent or never throwing say so.
func TestValueContracts(t *testing.T) {
	cat := assembled(t)
	tests := []struct {
		name   string
		callee c.Callee
		check  func(t *testing.T, e *c.Entry)
	}{
		{"JSON.parse('null') is null and a scalar text a primitive; the reviver receives values of the text", m("JSON", "parse"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil)
			require.False(t, e.Summary.Results[0].Fresh)
			cb := e.Summary.Callbacks[0]
			require.Equal(t, []c.Passed{c.PassDerived(s.A0), c.PassDerived(s.A0)}, cb.Params)
			require.Equal(t, c.Arity(s.A1, c.FormFunction), cb.If)
		}},
		{"RegExp(re) is re itself when re is a RegExp and flags are undefined (§22.2.4.1)", g("RegExp"), func(t *testing.T, e *c.Entry) {
			require.False(t, e.Summary.Results[0].Fresh)
			require.Contains(t, e.Summary.Flows, flow(s.A0, s.R0, c.HowCopy))
		}},
		{"Object(v) is v when v is an object", g("Object"), func(t *testing.T, e *c.Entry) {
			require.False(t, e.Summary.Results[0].Fresh)
			require.Contains(t, e.Summary.Flows, flow(s.A0, s.R0, c.HowCopy))
		}},
		{"Date#toJSON is null for an invalid date", m("Date", "toJSON"), func(t *testing.T, e *c.Entry) { require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil) }},
		{"Math.max is ToNumber of an argument, not the argument", m("Math", "max"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []c.Flow{flow(s.A0, s.R0, c.HowDerived)}, e.Summary.Flows)
		}},
		{"Math.min likewise", m("Math", "min"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []c.Flow{flow(s.A0, s.R0, c.HowDerived)}, e.Summary.Flows)
		}},
		{"String.raw's content is the template's raw strings", m("StringConstructor", "raw"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(s.A0.At("raw").Elem(), s.R0, c.HowDerived))
		}},
		{"Reflect.set writes the key too", m("Reflect", "set"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(s.A1, s.A0.Keys(), c.HowTransformed))
		}},
		{"Array.from's thisArg is the callback's this", m("ArrayConstructor", "from"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, s.T(c.Pass(s.A2)), e.Summary.Callbacks[0].This)
		}},
		{"Object.groupBy's callback result is the group key, each group an array of elements", m("ObjectConstructor", "groupBy"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, s.R0.Keys(), *e.Summary.Callbacks[0].Results[0].To)
			require.Contains(t, e.Summary.Flows, flow(s.A0.Elem(), s.R0.Elem().Elem(), c.HowCopy))
		}},
		{"Map.groupBy likewise", m("MapConstructor", "groupBy"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(s.A0.Elem(), s.R0.Elem().Elem(), c.HowCopy))
		}},
		{"Object.entries' pairs hold the key and the value", m("ObjectConstructor", "entries"), func(t *testing.T, e *c.Entry) {
			require.ElementsMatch(t, []c.Flow{flow(s.A0.Elem(), s.R0.Elem().Elem(), c.HowCopy), flow(s.A0.Keys(), s.R0.Elem().Elem(), c.HowCopy)}, e.Summary.Flows)
		}},
		{"new Map(entries) reads each entry's key and value", ctor("Map"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(s.A0.Elem().Elem(), s.Self.Elem(), c.HowCopy))
			require.Contains(t, e.Summary.Flows, flow(s.A0.Elem().Elem(), s.Self.Keys(), c.HowCopy))
		}},
		{"Map#entries' pairs", m("Map", "entries"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(s.Self.Keys(), s.R0.Elem().Elem(), c.HowCopy))
		}},
		{"flat lifts the nested elements", m("Array", "flat"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(s.Self.Elem().Elem(), s.R0.Elem(), c.HowCopy))
			require.False(t, e.Summary.Complete, "flat(depth) beyond one level reaches parts no endpoint names")
		}},
		{"sort permutes the elements (no new source)", m("Array", "sort"), func(t *testing.T, e *c.Entry) {
			require.Empty(t, e.Summary.Writes)
			require.Contains(t, e.Summary.Flows, flow(s.Self.Elem(), s.Self.Elem(), c.HowCopy))
		}},
		{"reverse permutes too", m("Array", "reverse"), func(t *testing.T, e *c.Entry) { require.Empty(t, e.Summary.Writes) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.check(t, summaryOf(t, cat, tt.callee)) })
	}
}

// The specification's TypeError and RangeError throws are stated (§23.1.3.39 with, §23.1.1.1 Array(len),
// §20.1.2 Object statics on null/undefined, §22.1.3.15 normalize, Intl locales, §21.4.4.36 toISOString).
func TestSpecThrows(t *testing.T) {
	cat := assembled(t)
	for _, callee := range []c.Callee{m("Array", "with"), m("ReadonlyArray", "with"), ctor("Array"), g("Array"),
		m("ObjectConstructor", "keys"), m("ObjectConstructor", "values"), m("ObjectConstructor", "entries"),
		m("ObjectConstructor", "assign"), m("ObjectConstructor", "hasOwn"), m("ObjectConstructor", "create"),
		m("ObjectConstructor", "getOwnPropertyNames"), m("ObjectConstructor", "fromEntries"),
		m("String", "normalize"), m("String", "localeCompare"), m("String", "toLocaleUpperCase"), m("String", "toLocaleLowerCase"),
		m("Date", "toISOString")} {
		require.True(t, summaryOf(t, cat, callee).Summary.Panics, callee.String())
	}
}

// Readonly collections declare their own read members; RegExp.escape is not declared in TypeScript 5.9's lib.
func TestCollectionKeys(t *testing.T) {
	cat := assembled(t)
	for _, callee := range []c.Callee{m("ReadonlyMap", "get"), m("ReadonlyMap", "forEach"), m("ReadonlyMap", "entries"),
		m("ReadonlySet", "has"), m("ReadonlySet", "values"), m("ReadonlySet", "union")} {
		require.Len(t, cat.Lookup(callee), 1, callee.String())
	}
	require.Empty(t, cat.Lookup(m("RegExpConstructor", "escape")))
	require.Empty(t, cat.Lookup(m("ReadonlyMap", "set")))
}
