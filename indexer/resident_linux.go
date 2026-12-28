package indexer

import (
	"bufio"
	"bytes"
	"os"
	"strconv"
	"strings"
)

// peakRSS reads the process's peak resident set (VmHWM) from /proc; 0 when unavailable.
func peakRSS() int64 { return procStatus("VmHWM:") }

// rss reads the process's resident set (VmRSS) from /proc; 0 when unavailable.
func rss() int64 { return procStatus("VmRSS:") }

// procStatus is the bytes of a kB field of /proc/self/status; 0 when unavailable.
func procStatus(field string) int64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), field); ok {
			kb, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "kB")), 10, 64)
			if err == nil {
				return kb << 10
			}
		}
	}
	return 0
}
