package store

import "math"

// mapBudget is how many blobs the process may hold mapped at once: any number. macOS sets no limit on a process's
// memory mappings (it has no counterpart of Linux's vm.max_map_count), so no blob is read onto the heap for want of one.
var mapBudget = func() (int64, error) { return math.MaxInt64, nil }
