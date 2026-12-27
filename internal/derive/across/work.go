package across

// work counts work units: an op evaluation, a set-union node and a placement step are one unit each.
// A function group's counter charges against the work fuse (capacity.AcrossWork) and, through grow, the memory
// that work takes to the step's ledger; a pass over rows charges against the AcrossReadWork fuse. It satisfies
// derive.Charge, so placement charges it too.
type work struct {
	n, max uint64
	stop   bool // a group's counter: passing max stops the group where it is (analyseGroup recovers budgetStop)
	// grow, set on a group's counter, charges the memory of the work from next on before the work is done
	// (groupMemory.grow); next is where the charge runs out
	grow func()
	next uint64
}

// budgetStop is what a group's counter panics with when it passes the budget; analyseGroup records the group
// unresolved.
type budgetStop struct{}

// Add charges k work units. A group's counter stops the group the moment it passes its budget: a single pass over
// a function can charge without limit, so checking between passes alone would let one pass run on.
func (w *work) Add(k int) {
	w.n += uint64(k)
	if w.stop && w.n > w.max {
		panic(budgetStop{})
	}
	if w.grow != nil && w.n >= w.next {
		w.grow()
	}
}

// Over reports whether the charged work passed max.
func (w *work) Over() bool { return w.n > w.max }
