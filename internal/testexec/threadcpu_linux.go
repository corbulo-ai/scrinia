package testexec

import (
	"syscall"
	"time"
)

// ThreadCPU is the CPU time the calling thread has taken.
func ThreadCPU() (time.Duration, error) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(1, &ru); err != nil { // RUSAGE_THREAD
		return 0, err
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano()), nil
}
