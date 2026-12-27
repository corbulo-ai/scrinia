package link

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A generic library callee boxes nothing only when every summary that applies to it says so (catalog.LookupAt
// returns an unversioned rule's and the required version's set's entries, so two summaries can apply): one that
// reflects, or is not complete, may box the type argument. Controls: a complete non-reflecting summary beside a
// label-only rule boxes nothing; no summary states nothing.
func TestBoxesNothing(t *testing.T) {
	complete := &catalog.Entry{Summary: &catalog.Summary{Complete: true}}
	reflects := &catalog.Entry{Summary: &catalog.Summary{Complete: true, Reflects: true}}
	open := &catalog.Entry{Summary: &catalog.Summary{}}
	label := &catalog.Entry{Labels: []model.LabelKind{model.LabelTestDouble}}
	require.True(t, boxesNothing([]*catalog.Entry{complete}), "control")
	require.True(t, boxesNothing([]*catalog.Entry{complete, label}), "control: a label-only rule states nothing")
	require.False(t, boxesNothing([]*catalog.Entry{complete, reflects}), "another applying summary reflects")
	require.False(t, boxesNothing([]*catalog.Entry{reflects, complete}))
	require.False(t, boxesNothing([]*catalog.Entry{complete, open}))
	require.False(t, boxesNothing([]*catalog.Entry{label}), "no summary")
	require.False(t, boxesNothing(nil))
}
