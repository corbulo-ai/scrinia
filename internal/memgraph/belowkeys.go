package memgraph

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The below run's key sets as stored (model.BelowRecord): a family of key sets is the condensation its sets are
// unions over, per component its own keys and the components it calls directly. A node's set is never flattened from
// everything below it: that is as large as the sum over the nodes of what is below each (a chain of n functions each
// writing its own key holds n²/2 keys), while the components and their own keys are as large as the call layer and
// the writes. Whether a node's set holds a key is a question over the stored condensation (keyDAG.holds).

// compOwn is per component of s the keys its nodes' own (ascending ids), with the steps taken: each node and key read.
func compOwn(s *callSCCs, own func(v uint32) []uint32) (out [][]uint32, work int64) {
	out = make([][]uint32, len(s.members))
	for c, members := range s.members {
		var o []uint32
		for _, v := range members {
			o = append(o, own(v)...)
		}
		work += int64(len(members) + len(o))
		sortU32(o)
		out[c] = dedupSorted(o)
	}
	return out, work
}

// keyRowsOf numbers the keys the families' own runs hold, ascending by key id, names each row (name) into keys, and
// returns key id → row, with the steps taken.
func keyRowsOf(fams [][][]uint32, name func(k uint32) (string, error), keys *model.Strings) (row map[uint32]uint32, work int64, err error) {
	row = map[uint32]uint32{}
	var held []uint32
	for _, own := range fams {
		for _, ks := range own {
			work += int64(len(ks))
			for _, k := range ks {
				if _, ok := row[k]; !ok {
					row[k] = 0
					held = append(held, k)
				}
			}
		}
	}
	sortU32(held)
	in := model.NewInterner(keys)
	for i, k := range held {
		id, err := name(k)
		if err != nil {
			return nil, 0, err
		}
		if got := in.Intern(id); int(got) != i {
			return nil, 0, fmt.Errorf("memgraph: the below run's keys %d and %d share the name %s", held[got], k, id)
		}
		row[k] = uint32(i)
	}
	return row, work + int64(len(held)), nil
}

// putOwn appends per component its own run of key rows (ascending: rows are numbered ascending by key id) to members,
// one span per component; it returns its steps.
func putOwn(own [][]uint32, row map[uint32]uint32, spans *[]model.Span, members *[]uint32) (int64, error) {
	var work int64
	*spans = make([]model.Span, len(own))
	for c, ks := range own {
		off, err := u32(len(*members))
		if err != nil {
			return 0, err
		}
		for _, k := range ks {
			*members = append(*members, row[k])
		}
		(*spans)[c] = model.Span{Off: off, N: uint32(len(ks))}
		work += int64(len(ks))
	}
	return work, nil
}

// putBelow appends per component of s its run of the components it calls directly to comps; it returns its steps.
func putBelow(s *callSCCs, spans *[]model.Span, comps *[]uint32) (int64, error) {
	var work int64
	*spans = make([]model.Span, len(s.succs))
	for c, ds := range s.succs {
		off, err := u32(len(*comps))
		if err != nil {
			return 0, err
		}
		*comps = append(*comps, ds...)
		(*spans)[c] = model.Span{Off: off, N: uint32(len(ds))}
		work += int64(len(ds))
	}
	return work, nil
}

// chargeKeys charges the unit the key runs the record holds (capacity.KeySetCost of comps runs, members keys in all),
// held while the run lasts; release returns it.
func (gr *Graph) chargeKeys(comps, members int64) (release func() error, err error) {
	n := capacity.KeySetCost(comps, members)
	if gr.charge.grow == nil || n == 0 {
		return func() error { return nil }, nil
	}
	if err := gr.charge.grow(n); err != nil {
		return nil, fmt.Errorf("memgraph: the below run's key runs (%d components): %w", comps, err)
	}
	return func() error { return gr.charge.shrink(n) }, nil
}

