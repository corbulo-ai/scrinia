package memgraph

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	irun "github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

type chanSink struct {
	mu       sync.Mutex
	events   []irun.Event
	progress chan irun.QueryProgress
	panics   bool
	hit      chan struct{} // closed by a panicking sink before it panics
	once     sync.Once
}

func (s *chanSink) Emit(e irun.Event) {
	if p, ok := e.(irun.QueryProgress); ok {
		if s.panics {
			s.once.Do(func() { close(s.hit) })
			panic("sink")
		}
		select {
		case s.progress <- p:
		default:
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, e)
}

func observedGraph(sink irun.Sink) *Graph {
	var mu sync.Mutex
	var tick int64
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		tick++
		return time.Unix(tick, 0)
	}
	return &Graph{g: &store.Generation{Pointer: store.Pointer{Manifest: "m"}},
		obs: &observer{sink: sink, now: now, heartbeat: time.Millisecond}}
}

// A long query heartbeats its live counters, then reports its answer once.
func TestObserved_heartbeat(t *testing.T) {
	sink := &chanSink{progress: make(chan irun.QueryProgress, 1)}
	gr := observedGraph(sink)
	res, err := gr.observed(context.Background(), &Desc{Name: "q"}, func(live *liveCounters) (*Result, error) {
		live.expanded.Store(7)
		live.scanned.Store(9)
		for p := range sink.progress {
			if p.Expanded == 7 {
				require.Equal(t, int64(9), p.Scanned)
				require.Equal(t, "q", p.Query)
				break
			}
		}
		return &Result{Expanded: 7, Scanned: 9}, nil
	})
	require.NoError(t, err)
	require.Equal(t, 7, res.Expanded)
	last, ok := sink.events[len(sink.events)-1].(irun.QueryAnswered)
	require.True(t, ok)
	require.Equal(t, 7, last.Expanded)
	require.Empty(t, last.Err)
}

// A query whose context carries a query sink reports to it as well as to the holder's sink: its heartbeat and its
// answer, and a sink nested inside it receives them first and passes them on.
func TestObserved_reportsToTheAskingWork(t *testing.T) {
	holder := &chanSink{progress: make(chan irun.QueryProgress, 1)}
	gr := observedGraph(holder)
	outer := &chanSink{progress: make(chan irun.QueryProgress, 1)}
	inner := &chanSink{progress: make(chan irun.QueryProgress, 1)}
	ctx := irun.WithQuerySink(irun.WithQuerySink(context.Background(), outer), inner)
	_, err := gr.observed(ctx, &Desc{Name: "q"}, func(live *liveCounters) (*Result, error) {
		live.expanded.Store(3)
		for p := range inner.progress {
			if p.Expanded == 3 {
				break
			}
		}
		return &Result{Expanded: 3, Breaks: []ResBreak{{Kind: "open"}, {Kind: "open"}}}, nil
	})
	require.NoError(t, err)
	for _, s := range []*chanSink{holder, outer, inner} {
		s.mu.Lock()
		last, ok := s.events[len(s.events)-1].(irun.QueryAnswered)
		s.mu.Unlock()
		require.True(t, ok)
		require.Equal(t, 3, last.Expanded)
		require.Equal(t, map[string]int{"open": 2}, last.Breaks)
	}
	require.Nil(t, irun.QuerySinkOf(context.Background()))
}

// A cancelled query is reported with its error; a panic in the heartbeat is the query's error, not a crash.
func TestObserved_cancelAndPanic(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sink := &chanSink{progress: make(chan irun.QueryProgress, 1)}
	gr := observedGraph(sink)
	_, err := gr.observed(ctx, &Desc{Name: "q"}, func(*liveCounters) (*Result, error) {
		cancel()
		return nil, ctx.Err()
	})
	require.ErrorIs(t, err, context.Canceled)
	last := sink.events[len(sink.events)-1].(irun.QueryAnswered)
	require.Contains(t, last.Err, "canceled")

	bad := &chanSink{panics: true, hit: make(chan struct{})}
	gr = observedGraph(bad)
	_, err = gr.observed(context.Background(), &Desc{Name: "q"}, func(*liveCounters) (*Result, error) {
		<-bad.hit
		return &Result{}, nil
	})
	require.Error(t, err, "the heartbeat's panic is the query's error")
	require.False(t, errors.Is(err, context.Canceled))
}

// Building a query's answer is reported after its walk, with the nodes placed and its time: a detector of 177k
// answers spent 4 of its 4.2 minutes placing them while its walks took a second (ClickHouse's self-equality).
func TestSection_reportsItsBuilding(t *testing.T) {
	sink := &chanSink{progress: make(chan irun.QueryProgress, 1)}
	gr := observedGraph(sink)
	s, err := gr.section(context.Background(), &Result{Desc: &Desc{Name: "q"}, Ends: map[uint32][]string{}}, nil)
	require.NoError(t, err)
	require.NotNil(t, s)
	last, ok := sink.events[len(sink.events)-1].(irun.QueryPlaced)
	require.True(t, ok, "the answer's building is reported")
	require.Equal(t, "q", last.Query)
	require.Equal(t, len(s.Nodes), last.Nodes)
	require.Positive(t, last.Duration, "the clock moved while it was built")
}
