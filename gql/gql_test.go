package gql_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/scope"
)

func fixedNow() time.Time { return time.Unix(0, 0).UTC() }

type discard struct{}

func (discard) Emit(held.Event) {}

// pinned indexes the checkout of files (repository r of project p) and pins its generation for the test.
func pinned(t *testing.T, files map[string]string) *held.Pin {
	t.Helper()
	return pinnedUnder(t, files, nil)
}

// pinnedUnder is pinned with the checkout read under sc (nil: no scope).
func pinnedUnder(t *testing.T, files map[string]string, sc *scope.Scope) *held.Pin {
	t.Helper()
	return pinnedWith(t, files, func(c *indexer.Config) { c.Scope = sc })
}

// heldWith indexes files, with the index run configured by set, and makes the holder of its graphs, which holds them with layers.
func heldWith(t *testing.T, files map[string]string, set func(*indexer.Config), layers []held.Layer) (*held.Holder, *held.Store) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	co := filepath.Join(root, "checkout")
	for p, c := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(co, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(co, p), []byte(c), 0o644))
	}
	cfg := indexer.Config{Checkout: co, Out: filepath.Join(root, "out"), Cache: filepath.Join(root, "cache"),
		Scratch: filepath.Join(root, "scratch"), Store: filepath.Join(root, "store"), Project: "p", Repository: "r",
		Commit: "c1", Claim: 1 << 28, Width: 2, CacheBound: 1 << 40, ScratchBound: 1 << 30, Retain: 1, Now: fixedNow}
	set(&cfg)
	res, err := indexer.Index(ctx, cfg, indexer.WalkSource(), discard{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit)
	st, err := held.OpenStore(cfg.Store)
	require.NoError(t, err)
	h, err := held.NewHolder(held.HolderConfig{ClaimsSince: map[string]int{}, Claim: 1 << 30, Width: 2, Scratch: t.TempDir(), Sink: discard{}, Now: fixedNow,
		Heartbeat: time.Minute, Layers: layers})
	require.NoError(t, err)
	return h, st
}

// pinnedWith is pinned with the index run configured by set.
func pinnedWith(t *testing.T, files map[string]string, set func(*indexer.Config)) *held.Pin {
	t.Helper()
	ctx := context.Background()
	h, st := heldWith(t, files, set, nil)
	pin, err := h.Pin(ctx, st, "p", "r", 0)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pin.Release()) })
	return pin
}

// TestRun_onAPin answers a document on a pinned generation as JSON: the module declares F and G, and G is the one
// function that calls F.
func TestRun_onAPin(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"m.go":   "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n\n// G calls F.\nfunc G() int { return F(1) }\n",
	})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess},
		`{ all: functions(named: "*") { total rows { name } } callers: functions(calls: ["example.com/m.F"]) { rows { name } } }`, gql.JSON)
	require.NoError(t, err, out)
	type name struct {
		Name string `json:"name"`
	}
	var answer struct {
		Data struct {
			All struct {
				Total int    `json:"total"`
				Rows  []name `json:"rows"`
			} `json:"all"`
			Callers struct {
				Rows []name `json:"rows"`
			} `json:"callers"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	require.Equal(t, 2, answer.Data.All.Total, out)
	require.ElementsMatch(t, []name{{"example.com/m.F"}, {"example.com/m.G"}}, answer.Data.All.Rows)
	require.Equal(t, []name{{"example.com/m.G"}}, answer.Data.Callers.Rows, out)
}

// TestRun_namesOneGeneration: a configuration names its generation, a pin or a reader, never neither.
func TestRun_namesOneGeneration(t *testing.T) {
	t.Parallel()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	_, err = gql.Run(context.Background(), gql.Config{Session: sess}, `{ functions { total } }`, gql.JSON)
	require.Error(t, err)
}

// TestOverview_identity: the overview names the pinned generation's commit, number and manifest.
func TestOverview_identity(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"m.go":   "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n",
	})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `{ overview { commit generation manifest } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Overview struct {
				Commit     string `json:"commit"`
				Generation int    `json:"generation"`
				Manifest   string `json:"manifest"`
			} `json:"overview"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	require.Equal(t, "c1", answer.Data.Overview.Commit)
	require.Equal(t, 1, answer.Data.Overview.Generation)
	require.Equal(t, pin.Generation().Manifest, answer.Data.Overview.Manifest)
	require.NotEmpty(t, answer.Data.Overview.Manifest)
}
