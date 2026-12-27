package store

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A generation states a value of an enum when its manifest names it: one written before the value was in the model does
// not, and one read by this code's own names states all of them.
func TestStatesName(t *testing.T) {
	before := &Generation{names: &Names{enums: map[string]storedEnum{"EffectRole": {names: []string{"Invalid", model.EffectURL.String()}}}}}
	require.True(t, before.StatesName(model.EffectURL))
	require.False(t, before.StatesName(model.EffectWaitUnlimited))
	require.True(t, (&Generation{}).StatesName(model.EffectWaitUnlimited))
}
