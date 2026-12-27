package capacity

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func limits(t *testing.T, claim int64, width int) *Limits {
	t.Helper()
	l, err := Effective(claim, width)
	require.NoError(t, err)
	return l
}

func units(n int) []Unit {
	out := make([]Unit, n)
	for i := range out {
		out[i] = Unit{Name: fmt.Sprintf("u%d", i), Cost: 1 << 20}
	}
	return out
}

func TestOrdered_commitsInInputOrderAtAnyWidth(t *testing.T) {
	for _, width := range []int{1, 8} {
		var got []int
		err := Ordered(context.Background(), limits(t, 1<<30, width), DiscoverMemory, "test", units(50), nil,
			func(_ context.Context, i int) (int, error) { return i * i, nil },
			func(i, r int) error { got = append(got, r); return nil })
		require.NoError(t, err)
		require.Len(t, got, 50)
		for i, r := range got {
			require.Equal(t, i*i, r)
		}
	}
}

func TestDAG_unitStartsAfterItsDependencies(t *testing.T) {
	// 0 ← 1 ← 3, 0 ← 2 ← 3, 4 independent.
	deps := [][]int{nil, {0}, {0}, {1, 2}, nil}
	var mu sync.Mutex
	finished := map[int]bool{}
	err := DAG(context.Background(), limits(t, 1<<30, 4), ResolveMemory, "test", units(5), deps, nil,
		func(_ context.Context, i int, _ Memory) error {
			mu.Lock()
			defer mu.Unlock()
			for _, d := range deps[i] {
				if !finished[d] {
					return fmt.Errorf("unit %d started before its dependency %d", i, d)
				}
			}
			finished[i] = true
			return nil
		})
	require.NoError(t, err)
	require.Len(t, finished, 5)
}

func TestDAG_rejectsCycles(t *testing.T) {
	err := DAG(context.Background(), limits(t, 1<<30, 2), ResolveMemory, "test", units(2), [][]int{{1}, {0}}, nil,
		func(context.Context, int, Memory) error { return nil })
	require.ErrorContains(t, err, "cycle")
}

func TestDAG_panicIsAnErrorNotACrash(t *testing.T) {
	err := DAG(context.Background(), limits(t, 1<<30, 2), ResolveMemory, "test", units(3), [][]int{nil, nil, nil}, nil,
		func(_ context.Context, i int, _ Memory) error {
			if i == 1 {
				panic("boom")
			}
			return nil
		})
	var pe *PanicError
	require.ErrorAs(t, err, &pe)
	require.Equal(t, "boom", pe.Value)
	require.NotEmpty(t, pe.Stack)
}

func TestDAG_overClaimUnitRunsAlone(t *testing.T) {
	l := limits(t, MinClaimBytes(), 4)
	us := units(3)
	us[1].Cost = 1 << 40
	var over []int
	ran := 0
	err := DAG(context.Background(), l, ResolveMemory, "test", us, [][]int{nil, nil, nil},
		func(i int, cost, budget int64) { over = append(over, i) },
		func(context.Context, int, Memory) error { ran++; return nil })
	require.NoError(t, err)
	require.Equal(t, []int{1}, over)
	require.Equal(t, 3, ran)
}

func TestDAG_cancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	err := DAG(ctx, limits(t, 1<<30, 1), ResolveMemory, "test", units(10), make([][]int, 10), nil,
		func(ctx context.Context, i int, _ Memory) error {
			if i == 2 {
				cancel()
				return ctx.Err()
			}
			return nil
		})
	require.True(t, errors.Is(err, context.Canceled), "%v", err)
}

