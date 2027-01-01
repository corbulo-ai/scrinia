package readcmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
)

func fixedNow() time.Time { return time.Unix(0, 0).UTC() }

type discard struct{}

func (discard) Emit(held.Event) {}

// counted counts the answers a document took.
type counted struct {
	*Answers
	taken int
}

func (c *counted) Take(key string) *gql.HeldAnswer {
	h := c.Answers.Take(key)
	if h != nil {
		c.taken++
	}
	return h
}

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

// pinnedOf is a generation of the one file f.go.
func pinnedOf(t *testing.T, src string) *held.Pin {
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
	st, err := held.OpenStore(cfg.Store)
	ok(t, err)
	h, err := held.NewHolder(held.HolderConfig{ClaimsSince: map[string]int{}, Claim: 1 << 30, Width: 2, Scratch: t.TempDir(), Sink: discard{}, Now: fixedNow, Heartbeat: time.Minute})
	ok(t, err)
	pin, err := h.Pin(context.Background(), st, "p", "r", 0)
	ok(t, err)
	t.Cleanup(func() { ok(t, pin.Release()) })
	return pin
}

// TestAnswers_aPagedListIsMadeOnce: the answer a page leaves is taken by the next page, which answers what it does
// without it; a document that does not take it gives it up; and none is held where the claim has no room for it.
func TestAnswers_aPagedListIsMadeOnce(t *testing.T) {
	pin := pinned(t)
	room := int64(1 << 20)
	kept := NewAnswers(func() int64 { return room })
	ask := func(held gql.HeldAnswers, doc string) string {
		sess, err := gql.OpenSession("")
		ok(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, Held: held}, doc, gql.JSON)
		ok(t, err)
		return out
	}
	page := func(after int) string {
		return fmt.Sprintf(`{ functions { total rows(first: 2, after: "%d") { name } } }`, after)
	}
	holds := func(n int, why string) {
		t.Helper()
		if len(kept.held) != n {
			t.Fatalf("%d answers held, want %d: %s", len(kept.held), n, why)
		}
	}
	for i, after := range []int{0, 2, 4} {
		seen := &counted{Answers: kept}
		if want, got := ask(nil, page(after)), ask(seen, page(after)); got != want {
			t.Fatalf("the page after %d is %s, without the list of the page before %s", after, got, want)
		}
		kept.Ended()
		if seen.taken != min(i, 1) {
			t.Fatalf("the page after %d took %d lists, want that of the page before", after, seen.taken)
		}
		holds(1-i/2, "a page leaves the list while rows follow it")
	}
	ask(kept, page(0))
	kept.Ended()
	holds(1, "a page leaves the list")
	ask(kept, `{ files { total } }`)
	kept.Ended()
	holds(0, "the document after did not take it")

	room = 1
	ask(kept, page(0))
	kept.Ended()
	holds(0, "the claim has no room for it")
}
