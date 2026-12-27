package testexec

import (
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// growthRounds is the number of rounds ThreadCPUGrowth measures both ops in: its median is the fifth ratio, so four
// rounds a contention burst stretches on either side leave it unmoved.
const growthRounds = 9

// ThreadCPUGrowth is how many times the CPU time of one call of small a call of large takes: the median over
// growthRounds rounds of the ratio of the two, measured back to back in each round on the calling goroutine's own
// thread (cpuPerOp over 30 ms each). CPU time counts the work an op does and none of the waits for a core: under a
// gate's load (~140 on 64 cores) wall time grew by those waits, identities 10.8x for 4x the values against 4.0x alone,
// the bounds index reads 22.8x to 76.7x for 16x the reads over the stored gates. An op whose data outgrows the core's
// caches still pays for its cache misses in CPU time, and a loaded box (other processes on the core between its
// slices, memory traffic beside it) raises that price while the load lasts: one CPU reading of each size taken one
// after the other (200 ms each), the bounds index reads spread 14.9x to 56.5x over 50 runs under 128 bursty CPU loops
// and 24 memory-streaming ones. Back to back, both sizes see the same load, and the median leaves out the rounds a
// burst split: 23.9x to 38.3x over 50 runs under the same load.
func ThreadCPUGrowth(t testing.TB, small, large func()) float64 {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ratios := make([]float64, growthRounds)
	for i := range ratios {
		s := cpuPerOp(t, small, 30*time.Millisecond)
		l := cpuPerOp(t, large, 30*time.Millisecond)
		ratios[i] = float64(l) / float64(s)
	}
	slices.Sort(ratios)
	t.Logf("CPU growth per round, sorted: %.1f", ratios)
	return ratios[growthRounds/2]
}

// cpuPerOp is the thread CPU time of one call of op, averaged over calls until they have taken d, after one call
// that warms the heap and caches (as testing.Benchmark's first round does). The caller holds its OS thread.
func cpuPerOp(t testing.TB, op func(), d time.Duration) time.Duration {
	t.Helper()
	threadCPU := func() time.Duration {
		var ru syscall.Rusage
		require.NoError(t, syscall.Getrusage(1, &ru)) // RUSAGE_THREAD
		return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
	}
	op()
	start, calls := threadCPU(), 0
	for calls == 0 || threadCPU()-start < d {
		op()
		calls++
	}
	return (threadCPU() - start) / time.Duration(calls)
}
