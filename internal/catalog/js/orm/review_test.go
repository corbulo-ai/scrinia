package orm

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// TypeORM: transaction(isolationLevel, fn) runs the last argument; save and remove write the database's generated
// columns into the entity they were given and resolve to it; getRepository returns the cached repository.
// Prisma: PrismaClient is generated into .prisma/client (@prisma/client re-exports it); $transaction(fn) runs fn,
// $transaction([q1, q2]) calls nothing and resolves to the queries' results.
func TestORMContracts(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	for _, recv := range []string{"DataSource", "EntityManager"} {
		require.Equal(t, c.LastFunc(), one(c.M(typeorm, recv, "transaction")).Summary.Callbacks[0].Function, recv)
	}
	for _, name := range []string{"save", "remove"} {
		e := one(c.M(typeorm, "Repository", name))
		require.Equal(t, []c.Endpoint{s.A0.Elem()}, e.Summary.Writes, name)
	}
	require.False(t, one(c.M(typeorm, "DataSource", "getRepository")).Summary.Results[0].Fresh)
	tx := one(c.M(prisma, "PrismaClient", "$transaction"))
	require.Equal(t, c.Arity(s.A0, c.FormFunction), tx.Summary.Callbacks[0].If)
	require.Equal(t, []c.Flow{{From: s.A0.Elem().Elem(), To: s.R0.Elem().Elem(), How: c.HowCopy}}, tx.Summary.Flows)
	require.Empty(t, cat.Lookup(c.M("npm:@prisma/client", "PrismaClient", "$transaction")))
}