func TestEffective(t *testing.T) {
	_, err := Effective(1, 1)
	require.ErrorContains(t, err, "below the smallest")
	l := limits(t, 4<<30, 16)
	require.Equal(t, int64(3<<30), l.Value(ResolveMemory))
	require.Equal(t, int64(16), l.Value(UnitWidth))
	require.Equal(t, RoleFuse, l.Get(AcrossWork).Role)
	require.Equal(t, l.Value(AcrossWork), limits(t, MinClaimBytes(), 1).Value(AcrossWork), "a group's fuse is the same at any claim")
	for _, lim := range l.Table() {
		require.NotEmpty(t, lim.Name)
		require.NotEmpty(t, lim.Bounds)
		require.NotEmpty(t, lim.Derivation)
		require.NotEqual(t, RoleInvalid, lim.Role)
		require.NotEmpty(t, lim.Prevents, lim.Name)
	}
}

// Narrowed lowers the width alone, saying why in its derivation, and never widens: the limits a run holds a share of
// its process's width under.
func TestNarrowed(t *testing.T) {
	l := limits(t, 4<<30, 4)
	n, err := l.Narrowed(1, "a share")
	require.NoError(t, err)
	require.Equal(t, int64(1), n.Value(UnitWidth))
	require.Contains(t, n.Get(UnitWidth).Derivation, "narrowed to 1: a share")
	require.Equal(t, int64(4), l.Value(UnitWidth), "the limits narrowed are left as they were")
	require.Equal(t, l.Value(QuestionMemory), n.Value(QuestionMemory))
	same, err := l.Narrowed(8, "more than there is")
	require.NoError(t, err)
	require.Same(t, l, same)
	_, err = l.Narrowed(0, "none")
	require.Error(t, err)
}

// Changing one limit's value changes the key of exactly the limit sets that name it; a scheduling, report or
// configuration limit cannot be named.
func TestKeyOfIsPerLimit(t *testing.T) {
	sets := [][]LimitID{{PartBytes}, {MaxOpsPerCallable, PartBytes}, {MaxDeriveWork}, {LinkShardRows},
		{ConstraintWork}, {AcrossReadWork}}
	require.Equal(t, KeyOf(PartBytes, MaxOpsPerCallable), KeyOf(MaxOpsPerCallable, PartBytes), "order of the names")
	for _, changed := range []LimitID{PartBytes, MaxOpsPerCallable, MaxDeriveWork, LinkShardRows, ConstraintWork, AcrossReadWork} {
		table := map[LimitID]Limit{}
		for k, v := range fixed {
			table[k] = v
		}
		lim := table[changed]
		lim.Value++
		table[changed] = lim
		for _, set := range sets {
			names := false
			for _, id := range set {
				names = names || id == changed
			}
			require.Equal(t, names, string(keyOf(fixed, set)) != string(keyOf(table, set)), "%v in %v", changed, set)
		}
	}
	for _, id := range []LimitID{ResolveMemory, UnitWidth, ReportSlowest, MinClaim, ResolveBytesPerSourceByte} {
		require.Panics(t, func() { KeyOf(id) }, "limit %d", id)
	}
}

// measurementDefects are the fuses and partitioning bounds whose second measurement, on another repository, the
// acceptance run supplies: known defects, each failing the test once it is filled.
var measurementDefects = map[LimitID]bool{PartBytes: true, MaxDeriveWork: true, ConstraintWork: true, NoReturnWork: true, LinkShardRows: true,
	AcrossReadWork: true, ParamClassWork: true}

// Every fuse and partitioning bound rests on measurements of more than one repository.
func TestFusesAndPartitionsAreMeasured(t *testing.T) {
	for id := LimitInvalid + 1; id <= lastLimit; id++ {
		lim, ok := fixed[id]
		if !ok || (lim.Role != RoleFuse && lim.Role != RolePartitioning) {
			require.False(t, measurementDefects[id], "%s is not a fuse or partitioning bound", lim.Name)
			continue
		}
		repos := map[string]bool{}
		for _, m := range lim.Measured {
			repos[m.Repository] = true
		}
		if measurementDefects[id] {
			require.Less(t, len(repos), 2, "%s: measured on two repositories now; delete its defect", lim.Name)
			continue
		}
		require.GreaterOrEqual(t, len(repos), 2, "%s: a fuse or partitioning bound needs measurements of two repositories", lim.Name)
	}
}

