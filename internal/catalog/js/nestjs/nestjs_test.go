package nestjs

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// @Get(':id') on a method of a @Controller('users') class is a GET route of the decorated method, keyed on the
// resolved decorator; a Get of routing-controllers, of tsoa, or a local decorator named Get is not.
func TestDecorators(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) c.Wiring {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0].Wiring[0]
	}
	for _, v := range verbs {
		w := one(c.Fn(common, v.name))
		require.Equal(t, c.Wiring{Kind: c.WireRoute, Method: v.method, Path: s.P(s.A0), Target: true, Join: c.JoinSlashTrimmed,
			Runs: model.RunsConcurrent}, w)
	}
	require.Equal(t, c.Wiring{Kind: c.WirePrefix, Path: s.P(s.A0), Target: true}, one(c.Fn(common, "Controller")))
	require.Equal(t, c.WireUse, one(c.Fn(common, "UseGuards")).Kind)
	require.Equal(t, model.InputBody, one(c.Fn(common, "Body")).Source)
	require.Equal(t, c.WireProvide, one(c.Fn(common, "Injectable")).Kind)
	require.Equal(t, c.WireInject, one(c.Fn(orm, "InjectRepository")).Kind)
	require.Equal(t, c.WireUse, one(c.M(common, "INestApplication", "useGlobalGuards")).Kind)
	for _, miss := range []c.Callee{c.Fn("npm:routing-controllers", "Get"), c.Fn("npm:tsoa", "Get"), c.Fn("src/decorators.ts", "Get"),
		c.Fn(core, "Get")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
	require.Empty(t, cat.Lookup(c.M(common, "INestApplication", "get")))
}

// INestApplicationContext#get throws UnknownElementException for a token no module provides.
func TestContextGetThrows(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	require.True(t, cat.Lookup(c.M(common, "INestApplicationContext", "get"))[0].Summary.Panics)
}
