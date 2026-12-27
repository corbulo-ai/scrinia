package capacity

import (
	"bytes"
	"context"
	"io"
	"runtime"
	"runtime/pprof"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// rusageThread is Linux's RUSAGE_THREAD: the calling thread's own CPU time.
const rusageThread = 1

// burnCPU takes cpu of the calling goroutine's CPU time, on a thread of its own (its CPU read exactly, not sampled).
func burnCPU(t *testing.T, cpu time.Duration) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	threadCPU := func() (time.Duration, bool) {
		var ru syscall.Rusage
		if err := syscall.Getrusage(rusageThread, &ru); err != nil {
			t.Errorf("reading the thread's CPU: %v", err)
			return 0, false
		}
		return time.Duration(ru.Utime.Nano() + ru.Stime.Nano()), true
	}
	start, ok := threadCPU()
	x := uint64(1)
	for ok {
		now, read := threadCPU()
		if !read || now-start >= cpu {
			break
		}
		for range 10000 {
			x = x*6364136223846793005 + 1442695040888963407
		}
	}
	sink.Add(x)
}

var sink atomic.Uint64

// burnUnder burns cpu on a goroutine started under labels key=value and by=name (the goroutine it starts inherits
// them, as a unit's fan-out does).
func burnUnder(t *testing.T, key, value, by, name string, cpu time.Duration) {
	t.Helper()
	pprof.Do(context.Background(), pprof.Labels(key, value, by, name), func(context.Context) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			burnCPU(t, cpu)
		}()
		<-done
	})
}

// TestCPUAccount_chargesEachLabelTheCPUItsGoroutinesTook: two units burning 400 ms and 100 ms of CPU at once, each on
// a goroutine its labelled goroutine started, are each charged their own CPU to the profile's 10 ms samples, a unit
// of another account none of it, and the process's CPU over the account holds both.
func TestCPUAccount_chargesEachLabelTheCPUItsGoroutinesTook(t *testing.T) {
	a := OpenCPU("run", "1", "unit")
	other := OpenCPU("run", "2", "unit")
	var wg sync.WaitGroup
	for name, cpu := range map[string]time.Duration{"heavy": 400 * time.Millisecond, "light": 100 * time.Millisecond} {
		wg.Go(func() { burnUnder(t, "run", "1", "unit", name, cpu) })
	}
	wg.Wait()
	m := a.Close()
	o := other.Close()

	require.Empty(t, m.Gaps)
	require.InDelta(t, 400, m.By["heavy"].Milliseconds(), 150, "heavy: %v", m.By)
	require.InDelta(t, 100, m.By["light"].Milliseconds(), 70, "light: %v", m.By)
	require.GreaterOrEqual(t, m.Process, m.By["heavy"]+m.By["light"]-20*time.Millisecond, "the process's CPU holds the units'")
	require.Empty(t, o.By, "no goroutine ran under the other account's label")
}

// TestLendCPUProfile_theBorrowersSamplesAreTheAccounts: an operator's profile lent the process's profile writes the
// profile it asked for (a readable one, the units' labels in it), and an account open across the lend is charged the
// CPU sampled before, during and after it, with no gap.
func TestLendCPUProfile_theBorrowersSamplesAreTheAccounts(t *testing.T) {
	a := OpenCPU("run", "lend", "unit")
	burnUnder(t, "run", "lend", "unit", "before", 100*time.Millisecond)
	var operator bytes.Buffer
	LendCPUProfile(func(tee func(io.Writer) io.Writer) {
		require.NoError(t, pprof.StartCPUProfile(tee(&operator)))
		burnUnder(t, "run", "lend", "unit", "during", 200*time.Millisecond)
		pprof.StopCPUProfile()
	})
	burnUnder(t, "run", "lend", "unit", "after", 100*time.Millisecond)
	m := a.Close()

	require.Empty(t, m.Gaps)
	require.InDelta(t, 100, m.By["before"].Milliseconds(), 70, "%v", m.By)
	require.InDelta(t, 200, m.By["during"].Milliseconds(), 100, "%v", m.By)
	require.InDelta(t, 100, m.By["after"].Milliseconds(), 70, "%v", m.By)
	samples, err := readCPUProfile(operator.Bytes())
	require.NoError(t, err, "the operator's profile is a profile")
	var during time.Duration
	for _, s := range samples {
		if s.labels["unit"] == "during" {
			during += s.cpu
		}
	}
	require.Equal(t, m.By["during"], during, "the operator's profile holds the samples the account was charged")
}

// TestCPUAccount_aProfileThatDidNotRunIsAGap: an account open while another holds the process's profile (not lent)
// was not sampled, and says why; so does one closed during a lend, whose samples since are the borrower's.
func TestCPUAccount_aProfileThatDidNotRunIsAGap(t *testing.T) {
	var held bytes.Buffer
	require.NoError(t, pprof.StartCPUProfile(&held))
	a := OpenCPU("run", "unsampled", "unit")
	pprof.StopCPUProfile()
	m := a.Close()
	require.Len(t, m.Gaps, 1)
	require.Contains(t, m.Gaps[0], "the CPU profile did not start")

	var closed CPUMeasure
	LendCPUProfile(func(tee func(io.Writer) io.Writer) {
		require.NoError(t, pprof.StartCPUProfile(tee(io.Discard)))
		closed = OpenCPU("run", "in-lend", "unit").Close()
		pprof.StopCPUProfile()
	})
	require.Len(t, closed.Gaps, 1)
	require.Contains(t, closed.Gaps[0], "lent to an operator's profile")
}

// TestReadCPUProfile_refusesWhatIsNoProfile: bytes that are no gzipped profile are refused, not read as no samples.
func TestReadCPUProfile_refusesWhatIsNoProfile(t *testing.T) {
	_, err := readCPUProfile(nil)
	require.Error(t, err)
	_, err = readCPUProfile([]byte("not a profile"))
	require.Error(t, err)
}
