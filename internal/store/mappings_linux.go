package store

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

// mapBudget is how many blobs the process may hold mapped at once: three quarters of the kernel's limit on a
// process's memory mappings (vm.max_map_count, 65,530 by default), leaving the rest to the Go heap, the parsers' C
// heap, thread stacks and the spill files. Each mapped blob is one mapping, held while its generation is open: a
// call layer over MCPJam inspector's 152,596 blobs passed the limit at 3.3 GB RSS ("mapping blob …: cannot
// allocate memory"), and Web3Bugs's held generation left the Go heap no mapping to grow into ("runtime: out of
// memory" at 8.3 GB of a 24 GB cap). Blobs past the budget are read onto the heap.
var mapBudget = sync.OnceValues(func() (int64, error) {
	b, err := os.ReadFile("/proc/sys/vm/max_map_count")
	if err != nil {
		return 0, fmt.Errorf("reading the process's mapping limit: %w", err)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("the process's mapping limit %q is no positive count", strings.TrimSpace(string(b)))
	}
	return n / 4 * 3, nil
})
