package across

import (
	"math/bits"
	"sort"
)

// trieID is a node of a tries table; 0 is the empty trie.
type trieID uint32

// trieKind is what a trie node is.
type trieKind uint8

const (
	trieEmpty trieKind = iota
	trieLeaf
	trieBranch
)

// trieNode is one node of a big-endian Patricia trie over uint64 keys: a leaf holds one key; a branch holds the bits
// its keys share above its branching bit (the highest bit its two sides differ in) and its two sides, keys with that
// bit clear on the left. The structure depends only on the keys held, so with every node hash-consed the same set of
// keys is always the same node.
type trieNode struct {
	kind trieKind
	key  uint64 // a leaf's key; a branch's prefix (its keys' bits above bit, the rest zero)
	bit  uint64 // a branch's branching bit
	l, r trieID // a branch's sides
}

// tries is a table of hash-consed tries sharing structure: adding one key to a trie of n keys makes O(log n) new
// nodes (at most one per bit of the key) and keeps the rest; a merge recurses only where its sides differ and is
// memoised per pair of nodes; equal subtrees are one node. Every node an operation visits charges one work unit, so
// an operation costs what it touches, never the size of its result. There is no size limit.
type tries struct {
	nodes  []trieNode
	size   []uint32 // per node: the keys below it
	byNode map[trieNode]trieID
	merges map[[2]trieID]trieID
}

func newTries() *tries {
	t := &tries{nodes: []trieNode{{}}, size: []uint32{0}, byNode: map[trieNode]trieID{}, merges: map[[2]trieID]trieID{}}
	t.byNode[trieNode{}] = 0
	return t
}

func (t *tries) intern(n trieNode, size uint32) trieID {
	if id, ok := t.byNode[n]; ok {
		return id
	}
	id := trieID(len(t.nodes))
	t.nodes, t.size = append(t.nodes, n), append(t.size, size)
	t.byNode[n] = id
	return id
}

func (t *tries) leaf(k uint64) trieID { return t.intern(trieNode{kind: trieLeaf, key: k}, 1) }

// branch is the branch of prefix p and bit b over l and r, or the one side that is not empty.
func (t *tries) branch(p, b uint64, l, r trieID) trieID {
	switch {
	case l == 0:
		return r
	case r == 0:
		return l
	}
	return t.intern(trieNode{kind: trieBranch, key: p, bit: b, l: l, r: r}, t.size[l]+t.size[r])
}

// prefixOf is k's bits above bit b.
func prefixOf(k, b uint64) uint64 { return k &^ (b | (b - 1)) }

// within reports whether node n's keys lie under branch node m (whose bit is above n's).
func within(n, m trieNode) bool { return m.bit > n.bit && prefixOf(n.key, m.bit) == m.key }

// join is the branch over two nodes whose keys share no prefix down to either's bit.
func (t *tries) join(a, b trieID) trieID {
	ka, kb := t.nodes[a].key, t.nodes[b].key
	bit := uint64(1) << (63 - bits.LeadingZeros64(ka^kb))
	if ka&bit == 0 {
		return t.branch(prefixOf(ka, bit), bit, a, b)
	}
	return t.branch(prefixOf(ka, bit), bit, b, a)
}

// len is how many keys trie n holds.
func (t *tries) len(n trieID) int { return int(t.size[n]) }

// fromSorted is the trie of keys (ascending, distinct), built in one pass over them: one node per key and per
// branch, where adding the keys one by one makes O(log n) nodes each. A trie is canonical for its keys, so it is the
// node merge would reach.
func (t *tries) fromSorted(keys []uint64, w *work) trieID {
	if len(keys) == 0 {
		return 0
	}
	w.Add(1)
	if len(keys) == 1 {
		return t.leaf(keys[0])
	}
	lo := keys[0]
	bit := uint64(1) << (63 - bits.LeadingZeros64(lo^keys[len(keys)-1]))
	split := sort.Search(len(keys), func(i int) bool { return keys[i]&bit != 0 })
	return t.branch(prefixOf(lo, bit), bit, t.fromSorted(keys[:split], w), t.fromSorted(keys[split:], w))
}

