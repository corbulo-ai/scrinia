package query

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// TanStack Query v5 (5.90.21): a queryFn rejection is the result's error, not its data; the queryFn receives a
// context holding the options' queryKey; select, initialData and placeholderData reach data; an infinite query's
// pages hold the queryFn results; setQueryData calls an updater with the old data. QueryClient is declared in
// @tanstack/query-core (react-query re-exports it: `export * from '@tanstack/query-core'`).
func TestQueryContracts(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	q := one(c.Fn(v5, "useQuery"))
	fetch := q.Summary.Callbacks[0]
	require.Equal(t, c.CellOf(s.R0, resultError), *fetch.Rejects, "what the queryFn throws or rejects with is the result's error member")
	require.Equal(t, []c.Passed{c.PassDerived(s.A0.At("queryKey"))}, fetch.Params)
	require.Contains(t, q.Summary.Flows, c.Flow{From: s.A0.At("initialData"), To: s.R0.At("data"), How: c.HowCopy})
	require.Contains(t, q.Summary.Flows, c.Flow{From: s.A0.At("placeholderData"), To: s.R0.At("data"), How: c.HowCopy})
	require.Equal(t, s.A0.At("select"), q.Summary.Callbacks[1].Function)
	require.False(t, q.Summary.Complete, "data is also read from the cache other calls write")
	inf := one(c.Fn(v5, "useInfiniteQuery"))
	require.Equal(t, s.R0.At("data.pages").Elem(), *inf.Summary.Callbacks[0].Results[0].To)
	set := one(c.M(core, "QueryClient", "setQueryData"))
	up := set.Summary.Callbacks[0]
	require.Equal(t, s.A1, up.Function)
	require.Equal(t, []c.Passed{c.Pass(s.Self.Elem())}, up.Params)
	require.Empty(t, cat.Lookup(c.M(v5, "QueryClient", "setQueryData")), "the class is not declared in react-query")
	require.Len(t, cat.Lookup(c.M(v3, "QueryClient", "setQueryData")), 1, "v3 declares it inside its own package")
}
