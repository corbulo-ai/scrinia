package query

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// useQuery calls its queryFn later and its awaited result is the hook's data, in the object form (v5) and the
// positional form (v3); a useQuery of another module is not it.
func TestUseQuery(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for _, tt := range []struct {
		callee c.Callee
		fn     c.Endpoint
	}{{c.Fn(v5, "useQuery"), s.A0.At("queryFn")}, {c.Fn(v3, "useQuery"), s.A1}, {c.Fn(v5, "useMutation"), s.A0.At("mutationFn")}} {
		es := cat.Lookup(tt.callee)
		require.Len(t, es, 1, tt.callee.String())
		cb := es[0].Summary.Callbacks[0]
		require.Equal(t, tt.fn, cb.Function)
		require.True(t, cb.Awaited)
		require.Equal(t, s.R0.At("data"), *cb.Results[0].To)
		require.Equal(t, c.WhenRepeated, cb.When)
	}
	for _, miss := range []c.Callee{c.Fn("npm:swr", "useQuery"), c.Fn("src/hooks/useQuery.ts", "useQuery"), c.Fn("npm:@tanstack/query-core", "useQuery")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
