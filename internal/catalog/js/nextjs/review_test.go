package nextjs

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// next/router's useRouter reads the request's route values (query, pathname), as next/navigation's hooks do.
func TestPagesRouterHook(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	e := cat.Lookup(c.Fn(pkg+"/router", "useRouter"))[0]
	require.Equal(t, []c.Wiring{{Kind: c.WireRequestParam, Source: model.InputRequest}}, e.Wiring)
}
