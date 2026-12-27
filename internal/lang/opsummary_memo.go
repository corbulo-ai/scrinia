package lang

import (
	"fmt"
	"sort"
	"strings"
)

// A closure's body is read once per invocation shape. Reading a body costs its fixed point, and a body is entered
// from every call that may run it on every pass of the body calling it, at every nesting level: read anew each
// time, the cost multiplies per level (passes × sites, to the power of the nesting). A reading is a function of
// what the closure is handed and of the cells it can reach — nothing else of the frames around it is read — so a
// finished reading stands for every later invocation that hands the same values while those cells have not grown.

// sumReading is one finished reading of a closure's body: what it returned, and the cells it could read with the
// version each had when the reading finished.
type sumReading struct {
	ret   sumValue
	cells []*sumValue
	vers  []uint64
}

// newSumReading records the reading of closure g invoked with in that returned ret.
func newSumReading(a *sumAcc, g sumFn, in sumInvocation, ret sumValue) *sumReading {
	r := &sumReading{ret: ret}
	seen := map[*sumValue]bool{}
	var cell func(c *sumValue)
	value := func(v sumValue) {
		for _, h := range v.fns {
			for _, c := range h.captures {
				cell(c)
			}
		}
	}
	cell = func(c *sumValue) {
		if seen[c] {
			return
		}
		seen[c] = true
		r.cells, r.vers = append(r.cells, c), append(r.vers, a.cellVer[c])
		value(*c)
	}
	for _, c := range g.captures {
		cell(c)
	}
	value(in.recv)
	for _, x := range in.args {
		value(x)
	}
	return r
}

// current reports whether no cell the reading could read has grown since it finished: the reading again would read
// the same values, return the same value and record the same rows.
func (r *sumReading) current(a *sumAcc) bool {
	for i, c := range r.cells {
		if a.cellVer[c] != r.vers[i] {
			return false
		}
	}
	return true
}

// readingKey names an invocation of closure g by everything its reading is a function of besides the contents of
// the cells it reaches (sumReading.current): the closure (its body and its captured cells), the values handed,
// whether after the summarised callable returned, and whether the summary's rows are recorded.
func (f *sumFrame) readingKey(g sumFn, in sumInvocation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%p %t %t %t|", g.body, in.later, in.needed, f.emit)
	for _, c := range g.captures {
		fmt.Fprintf(&b, "%p,", c)
	}
	b.WriteByte('|')
	in.recv.shape(&b)
	for _, x := range in.args {
		b.WriteByte('|')
		x.shape(&b)
	}
	return b.String()
}

// shape writes value v canonically: equal values write equal text. A closure is written as its body and the cells
// it captured (their identity: what they hold is the reading's cells).
func (v *sumValue) shape(b *strings.Builder) {
	var parts []string
	for in, how := range v.in {
		parts = append(parts, fmt.Sprintf("i%d:%d", in, how))
	}
	for k := range v.may {
		parts = append(parts, fmt.Sprintf("r%d", k))
	}
	for k := range v.below {
		parts = append(parts, fmt.Sprintf("b%d", k))
	}
	for c := range v.cbs {
		parts = append(parts, fmt.Sprintf("c%d:%s:%t:%t:%d", c.cb.input, calleeText(c.cb.method), c.cb.bound, c.cb.later, c.result))
	}
	for m := range v.of {
		parts = append(parts, fmt.Sprintf("m%d:%s", m.in, calleeText(m.name)))
	}
	for _, g := range v.fns {
		if g.static {
			parts = append(parts, fmt.Sprintf("s%t %s", g.outside, calleeText(g.name)))
			continue
		}
		p := fmt.Sprintf("f%p", g.body)
		for _, c := range g.captures {
			p += fmt.Sprintf(",%p", c)
		}
		parts = append(parts, p)
	}
	sort.Strings(parts)
	b.WriteString(strings.Join(parts, ";"))
}