// each calls f with trie n's keys in ascending order.
func (t *tries) each(n trieID, w *work, f func(k uint64)) {
	if n == 0 {
		return
	}
	w.Add(1)
	x := t.nodes[n]
	if x.kind == trieLeaf {
		f(x.key)
		return
	}
	t.each(x.l, w, f)
	t.each(x.r, w, f)
}

// merge is the union of tries a and b.
func (t *tries) merge(a, b trieID, w *work) trieID {
	switch {
	case a == b || b == 0:
		return a
	case a == 0:
		return b
	}
	k := [2]trieID{min(a, b), max(a, b)}
	if u, ok := t.merges[k]; ok {
		return u
	}
	w.Add(1)
	x, y := t.nodes[a], t.nodes[b]
	var u trieID
	switch {
	case x.kind == trieBranch && y.kind == trieBranch && x.bit == y.bit && x.key == y.key:
		u = t.branch(x.key, x.bit, t.merge(x.l, y.l, w), t.merge(x.r, y.r, w))
	case within(y, x):
		if y.key&x.bit == 0 {
			u = t.branch(x.key, x.bit, t.merge(x.l, b, w), x.r)
		} else {
			u = t.branch(x.key, x.bit, x.l, t.merge(x.r, b, w))
		}
	case within(x, y):
		if x.key&y.bit == 0 {
			u = t.branch(y.key, y.bit, t.merge(a, y.l, w), y.r)
		} else {
			u = t.branch(y.key, y.bit, y.l, t.merge(a, y.r, w))
		}
	default:
		u = t.join(a, b)
	}
	t.merges[k] = u
	return u
}

// Maps keyed by a high word. A trie whose keys are pairs (h<<32 | l) and that holds at most one key per high word h
// is a map from h to l: its branches all branch at a bit of the high word. The operations below keep that shape.

// has reports whether trie n holds key k.
func (t *tries) has(n trieID, k uint64, w *work) bool {
	for n != 0 {
		w.Add(1)
		x := t.nodes[n]
		if x.kind == trieLeaf {
			return x.key == k
		}
		if prefixOf(k, x.bit) != x.key {
			return false
		}
		if k&x.bit == 0 {
			n = x.l
		} else {
			n = x.r
		}
	}
	return false
}

// lookupHigh is map n's leaf of high word h; 0 when it has none.
func (t *tries) lookupHigh(n trieID, h uint64, w *work) trieID {
	k := h << 32
	for n != 0 {
		w.Add(1)
		x := t.nodes[n]
		if x.kind == trieLeaf {
			if x.key>>32 == h {
				return n
			}
			return 0
		}
		if prefixOf(k, x.bit) != x.key {
			return 0
		}
		if k&x.bit == 0 {
			n = x.l
		} else {
			n = x.r
		}
	}
	return 0
}

// removeHigh is map n without its key of high word h.
func (t *tries) removeHigh(n trieID, h uint64, w *work) trieID {
	if n == 0 {
		return 0
	}
	w.Add(1)
	k := h << 32
	x := t.nodes[n]
	switch {
	case x.kind == trieLeaf:
		if x.key>>32 == h {
			return 0
		}
		return n
	case prefixOf(k, x.bit) != x.key:
		return n
	case k&x.bit == 0:
		return t.branch(x.key, x.bit, t.removeHigh(x.l, h, w), x.r)
	}
	return t.branch(x.key, x.bit, x.l, t.removeHigh(x.r, h, w))
}

// restrictHigh is map c restricted to the high words trie p holds (p's keys are the high words), memoised per pair
// of nodes: a part both share is decided once.
func (t *tries) restrictHigh(p, c trieID, memo map[[2]trieID]trieID, w *work) trieID {
	if p == 0 || c == 0 {
		return 0
	}
	if r, ok := memo[[2]trieID{p, c}]; ok {
		return r
	}
	w.Add(1)
	x, y := t.nodes[p], t.nodes[c]
	var r trieID
	switch {
	case x.kind == trieLeaf:
		r = t.lookupHigh(c, x.key, w)
	case y.kind == trieLeaf:
		if t.has(p, y.key>>32, w) {
			r = c
		}
	default:
		pb, pk := x.bit<<32, x.key<<32 // p's branch in the key space of c
		switch {
		case pb == y.bit && pk == y.key:
			r = t.branch(y.key, y.bit, t.restrictHigh(x.l, y.l, memo, w), t.restrictHigh(x.r, y.r, memo, w))
		case pb > y.bit && prefixOf(y.key, pb) == pk:
			if y.key&pb == 0 {
				r = t.restrictHigh(x.l, c, memo, w)
			} else {
				r = t.restrictHigh(x.r, c, memo, w)
			}
		case y.bit > pb && prefixOf(pk, y.bit) == y.key:
			if pk&y.bit == 0 {
				r = t.restrictHigh(p, y.l, memo, w)
			} else {
				r = t.restrictHigh(p, y.r, memo, w)
			}
		}
	}
	memo[[2]trieID{p, c}] = r
	return r
}

