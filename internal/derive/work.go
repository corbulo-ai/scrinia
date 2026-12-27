package derive

// work counts the work units a group's derivation charges against its budget.
type work struct {
	n, max uint64
}

// Add charges k work units.
func (w *work) Add(k int) { w.n += uint64(k) }

// Over reports whether the charged work passed the budget.
func (w *work) Over() bool { return w.n > w.max }
