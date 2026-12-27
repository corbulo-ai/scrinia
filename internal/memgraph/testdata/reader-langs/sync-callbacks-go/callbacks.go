package synccb

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// library callbacks and their timing: Once.Do runs f at most once before it returns (Maybe), sort.Slice runs less
// for each comparison (Each), WaitGroup.Go runs f on a new goroutine (Later), time.AfterFunc runs f once the
// duration has elapsed, on its own goroutine (Later)
var (
	gmu   sync.Mutex
	once  sync.Once
	total int
	hits  int64
)

// a callback run before the call returns, while the caller holds a package variable's lock: the callback holds it
func Setup() {
	gmu.Lock()
	once.Do(func() {
		total = 1
	})
	gmu.Unlock()
}

// a callback run on a new goroutine while the caller holds a package variable's lock: the callback holds nothing
func Later() {
	var wg sync.WaitGroup
	gmu.Lock()
	wg.Go(func() {
		total = 2
	})
	gmu.Unlock()
	wg.Wait()
}

// a callback run for each comparison while the caller holds its receiver's lock: a parameter's lock does not carry
// into the callback (the library binds its parameters), so it holds nothing
type S struct {
	mu sync.Mutex
	xs []int
}

func (s *S) Sort() {
	s.mu.Lock()
	sort.Slice(s.xs, func(i, j int) bool {
		return s.xs[i] < s.xs[j]
	})
	s.mu.Unlock()
}

// order through a spawning library call and its join: what the caller writes before wg.Go is written before the
// callback reads it; what the callback writes is written before the caller reads it after wg.Wait, and not before a
// read between the two
func Order() (int, int) {
	var wg sync.WaitGroup
	in, out := 1, 0
	wg.Go(func() {
		out = in
	})
	early := out
	wg.Wait()
	return early, out
}

// blocking operations: a lock taken (not tried), a wait, a sleep, a channel operation with no default arm; an
// atomic add, a release and a try do not wait
func Blocks(ch chan int) bool {
	var wg sync.WaitGroup
	gmu.Lock()
	gmu.Unlock()
	ok := gmu.TryLock()
	wg.Wait()
	time.Sleep(time.Millisecond)
	atomic.AddInt64(&hits, 1)
	ch <- 1
	select {
	case v := <-ch:
		return v > 0
	default:
	}
	time.AfterFunc(time.Second, func() {
		hits = 0
	})
	return ok
}
