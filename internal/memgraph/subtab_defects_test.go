package memgraph

import (
	"runtime"
	"testing"
)

// defectChainBytes is the bytes a tabulation of n facts in a chain allocates answering its first fact, every fourth
// fact meeting an index-defect break of its own: each fact reaches every defect after it.
func defectChainBytes(t *testing.T, n int) float64 {
	t.Helper()
	lg, err := newSubLog(&Desc{Name: "defect chain"}, tabSub)
	if err != nil {
		t.Fatal(err)
	}
	lg.facts = make([]subFact, n)
	for i := range n {
		if i+1 < n {
			lg.facts[i].out = []uint32{uint32(i + 1)}
		}
		if i%4 == 0 {
			lg.facts[i].defects = []uint32{lg.defect(ResBreak{At: uint32(i), Kind: "no_stored_hop"})}
		}
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	a := lg.answer(0)
	runtime.ReadMemStats(&after)
	if !a.reachesDefect() {
		t.Fatalf("the chain's first fact reaches no defect")
	}
	return float64(after.TotalAlloc-before.TotalAlloc) / float64(n)
}

// TestSubTabDefectsFlatInReachableDefects: the defects a tabulation's answers reach are not copied into each answer.
// Copied, a chain whose facts each reach every defect after them allocates per fact in proportion to the chain: the
// sub-query tabulations of a generation with many index-defect breaks (grafana's reach and wiring runs) went from
// minutes to hours.
func TestSubTabDefectsFlatInReachableDefects(t *testing.T) {
	small, large := defectChainBytes(t, 2000), defectChainBytes(t, 16000)
	t.Logf("bytes per fact: %.0f at 2000 facts, %.0f at 16000", small, large)
	if large > 2*small {
		t.Fatalf("bytes per fact grew from %.0f to %.0f with 8× the chain: answers copy the defects they reach", small, large)
	}
}
