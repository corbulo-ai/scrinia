package cellbind

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Descent is how a cell's objects sit inside an operand's (BindAbove): per pair (an operand object a, a cell object
// s inside it), every walk down the stored field-of edges of x from a to s. A walk is read off s's trajectory
// (Ancestors), entered at a: nothing is enumerated, and a cycle of parents is crossed once (its walks of every length
// are the same edges).
type Descent struct {
	x *model.AcrossFacts
	// pairs are the (operand object, cell object) pairs, sorted, each once
	pairs [][2]uint32
	// up are, per pair, the trajectory of its cell object (shared, never written)
	up []Ancestry
}

// newDescent is the descent of the pairs, each with its cell object's trajectory (ancestors).
func newDescent(x *model.AcrossFacts, pairs [][2]uint32, ancestors func(o uint32) Ancestry) *Descent {
	ps := slices.Clone(pairs)
	slices.SortFunc(ps, func(p, q [2]uint32) int {
		if p[0] != q[0] {
			return int(p[0]) - int(q[0])
		}
		return int(p[1]) - int(q[1])
	})
	ps = slices.Compact(ps)
	d := &Descent{x: x, pairs: ps, up: make([]Ancestry, len(ps))}
	for i, p := range ps {
		d.up[i] = ancestors(p[1])
	}
	return d
}

// SameDescent reports whether two descents are the same walks: nil (the empty walk) on both sides, or the same
// pairs of the same facts.
func SameDescent(a, b *Descent) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.x == b.x && slices.Equal(a.pairs, b.pairs)
}

// groups calls visit once per operand object of d, with the cell objects paired with it and their trajectories.
func (d *Descent) groups(visit func(a uint32, ends []uint32, ups []Ancestry)) {
	for i := 0; i < len(d.pairs); {
		j := i
		var ends []uint32
		for ; j < len(d.pairs) && d.pairs[j][0] == d.pairs[i][0]; j++ {
			ends = append(ends, d.pairs[j][1])
		}
		visit(d.pairs[i][0], ends, d.up[i:j])
		i = j
	}
}

// Descend follows every walk of d from callee object pm, as one trajectory over the walk's stored field-of edges and
// the callee's: a state is (an object of the caller's walk, a callee object), starting at (a, pm) for each operand
// object a, and visited once. A step crosses the caller's edge from b to an object c directly inside it on the
// trajectory of a cell object paired with a, by c's key K, and takes each callee object inside the state's callee
// object by K (inside); step is called once per (callee object, key) a step leaves from. A state whose caller object
// is a cell object paired with a gives its callee object. The callee objects given are returned ascending, each
// once. A nil d is the empty walk: pm alone, no step.
func (d *Descent) Descend(pm uint32, inside func(v uint32, k KeyStep) []uint32, step func(v uint32, k KeyStep)) []uint32 {
	if d == nil {
		return []uint32{pm}
	}
	x := d.x
	type at struct {
		v uint32
		k KeyStep
	}
	in := map[at][]uint32{}
	stepped := map[at]bool{}
	got := map[uint32]bool{}
	var out []uint32
	d.groups(func(a uint32, ends []uint32, ups []Ancestry) {
		type state struct{ u, v uint32 }
		seen := map[state]bool{{a, pm}: true}
		todo := []state{{a, pm}}
		for len(todo) > 0 {
			s := todo[0]
			todo = todo[1:]
			if slices.Contains(ends, s.u) && !got[s.v] {
				got[s.v] = true
				out = append(out, s.v)
			}
			for _, up := range ups {
				for _, c := range up.Down[s.u] {
					k := KeyStep{x.Objects.KeyKind[c], x.Objects.Key[c]}
					key := at{s.v, k}
					if !stepped[key] {
						stepped[key] = true
						in[key] = inside(s.v, k)
						if step != nil {
							step(s.v, k)
						}
					}
					for _, w := range in[key] {
						if n := (state{c, w}); !seen[n] {
							seen[n] = true
							todo = append(todo, n)
						}
					}
				}
			}
		}
	})
	slices.Sort(out)
	return out
}

// Steps is the one key path every walk of d spells, from the operand's object down to the cell's: false when walks
// spell different ones (two first steps, two lengths, a cycle on the way) or d has none. A nil d spells the empty
// path.
func (d *Descent) Steps() ([]KeyStep, bool) {
	if d == nil {
		return nil, true
	}
	x := d.x
	var path []KeyStep
	found, one := false, true
	d.groups(func(a uint32, ends []uint32, ups []Ancestry) {
		if !one {
			return
		}
		// one depth per object of the walks, one key per depth, every cell object at one depth: then every walk
		// spells the same path
		depth := map[uint32]int{a: 0}
		var keys []KeyStep
		end := -1
		todo := []uint32{a}
		for len(todo) > 0 && one {
			u := todo[0]
			todo = todo[1:]
			du := depth[u]
			if slices.Contains(ends, u) {
				one = end < 0 || end == du
				end = du
			}
			for _, up := range ups {
				for _, c := range up.Down[u] {
					k := KeyStep{x.Objects.KeyKind[c], x.Objects.Key[c]}
					switch {
					case du < len(keys) && keys[du] != k:
						one = false
					case du == len(keys):
						keys = append(keys, k)
					}
					if dc, ok := depth[c]; ok {
						one = one && dc == du+1
						continue
					}
					depth[c] = du + 1
					todo = append(todo, c)
				}
			}
		}
		if !one || end < 0 {
			one = one && end >= 0
			return
		}
		keys = keys[:end]
		if found && !slices.Equal(path, keys) {
			one = false
		}
		path, found = keys, true
	})
	return path, one && found
}
