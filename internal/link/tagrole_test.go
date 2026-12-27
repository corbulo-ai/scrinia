package link

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A tag row's role is its rule's; a rule that states none names the field.
func TestTagRole(t *testing.T) {
	require.Equal(t, model.TagName, tagRole(&catalog.TagRule{Key: "json"}))
	require.Equal(t, model.TagDefault, tagRole(&catalog.TagRule{Key: "envDefault", Role: model.TagDefault}))
	require.Equal(t, model.TagPrefix, tagRole(&catalog.TagRule{Key: "envPrefix", Role: model.TagPrefix}))
}
