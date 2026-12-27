package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// lockingFile has one lock per function, whose ways on differ: released on every way, on some, on none; taken again;
// past a call of code outside the repository, before or after the release; past a call whose callee is not known; past
// a call that raises, that never returns, that loops; and released by a helper or by a caller.
const lockingFile = `package m

import (
	"os"
	"sync"

	"example.com/other/lib"
)

type Doer interface{ Do() }

type box struct {
	mu, second sync.Mutex
	n          int
}

func (b *box) every() { b.mu.Lock(); defer b.mu.Unlock(); b.n++ }

func (b *box) some(x bool) {
	b.mu.Lock()
	if x {
		return
	}
	b.mu.Unlock()
}

func (b *box) never() { b.mu.Lock(); b.n++ }

func (b *box) again() { b.mu.Lock(); b.never() }

func (b *box) nested() { b.mu.Lock(); b.inner(); b.mu.Unlock() }

func (b *box) inner() { b.second.Lock(); b.second.Unlock() }

func (b *box) insideCall(w lib.Writer) { b.mu.Lock(); w.Write(); b.mu.Unlock() }

func (b *box) outsideAfter(w lib.Writer) { b.mu.Lock(); b.mu.Unlock(); w.Write() }

func (b *box) outsideOneWay(w lib.Writer, x bool) {
	b.mu.Lock()
	if x {
		w.Write()
	}
	b.mu.Unlock()
}

func (b *box) outsideThenAgain(w lib.Writer, x bool) {
	b.mu.Lock()
	if x {
		w.Write()
	} else {
		b.never()
	}
}

func (b *box) unknown(d Doer) { b.mu.Lock(); d.Do(); b.mu.Unlock() }

func (b *box) called(f func()) { b.mu.Lock(); f(); b.never() }

func (b *box) raises() { b.mu.Lock(); if b.n > 3 { panic("n") }; b.mu.Unlock() }

func (b *box) exits() { b.mu.Lock(); if b.n > 3 { os.Exit(1) }; b.mu.Unlock() }

func (b *box) loops() { b.mu.Lock(); for { b.n++ } }

func (b *box) helped() { b.mu.Lock(); b.release() }

func (b *box) release() { b.mu.Unlock() }

func (b *box) take() { b.mu.Lock() }

func (b *box) byCaller() { b.take(); b.release() }

func Open(w lib.Writer, d Doer) {
	b := &box{}
	b.every(); b.some(true); b.never(); b.again(); b.nested(); b.insideCall(w); b.outsideAfter(w); b.outsideOneWay(w, true)
	b.outsideThenAgain(w, false); b.unknown(d); b.called(func() {}); b.raises(); b.exits(); b.helped(); b.byCaller(); b.loops()
}
`

// TestThen_groupsAreEachRowsVerdict: a list's verdicts are read off each row's run alone, no answer made of it, and are
// what the row's own question answers: its result, and whether it rests on an assumption (the group's count is then
// not exact).
func TestThen_groupsAreEachRowsVerdict(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": lockingFile})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	ask := func(q string, into any) {
		t.Helper()
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, q, gql.JSON)
		require.NoError(t, err, out)
		require.NotContains(t, out, `"errors"`, out)
		require.NoError(t, json.Unmarshal([]byte(out), into), out)
	}
	type row struct {
		Owner struct{ Name string }
		Then  struct {
			Result  string
			Assumed []struct{ Kind string }
		}
	}
	seen := map[string]int{}
	for _, claim := range []string{
		"effect: [LockRelease], claim: EveryPath, same: Subject",
		"effect: [LockRelease], claim: EveryPath",
		"effect: [LockRelease], claim: SomePath, same: Subject",
		"effect: [LockAcquire], claim: SomePath, before: {effect: [LockRelease], same: Subject}",
		"effect: [LockAcquire], claim: SomePath, before: {effect: [LockRelease]}",
	} {
		for _, assume := range []string{"", ", assume: [OutsideReturns]"} {
			then := "then(" + claim + assume + ")"
			var each struct {
				Data struct{ Ops struct{ Rows []row } }
			}
			ask(`{ ops(effect: [LockAcquire], op: [Call]) { rows(first: 100) { owner { name } `+then+` { result assumed { kind } } } } }`, &each)
			require.Greater(t, len(each.Data.Ops.Rows), 15)
			for _, r := range each.Data.Ops.Rows {
				var one struct {
					Data struct {
						Ops struct {
							Then []struct {
								Key   string
								Count int
								Exact bool
							}
						}
					}
				}
				ask(fmt.Sprintf(`{ ops(effect: [LockAcquire], op: [Call], owner: %q) { %s { key count exact } } }`, r.Owner.Name, then), &one)
				require.Len(t, one.Data.Ops.Then, 1, "%s: one lock, one group", r.Owner.Name)
				g := one.Data.Ops.Then[0]
				require.Equal(t, r.Then.Result, g.Key, "%s: %s", r.Owner.Name, then)
				rests := len(r.Then.Assumed) > 0
				require.Equal(t, r.Then.Result != "Unresolved" && !rests, g.Exact, "%s: %s: %v", r.Owner.Name, then, r.Then)
				seen[fmt.Sprint(strings.Fields(claim)[3], " ", g.Key, " ", rests)]++
			}
		}
	}
	for _, claim := range []string{"EveryPath,", "SomePath,"} {
		for _, want := range []string{"Holds false", "Holds true", "Refuted false", "Refuted true", "Unresolved false"} {
			require.True(t, slices.ContainsFunc([]string{claim, strings.TrimSuffix(claim, ",")}, func(c string) bool { return seen[c+" "+want] > 0 }),
				"no lock whose claim %s is %s: %v", claim, want, seen)
		}
	}
}

// TestThen_groupsCost: the verdicts of a list place no answer per row (what is placed is the list and its groups), a
// row whose claim does not hold is not asked where it ends, and the groups are the same where the rows are decided one
// at a time (a question whose answers are charged to a unit's share) as side by side; a question ended is an error.
func TestThen_groupsCost(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": lockingFile})
	ask := func(ctx context.Context, rows string) (out string, placed int, err error) {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		own := &collect{}
		out, err = gql.Run(held.ObserveQueries(ctx, own), gql.Config{Pin: pin, Session: sess},
			`{ ops(effect: [LockAcquire], op: [Call]) { then(effect: [LockRelease], claim: EveryPath, same: Subject) { key count exact rows(first: 100) { place `+rows+` } } } }`, gql.JSON)
		own.mu.Lock()
		defer own.mu.Unlock()
		for _, e := range own.events {
			if e.Kind == indexer.EventQueryPlaced {
				placed++
			}
		}
		return out, placed, err
	}
	wide, placed, err := ask(context.Background(), "")
	require.NoError(t, err)
	require.NotContains(t, wide, `"errors"`)
	require.Less(t, placed, 10, "answers placed for the verdicts of 18 locks")
	_, ends, err := ask(context.Background(), "ends")
	require.NoError(t, err)
	require.Less(t, ends-placed, 18, "a lock whose release is not on every way has no end: %d answers more", ends-placed)

	ledger, err := capacity.NewAnswers(1 << 30)
	require.NoError(t, err)
	m, err := ledger.Meter("the question", 1<<29)
	require.NoError(t, err)
	defer m.Close()
	narrow, _, err := ask(capacity.WithMeter(context.Background(), m), "")
	require.NoError(t, err)
	require.Equal(t, wide, narrow)

	ended, cancel := context.WithCancel(context.Background())
	cancel()
	out, _, err := ask(ended, "")
	require.True(t, err != nil || strings.Contains(out, `"errors"`), out)
}