// A holding is placed on the heap while it fits the claim's HeldMemory share beside what is charged, else spilled
// with its heap part charged; a heap part above the whole claim is over-claim; the smallest claim has no heap share.
func TestClaim_placesHoldings(t *testing.T) {
	c := NewClaim(limits(t, MinClaimBytes()+1<<20, 1))
	require.Equal(t, int64(1<<20), c.Budget())
	p, err := c.Place("a", 1<<19, 1<<18)
	require.NoError(t, err)
	require.Equal(t, Placement{Charged: 1 << 19}, p)
	_, err = c.Place("a", 1, 0)
	require.Error(t, err, "a holding is placed once")
	_, err = c.Place("b", 1, 2)
	require.Error(t, err, "arrays above heap")
	p, err = c.Place("b", 1<<19+1, 1<<19)
	require.NoError(t, err)
	require.Equal(t, Placement{Spill: true, Charged: 1}, p, "does not fit beside a: spilled, its heap part charged")
	require.Equal(t, int64(1<<19+1), c.Held())
	require.NoError(t, c.Release("a"))
	require.Error(t, c.Release("a"), "released twice")
	require.NoError(t, c.Release("b"))
	require.Zero(t, c.Held())

	min := NewClaim(limits(t, MinClaimBytes(), 1))
	require.Zero(t, min.Budget(), "the smallest claim holds nothing on the heap")
	p, err = min.Place("small", 10, 4)
	require.NoError(t, err)
	require.Equal(t, Placement{Spill: true, Charged: 6}, p)
	p, err = min.Place("unit larger than the claim", MinClaimBytes()+100, 50)
	require.NoError(t, err)
	require.Equal(t, Placement{Spill: true, OverClaim: true, Charged: MinClaimBytes() + 50}, p, "held anyway, reported over-claim")
}

func raisesIndex(xs []int, i int) int { return xs[i] }

// The site of a recovered panic is the function and line that raised it, also when a deferred function between
// panicked again with the value it recovered; the error's text is the panic value alone.
func TestPanicSite_namesTheRaisingFrame(t *testing.T) {
	err := Recover(func() error {
		defer func() {
			if r := recover(); r != nil {
				panic(r)
			}
		}()
		_ = raisesIndex(nil, 2)
		return nil
	})
	var pe *PanicError
	require.ErrorAs(t, err, &pe)
	require.Equal(t, "panic: runtime error: index out of range [2] with length 0", err.Error())
	require.Regexp(t, `capacity\.raisesIndex \(capacity_test\.\w+:\d+\)$`, PanicSite(string(pe.Stack)))
	require.Empty(t, PanicSite("no stack"))
}

// The runtime's memory limit of a command is its claim; a claim below the smallest supported one is refused, as a
// run's limits refuse it.
func TestRuntimeMemoryLimit(t *testing.T) {
	tests := []struct {
		name  string
		claim int64
		want  int64
		err   string
	}{
		{name: "the smallest claim", claim: MinClaimBytes(), want: MinClaimBytes()},
		{name: "the standard worker's claim", claim: 32 << 30, want: 32 << 30},
		{name: "a large claim", claim: 96 << 30, want: 96 << 30},
		{name: "one byte below the smallest claim", claim: MinClaimBytes() - 1, err: "claim 268435455 is below the smallest supported claim 268435456"},
		{name: "no claim", claim: 0, err: "claim 0 is below the smallest supported claim 268435456"},
		{name: "a negative claim", claim: -1, err: "claim -1 is below the smallest supported claim 268435456"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := RuntimeMemoryLimit(tt.claim)
			if tt.err != "" {
				require.EqualError(t, err, tt.err)
				_, runErr := Effective(tt.claim, 1)
				require.Error(t, runErr, "a run refuses the same claim")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
