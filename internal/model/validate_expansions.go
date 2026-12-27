package model

import "fmt"

// expansions checks the Expansions side table: rows name ops in op order without repeats, each op carries
// OpExpanded, its strings are in the pool, and the expansions are numbered in the order of their first row.
func (c *checker) expansions(b *Body, ns int) {
	e := &b.Expansions
	if !c.table("Expansions", e) {
		return
	}
	next := uint32(0)
	for i := range e.Op {
		w := fmt.Sprintf("expansion row %d", i)
		op := e.Op[i]
		if int(op) >= len(b.Ops.Kind) {
			c.failf("%s: op %d outside %d", w, op, len(b.Ops.Kind))
			continue
		}
		if b.Ops.Flags[op]&OpExpanded == 0 {
			c.failf("%s: op %d does not carry the Expanded flag", w, op)
		}
		if i > 0 && op <= e.Op[i-1] {
			c.failf("%s: rows not in op order", w)
		}
		c.str(w, e.Macro[i], ns, false)
		c.str(w, e.File[i], ns, true)
		switch {
		case e.File[i] == NoStr && (e.At[i] != 0 || e.Line[i] != 0):
			c.failf("%s: an offset or a line in no file", w)
		case e.File[i] != NoStr && e.Line[i] == 0:
			c.failf("%s: no line in file", w)
		}
		switch x := e.Expansion[i]; {
		case x == next:
			next++
		case x > next:
			c.failf("%s: expansion %d before expansion %d", w, x, next)
		}
	}
}
