package orm

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Repository and EntityManager operations are store effects; $transaction and transaction run their callback in
// a transaction; @Entity maps the decorated class; another library's find or a local repository's is none.
func TestRules(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	for _, callee := range []c.Callee{c.M(typeorm, "Repository", "find"), c.M(typeorm, "EntityManager", "save"),
		c.M(typeorm, "SelectQueryBuilder", "getMany"), c.M(prisma, "PrismaClient", "$queryRaw")} {
		require.Contains(t, one(callee).Labels, model.LabelStore, callee.String())
	}
	for _, callee := range []c.Callee{c.M(prisma, "PrismaClient", "$transaction"), c.M(typeorm, "DataSource", "transaction")} {
		e := one(callee)
		require.Equal(t, []c.Event{{Kind: c.EventTxBegin, Object: s.Self}, {Kind: c.EventTxEnd, Object: s.Self}}, e.Events)
		require.Equal(t, c.WhenNow, e.Summary.Callbacks[0].When)
	}
	require.Equal(t, c.Wiring{Kind: c.WireModel, Path: s.P(s.A0), Target: true}, one(c.Fn(typeorm, "Entity")).Wiring[0])
	require.True(t, one(c.M(typeorm, "Repository", "findOne")).Summary.Complete == false, "a nullable fulfilled value is not stated")
	for _, miss := range []c.Callee{c.M("npm:mongoose", "Model", "find"), c.M("src/repo.ts", "Repository", "find"),
		c.Fn("npm:typeorm", "find"), c.M(prisma, "PrismaClient", "user")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
