package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
)

func fixedNow() time.Time { return time.Unix(0, 0).UTC() }

type discard struct{}

func (discard) Emit(held.Event) {}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// pinned is a generation of six functions.
func pinned(t *testing.T) *held.Pin {
	t.Helper()
	src := "package m\n"
	for i := range 6 {
		src += fmt.Sprintf("\nfunc F%d() {}\n", i)
	}
	return pinnedOf(t, src)
}

// storeOf is a store with a generation of the one file f.go, of project p and repository r.
func storeOf(t *testing.T, src string) string {
	t.Helper()
	root := t.TempDir()
	co := filepath.Join(root, "checkout")
	ok(t, os.MkdirAll(co, 0o755))
	ok(t, os.WriteFile(filepath.Join(co, "go.mod"), []byte("module m\n\ngo 1.22\n"), 0o644))
	ok(t, os.WriteFile(filepath.Join(co, "f.go"), []byte(src), 0o644))
	cfg := indexer.Config{Checkout: co, Out: filepath.Join(root, "out"), Cache: filepath.Join(root, "cache"),
		Scratch: filepath.Join(root, "scratch"), Store: filepath.Join(root, "store"), Project: "p", Repository: "r",
		Commit: "c1", Claim: 1 << 28, Width: 2, CacheBound: 1 << 40, ScratchBound: 1 << 30, Retain: 1, Now: fixedNow}
	res, err := indexer.Index(context.Background(), cfg, indexer.WalkSource(), discard{})
	ok(t, err)
	if res.Exit != indexer.ExitClean {
		t.Fatalf("exit %v", res.Exit)
	}
	return cfg.Store
}

// pinnedOf is that generation, held.
func pinnedOf(t *testing.T, src string) *held.Pin {
	t.Helper()
	st, err := held.OpenStore(storeOf(t, src))
	ok(t, err)
	h, err := held.NewHolder(held.HolderConfig{ClaimsSince: map[string]int{}, Claim: 1 << 30, Width: 2, Scratch: t.TempDir(), Sink: discard{}, Now: fixedNow, Heartbeat: time.Minute})
	ok(t, err)
	pin, err := h.Pin(context.Background(), st, "p", "r", 0)
	ok(t, err)
	t.Cleanup(func() { ok(t, pin.Release()) })
	return pin
}
