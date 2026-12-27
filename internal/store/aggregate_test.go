package store

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The fold sums rows of one key and keeps key order, whatever unit a key first appears in; a portion without rows
// adds nothing.
func TestFoldAggregates(t *testing.T) {
	src, test := model.CodeClassSource, model.CodeClassTest
	a := &GenerationAggregate{
		Files: model.AggregateFiles{Lang: []model.LanguageID{1, 2}, Class: []model.CodeClass{test, src}, Files: []uint64{1, 2}, Lines: []uint64{10, 20},
			NonBlank: []uint64{5, 6}},
		Calls: model.CallCensus{Lang: []model.LanguageID{1}, Class: []model.CodeClass{test}, Kind: []model.CallCensusKind{model.CallCensusOpaque},
			Calls: []uint64{4}, Sites: []uint64{1}},
	}
	b := &GenerationAggregate{
		Files: model.AggregateFiles{Lang: []model.LanguageID{1, 1}, Class: []model.CodeClass{src, test}, Files: []uint64{3, 4}, Lines: []uint64{30, 40},
			NonBlank: []uint64{7, 8}},
		Calls: model.CallCensus{Lang: []model.LanguageID{1, 1}, Class: []model.CodeClass{src, test},
			Kind: []model.CallCensusKind{model.CallCensusStatic, model.CallCensusOpaque}, Calls: []uint64{2, 3}, Sites: []uint64{1, 3}},
	}
	got := foldAggregates([]*GenerationAggregate{a, {}, b})
	require.NoError(t, CheckAggregateRows(&got.Files, &got.Calls))
	require.Equal(t, GenerationAggregate{
		Files: model.AggregateFiles{Lang: []model.LanguageID{1, 1, 2}, Class: []model.CodeClass{src, test, src}, Files: []uint64{3, 5, 2},
			Lines: []uint64{30, 50, 20}, NonBlank: []uint64{7, 13, 6}},
		Calls: model.CallCensus{Lang: []model.LanguageID{1, 1}, Class: []model.CodeClass{src, test},
			Kind: []model.CallCensusKind{model.CallCensusStatic, model.CallCensusOpaque}, Calls: []uint64{2, 7}, Sites: []uint64{1, 4}},
	}, got)
	require.Equal(t, GenerationAggregate{}, foldAggregates(nil))
}

func TestCheckAggregate(t *testing.T) {
	src := model.CodeClassSource
	dup := &GenerationAggregate{Files: model.AggregateFiles{Lang: []model.LanguageID{1, 1}, Class: []model.CodeClass{src, src},
		Files: []uint64{1, 1}, Lines: []uint64{1, 1}, NonBlank: []uint64{1, 1}}}
	require.ErrorIs(t, CheckAggregateRows(&dup.Files, &dup.Calls), ErrCorrupt)
	short := &GenerationAggregate{Calls: model.CallCensus{Lang: []model.LanguageID{1}, Class: []model.CodeClass{src}}}
	require.ErrorIs(t, CheckAggregateRows(&short.Files, &short.Calls), ErrCorrupt)
	require.ErrorIs(t, CheckAggregate(&model.AggregatePortion{}), ErrCorrupt) // it names no unit
}
