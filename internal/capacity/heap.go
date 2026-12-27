package capacity

import (
	"fmt"
	"sync/atomic"
)

// Heap-read store blobs. A store blob is mapped (file-backed: the kernel drops its pages under pressure, and nothing
// charges it), except past the process's mapping budget (the kernel's limit on a process's mappings): those are read
// onto the heap and held there while their generation is open, memory of the claim like any other heap bytes.
// MCPJam inspector's 152,596 blobs put several GiB on the heap no unit's cost stated (rss 24.0 GB under a 24 GB cap,
// a 20 GiB claim). The store holds them here (HoldHeap) and releases them when the blob is closed; the shared
// admission takes what is held off every budget it hands out: a fan-out started while they are held admits its units
// against what is left of its step's budget (config: units wait), and a holding placed while they are held spills
// its arrays sooner (Claim.Place: the holding splits).

var heapHeld, heapPeak atomic.Int64

// HoldHeap charges n bytes of store blobs read onto the heap; ReleaseHeap ends the charge.
func HoldHeap(n int64) error {
	if n <= 0 {
		return fmt.Errorf("capacity: holding %d heap bytes of store blobs", n)
	}
	h := heapHeld.Add(n)
	for {
		p := heapPeak.Load()
		if h <= p || heapPeak.CompareAndSwap(p, h) {
			return nil
		}
	}
}

// ReleaseHeap ends a charge HoldHeap made; releasing more than is held is a defect of the caller.
func ReleaseHeap(n int64) error {
	if h := heapHeld.Add(-n); n <= 0 || h < 0 {
		heapHeld.Add(n)
		return fmt.Errorf("capacity: releasing %d heap bytes of store blobs, %d held", n, h+n)
	}
	return nil
}

// HeapHeld is the bytes of store blobs held on the heap now.
func HeapHeld() int64 { return heapHeld.Load() }

// HeapHeldPeak is the most bytes of store blobs held on the heap at once in this process.
func HeapHeldPeak() int64 { return heapPeak.Load() }

// leftOf is what a budget leaves beside the store blobs held on the heap: at least one byte, so a fan-out admitting
// against it still runs (every unit then costs more than it and runs alone).
func leftOf(budget int64) int64 {
	return max(budget-HeapHeld(), 1)
}
