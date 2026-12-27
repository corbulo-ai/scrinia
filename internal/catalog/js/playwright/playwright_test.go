package playwright

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// test(name, fn) and test.describe register test entries; page.goto reaches the network.
func TestRules(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for _, callee := range []c.Callee{c.Fn(pkg, "default"), c.M(pkg, "TestType", "describe")} {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		require.Equal(t, model.EntryTest, es[0].Wiring[0].Entry)
	}
	require.Contains(t, cat.Lookup(c.M(pkg, "TestType", "beforeEach"))[0].Labels, model.LabelTestSetup)
	require.Contains(t, cat.Lookup(c.M(core, "Page", "goto"))[0].Labels, model.LabelNetwork)
	for _, miss := range []c.Callee{c.Fn("npm:@playwright/test", "test"), c.Fn("e2e/fixtures.ts", "test"), c.M(core, "Browser", "goto")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
