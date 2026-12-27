package store

import (
	"bytes"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// KeyRange is one part of a generation-wide merged structure: the keys whose first Depth bits are
// those of Prefix (the remaining bits of Prefix are zero). The parts of a structure are the leaves of a prefix trie
// over its key digests, so they are disjoint and a function of the key set alone.
type KeyRange struct {
	Prefix model.KeyHash
	Depth  uint8
}

// keyBits is the number of bits of a key: the deepest a range can be.
const keyBits = 8 * len(model.KeyHash{})

// Contains reports whether key k is in r.
func (r KeyRange) Contains(k model.KeyHash) bool {
	full := int(r.Depth) / 8
	if !bytes.Equal(k[:full], r.Prefix[:full]) {
		return false
	}
	rest := r.Depth % 8
	if rest == 0 {
		return true
	}
	mask := byte(0xff) << (8 - rest)
	return k[full]&mask == r.Prefix[full]
}

// child is r's child on bit b (0 or 1).
func (r KeyRange) child(b byte) KeyRange {
	c := KeyRange{Prefix: r.Prefix, Depth: r.Depth + 1}
	if b == 1 {
		c.Prefix[r.Depth/8] |= 0x80 >> (r.Depth % 8)
	}
	return c
}

// Rows returns the row interval [lo, hi) of sorted keys inside r: two binary searches, no row is read beyond them.
func (r KeyRange) Rows(keys []model.KeyHash) (lo, hi int) {
	lo = sort.Search(len(keys), func(i int) bool { return bytes.Compare(keys[i][:], r.Prefix[:]) >= 0 })
	hi = lo + sort.Search(len(keys)-lo, func(i int) bool { return !r.Contains(keys[lo+i]) && bytes.Compare(keys[lo+i][:], r.Prefix[:]) > 0 })
	return lo, hi
}

// PartitionWork counts what Partition did: trie prefixes sized, binary searches run, and the most prefixes it held.
type PartitionWork struct {
	Prefixes int64
	Searches int64
	Stack    int
}

// Partition returns the parts of a merged structure built from sorted per-unit portions (each portion its keys in
// ascending order): the leaves of the prefix trie over their keys, a prefix split while its rows times rowBytes,
// plus what extra says the prefix's keys hold beyond their rows (nil: nothing), exceed bound; leaves without rows
// left out, in key order. A prefix's size is two binary searches per portion, so Partition reads no row and holds
// nothing per row or per portion: its stack is the prefixes still to size, at most two per trie level. The result
// depends on the keys and on extra alone, never on the order of the portions, width or claim. A single key whose
// size exceeds bound is one part (it cannot split).
func Partition(portions [][]model.KeyHash, rowBytes, bound int64, extra func(KeyRange) int64) ([]KeyRange, PartitionWork) {
	var out []KeyRange
	var w PartitionWork
	stack := []KeyRange{{}}
	for len(stack) > 0 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		w.Prefixes++
		var n int64
		for _, p := range portions {
			lo, hi := r.Rows(p)
			w.Searches += 2
			n += int64(hi - lo)
		}
		if n == 0 {
			continue
		}
		size := n * rowBytes
		if extra != nil {
			size += extra(r)
		}
		if size <= bound || int(r.Depth) == keyBits {
			out = append(out, r)
			continue
		}
		stack = append(stack, r.child(1), r.child(0)) // zero first: parts come out in key order
		w.Stack = max(w.Stack, len(stack))
	}
	return out, w
}

// MergeRange emits the rows of every portion inside r in key order, rows of one key by tie (nil: none), then in
// portion order: a bounded k-way merge holding one cursor per portion with rows in r. It returns the cursors it
// held. Each portion must be sorted by key and, within a key, by tie.
func MergeRange(portions [][]model.KeyHash, r KeyRange, tie func(ap, arow, bp, brow int) bool, emit func(portion, row int)) int {
	los := make([]int, len(portions))
	lens := make([]int, len(portions))
	for i, p := range portions {
		lo, hi := r.Rows(p)
		los[i], lens[i] = lo, hi-lo
	}
	held := 0
	for _, n := range lens {
		if n > 0 {
			held++
		}
	}
	merge(lens, func(a, b cursor) bool {
		ar, br := los[a.run]+a.row, los[b.run]+b.row
		if c := bytes.Compare(portions[a.run][ar][:], portions[b.run][br][:]); c != 0 || tie == nil {
			return c < 0
		}
		return tie(a.run, ar, b.run, br)
	}, func(c cursor) { emit(c.run, los[c.run]+c.row) })
	return held
}
