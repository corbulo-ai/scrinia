package across

import (
	"math"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

func unlimited() *work { return &work{max: math.MaxUint64} }

// rng is a fixed pseudo-random sequence (splitmix64): the same keys on every run.
type rng struct{ s uint64 }

func (r *rng) Uint64() uint64 {
	r.s += 0x9e3779b97f4a7c15
	z := r.s
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return z ^ z>>31
}

func (r *rng) Intn(n int) int { return int(r.Uint64() % uint64(n)) }

func (r *rng) Shuffle(n int, swap func(i, j int)) {
	for i := n - 1; i > 0; i-- {
		swap(i, r.Intn(i+1))
	}
}

// randomKeys are n keys drawn from dense small values and from sparse values with high bits set, so branches form at
// every bit position.
func randomKeys(rng *rng, n int) []uint64 {
	out := make([]uint64, n)
	for i := range out {
		switch rng.Intn(3) {
		case 0:
			out[i] = uint64(rng.Intn(64))
		case 1:
			out[i] = rng.Uint64()
		default:
			out[i] = uint64(rng.Intn(4))<<62 | uint64(rng.Intn(16))
		}
	}
	return out
}

// build is the trie of the keys, inserted one by one in the given order.
func build(t *tries, keys []uint64) trieID {
	r := trieID(0)
	for _, k := range keys {
		r = t.merge(r, t.leaf(k), unlimited())
	}
	return r
}

// contents is trie n's keys, checked to be iterated in ascending order and counted right.
func contents(t *testing.T, tr *tries, n trieID) map[uint64]bool {
	out := map[uint64]bool{}
	var keys []uint64
	tr.each(n, unlimited(), func(k uint64) { out[k], keys = true, append(keys, k) })
	require.True(t, sort.SliceIsSorted(keys, func(i, j int) bool { return keys[i] < keys[j] }), "iterated in key order")
	require.Equal(t, len(out), tr.len(n))
	return out
}

// A trie is canonical: the same keys give the same node whatever the insertion order or the grouping of the merges.
func TestTrieCanonical(t *testing.T) {
	rng := &rng{s: 1}
	tr := newTries()
	for round := 0; round < 200; round++ {
		keys := randomKeys(rng, rng.Intn(40))
		want := build(tr, keys)
		shuffled := append([]uint64(nil), keys...)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		require.Equal(t, want, build(tr, shuffled))
		h := len(shuffled) / 2
		require.Equal(t, want, tr.merge(build(tr, shuffled[:h]), build(tr, shuffled[h:]), unlimited()))
		repeated := append(append([]uint64(nil), shuffled...), keys...)
		require.Equal(t, want, build(tr, repeated))
	}
}

// A trie built in one pass over sorted keys is the node merging them one by one reaches, and charges one unit per node
// it makes (at most two per key).
func TestTrieFromSorted(t *testing.T) {
	rng := &rng{s: 3}
	tr := newTries()
	require.Equal(t, trieID(0), tr.fromSorted(nil, unlimited()))
	for round := 0; round < 300; round++ {
		keys := randomKeys(rng, rng.Intn(60))
		want := build(tr, keys)
		set := map[uint64]bool{}
		for _, k := range keys {
			set[k] = true
		}
		sorted := make([]uint64, 0, len(set))
		for k := range set {
			sorted = append(sorted, k)
		}
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		w := unlimited()
		require.Equal(t, want, tr.fromSorted(sorted, w))
		require.LessOrEqual(t, w.n, uint64(2*len(sorted)))
	}
}

// A union holds exactly the keys of both sides, on random tries, overlapping or not.
func TestTrieUnion(t *testing.T) {
	rng := &rng{s: 2}
	tr := newTries()
	for round := 0; round < 300; round++ {
		ka, kb := randomKeys(rng, rng.Intn(30)), randomKeys(rng, rng.Intn(30))
		if rng.Intn(2) == 0 {
			kb = append(kb, ka[:len(ka)/2]...)
		}
		want := map[uint64]bool{}
		for _, k := range append(append([]uint64(nil), ka...), kb...) {
			want[k] = true
		}
		require.Equal(t, want, contents(t, tr, tr.merge(build(tr, ka), build(tr, kb), unlimited())))
	}
}

// Adding members one by one makes O(log n) nodes per add and charges O(log n) work per add: n adds of dense keys (n,
// 2n, 4n, 8n) grow the node table and the work by at most 2·(1 + 1/log2 n) per doubling plus slack, never quadratic.
func TestTrieGrowth(t *testing.T) {
	measure := func(n int) (nodes, work float64) {
		tr := newTries()
		w := unlimited()
		r := trieID(0)
		for k := 0; k < n; k++ {
			r = tr.merge(r, tr.leaf(uint64(k)), w)
		}
		require.Equal(t, n, tr.len(r))
		return float64(len(tr.nodes)), float64(w.n)
	}
	sizes := []int{1024, 2048, 4096, 8192}
	var nodes, work []float64
	for _, n := range sizes {
		x, y := measure(n)
		require.LessOrEqual(t, x, float64(n)*(math.Log2(float64(n))+2), "nodes ≤ n·(log2 n + 2) at n=%d", n)
		nodes, work = append(nodes, x), append(work, y)
	}
	for i := 1; i < len(sizes); i++ {
		bound := 2 * (1 + 1/math.Log2(float64(sizes[i-1]))) * 1.02
		require.LessOrEqual(t, nodes[i]/nodes[i-1], bound, "nodes %v", nodes)
		require.LessOrEqual(t, work[i]/work[i-1], bound, "work %v", work)
	}
}
