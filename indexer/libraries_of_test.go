package indexer_test

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/libfetch"
)

// planPhases are the languages' resolve plans a library plan ran, in order.
func planPhases(r *recorder) []string {
	var out []string
	for _, e := range r.events {
		if e.Kind == indexer.EventStepStarted && e.Phase != "" {
			out = append(out, e.Phase)
		}
	}
	return out
}

// TestPlanLibrariesOf_plansOnlyTheEcosystemsAsked: a checkout of Go and TypeScript code. Planned for every
// ecosystem, both languages plan, each naming its own ecosystem's versions; planned for go alone (a fetch round that
// added Go modules only), the TypeScript plan does not run, and the Go versions are the same.
func TestPlanLibrariesOf_plansOnlyTheEcosystemsAsked(t *testing.T) {
	ctx := context.Background()
	files := maps.Clone(goApp)
	maps.Copy(files, npmApp)
	cfg := config(t, files, "c1")
	held := filepath.Join(t.TempDir(), "held")
	require.NoError(t, os.MkdirAll(held, 0o755))
	cfg.Libraries = held
	byEco := func(ps []libfetch.Planned) map[string]int {
		out := map[string]int{}
		for _, p := range ps {
			out[p.Ecosystem]++
		}
		return out
	}

	every := &recorder{}
	all, exit, err := indexer.PlanLibrariesOf(ctx, cfg, indexer.WalkSource(), every, nil)
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, exit)
	require.Equal(t, map[string]int{"go": 1, "npm": 3}, byEco(all))
	require.Equal(t, []string{"plan Go", "plan TypeScript/JavaScript"}, planPhases(every))

	goOnly := &recorder{}
	got, exit, err := indexer.PlanLibrariesOf(ctx, cfg, indexer.WalkSource(), goOnly, map[string]bool{"go": true})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, exit)
	require.Equal(t, []libfetch.Planned{planned("go", "example.com/a", "v1.0.0", "h1:aaaa=", false)}, got)
	require.Equal(t, []string{"plan Go"}, planPhases(goOnly), "the TypeScript plan does not run")
}