// keyDAG reads one family of stored key sets: per component its own run of key rows (own, members) and its run of
// the components it calls directly (below, belowComp); byKey is per key row the components whose own run holds it,
// ascending (keyOff, keyComp), made when the record is held. reach memoises, per key row, whether a component at or
// below a component holds it, for the components the questions asked reached.
type keyDAG struct {
	own       []model.Span
	members   []uint32
	below     []model.Span
	belowComp []uint32
	keyOff    []uint32
	keyComp   []uint32
	reach     []keyReach
	// grew are the counters reach's memos' bytes are added to as they grow (the held record's memo and the graph's
	// lifetime caches: life_charge.go); none on a run's own key sets
	grew []*atomic.Int64
}

// keyReach is one key row's memo: component → whether it or a component below it holds the key.
type keyReach struct {
	mu   sync.Mutex
	seen map[uint32]bool
}

// newKeyDAG indexes a family of nkeys key rows by key: per key row the components whose own run holds it.
func newKeyDAG(own []model.Span, members []uint32, below []model.Span, belowComp []uint32, nkeys int) *keyDAG {
	d := &keyDAG{own: own, members: members, below: below, belowComp: belowComp, keyOff: make([]uint32, nkeys+1),
		reach: make([]keyReach, nkeys)}
	for _, sp := range own {
		for _, k := range members[sp.Off : sp.Off+sp.N] {
			d.keyOff[k+1]++
		}
	}
	for k := range nkeys {
		d.keyOff[k+1] += d.keyOff[k]
	}
	d.keyComp = make([]uint32, d.keyOff[nkeys])
	next := slices.Clone(d.keyOff[:nkeys])
	for c, sp := range own { // ascending components: each key's run is ascending
		for _, k := range members[sp.Off : sp.Off+sp.N] {
			d.keyComp[next[k]] = uint32(c)
			next[k]++
		}
	}
	return d
}

// holds reports whether component c or a component at or below it holds key row k. Components are numbered bottom-up
// (a component calls only components numbered below it), so no component below the least holder of k reaches one,
// and the question descends only into components at or above it.
func (d *keyDAG) holds(c, k uint32) bool {
	if int(k) >= len(d.reach) || int(c) >= len(d.own) {
		return false
	}
	ws := d.keyComp[d.keyOff[k]:d.keyOff[k+1]]
	if len(ws) == 0 || c < ws[0] {
		return false
	}
	if _, ok := slices.BinarySearch(ws, c); ok {
		return true
	}
	m := &d.reach[k]
	m.mu.Lock()
	defer m.mu.Unlock()
	was := -1 // no map yet
	if m.seen == nil {
		m.seen = map[uint32]bool{}
	} else {
		was = len(m.seen)
	}
	got := d.reaches(c, ws, m.seen)
	if len(d.grew) > 0 {
		n := capacity.MapBytes(len(m.seen), seenSlot)
		if was >= 0 {
			n -= capacity.MapBytes(was, seenSlot)
		}
		for _, c := range d.grew {
			c.Add(n)
		}
	}
	return got
}

// seenSlot is a slot of a key row's memo (keyReach.seen).
var seenSlot = capacity.SlotOf[uint32, bool]()

// reaches is whether component c, held by none of ws (ascending), calls a component at or below which one of ws holds
// the key: a depth-first descent over below, skipping components under ws[0], each component's answer kept in seen.
func (d *keyDAG) reaches(c uint32, ws []uint32, seen map[uint32]bool) bool {
	if r, ok := seen[c]; ok {
		return r
	}
	type frame struct{ c, i uint32 }
	stack := []frame{{c: c}}
	child := false // the component just settled holds the key below it
	for len(stack) > 0 {
		top := len(stack) - 1
		x := stack[top].c
		sp := d.below[x]
		res := child
		child = false
		descended := false
		for !res && stack[top].i < sp.N {
			n := d.belowComp[sp.Off+stack[top].i]
			stack[top].i++
			if n < ws[0] {
				continue
			}
			if r, ok := seen[n]; ok {
				res = r
				continue
			}
			if _, ok := slices.BinarySearch(ws, n); ok {
				seen[n] = true
				res = true
				continue
			}
			stack = append(stack, frame{c: n})
			descended = true
			break
		}
		if descended {
			continue
		}
		seen[x] = res
		stack = stack[:top]
		child = res
	}
	return seen[c]
}
