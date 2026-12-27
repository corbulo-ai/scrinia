package indexer_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// records lists the named records stored for the generation of manifest under store root, by file name.
func records(t *testing.T, root, manifest string) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Join(root, "p", "record", manifest))
	require.NoError(t, err)
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

// publishUnits are the Publish units a run's ledger states as finished, with their state.
func publishUnits(t *testing.T, out string) map[string]string {
	t.Helper()
	units := map[string]string{}
	for r, err := range run.ReadLedger(out) {
		require.NoError(t, err)
		if r.Event == "unit-finished" && r.Step == "Publish" {
			units[strings.Fields(r.Unit)[0]] = r.State
		}
	}
	return units
}

// TestPublicationRuns_storesTheRecordsAGenerationLacks: a published generation whose value-flow, below and reach
// records are gone (as on a generation published before their code changed) gets them again from the record run,
// in a run directory of its own whose ledger states each Publish unit; the records it already holds are reused, and
// a second record run runs nothing.
func TestPublicationRuns_storesTheRecordsAGenerationLacks(t *testing.T) {
	ctx := context.Background()
	cfg := config(t, module, "c1")
	res, err := indexer.Index(ctx, cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit)
	manifest := res.Pointer.Manifest
	published := records(t, cfg.Store, manifest)
	var dropped []string
	for _, name := range published {
		kind := strings.SplitN(name, ".", 2)[0]
		if kind == "value-flow" || kind == "below" || kind == "reach" {
			require.NoError(t, os.Remove(filepath.Join(cfg.Store, "p", "record", manifest, name)))
			dropped = append(dropped, kind)
		}
	}
	require.ElementsMatch(t, []string{"value-flow", "below", "reach"}, dropped)

	rc := cfg
	rc.Out = filepath.Join(filepath.Dir(cfg.Out), "records")
	rc.Checkout, rc.Commit = "", ""
	res, err = indexer.PublicationRuns(ctx, rc, 0, &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit)
	require.Equal(t, manifest, res.Pointer.Manifest)
	require.Equal(t, "c1", res.Pointer.Commit, "the run is the generation's commit")
	require.Equal(t, published, records(t, cfg.Store, manifest), "the records the generation lacked are stored again, by the same names")
	units := publishUnits(t, rc.Out)
	for _, u := range []string{"value-flow", "below", "reach", "wiring", "similarity", "sync", "persist"} {
		require.Contains(t, units, u, "the run's ledger states the %s unit", u)
	}
	require.Equal(t, "done", units["value-flow"])
	require.Equal(t, "done", units["reach"])
	require.Contains(t, res.Report.Text, "value-flow run microseconds", "the unit's work is a line of the run's report")

	// every record is stored now: a second run makes none
	again := rc
	again.Out = filepath.Join(filepath.Dir(cfg.Out), "records-again")
	res, err = indexer.PublicationRuns(ctx, again, 1, &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit)
	require.NotContains(t, res.Report.Text, "value-flow run microseconds")
	require.Equal(t, published, records(t, cfg.Store, manifest))
}

// TestPublicationRuns_refusesAGenerationNotStored: a generation the store does not hold is the operator's to fix.
func TestPublicationRuns_refusesAGenerationNotStored(t *testing.T) {
	cfg := config(t, module, "c1")
	res, err := indexer.PublicationRuns(context.Background(), cfg, 3, &recorder{})
	require.Error(t, err)
	require.Equal(t, indexer.ExitConfig, res.Exit)
}
