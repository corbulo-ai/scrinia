package testinglib

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// userEvent is `declare const userEvent: {…}` (user-event 14 setup/index.d.ts), so its direct API is keyed on
// `typeof userEvent`; setup()'s result is the exported alias UserEvent; fireEvent.click is FireObject's mapped
// member.
func TestTestingLibraryKeys(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for _, callee := range []c.Callee{c.M(user, "typeof userEvent", "click"), c.M(user, "typeof userEvent", "setup"),
		c.M(user, "typeof userEvent", "tripleClick"), c.M(user, "UserEvent", "click"), c.M(dom, "FireObject", "click")} {
		require.Len(t, cat.Lookup(callee), 1, callee.String())
	}
}
