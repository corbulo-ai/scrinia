package tlc

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// A run of TLC is limited by the processor time it takes: on a busy machine the clock goes on while the run stands still, and how busy
// the machine is says nothing of the question. The clock is the last stop, for a run that gets no processor or waits for ever.

// clocks is how many times its processor time a run may take by the clock.
const clocks = 5

var (
	errProcessor = errors.New("the processor time of the question is used up")
	errClock     = errors.New("the time by the clock of the question is used up")
)

// run starts the program that made gives, and ends it at the first of the two limits. tooLate says which one ended it, "" none. A run
// that the clock ended did not get the processor time it may take: it is made once more.
func (e Engine) run(ctx context.Context, made func(context.Context) *exec.Cmd) (tooLate string, err error) {
	for range 2 {
		bounded, end := context.WithCancelCause(ctx)
		cmd := made(bounded)
		if err = cmd.Start(); err != nil {
			end(nil)
			return "", err
		}
		watched := make(chan struct{})
		go func() {
			defer close(watched)
			e.watch(bounded, cmd.Process.Pid, end)
		}()
		err = cmd.Wait()
		end(nil)
		<-watched
		switch cause := context.Cause(bounded); {
		case ctx.Err() != nil:
			return "", ctx.Err()
		case err != nil && errors.Is(cause, errProcessor):
			return "no answer in " + e.Time.String() + " of processor time", err
		case err != nil && errors.Is(cause, errClock):
			took := cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
			tooLate = fmt.Sprintf("no answer in %v by the clock, twice: it got %v of the %v of processor time that it may take", clocks*e.Time, took.Round(10*time.Millisecond), e.Time)
		default:
			return "", err
		}
	}
	return tooLate, err
}

// watch ends the run of process pid at the first limit it comes to. It returns when the run has ended.
func (e Engine) watch(run context.Context, pid int, end context.CancelCauseFunc) {
	clock := time.NewTimer(clocks * e.Time)
	defer clock.Stop()
	look := time.NewTicker(min(max(e.Time/100, 10*time.Millisecond), time.Second))
	defer look.Stop()
	for {
		select {
		case <-run.Done():
			return
		case <-clock.C:
			end(errClock)
			return
		case <-look.C:
			if took, err := processorTime(run, pid); err == nil && took >= e.Time { // it cannot be read of a process that has just ended
				end(errProcessor)
				return
			}
		}
	}
}
