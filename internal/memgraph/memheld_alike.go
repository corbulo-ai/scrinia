package memgraph

import (
	"encoding/binary"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Where a held cell is handed back to every caller of a function (a follow that is in the function under no call), two
// calls of it in one function hold the same below their results: { main: load(), spare: load() }. What holds the two
// results then has one cell for both, with the ways to each. Without it a nesting of n such functions has 2^n cells, each
// naming other ways to the same written object.

// toEveryCaller is held cell id, of the result of call site, marked as one every caller of the function called has
// (cellKey.hidden). Any other cell is itself: an argument's object holds what other calls gave it too.
func (gr *Graph) toEveryCaller(id, site uint32) uint32 {
	c, ok := gr.cellAt(id)
	if !ok || c.role != cellHeld || c.gone != "" {
		return id
	}
	x := gr.fns[c.owner].x
	for _, o := range cellbind.Members(x, c.set) {
		if x.Objects.Kind[o] != model.ObjResult || uint32(x.Objects.Op[o]) != gr.Local(site) {
			return id
		}
	}
	c.hidden = true
	return gr.cellOf(c)
}

// alikeKey is a group of results alike (alikeTo) of a callable, by its first, and the ways below each.
type alikeKey struct {
	callable, first uint32
	rest            *holdWays
}

// alikeHeld is how a group's results are held, whole as holdingsOf's.
type alikeHeld struct {
	held  []heldBelow
	whole bool
}

// heldAfter is how object o of f, holding what cell c names by the ways rest, is held, with the ways on to what was
// written; the results alike to it with it, where every caller of the function that gave it has c.
func (r *run) heldAfter(f *fnInfo, c cellKey, o uint32, rest *holdWays) ([]heldBelow, bool) {
	of := []uint32{o}
	if c.role == cellHeld && c.hidden {
		of = r.alikeTo(f, o)
	}
	k := alikeKey{r.gr.callableOf(f), of[0], rest}
	if len(of) > 1 {
		if a, ok := r.fw.alikeOut[k]; ok {
			return a.held, a.whole
		}
	}
	a := alikeHeld{whole: true}
	for _, o := range of {
		held, all := r.holdingsOf(f, o)
		a.whole = a.whole && all
		for _, e := range held {
			ways, all := r.fw.holds.after(e.ways, rest)
			a.whole = a.whole && all
			if ways == nil {
				continue
			}
			if i := slices.IndexFunc(a.held, func(b heldBelow) bool { return b.root == e.root }); i >= 0 {
				a.held[i].ways = r.fw.holds.join(a.held[i].ways, ways)
				continue
			}
			a.held = append(a.held, heldBelow{e.root, ways})
		}
	}
	if len(of) > 1 {
		r.fw.alikeOut[k] = a
		r.fw.made += sliceHeld(a.held)
	}
	return a.held, a.whole
}

// alikeTo are the results of f's calls of just the functions the call giving result o calls, o among them, ascending.
func (r *run) alikeTo(f *fnInfo, o uint32) []uint32 {
	gr := r.gr
	c := gr.callableOf(f)
	groups, ok := r.fw.alike[c]
	if !ok {
		groups = map[uint32][]uint32{}
		by := map[string][]uint32{}
		for m, k := range f.x.Objects.Kind {
			op := uint32(f.x.Objects.Op[m])
			if k != model.ObjResult || op >= uint32(len(f.b.Ops.Kind)) || f.b.Ops.Kind[op] != model.OpCall {
				continue
			}
			var to []uint32
			gr.bindCallees(f.value(op), func(c callee) {
				if c.givesResult() {
					to = append(to, gr.callableOf(c.f))
				}
			})
			if _, gap := gapReason(f.x, op); gap || len(to) == 0 {
				continue
			}
			slices.Sort(to)
			var key []byte
			for _, t := range to {
				key = binary.BigEndian.AppendUint32(key, t)
			}
			by[string(key)] = append(by[string(key)], uint32(m))
		}
		for _, ms := range by {
			for _, m := range ms {
				groups[m] = ms
			}
			r.fw.made += sliceHeld(ms) // one list for all its members
		}
		r.fw.alike[c] = groups
		r.fw.made += mapBytes(groups)
	}
	if g := groups[o]; len(g) > 0 {
		return g
	}
	return []uint32{o}
}
