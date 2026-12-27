package fanout

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func width(n int) Width { return Width{Lane: "test", N: n, Derivation: "test width"} }

func unitName(i int, _ int) string { return fmt.Sprintf("u%d", i) }

func TestRun_OrderMatchesSerialAtEveryWidth(t *testing.T) {
	items := make([]int, 500)
	for i := range items {
		items[i] = i
	}
	square := func(_ context.Context, _ int, v int) (int, error) {
		time.Sleep(time.Duration(rand.IntN(200)) * time.Microsecond)
		return v * v, nil
	}
	serial, _, err := Run(context.Background(), Config{Width: width(1)}, items, unitName, square)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{2, 7, 64, 1000} {
		parallel, unresolved, err := Run(context.Background(), Config{Width: width(n)}, items, unitName, square)
		if err != nil {
			t.Fatal(err)
		}
		if len(unresolved) != 0 {
			t.Fatalf("width %d: unexpected unresolved %v", n, unresolved)
		}
		for i := range serial {
			if serial[i] != parallel[i] {
				t.Fatalf("width %d: result %d is %d, serial %d", n, i, parallel[i], serial[i])
			}
		}
	}
}

func TestRun_WidthBoundsRunningUnits(t *testing.T) {
	var running, peak atomic.Int64
	items := make([]int, 64)
	_, _, err := Run(context.Background(), Config{Width: width(5)}, items, unitName, func(context.Context, int, int) (int, error) {
		now := running.Add(1)
		for {
			old := peak.Load()
			if now <= old || peak.CompareAndSwap(old, now) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		running.Add(-1)
		return 0, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if peak.Load() > 5 {
		t.Fatalf("peak running %d exceeds width 5", peak.Load())
	}
}

func TestRun_FirstErrorCancelsTheRest(t *testing.T) {
	boom := errors.New("boom")
	var started atomic.Int64
	items := make([]int, 100)
	_, _, err := Run(context.Background(), Config{Width: width(2)}, items, unitName, func(ctx context.Context, i int, _ int) (int, error) {
		started.Add(1)
		if i == 3 {
			return 0, boom
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(5 * time.Millisecond):
			return i, nil
		}
	})
	var unitErr *UnitError
	if !errors.As(err, &unitErr) || unitErr.Index != 3 || !errors.Is(err, boom) {
		t.Fatalf("error = %v, want unit 3's boom", err)
	}
	if started.Load() > 6 {
		t.Fatalf("%d units started after the failure; the fan-out did not stop", started.Load())
	}
}

func TestRun_PanicIsTheUnitsError(t *testing.T) {
	items := make([]int, 10)
	_, _, err := Run(context.Background(), Config{Width: width(4)}, items, unitName, func(_ context.Context, i int, _ int) (int, error) {
		if i == 2 {
			panic("bad node")
		}
		return i, nil
	})
	var panicked *UnitPanic
	if !errors.As(err, &panicked) || panicked.Index != 2 || panicked.Unit != "u2" || len(panicked.Stack) == 0 {
		t.Fatalf("error = %v, want unit u2's recovered panic with a stack", err)
	}
}

func TestRun_IrreducibleUnitFailsAlone(t *testing.T) {
	tooBig := errors.New("too big")
	items := []int{1, 2, 3, 4}
	results, unresolved, err := Run(context.Background(), Config{Width: width(2), Irreducible: func(err error) bool { return errors.Is(err, tooBig) }},
		items, unitName, func(_ context.Context, _ int, v int) (int, error) {
			if v == 3 {
				return 0, tooBig
			}
			return v * 10, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(unresolved) != 1 || unresolved[0].Index != 2 || unresolved[0].Name != "u2" {
		t.Fatalf("unresolved = %v, want unit u2", unresolved)
	}
	if results[0] != 10 || results[1] != 20 || results[2] != 0 || results[3] != 40 {
		t.Fatalf("results = %v", results)
	}
}

func TestRun_CancellationReturnsAndLeaksNothing(t *testing.T) {
	baseline := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	items := make([]int, 1000)
	time.AfterFunc(20*time.Millisecond, cancel)
	_, _, err := Run(ctx, Config{Width: width(8)}, items, unitName, func(ctx context.Context, _ int, _ int) (int, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baseline && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > baseline {
		t.Fatalf("%d goroutines remain over the %d baseline", n-baseline, baseline)
	}
}

func TestGroup_WeightBoundsAdmittedUnits(t *testing.T) {
	group, err := NewGroup(context.Background(), Config{Width: width(10), Weight: 10})
	if err != nil {
		t.Fatal(err)
	}
	var held, peak atomic.Int64
	for i := range 40 {
		if err := group.Go(Unit{Index: i, Name: fmt.Sprintf("u%d", i), Weight: 4}, func(context.Context) error {
			now := held.Add(4)
			for {
				old := peak.Load()
				if now <= old || peak.CompareAndSwap(old, now) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			held.Add(-4)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := group.Wait(); err != nil {
		t.Fatal(err)
	}
	if peak.Load() > 10 {
		t.Fatalf("peak weight %d exceeds capacity 10", peak.Load())
	}
	if err := (&Group{}).cfg.Width.Validate(); err == nil {
		t.Fatal("an empty width validated")
	}
}

// Units that grow while running wait for one another's memory and never hold more than the capacity together: when
// every running unit waits, the later ones yield and start over. Their results are the same at width 1 and width N.
func TestGroup_GrowWaitsAndNeverExceedsTheCapacity(t *testing.T) {
	results := map[int][]int{}
	for _, n := range []int{1, 4} {
		group, err := NewGroup(context.Background(), Config{Width: width(n), Weight: 10})
		if err != nil {
			t.Fatal(err)
		}
		var peak, forced, yields atomic.Int64
		out := make([]int, 12)
		for i := range 12 {
			if err := group.Go(Unit{Index: i, Name: fmt.Sprintf("u%d", i), Weight: 1}, func(ctx context.Context) error {
				growth := group.Growth()
			start:
				sum := 0
				for step := range 3 {
					f, err := growth.Grow(ctx, 2)
					if errors.Is(err, ErrYield) {
						yields.Add(1)
						if err := growth.Shrink(growth.Held()); err != nil {
							return err
						}
						goto start
					}
					if err != nil {
						return err
					}
					if f {
						forced.Add(1)
					}
					for {
						h, old := group.Held(), peak.Load()
						if h <= old || peak.CompareAndSwap(old, h) {
							break
						}
					}
					sum += i * (step + 1)
					time.Sleep(100 * time.Microsecond)
				}
				out[i] = sum
				return growth.Shrink(6)
			}); err != nil {
				t.Fatal(err)
			}
		}
		if err := group.Wait(); err != nil {
			t.Fatal(err)
		}
		if forced.Load() != 0 {
			t.Fatalf("width %d: %d growths forced although a unit could always finish", n, forced.Load())
		}
		if peak.Load() > 10 {
			t.Fatalf("width %d: held %d above the capacity 10", n, peak.Load())
		}
		if group.Held() != 0 {
			t.Fatalf("width %d: %d still held after every unit returned", n, group.Held())
		}
		results[n] = out
	}
	if fmt.Sprint(results[1]) != fmt.Sprint(results[4]) {
		t.Fatalf("results differ: width 1 %v, width 4 %v", results[1], results[4])
	}
}

// When every running unit waits to grow, the later waiter holding growth yields it (ErrYield) and the first goes
// on within the capacity; when only the others' admission weights block the first, it is charged beyond the
// capacity (forced) instead of every unit waiting for ever.
func TestGroup_GrowWhenEveryRunningUnitWaits(t *testing.T) {
	for _, tc := range []struct {
		name           string
		weight, before int64 // each unit's admission weight; what each grows by before both ask for 4 more
		yield, forced  bool
	}{
		{name: "the later yields", weight: 1, before: 4, yield: true},     // 1+1+4+4 = 10, then 4 more each
		{name: "the first is forced", weight: 3, before: 0, forced: true}, // 3+3 = 6, then 5 more each
	} {
		group, err := NewGroup(context.Background(), Config{Width: width(2), Weight: 10})
		if err != nil {
			t.Fatal(err)
		}
		var forced, yields, peak atomic.Int64
		var both sync.WaitGroup
		both.Add(2)
		for i := range 2 {
			if err := group.Go(Unit{Index: i, Name: fmt.Sprintf("u%d", i), Weight: tc.weight}, func(ctx context.Context) error {
				growth := group.Growth()
				more := int64(4)
				if tc.before == 0 {
					more = 5
				}
				waited := false
			start:
				if tc.before > 0 {
					if _, err := growth.Grow(ctx, tc.before); err != nil {
						return err
					}
				}
				if !waited {
					waited = true
					both.Done()
					both.Wait() // both hold what they grew before either asks for more
				}
				f, err := growth.Grow(ctx, more)
				if errors.Is(err, ErrYield) {
					yields.Add(1)
					if err := growth.Shrink(growth.Held()); err != nil {
						return err
					}
					goto start
				}
				if err != nil {
					return err
				}
				if f {
					forced.Add(1)
				}
				if h := group.Held(); h > peak.Load() {
					peak.Store(h)
				}
				time.Sleep(time.Millisecond)
				return growth.Shrink(growth.Held())
			}); err != nil {
				t.Fatal(err)
			}
		}
		if err := group.Wait(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if (yields.Load() > 0) != tc.yield || (forced.Load() > 0) != tc.forced {
			t.Fatalf("%s: %d yields, %d forced", tc.name, yields.Load(), forced.Load())
		}
		if tc.yield && peak.Load() > 10 {
			t.Fatalf("%s: held %d above the capacity although the later unit yielded", tc.name, peak.Load())
		}
		if group.Held() != 0 {
			t.Fatalf("%s: %d still held", tc.name, group.Held())
		}
	}
}

// When no unit's growth fits the capacity at all, each unit grows more than once and every one ends: the unit
// already going on beyond the capacity (forced) goes on when it asks again, alone, and the others wait for it. The
// ledger once forced the first waiter instead and told the forced unit, asking again behind it, to yield: each unit
// in turn was forced, asked again, yielded and started over, and none ended (a fan-out of origins questions charged
// as they grow, on a budget below one question's charge).
func TestGroup_GrowBeyondTheCapacityEnds(t *testing.T) {
	for _, n := range []int{1, 2, 4} {
		group, err := NewGroup(context.Background(), Config{Width: width(n), Weight: 1})
		if err != nil {
			t.Fatal(err)
		}
		var forced, yields atomic.Int64
		results := make([]int64, 4*n)
		for i := range 4 * n {
			if err := group.Go(Unit{Index: i, Name: fmt.Sprintf("u%d", i)}, func(ctx context.Context) error {
				growth := group.Growth()
			start:
				for range 3 { // three growths, each past the capacity
					f, err := growth.Grow(ctx, 5)
					if errors.Is(err, ErrYield) {
						yields.Add(1)
						if h := growth.Held(); h > 0 {
							if err := growth.Shrink(h); err != nil {
								return err
							}
						}
						goto start
					}
					if err != nil {
						return err
					}
					if f {
						forced.Add(1)
					}
				}
				results[i] = growth.Held() // what the unit's work comes to, whatever ran beside it
				return growth.Shrink(growth.Held())
			}); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		done := make(chan error, 1)
		go func() { done <- group.Wait() }()
		select {
		case err := <-done:
			cancel()
			if err != nil {
				t.Fatalf("width %d: %v", n, err)
			}
		case <-ctx.Done():
			cancel()
			t.Fatalf("width %d: the units never ended (%d forced, %d yields)", n, forced.Load(), yields.Load())
		}
		for i, r := range results {
			if r != 15 {
				t.Fatalf("width %d: unit %d came to %d, want 15 as at width 1", n, i, r)
			}
		}
		if forced.Load() != int64(3*4*n) {
			t.Fatalf("width %d: %d growths forced, want every one (%d)", n, forced.Load(), 3*4*n)
		}
		if group.Held() != 0 {
			t.Fatalf("width %d: %d still held", n, group.Held())
		}
	}
}

// A unit going on beyond the capacity (forced twice: the second time as the waiter holding the most growth, behind
// the other) while another waits to grow: cancelling the fan-out ends both with ctx's error, and the forced unit's panic is the
// fan-out's error while the waiter returns instead of waiting for ever. Nothing stays held.
func TestGroup_ForcedGrowerCancellationAndPanic(t *testing.T) {
	for _, mode := range []string{"cancel", "panic"} {
		ctx, cancel := context.WithCancel(context.Background())
		group, err := NewGroup(ctx, Config{Width: width(2), Weight: 1})
		if err != nil {
			t.Fatal(err)
		}
		again := make(chan struct{})
		if err := group.Go(Unit{Index: 0, Name: "forced"}, func(ctx context.Context) error {
			growth := group.Growth()
			defer func() {
				if h := growth.Held(); h > 0 {
					if err := growth.Shrink(h); err != nil {
						t.Error(err)
					}
				}
			}()
			for range 2 {
				f, err := growth.Grow(ctx, 5)
				if err != nil {
					return err
				}
				if !f {
					t.Errorf("%s: a growth past the capacity not forced", mode)
				}
			}
			close(again)
			if mode == "panic" {
				time.Sleep(10 * time.Millisecond) // the waiter is waiting
				panic("boom")
			}
			<-ctx.Done()
			return ctx.Err()
		}); err != nil {
			t.Fatal(err)
		}
		waited := make(chan error, 1)
		if err := group.Go(Unit{Index: 1, Name: "waiter"}, func(ctx context.Context) error {
			growth := group.Growth()
			time.Sleep(10 * time.Millisecond) // the forced unit asks first
			_, err := growth.Grow(ctx, 5)
			if err == nil {
				err = growth.Shrink(5)
			}
			waited <- err
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if mode == "cancel" {
			<-again
			time.Sleep(10 * time.Millisecond)
			cancel()
		}
		err = group.Wait()
		switch mode {
		case "cancel":
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel: %v", err)
			}
		case "panic":
			if err == nil || !strings.Contains(err.Error(), "boom") {
				t.Fatalf("panic: %v", err)
			}
		}
		select {
		case werr := <-waited: // it grew once the forced unit ended, or the fan-out ended its wait
			if werr != nil && !errors.Is(werr, context.Canceled) {
				t.Fatalf("%s: the waiter: %v", mode, werr)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the waiter never returned", mode)
		}
		if group.Held() != 0 {
			t.Fatalf("%s: %d still held", mode, group.Held())
		}
		cancel()
	}
}

// A unit waiting to grow returns ctx's error when the fan-out is cancelled; a unit panicking while another waits to
// grow is the fan-out's error, and the waiter returns instead of waiting for ever. Nothing stays held.
func TestGroup_GrowCancellationAndPanic(t *testing.T) {
	for _, mode := range []string{"cancel", "panic"} {
		ctx, cancel := context.WithCancel(context.Background())
		group, err := NewGroup(ctx, Config{Width: width(2), Weight: 10})
		if err != nil {
			t.Fatal(err)
		}
		holding := make(chan struct{})
		if err := group.Go(Unit{Index: 0, Name: "holder", Weight: 1}, func(ctx context.Context) error {
			growth := group.Growth()
			if _, err := growth.Grow(ctx, 8); err != nil {
				return err
			}
			defer func() {
				if err := growth.Shrink(8); err != nil {
					t.Error(err)
				}
			}()
			close(holding)
			if mode == "panic" {
				time.Sleep(10 * time.Millisecond) // let the other unit start waiting
				panic("boom")
			}
			<-ctx.Done()
			return ctx.Err()
		}); err != nil {
			t.Fatal(err)
		}
		<-holding
		waited := make(chan error, 1)
		if err := group.Go(Unit{Index: 1, Name: "grower", Weight: 1}, func(ctx context.Context) error {
			growth := group.Growth()
			_, err := growth.Grow(ctx, 5) // 1+8+1+5 > 10, and the holder is not waiting: wait
			waited <- err
			if err == nil {
				return growth.Shrink(5)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if mode == "cancel" {
			time.Sleep(10 * time.Millisecond)
			cancel()
		}
		werr := group.Wait()
		if werr == nil {
			t.Fatalf("%s: Wait returned no error", mode)
		}
		err = <-waited
		var p *UnitPanic
		switch mode {
		case "cancel":
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel: the waiting grower returned %v", err)
			}
		case "panic":
			if !errors.As(werr, &p) {
				t.Fatalf("panic: Wait returned %v, not the unit's panic", werr)
			}
		}
		if group.Held() != 0 {
			t.Fatalf("%s: %d still held", mode, group.Held())
		}
		cancel()
	}
}

func TestGroup_UnitAboveWholeWeightIsRefused(t *testing.T) {
	group, err := NewGroup(context.Background(), Config{Width: width(2), Weight: 5})
	if err != nil {
		t.Fatal(err)
	}
	if err := group.Go(Unit{Index: 0, Name: "huge", Weight: 6}, func(context.Context) error { return nil }); err == nil {
		t.Fatal("a unit above the whole capacity was admitted")
	}
	if err := group.Wait(); err == nil {
		t.Fatal("Wait hid the refused unit")
	}
}

func TestResources_BoundEveryFanOutInTheProcess(t *testing.T) {
	cpu, err := NewResource(CPU, 3, "test cpu")
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := WithResources(context.Background(), cpu)
	if err != nil {
		t.Fatal(err)
	}
	var running, peak atomic.Int64
	work := func(context.Context, int, int) (int, error) {
		now := running.Add(1)
		for {
			old := peak.Load()
			if now <= old || peak.CompareAndSwap(old, now) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		running.Add(-1)
		return 0, nil
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := Run(ctx, Config{Width: width(8), Holds: []Kind{CPU}}, make([]int, 30), unitName, work); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if peak.Load() > 3 {
		t.Fatalf("peak %d CPU units across fan-outs exceeds the process pool of 3", peak.Load())
	}
}

func TestResources_NestedFanOutInheritsItsParentsToken(t *testing.T) {
	llm, err := NewResource(LLMRun, 1, "test llm")
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := WithResources(context.Background(), llm)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := Run(ctx, Config{Width: width(1), Holds: []Kind{LLMRun}}, []int{0}, unitName, func(ctx context.Context, _ int, _ int) (int, error) {
			_, _, err := Run(ctx, Config{Width: width(2), Holds: []Kind{LLMRun}}, []int{0, 1}, unitName, func(context.Context, int, int) (int, error) { return 0, nil })
			return 0, err
		})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nested fan-out waited for the token its parent unit holds")
	}
}

func TestResources_AcquiringAgainstTheOrderIsRefused(t *testing.T) {
	_, _, err := Run(context.Background(), Config{Width: width(1), Holds: []Kind{Connection}}, []int{0}, unitName, func(ctx context.Context, _ int, _ int) (int, error) {
		_, _, err := Run(ctx, Config{Width: width(1), Holds: []Kind{LLMRun}}, []int{0}, unitName, func(context.Context, int, int) (int, error) { return 0, nil })
		return 0, err
	})
	if err == nil {
		t.Fatal("a unit holding a connection acquired an LLM run")
	}
}

func TestOrdered_CommitsInIndexOrderWithABoundedWindow(t *testing.T) {
	var committed []int
	var maxPending atomic.Int64
	var outstanding atomic.Int64
	ordered, err := NewOrdered(context.Background(), Config{Width: width(3)}, 10, func(index int, value int) error {
		outstanding.Add(-1)
		committed = append(committed, value)
		if index != value {
			return fmt.Errorf("index %d carries %d", index, value)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 10; i < 60; i++ {
		if now := outstanding.Add(1); now > maxPending.Load() {
			maxPending.Store(now)
		}
		if err := ordered.Go(Unit{Index: i, Name: fmt.Sprintf("u%d", i)}, func(context.Context) (int, error) {
			if i%7 == 0 {
				time.Sleep(3 * time.Millisecond)
			}
			return i, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := ordered.Wait(); err != nil {
		t.Fatal(err)
	}
	for i, value := range committed {
		if value != i+10 {
			t.Fatalf("commit %d is %d", i, value)
		}
	}
	if maxPending.Load() > 4 {
		t.Fatalf("%d results outstanding at once with a window of 3", maxPending.Load())
	}
}

// weightWindow is an ordered fan-out of width n whose reorder window is a
// capacity of 100, every unit weighing 10: ten units between submission and
// commit, whatever the width.
func weightWindow(ctx context.Context, n int, commit func(int, int) error) (*Ordered[int], error) {
	return NewOrdered(ctx, Config{Width: width(n), Weight: 100, WeightWindow: true}, 0, commit)
}

func TestOrdered_WeightWindowKeepsTheWidthBusyBehindASlowHead(t *testing.T) {
	// The head unit finishes only after eight later units have: a count window
	// of the width (4) admits three units behind it, so it would never finish.
	var finished atomic.Int64
	enough := make(chan struct{})
	var committed []int
	var held, peak atomic.Int64
	ordered, err := weightWindow(context.Background(), 4, func(index int, value int) error {
		held.Add(-10)
		committed = append(committed, value)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		if now := held.Add(10); now > peak.Load() {
			peak.Store(now)
		}
		if err := ordered.Go(Unit{Index: i, Name: fmt.Sprintf("u%d", i), Weight: 10}, func(context.Context) (int, error) {
			if i == 0 {
				select {
				case <-enough:
				case <-time.After(5 * time.Second):
					return 0, errors.New("the units behind the head did not run while it did")
				}
				return i, nil
			}
			if finished.Add(1) == 8 {
				close(enough)
			}
			return i, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := ordered.Wait(); err != nil {
		t.Fatal(err)
	}
	for i, value := range committed {
		if value != i {
			t.Fatalf("commit %d is %d", i, value)
		}
	}
	if len(committed) != 40 {
		t.Fatalf("%d commits of 40", len(committed))
	}
	if peak.Load() > 100+10 { // the submitter counts a unit before Go admits it
		t.Fatalf("%d weight outstanding at once with a capacity of 100", peak.Load())
	}
}

func TestOrdered_WeightWindowCommitsTheSameAtEveryWidth(t *testing.T) {
	run := func(n int) []int {
		var out []int
		ordered, err := weightWindow(context.Background(), n, func(index int, value int) error {
			out = append(out, index*1000+value)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for i := range 200 {
			if err := ordered.Go(Unit{Index: i, Name: "u", Weight: 10}, func(context.Context) (int, error) {
				time.Sleep(time.Duration(rand.IntN(200)) * time.Microsecond)
				return i * i, nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		if err := ordered.Wait(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	serial := fmt.Sprint(run(1))
	for _, n := range []int{2, 8, 64} {
		if got := fmt.Sprint(run(n)); got != serial {
			t.Fatalf("width %d commits differ from width 1", n)
		}
	}
}

func TestOrdered_WeightWindowCancellationReturnsAndLeaksNothing(t *testing.T) {
	baseline := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	ordered, err := weightWindow(ctx, 8, func(int, int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(20*time.Millisecond, cancel)
	for i := range 1000 {
		if err := ordered.Go(Unit{Index: i, Name: "u", Weight: 10}, func(ctx context.Context) (int, error) {
			if i == 0 {
				<-ctx.Done() // the head holds every later commit back until the cancel
				return 0, ctx.Err()
			}
			return i, nil
		}); err != nil {
			break
		}
	}
	if err := ordered.Wait(); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baseline && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > baseline {
		t.Fatalf("%d goroutines remain over the %d baseline", n-baseline, baseline)
	}
}

func TestOrdered_WeightWindowPanicIsTheUnitsError(t *testing.T) {
	ordered, err := weightWindow(context.Background(), 4, func(int, int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		if err := ordered.Go(Unit{Index: i, Name: fmt.Sprintf("u%d", i), Weight: 10}, func(context.Context) (int, error) {
			if i == 2 {
				panic("bad node")
			}
			return i, nil
		}); err != nil {
			break
		}
	}
	var panicked *UnitPanic
	if err := ordered.Wait(); !errors.As(err, &panicked) || panicked.Unit != "u2" {
		t.Fatalf("error = %v, want unit u2's recovered panic", err)
	}
}

func TestOrdered_WeightWindowRefusesAWeightlessUnit(t *testing.T) {
	if _, err := NewOrdered(context.Background(), Config{Width: width(2), WeightWindow: true}, 0, func(int, int) error { return nil }); err == nil {
		t.Fatal("a weight window with no capacity was opened")
	}
	ordered, err := weightWindow(context.Background(), 2, func(int, int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := ordered.Go(Unit{Index: 0, Name: "light"}, func(context.Context) (int, error) { return 0, nil }); err == nil {
		t.Fatal("a unit of no weight was admitted to a weight window")
	}
	if err := ordered.Wait(); err == nil {
		t.Fatal("Wait hid the refused unit")
	}
}

func TestOrdered_ReversedCommitIsDetected(t *testing.T) {
	// The control for the identical-output tests: a consumer that depends on
	// order sees every index in sequence, so committing out of order is visible.
	var last = -1
	ordered, err := NewOrdered(context.Background(), Config{Width: width(8)}, 0, func(index int, _ struct{}) error {
		if index != last+1 {
			return fmt.Errorf("index %d after %d", index, last)
		}
		last = index
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 100 {
		if err := ordered.Go(Unit{Index: i, Name: "u"}, func(context.Context) (struct{}, error) {
			time.Sleep(time.Duration(rand.IntN(100)) * time.Microsecond)
			return struct{}{}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := ordered.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := ordered.Go(Unit{Index: 0, Name: "late"}, func(context.Context) (struct{}, error) { return struct{}{}, nil }); err == nil {
		t.Fatal("an out-of-sequence unit was accepted")
	}
}

func TestOrdered_SkipsIrreducibleUnits(t *testing.T) {
	skip := errors.New("skip")
	var committed []int
	ordered, err := NewOrdered(context.Background(), Config{Width: width(4), Irreducible: func(err error) bool { return errors.Is(err, skip) }}, 0,
		func(index int, _ int) error { committed = append(committed, index); return nil })
	if err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		if err := ordered.Go(Unit{Index: i, Name: "u"}, func(context.Context) (int, error) {
			if i == 2 {
				return 0, skip
			}
			return i, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := ordered.Wait(); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(committed) != "[0 1 3 4 5]" || len(ordered.Unresolved()) != 1 {
		t.Fatalf("committed %v, unresolved %v", committed, ordered.Unresolved())
	}
}

func TestTask_PanicIsReturnedAndStopWaits(t *testing.T) {
	task := Start(context.Background(), "watch", func(context.Context) error { panic("broken watcher") })
	var panicked *UnitPanic
	if err := task.Wait(); !errors.As(err, &panicked) {
		t.Fatalf("Wait = %v, want the recovered panic", err)
	}
	var ticks atomic.Int64
	ticker := Every(context.Background(), "tick", time.Millisecond, func(context.Context) { ticks.Add(1) })
	time.Sleep(10 * time.Millisecond)
	if err := ticker.Stop(); err != nil {
		t.Fatal(err)
	}
	after := ticks.Load()
	time.Sleep(5 * time.Millisecond)
	if ticks.Load() != after || after == 0 {
		t.Fatalf("ticks %d then %d: the ticker did not run or did not stop", after, ticks.Load())
	}
}

// Stop returns no error only for a cancellation it caused: the parent's cancel, or a cancellation the
// function met on its own before Stop, is returned as Wait returns it.
func TestTask_StopReturnsOnlyItsOwnCancelAsNil(t *testing.T) {
	waitCtx := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	t.Run("stopped by Stop", func(t *testing.T) {
		task := Start(context.Background(), "stopped", waitCtx)
		if err := task.Stop(); err != nil {
			t.Fatalf("Stop = %v, want nil", err)
		}
	})
	t.Run("parent cancelled first", func(t *testing.T) {
		parent, cancel := context.WithCancel(context.Background())
		task := Start(parent, "parent", waitCtx)
		cancel()
		<-task.Done()
		if err := task.Stop(); !errors.Is(err, context.Canceled) {
			t.Fatalf("Stop = %v, want context.Canceled", err)
		}
		if err := task.Wait(); !errors.Is(err, context.Canceled) {
			t.Fatalf("Wait = %v, want context.Canceled", err)
		}
	})
	t.Run("its own cancellation before Stop", func(t *testing.T) {
		inner := fmt.Errorf("an inner request: %w", context.Canceled)
		task := Start(context.Background(), "own", func(context.Context) error { return inner })
		<-task.Done()
		if err := task.Stop(); !errors.Is(err, inner) {
			t.Fatalf("Stop = %v, want the function's own error", err)
		}
	})
}

// TestGrowOrSplit_neverForcesASplittableUnit: units that can split their work grow with GrowOrSplit. Where Grow
// would force one beyond the capacity it gets ErrOverBudget, and where it would tell it to yield ErrYield; either way it
// closes the part of its work it holds (giving back its growth) and goes on with the rest: the ledger never holds more than its capacity, and each unit's result is the one
// it gives at width 1.
func TestGrowOrSplit_neverForcesASplittableUnit(t *testing.T) {
	results := map[int][]int{}
	splits := map[int]int64{}
	for _, n := range []int{1, 4} {
		group, err := NewGroup(context.Background(), Config{Width: width(n), Weight: 10})
		if err != nil {
			t.Fatal(err)
		}
		var peak, split atomic.Int64
		out := make([]int, 12)
		for i := range 12 {
			if err := group.Go(Unit{Index: i, Name: fmt.Sprintf("u%d", i), Weight: 1}, func(ctx context.Context) error {
				growth := group.Growth()
				sum, part := 0, 0
				for item := 0; item < 6; item++ { // each item held (3) until the unit's part closes
					err := growth.GrowOrSplit(ctx, 3)
					// past the capacity, or told to yield to an earlier waiter: a unit that can split closes its part
					if errors.Is(err, ErrOverBudget) || errors.Is(err, ErrYield) {
						split.Add(1)
						if h := growth.Held(); h > 0 { // close the part: its items are done, what they held returned
							sum += part
							part = 0
							if err := growth.Shrink(h); err != nil {
								return err
							}
						}
						item-- // the item goes into the next part
						continue
					}
					if err != nil {
						return err
					}
					for {
						h, old := group.Held(), peak.Load()
						if h <= old || peak.CompareAndSwap(old, h) {
							break
						}
					}
					part += i*10 + item
					time.Sleep(50 * time.Microsecond)
				}
				out[i] = sum + part
				if h := growth.Held(); h > 0 {
					return growth.Shrink(h)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		done := make(chan error, 1)
		go func() { done <- group.Wait() }()
		select {
		case err := <-done:
			cancel()
			if err != nil {
				t.Fatalf("width %d: %v", n, err)
			}
		case <-ctx.Done():
			cancel()
			t.Fatalf("width %d: the units never ended (%d splits)", n, split.Load())
		}
		if peak.Load() > 10 {
			t.Fatalf("width %d: held %d above the capacity 10", n, peak.Load())
		}
		if group.Held() != 0 {
			t.Fatalf("width %d: %d still held", n, group.Held())
		}
		results[n], splits[n] = out, split.Load()
	}
	if fmt.Sprint(results[1]) != fmt.Sprint(results[4]) {
		t.Fatalf("results differ: width 1 %v, width 4 %v", results[1], results[4])
	}
	if splits[1] == 0 {
		t.Fatal("width 1: a unit growing past the capacity alone split no part")
	}
}

// A GrowOrSplit waiter ends with ctx's error when the fan-out is cancelled, and a splitting unit's panic is the
// fan-out's error; nothing stays held.
func TestGrowOrSplit_cancellationAndPanic(t *testing.T) {
	for _, mode := range []string{"cancel", "panic"} {
		ctx, cancel := context.WithCancel(context.Background())
		group, err := NewGroup(ctx, Config{Width: width(2), Weight: 10})
		if err != nil {
			t.Fatal(err)
		}
		holding := make(chan struct{})
		if err := group.Go(Unit{Index: 0, Name: "holder", Weight: 1}, func(ctx context.Context) error {
			growth := group.Growth()
			if err := growth.GrowOrSplit(ctx, 8); err != nil {
				return err
			}
			close(holding)
			if mode == "panic" {
				panic("a broken splitting unit")
			}
			<-ctx.Done()
			if err := growth.Shrink(8); err != nil {
				return err
			}
			return ctx.Err()
		}); err != nil {
			t.Fatal(err)
		}
		if err := group.Go(Unit{Index: 1, Name: "waiter", Weight: 1}, func(ctx context.Context) error {
			<-holding
			growth := group.Growth()
			return growth.GrowOrSplit(ctx, 5) // does not fit beside the holder: waits until the fan-out ends
		}); err != nil {
			t.Fatal(err)
		}
		if mode == "cancel" {
			<-holding
			cancel()
		}
		err = group.Wait()
		cancel()
		if err == nil {
			t.Fatalf("%s: the fan-out ended with no error", mode)
		}
		if mode == "panic" && !strings.Contains(err.Error(), "a broken splitting unit") {
			t.Fatalf("panic: the fan-out's error is %v", err)
		}
		if mode == "cancel" && !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: the fan-out's error is %v", err)
		}
	}
}
