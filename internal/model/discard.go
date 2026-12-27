package model

import "fmt"

// DeclaredDiscards is what a fragment states of the values its program discards by name (FileHeader.Discards).
type DeclaredDiscards uint8

// Declared discards.
const (
	// DeclaredDiscardsInvalid: zero value; a fragment that holds it states nothing of discards (written before the
	// model stated them, or a language with no discarding name): whether a value is discarded on purpose is not
	// recorded
	DeclaredDiscardsInvalid DeclaredDiscards = iota
	// DeclaredDiscardsStated: every value the program assigns to the language's discarding name (Go's blank
	// identifier `_`) has its Discards row; a value with no row is not so assigned
	DeclaredDiscardsStated
)

// Discards is a Body's side table of the values the program explicitly discards: one row per op whose value an
// assignment stores into the language's discarding name (Go `_ = f()`, the `_` of `v, _ := f()`), rows sorted by Op
// without repeats. Such a store writes no cell and leaves no use, so the value reads as unused like one never
// assigned; the row is what tells the explicit discard from the value left unused.
type Discards struct {
	Op []OpIx // the op whose value is discarded
}

// Discarded reports whether body b holds a Discards row of op i.
func (b *Body) Discarded(i OpIx) bool {
	d := b.Discards.Op
	lo, hi := 0, len(d)
	for lo < hi {
		m := (lo + hi) / 2
		switch {
		case d[m] == i:
			return true
		case d[m] < i:
			lo = m + 1
		default:
			hi = m
		}
	}
	return false
}

// AddDiscard records that the program discards the value of op v by name (a Discards row), keeping the rows in op
// order without repeats.
func (b *BodyBuilder) AddDiscard(v ValIx) {
	if int(v) >= len(b.body.Ops.Kind) {
		b.fail("discard row of op %d outside %d ops", v, len(b.body.Ops.Kind))
		return
	}
	d := &b.body.Discards
	at := len(d.Op)
	for at > 0 && d.Op[at-1] >= v {
		if d.Op[at-1] == v {
			return
		}
		at--
	}
	d.Op = append(d.Op, 0)
	copy(d.Op[at+1:], d.Op[at:])
	d.Op[at] = v
}

// discards checks the Discards side table: rows name ops of the body in op order without repeats.
func (c *checker) discards(b *Body) {
	d := &b.Discards
	for i, op := range d.Op {
		w := fmt.Sprintf("discard row %d", i)
		if int(op) >= len(b.Ops.Kind) {
			c.failf("%s: op %d outside %d", w, op, len(b.Ops.Kind))
			continue
		}
		if i > 0 && op <= d.Op[i-1] {
			c.failf("%s: rows not in op order", w)
		}
	}
}
