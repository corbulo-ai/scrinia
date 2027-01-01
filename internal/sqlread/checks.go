package sqlread

import (
	"slices"
	"strconv"
)

// What a table's check says of its columns. A condition that asks only which columns are filled (IS NULL, num_nonnulls, a sum of such tests) has one
// answer for each way to fill them, so it is tried with every one: how it is written doesn't matter.

// maxTried is how many columns are tried in every combination: 2^12 conditions. A check of more columns is read if it is a plain num_nonnulls, and is
// told as not read otherwise.
const maxTried = 12

// checksOf are the parts of check condition e, those it joins with AND one by one. What isn't read is a part of its own, with its columns.
func checksOf(e *node) []Check {
	e = uncast(e)
	if e != nil && e.kind == nBinary && e.op == "AND" {
		if got := emptiness(e); got != nil {
			return got // (a IS NULL) AND … as one condition of which columns are filled
		}
		return append(checksOf(e.args[0]), checksOf(e.args[1])...)
	}
	if got := emptiness(e); got != nil {
		return got
	}
	if cols, allowed := checkAllowed(orNull(e)); allowed != nil {
		return []Check{{Kind: CheckAllowed, Columns: cols, Allowed: allowed}}
	}
	return []Check{{Kind: CheckUnread, Columns: columnsOf(e)}}
}

func uncast(n *node) *node {
	for n != nil && n.kind == nOther && n.op == "::" && len(n.args) == 1 {
		n = n.args[0]
	}
	return n
}

// orNull is e without "column IS NULL OR": an empty column meets every check of its value anyway.
func orNull(e *node) *node {
	e = uncast(e)
	if e == nil || e.kind != nBinary || e.op != "OR" {
		return e
	}
	for i, a := range e.args {
		a, other := uncast(a), e.args[1-i]
		if a != nil && a.op == "IS" && a.text == "NULL" && uncast(a.args[0]).kind == nColumn {
			if cols := columnsOf(other); len(cols) == 1 && cols[0] == uncast(a.args[0]).name {
				return orNull(other)
			}
		}
	}
	return e
}

// emptiness is what condition e says of which columns are filled (nil: it asks for more than that, or for a form that has no name here).
func emptiness(e *node) []Check {
	cols := columnsOf(e)
	if len(cols) == 0 {
		return nil
	}
	if len(cols) > maxTried {
		return manyFilled(e, cols)
	}
	var met []uint // each a set of filled columns with which the condition holds
	for set := uint(0); set < 1<<len(cols); set++ {
		v, ok := tried(e, func(name string) bool { return set&(1<<slices.Index(cols, name)) != 0 })
		if !ok || v.number {
			return nil
		}
		if v.n != 0 {
			met = append(met, set)
		}
	}
	if len(met) == 0 {
		return nil // no row may be: not what anybody means
	}
	always := uint(1)<<len(cols) - 1
	for _, s := range met {
		always &= s
	}
	var filled, rest []string
	var free []int
	for i, c := range cols {
		if always&(1<<i) != 0 {
			filled = append(filled, c)
		} else {
			rest = append(rest, c)
			free = append(free, i)
		}
	}
	var out []Check
	if len(filled) > 0 {
		out = append(out, Check{Kind: CheckFilled, Columns: filled})
	}
	if len(rest) == 0 {
		return out
	}
	counts := map[int]int{} // how many of the rest are filled → in how many of the ways
	for _, s := range met {
		n := 0
		for _, i := range free {
			if s&(1<<i) != 0 {
				n++
			}
		}
		counts[n]++
	}
	n, all := len(rest), len(met)
	switch {
	case all == 1<<n && len(filled) > 0: // nothing is said of them
		return out
	case all == n && counts[1] == n:
		return append(out, Check{Kind: CheckExactlyOne, Columns: rest})
	case all == 1<<n-1 && counts[0] == 0:
		return append(out, Check{Kind: CheckAtLeastOne, Columns: rest})
	case all == n+1 && counts[0] == 1 && counts[1] == n:
		return append(out, Check{Kind: CheckAtMostOne, Columns: rest})
	case all == 2 && counts[0] == 1 && counts[n] == 1:
		return append(out, Check{Kind: CheckAllOrNone, Columns: rest})
	}
	return nil
}

// manyFilled reads num_nonnulls(columns) compared with 1, for more columns than are tried.
func manyFilled(e *node, cols []string) []Check {
	if e.kind != nBinary || len(e.args) != 2 {
		return nil
	}
	f, k := uncast(e.args[0]), uncast(e.args[1])
	if f.kind != nFunc || f.text != "num_nonnulls" || k.kind != nLiteral || k.text != "1" || len(f.args) != len(cols) {
		return nil
	}
	for _, a := range f.args {
		if uncast(a).kind != nColumn {
			return nil
		}
	}
	switch e.op {
	case "=":
		return []Check{{Kind: CheckExactlyOne, Columns: cols}}
	case ">=":
		return []Check{{Kind: CheckAtLeastOne, Columns: cols}}
	case "<=":
		return []Check{{Kind: CheckAtMostOne, Columns: cols}}
	}
	return nil
}

// triedValue is what a condition gives for one way to fill the columns: a truth (1 or 0), or a number.
type triedValue struct {
	n      int
	number bool
}

func truth(b bool) (triedValue, bool) {
	if b {
		return triedValue{n: 1}, true
	}
	return triedValue{}, true
}

// tried is e where filled says which columns are (false: e asks for more than that).
func tried(e *node, filled func(name string) bool) (triedValue, bool) {
	if e == nil {
		return triedValue{}, false
	}
	switch {
	case e.kind == nOther && e.op == "::" && len(e.args) == 1: // (a IS NULL)::int
		return tried(e.args[0], filled)
	case e.kind == nOther && e.op == "IS" && e.text != "":
		c := uncast(e.args[0])
		if c == nil || c.kind != nColumn {
			return triedValue{}, false
		}
		return truth(filled(c.name) == (e.text == "NOT NULL"))
	case e.kind == nLiteral:
		n, err := strconv.Atoi(e.text)
		return triedValue{n: n, number: true}, err == nil
	case e.kind == nFunc && (e.text == "num_nonnulls" || e.text == "num_nulls"):
		n := 0
		for _, a := range e.args {
			c := uncast(a)
			if c == nil || c.kind != nColumn {
				return triedValue{}, false
			}
			if filled(c.name) == (e.text == "num_nonnulls") {
				n++
			}
		}
		return triedValue{n: n, number: true}, true
	case e.kind == nUnary && e.op == "NOT":
		v, ok := tried(e.args[0], filled)
		if !ok || v.number {
			return triedValue{}, false
		}
		return truth(v.n == 0)
	case e.kind != nBinary || len(e.args) != 2 || e.any:
		return triedValue{}, false
	}
	a, ok := tried(e.args[0], filled)
	if !ok {
		return triedValue{}, false
	}
	b, ok := tried(e.args[1], filled)
	if !ok {
		return triedValue{}, false
	}
	switch e.op {
	case "AND":
		return truth(a.n != 0 && b.n != 0)
	case "OR":
		return truth(a.n != 0 || b.n != 0)
	case "=":
		return truth(a.n == b.n)
	case "<>", "!=":
		return truth(a.n != b.n)
	case "<":
		return truth(a.n < b.n)
	case "<=":
		return truth(a.n <= b.n)
	case ">":
		return truth(a.n > b.n)
	case ">=":
		return truth(a.n >= b.n)
	case "+":
		return triedValue{n: a.n + b.n, number: true}, true
	}
	return triedValue{}, false
}
