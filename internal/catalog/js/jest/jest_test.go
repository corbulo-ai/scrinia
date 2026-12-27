package jest

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// An import of @jest/globals is exact; the injected globals are the same registrations on a convention basis.
func TestRules(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	imported, global := one(c.Fn(globals, "it")), one(c.Fn(s.Global, "it"))
	require.Equal(t, model.BasisInvalid, imported.Basis, "an import is an exact identity (basis catalogue)")
	require.Equal(t, model.BasisConvention, global.Basis)
	require.Equal(t, imported.Wiring, global.Wiring)
	require.Equal(t, model.EntryTest, global.Wiring[0].Entry)
	require.Equal(t, model.BasisConvention, one(c.M(s.Global, "jest", "fn")).Basis)
	require.Contains(t, one(c.M(environment, "Jest", "mock")).Labels, model.LabelTestDouble)
	require.Contains(t, one(c.M(s.Global, "jest.Matchers", "toBe")).Labels, model.LabelAssert)
	for _, miss := range []c.Callee{c.Fn("src/a.test.ts", "it"), c.Fn("npm:jest", "it"), c.M(s.Global, "", "fn")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