// highJoin joins maps: a high word both map to the same key keeps it; one they map differently, or that only one
// maps, maps to conflict(h). Memoised per pair of nodes (callers keep one memo per conflict function).
type highJoin struct {
	t        *tries
	w        *work
	conflict func(h uint64) uint64
	joins    map[[2]trieID]trieID
	remaps   map[trieID]trieID
}

// remap is map n with every key replaced by its high word's conflict key: the same high words, so the same branches.
func (j *highJoin) remap(n trieID) trieID {
	if n == 0 {
		return 0
	}
	if r, ok := j.remaps[n]; ok {
		return r
	}
	j.w.Add(1)
	t := j.t
	x := t.nodes[n]
	var r trieID
	if x.kind == trieLeaf {
		r = t.leaf(j.conflict(x.key >> 32))
	} else {
		r = t.branch(x.key, x.bit, j.remap(x.l), j.remap(x.r))
	}
	j.remaps[n] = r
	return r
}

// join is the join of maps a and b.
func (j *highJoin) join(a, b trieID) trieID {
	switch {
	case a == b:
		return a
	case a == 0:
		return j.remap(b)
	case b == 0:
		return j.remap(a)
	}
	k := [2]trieID{min(a, b), max(a, b)}
	if u, ok := j.joins[k]; ok {
		return u
	}
	j.w.Add(1)
	t := j.t
	x, y := t.nodes[a], t.nodes[b]
	var u trieID
	switch {
	case x.kind == trieLeaf && y.kind == trieLeaf && x.key>>32 == y.key>>32:
		u = t.leaf(j.conflict(x.key >> 32))
	case x.kind == trieBranch && y.kind == trieBranch && x.bit == y.bit && x.key == y.key:
		u = t.branch(x.key, x.bit, j.join(x.l, y.l), j.join(x.r, y.r))
	case within(y, x):
		if y.key&x.bit == 0 {
			u = t.branch(x.key, x.bit, j.join(x.l, b), j.remap(x.r))
		} else {
			u = t.branch(x.key, x.bit, j.remap(x.l), j.join(x.r, b))
		}
	case within(x, y):
		if x.key&y.bit == 0 {
			u = t.branch(y.key, y.bit, j.join(a, y.l), j.remap(y.r))
		} else {
			u = t.branch(y.key, y.bit, j.remap(y.l), j.join(a, y.r))
		}
	default:
		u = t.merge(j.remap(a), j.remap(b), j.w)
	}
	j.joins[k] = u
	return u
}

// filterHigh is map n keeping the keys whose high word keep accepts, memoised per node.
func (t *tries) filterHigh(n trieID, keep func(h uint64) bool, memo map[trieID]trieID, w *work) trieID {
	if n == 0 {
		return 0
	}
	if r, ok := memo[n]; ok {
		return r
	}
	w.Add(1)
	x := t.nodes[n]
	var r trieID
	if x.kind == trieLeaf {
		if keep(x.key >> 32) {
			r = n
		}
	} else {
		r = t.branch(x.key, x.bit, t.filterHigh(x.l, keep, memo, w), t.filterHigh(x.r, keep, memo, w))
	}
	memo[n] = r
	return r
}

// members marks the objects below trie node n, visiting each node once.
func (a *fn) members(n trieID, visited map[trieID]bool, keep []bool) {
	if n == 0 || visited[n] {
		return
	}
	visited[n] = true
	a.w.Add(1)
	v := a.org.ss.t.nodes[n]
	if v.kind == trieLeaf {
		keep[v.key] = true
		return
	}
	a.members(v.l, visited, keep)
	a.members(v.r, visited, keep)
}
