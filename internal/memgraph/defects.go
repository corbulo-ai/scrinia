package memgraph

import "sync/atomic"

// DefectObserver is told of every index-defect break a question or any of its sub-queries meets (the otherwise
// break, no_stored_hop: a node no stored hop leaves that is no origin), with the question's name. A sub-query's
// dead end decides what its question steps without always appearing in the answer: an observer sees each one.
type DefectObserver func(question string, gr *Graph, b ResBreak)

var defectObserver atomic.Pointer[DefectObserver]

// ObserveDefects installs f as the process's DefectObserver (nil removes it). The e2e suite installs one that fails
// the run on any dead end it is told of.
func ObserveDefects(f DefectObserver) {
	if f == nil {
		defectObserver.Store(nil)
		return
	}
	defectObserver.Store(&f)
}

// observeDefect tells the installed DefectObserver of index-defect break b of question q.
func observeDefect(q string, gr *Graph, b ResBreak) {
	if f := defectObserver.Load(); f != nil {
		(*f)(q, gr, b)
	}
}
