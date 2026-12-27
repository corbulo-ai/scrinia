package memgraph_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// viewFixture is the held module, the handles of its values, and each value's viewQuestion asked alone on the reader.
type viewFixture struct {
	h      *heldfixture.Held
	values []string
	alone  map[string]string
	// tab is a value whose viewQuestion grows a tabulation
	tab string
}

func holdView(t *testing.T) viewFixture {
	t.Helper()
	ctx := context.Background()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "held", "function-values.txtar"))
	require.Empty(t, h.Failed)
	every, err := h.Reader.Run(ctx, query.Written{Text: []byte(`{"name": "values", "ask": "find", "start": {"kinds": ["value"]}}`)})
	require.NoError(t, err)
	f := viewFixture{h: h, alone: map[string]string{}}
	for _, v := range every.Nodes {
		f.values = append(f.values, v.Handle)
		f.alone[v.Handle] = viewAsk(ctx, t, h.Reader, v.Handle)
		if f.tab == "" {
			view := sharer(t, h.Reader).Shared(ctx)
			_ = viewAsk(ctx, t, view, v.Handle)
			if memgraph.TabulatedFacts(view) > 0 {
				f.tab = v.Handle
			}
		}
	}
	require.NotEmpty(t, f.tab, "a value's viewQuestion grows a tabulation of the value-calls sub-query")
	return f
}

func sharer(t *testing.T, r query.Reader) query.Sharer {
	t.Helper()
	s, ok := r.(query.Sharer)
	require.True(t, ok, "the held reader gives shared views")
	return s
}

// viewQuestion is the question the view tests ask: the callees of a value, each callable that a function value made
// of it calls named by the value-calls sub-query (common.json "value-calls-query"), which a question tabulates. The
// callee query a question no longer asks (memgraph run.stored) was what the view's tabulations held before.
const viewQuestion = `{"name": "callees-value-called", "ask": "follow", "extends": "callees", "ends+": [{"name": "called", ` +
	`"when": {"kinds": ["callable"], "sub": {"query": "value-calls-query", "ends": ["called"]}}}]}`

// viewWritten is viewQuestion from handle.
func viewWritten(handle string) query.Written {
	return query.Written{Text: []byte(viewQuestion), Starts: []string{handle}}
}

// viewAsk is viewQuestion's answer from handle on r, as JSON.
func viewAsk(ctx context.Context, t *testing.T, r query.Reader, handle string) string {
	t.Helper()
	s, err := r.Run(ctx, viewWritten(handle))
	require.NoError(t, err)
	b, err := json.Marshal(s)
	require.NoError(t, err)
	return string(b)
}

// askAll asks every value's viewQuestion through r, starting at value from, and checks each against its alone answer.
func (f viewFixture) askAll(ctx context.Context, t *testing.T, r query.Reader, from int) error {
	for i := range f.values {
		v := f.values[(from+i)%len(f.values)]
		s, err := r.Run(ctx, viewWritten(v))
		if err != nil {
			return err
		}
		b, err := json.Marshal(s)
		if err != nil {
			return err
		}
		if string(b) != f.alone[v] {
			return errors.New("the answer for " + v + " through the view differs from its alone answer")
		}
	}
	return nil
}

// TestSharedView_concurrentAskersAnswerAlone: askers sharing one view ask at once (as the questions of one document do), each in its own order: every answer is the question's alone answer, and each tabulation is
// made once for all of them, as many as one asker alone makes. Before, a view was one asker's, its tabulations
// unguarded: concurrent askers raced on them (-race).
func TestSharedView_concurrentAskersAnswerAlone(t *testing.T) {
	t.Parallel()
	f := holdView(t)
	ctx := context.Background()
	one := sharer(t, f.h.Reader).Shared(ctx)
	require.NoError(t, f.askAll(ctx, t, one, 0))
	view := sharer(t, f.h.Reader).Shared(ctx)
	const askers = 4
	waits := make([]func() error, askers)
	for a := range askers {
		_, waits[a] = capacity.Start(ctx, "view asker", func(ctx context.Context) error { return f.askAll(ctx, t, view, a) })
	}
	for _, wait := range waits {
		require.NoError(t, wait())
	}
	require.Equal(t, memgraph.TabulationsMade(one), memgraph.TabulationsMade(view), "each tabulation made once for every asker")
}

