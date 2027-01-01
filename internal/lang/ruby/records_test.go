package ruby

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog/activerecord"
)

// TestRecordCallsHaveRules: each method that a statement is put on has a rule that reads it.
func TestRecordCallsHaveRules(t *testing.T) {
	t.Parallel()
	require.Subset(t, activerecord.Querying, slices.Collect(maps.Keys(writing)))
	require.Subset(t, activerecord.Saving, slices.Collect(maps.Keys(saving)))
	require.Subset(t, activerecord.Querying, slices.Collect(maps.Keys(reading)))
	require.Subset(t, activerecord.Making, append(slices.Collect(maps.Keys(chaining)), slices.Collect(maps.Keys(narrowing))...))
}
