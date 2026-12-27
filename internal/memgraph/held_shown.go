package memgraph

import (
	"fmt"
	"sort"
	"strconv"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// heldShown appends node n's held attributes (heldAttrs) to out as a Section node shows them, so a reader sees why a
// find matched: every attribute n's kind carries, under its predicate field key, once per value it holds — an enum
// value by its model name, each bit of a bit set by its name, a key attribute by its key, a number in decimal. A
// stored value with no
// name is an error (the load's own check refuses one, so it is a defect).
//
// One shower visits every attribute of the node: a visit closure made per attribute and per value set, as before,
// was most of placing a node (Sentry's 812,000 field writes and their operands, 38 s of a 75 s placement).
func (gr *Graph) heldShown(n uint32, out []query.Attr) ([]query.Attr, error) {
	sh := &shower{out: out}
	sh.ev = enumVisit{gr: gr, n: n, visit: sh.add}
	each := sh.ev.value
	k := kinds(gr.Kinds[n])
	tables := heldNameTables()
	for i := range tables {
		t := &tables[i]
		h := t.attr
		if h.Carriers&k == 0 || h.Prefix || h.Asked || h.RunCarriers&k != 0 {
			continue // one only asked; a prefix attribute repeats a key shown; a value decoded when tested is the node's own line
		}
		sh.name = h.Name
		switch {
		case h.Num != nil:
			if v, ok := h.Num(gr, n); ok {
				sh.add(strconv.FormatUint(uint64(v), 10))
			}
		case h.Keys != nil:
			h.Keys(gr, n, sh.ev.visit)
		default:
			sh.ev.t = t
			h.Each(gr, n, each)
			if sh.ev.err != nil {
				return nil, sh.ev.err
			}
		}
	}
	return sh.out, nil
}

// shower collects one node's shown attributes (heldShown): the attribute being shown is name, its enum and bit set
// values shown by ev.
type shower struct {
	name string
	out  []query.Attr
	ev   enumVisit
}

func (sh *shower) add(v string) { sh.out = append(sh.out, query.Attr{Name: sh.name, Value: v}) }

// shownValues visits the values of held attribute t.attr that node n of a carrier kind holds, as shown: a number in
// decimal, a key as stored, an enum's name, a bit set's name per bit. A value with no name is an error; in a
// generation read by other names than this reader's, the zero value is what a column it does not store or a name
// this reader does not know reads as, and shows nothing.
func (gr *Graph) shownValues(t heldNameTable, n uint32, visit func(string)) error {
	h := t.attr
	if h.Num != nil {
		if v, ok := h.Num(gr, n); ok {
			visit(strconv.FormatUint(uint64(v), 10))
		}
		return nil
	}
	if h.Keys != nil {
		h.Keys(gr, n, visit)
		return nil
	}
	ev := enumVisit{gr: gr, t: &t, n: n, visit: visit}
	h.Each(gr, n, ev.value)
	return ev.err
}

// enumVisit shows the enum or bit set values of one attribute of one node (shownValues).
type enumVisit struct {
	gr    *Graph
	t     *heldNameTable
	n     uint32
	visit func(string)
	err   error
}

func (ev *enumVisit) value(v uint32) {
	gr, t := ev.gr, ev.t
	if t.attr.Bits {
		for _, b := range t.bits {
			if v&b.bit != 0 {
				ev.visit(b.name)
				v &^= b.bit
			}
		}
		if v != 0 && ev.err == nil {
			ev.err = fmt.Errorf("memgraph: node %s holds %s bits %#x no name covers", gr.NodeID(ev.n), t.attr.Name, v)
		}
		return
	}
	name, ok := t.names[v]
	if !ok && v == 0 && gr.g != nil && gr.g.OtherNames() {
		return
	}
	if !ok && ev.err == nil {
		ev.err = fmt.Errorf("memgraph: node %s holds %s value %d, which has no name", gr.NodeID(ev.n), t.attr.Name, v)
	}
	ev.visit(name)
}

// heldNameTable is one held attribute's value names, inverted: an enum's name per value, a bit set's names per bit.
type heldNameTable struct {
	attr  *heldAttr
	names map[uint32]string
	bits  []heldBit
}

type heldBit struct {
	bit  uint32
	name string
}

// heldNameTables are every held attribute's name tables, in attribute name order, built once (heldAttrs is filled
// by the init functions of the files that declare them).
var heldNameTables = sync.OnceValue(func() []heldNameTable {
	out := make([]heldNameTable, 0, len(heldAttrs))
	for _, h := range heldAttrs {
		t := heldNameTable{attr: h, names: map[uint32]string{}}
		if h.Vocab != nil {
			for name, v := range h.Vocab() {
				t.names[v] = name
				t.bits = append(t.bits, heldBit{bit: v, name: name})
			}
			sort.Slice(t.bits, func(i, j int) bool { return t.bits[i].bit < t.bits[j].bit })
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].attr.Name < out[j].attr.Name })
	return out
})
