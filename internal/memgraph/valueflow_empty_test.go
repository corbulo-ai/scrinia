package memgraph_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestValueFlow_emptyReceiver: a method whose receiver holds no creation the run places (Sentry's
// SQLishFormatter.toSimpleMarkup: no caller the run binds) is reached by what the run does not place: its dispatch on
// `this` is open, never closed with nothing, so the closure it passes reaches _withSentry's fn() (or that site is
// open), never a closed site missing it.
func TestValueFlow_emptyReceiver(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "emptyReceiver")
	d := vfAt(t, sites, model.ValueSiteDispatch, "SQLishFormatter.toSimpleMarkup:15")
	require.False(t, d.Why == model.ReasonInvalid && len(d.Callees) == 0, "closed with nothing: %+v", d)
	s := vfAt(t, sites, model.ValueSiteCall, "SQLishFormatter._withSentry:24")
	require.True(t, s.Why != model.ReasonInvalid || slices.Contains(s.Callees, "SQLishFormatter.toSimpleMarkup.func1"),
		"closed without toSimpleMarkup.func1: %+v", s)
}

// TestValueFlow_noSiteClosedWithNothing: on every value-flow fixture, a site the run leaves closed runs a callable or
// names a make, unless its value is nil alone (valueflow_empty.go).
func TestValueFlow_noSiteClosedWithNothing(t *testing.T) {
	t.Parallel()
	names, err := filepath.Glob(filepath.Join("testdata", "value-flow", "*.txtar"))
	require.NoError(t, err)
	require.NotEmpty(t, names)
	for _, n := range names {
		name := strings.TrimSuffix(filepath.Base(n), ".txtar")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, _ := heldfixture.HoldArchive(t, n)
			bad, err := memgraph.ValueFlowClosedWithNothing(context.Background(), h.Graph)
			require.NoError(t, err)
			require.Empty(t, bad, "sites closed with nothing")
		})
	}
}