// TestSharedView_askerOverItsShareIsNamedNotWaitedBehind: a view's tabulation whose growth finds the budget full
// is let go while its question waits for room (capacity.Meter.ChargeNow, then Charge). Another asker of the view,
// over its own share, takes the tabulation, grows it at its own charge and is named over its share there
// (capacity.ErrOverShare); once it lets its answers go, the first question gets its room and answers alone. Waiting
// for room while holding the tabulation, the asker over its share waited behind it, never charging, never named,
// and every question waited until its deadline.
func TestSharedView_askerOverItsShareIsNamedNotWaitedBehind(t *testing.T) {
	f := holdView(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const budget = 1 << 30
	ledger, err := capacity.NewAnswers(budget)
	require.NoError(t, err)
	within, err := ledger.Meter("within", budget/2)
	require.NoError(t, err)
	defer within.Close()
	over, err := ledger.Meter("over", budget/2)
	require.NoError(t, err)
	require.NoError(t, over.Charge(ctx, budget-1)) // its answers: the budget full, over its share
	view := sharer(t, f.h.Reader).Shared(ctx)

	done, wait := capacity.Start(ctx, "within its share", func(ctx context.Context) error {
		got := viewAsk(capacity.WithMeter(ctx, within), t, view, f.tab)
		if got != f.alone[f.tab] {
			return errors.New("the origins through the view differ from the alone answer")
		}
		return nil
	})
	for ledger.Waiting() == 0 {
		select {
		case <-done:
			require.Fail(t, "the question within its share waits for room", "%v", wait())
		default:
			runtime.Gosched()
		}
	}
	_, err = view.Run(capacity.WithMeter(ctx, over), viewWritten(f.tab))
	require.ErrorIs(t, err, capacity.ErrOverShare, "the asker over its share is named at its own charge")
	over.Release(budget - 1) // its answers let go
	over.Close()
	require.NoError(t, wait())
}

// TestSharedView_cancelledWaitLeavesTheTabulationWhole: a question cancelled while its tabulation's growth waits
// for room ends with its context's error, the tabulation stopped between two of its steps; the view's next question
// resumes it and every answer is the alone one.
func TestSharedView_cancelledWaitLeavesTheTabulationWhole(t *testing.T) {
	f := holdView(t)
	const budget = 1 << 30
	ledger, err := capacity.NewAnswers(budget)
	require.NoError(t, err)
	m, err := ledger.Meter("asker", budget)
	require.NoError(t, err)
	full, err := ledger.Meter("full", budget)
	require.NoError(t, err)
	require.NoError(t, full.Charge(context.Background(), budget))
	view := sharer(t, f.h.Reader).Shared(context.Background())
	ctx, cancel := context.WithCancel(capacity.WithMeter(context.Background(), m))
	done, wait := capacity.Start(ctx, "cancelled asker", func(ctx context.Context) error {
		_, err := view.Run(ctx, viewWritten(f.tab))
		return err
	})
	for ledger.Waiting() == 0 {
		select {
		case <-done:
			require.Fail(t, "the question waits for room", "%v", wait())
		default:
			runtime.Gosched()
		}
	}
	cancel()
	require.ErrorIs(t, wait(), context.Canceled)
	full.Release(budget)
	require.NoError(t, f.askAll(capacity.WithMeter(context.Background(), m), t, view, 0))
}

// TestSharedView_panicDropsTheTabulation: a panic through a question holding a tabulation's turn may leave it
// between two steps: the view drops it, and the next questions make a new one and answer alone, never from the
// broken one.
func TestSharedView_panicDropsTheTabulation(t *testing.T) {
	t.Parallel()
	f := holdView(t)
	ctx := context.Background()
	view := sharer(t, f.h.Reader).Shared(ctx)
	require.NoError(t, f.askAll(ctx, t, view, 0))
	made := memgraph.TabulationsMade(view)
	require.Positive(t, made)
	memgraph.PanicHoldingTurns(view)
	require.NoError(t, f.askAll(ctx, t, view, 0))
	require.Equal(t, 2*made, memgraph.TabulationsMade(view), "each dropped tabulation made again")
}

// ticks is a clock that moves one second at each read: a wait spans two reads.
func ticks() func() time.Time {
	var n atomic.Int64
	return func() time.Time { return time.Unix(n.Add(1), 0) }
}

// TestSharedView_waitForATurnIsCounted: a question that waits for a tabulation another asker holds adds the wait to
// its asker's count (query.WithTurnWait), and answers alone once it has the turn; a question finding the turn free
// adds nothing.
func TestSharedView_waitForATurnIsCounted(t *testing.T) {
	f := holdView(t)
	ctx := context.Background()
	view := sharer(t, f.h.Reader).Shared(ctx)
	require.NoError(t, f.askAll(ctx, t, view, 0))
	free := &query.TurnWait{Now: ticks()}
	require.NoError(t, f.askAll(query.WithTurnWait(ctx, free), t, view, 0))
	require.Zero(t, free.Waited(), "no other asker held a turn")
	release := memgraph.HoldTurns(view)
	waited := &query.TurnWait{Now: ticks()}
	asked := make(chan struct{})
	done, wait := capacity.Start(ctx, "waiting asker", func(ctx context.Context) error {
		close(asked)
		return f.askAll(query.WithTurnWait(ctx, waited), t, view, 0)
	})
	<-asked
	for waited.Waited() == 0 {
		select {
		case <-done:
			require.Fail(t, "the asker waits for the held turn", "%v", wait())
		default:
			runtime.Gosched()
			if memgraph.TurnWaiters(view) > 0 {
				release()
				release = func() {}
			}
		}
	}
	require.NoError(t, wait())
	require.Positive(t, waited.Waited())
}

// TestSharedView_finishedSharerChargesEndWithTheView: what a finished sharer's questions grew stays charged to its
// closed meter while the view lives (the tabulation is still held), as closed bytes: they count against the budget
// and in no open unit's share, so they name no other unit over its share and do not hold off a unit run alone
// (capacity.Answers: Alone waits only for open units' charges). Another sharer asking the same is charged only its
// answers, not the facts already made; once the view is dropped and collected, every tabulation charge ends.
func TestSharedView_finishedSharerChargesEndWithTheView(t *testing.T) {
	f := holdView(t)
	ctx := context.Background()
	ledger, err := capacity.NewAnswers(1 << 30)
	require.NoError(t, err)

	alone, err := ledger.Meter("alone", 1<<29)
	require.NoError(t, err)
	aloneView := sharer(t, f.h.Reader).Shared(ctx)
	require.NoError(t, f.askAll(capacity.WithMeter(ctx, alone), t, aloneView, 0))
	ownTab := alone.Held() // its answers are dropped: what stays held is its view's tabulations
	require.Positive(t, ownTab)

	view := sharer(t, f.h.Reader).Shared(ctx)
	first, err := ledger.Meter("first", 1<<29)
	require.NoError(t, err)
	require.NoError(t, f.askAll(capacity.WithMeter(ctx, first), t, view, 0))
	grown := first.Held()
	first.Close()
	require.GreaterOrEqual(t, ledger.Held()-alone.Held(), grown, "the finished sharer's tabulations stay charged while the view lives")

	second, err := ledger.Meter("second", 1<<29)
	require.NoError(t, err)
	require.NoError(t, f.askAll(capacity.WithMeter(ctx, second), t, view, 0))
	require.Less(t, second.Held(), grown, "the second sharer is not charged the facts the first made")
	second.Close()
	alone.Close()

	// no open unit holds a charge: a unit run alone opens though the closed sharers' tabulations are still held
	opened, err := ledger.Alone(ctx, "run alone")
	require.NoError(t, err)
	opened.Close()

	runtime.KeepAlive(view)
	runtime.KeepAlive(aloneView)
	view, aloneView = nil, nil //nolint:ineffassign,wastedassign // dropped: their charges end when they are collected
	for i := 0; i < 100 && ledger.Held() != 0; i++ {
		runtime.GC()
		for j := 0; j < 1000 && ledger.Held() != 0; j++ {
			runtime.Gosched()
		}
	}
	require.Zero(t, ledger.Held(), "every tabulation charge ends once the views are collected")
}

// TestSharedView_unfinishedQuestionDropsItsTabulation: a question that leaves a view's tabulation unfinished (here
// cancelled while it waits for room) leaves facts queued that only its starts needed: the view drops the tabulation,
// so the next question tabulates only what it needs itself, as on a view of its own. Kept, the next question's loop
// expanded the failed question's queue too (pgx: fetch-response-data, 0.6 s alone, ran out of time draining the
// table secret-to-log left over its share).
func TestSharedView_unfinishedQuestionDropsItsTabulation(t *testing.T) {
	f := holdView(t)
	ctx := context.Background()
	factsOf := func(vs ...string) int64 {
		view := sharer(t, f.h.Reader).Shared(ctx)
		for _, v := range vs {
			_ = viewAsk(ctx, t, view, v)
		}
		return memgraph.TabulatedFacts(view)
	}
	other := ""
	for _, v := range f.values {
		if v != f.tab && factsOf(f.tab, v) > factsOf(v) {
			other = v
			break
		}
	}
	require.NotEmpty(t, other, "a value whose tabulation needs less than the first value's")

	const budget = 1 << 30
	ledger, err := capacity.NewAnswers(budget)
	require.NoError(t, err)
	m, err := ledger.Meter("asker", budget)
	require.NoError(t, err)
	full, err := ledger.Meter("full", budget)
	require.NoError(t, err)
	require.NoError(t, full.Charge(ctx, budget))
	view := sharer(t, f.h.Reader).Shared(ctx)
	cctx, cancel := context.WithCancel(capacity.WithMeter(ctx, m))
	done, wait := capacity.Start(cctx, "cancelled asker", func(ctx context.Context) error {
		_, err := view.Run(ctx, viewWritten(f.tab))
		return err
	})
	for ledger.Waiting() == 0 {
		select {
		case <-done:
			require.Fail(t, "the question waits for room", "%v", wait())
		default:
			runtime.Gosched()
		}
	}
	cancel()
	require.ErrorIs(t, wait(), context.Canceled)
	full.Release(budget)
	require.Equal(t, f.alone[other], viewAsk(ctx, t, view, other))
	require.Equal(t, factsOf(other), memgraph.TabulatedFacts(view), "the next question tabulates only what it needs")
}

// TestSharedView_droppedTabulationAsksAgain: a question that attached a tabulation another asker's question then
// left unfinished (dropped) is asked again on a tabulation made afresh, and answers alone.
func TestSharedView_droppedTabulationAsksAgain(t *testing.T) {
	f := holdView(t)
	ctx := context.Background()
	view := sharer(t, f.h.Reader).Shared(ctx)
	_ = viewAsk(ctx, t, view, f.tab)
	made := memgraph.TabulationsMade(view)
	release := memgraph.HoldTurns(view)
	got := ""
	done, wait := capacity.Start(ctx, "attached asker", func(ctx context.Context) error {
		got = viewAsk(ctx, t, view, f.tab)
		return nil
	})
	for memgraph.TurnWaiters(view) == 0 {
		select {
		case <-done:
			require.Fail(t, "the question waits for the held turn", "%v", wait())
		default:
			runtime.Gosched()
		}
	}
	memgraph.DropTabulations(view)
	release()
	require.NoError(t, wait())
	require.Equal(t, f.alone[f.tab], got)
	require.Greater(t, memgraph.TabulationsMade(view), made, "asked again on a tabulation made afresh")
}

// TestSharedView_droppedTabulationChargesEnd: the charges of a tabulation dropped from a view end once it is
// collected, while the view itself lives on. Ended only with the view, a dropped table's charges held the budget
// full for every sharer after it.
func TestSharedView_droppedTabulationChargesEnd(t *testing.T) {
	f := holdView(t)
	ctx := context.Background()
	ledger, err := capacity.NewAnswers(1 << 30)
	require.NoError(t, err)
	m, err := ledger.Meter("asker", 1<<30)
	require.NoError(t, err)
	view := sharer(t, f.h.Reader).Shared(ctx)
	require.NoError(t, f.askAll(capacity.WithMeter(ctx, m), t, view, 0))
	collect := func() {
		for i := 0; i < 100 && m.Held() != 0; i++ {
			runtime.GC()
			for j := 0; j < 1000 && m.Held() != 0; j++ {
				runtime.Gosched()
			}
		}
	}
	collect() // its answers are dropped: what stays held is the view's tabulations
	require.Positive(t, m.Held())
	memgraph.DropTabulations(view)
	collect()
	require.Zero(t, m.Held(), "the dropped tabulations' charges end while the view lives")
	runtime.KeepAlive(view)
}
