package tlc

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// processorTime is what process pid, with all its threads, has taken so far.
func processorTime(ctx context.Context, pid int) (time.Duration, error) {
	said, err := exec.CommandContext(ctx, "/bin/ps", "-o", "cputime=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, err
	}
	// [hours:]minutes:seconds.hundredths
	var seconds float64
	for _, part := range strings.Split(strings.TrimSpace(string(said)), ":") {
		n, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0, fmt.Errorf("ps said %q: %w", said, err)
		}
		seconds = seconds*60 + n
	}
	return time.Duration(seconds * float64(time.Second)), nil
}
