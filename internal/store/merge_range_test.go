package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// key is a deterministic digest key: the first 16 bytes of SHA-256(i).
func key(i int) model.KeyHash {
	h := sha256.Sum256(binary.LittleEndian.AppendUint64(nil, uint64(i)))
	var k model.KeyHash
	copy(k[:], h[:])
	return k
}

// minimalTrie is the partition computed directly over the sorted union of the keys (an independent statement of
// the rule): a prefix is a leaf when its rows fit bound, or when it is a single key.
func minimalTrie(all []model.KeyHash, rowBytes, bound int64) []KeyRange {
	var out []KeyRange
	var walk func(r KeyRange, keys []model.KeyHash)
	walk = func(r KeyRange, keys []model.KeyHash) {
		if len(keys) == 0 {
			return
		}
		if int64(len(keys))*rowBytes <= bound || int(r.Depth) == keyBits {
			out = append(out, r)
			return
		}
		z, o := r.child(0), r.child(1)
		cut := sort.Search(len(keys), func(i int) bool { return bytes.Compare(keys[i][:], o.Prefix[:]) >= 0 })
		walk(z, keys[:cut])
		walk(o, keys[cut:])
	}
	walk(KeyRange{}, all)
	return out
}

// TestMergeMemoryBound: a merge of 10⁴ portions holds at most one cursor per portion and one output part per range;
// the partition equals the minimal trie at the bound, is independent of portion order, and the ranges' merges are
// every row exactly once, in order.
func TestMergeMemoryBound(t *testing.T) {
	t.Parallel()
	const portions, perPortion, rowBytes, bound = 10_000, 6, 32, 32 * 1024
	ps := make([][]model.KeyHash, portions)
	var all []model.KeyHash
	for p := range ps {
		for r := 0; r < perPortion; r++ {
			k := key(p*perPortion + r)
			if r == 0 {
				k = key(7) // a key every portion holds: its rows exceed the bound, so it is one part alone
			}
			ps[p] = append(ps[p], k)
			all = append(all, k)
		}
		sort.Slice(ps[p], func(i, j int) bool { return bytes.Compare(ps[p][i][:], ps[p][j][:]) < 0 })
	}
	sort.Slice(all, func(i, j int) bool { return bytes.Compare(all[i][:], all[j][:]) < 0 })

	parts, work := Partition(ps, rowBytes, bound, nil)
	require.Equal(t, minimalTrie(all, rowBytes, bound), parts)
	require.Greater(t, len(parts), 1)
	require.LessOrEqual(t, work.Searches, 2*work.Prefixes*portions, "two binary searches per portion and prefix, no row read")
	require.LessOrEqual(t, work.Stack, 2*keyBits, "it holds at most two prefixes per trie level, nothing per portion")

	reversed := make([][]model.KeyHash, portions)
	for i := range ps {
		reversed[i] = ps[portions-1-i]
	}
	again, _ := Partition(reversed, rowBytes, bound, nil)
	require.Equal(t, parts, again, "the partition is a function of the key set")

	var merged []model.KeyHash
	for _, r := range parts {
		var out []model.KeyHash
		held := MergeRange(ps, r, nil, func(p, row int) { out = append(out, ps[p][row]) })
		require.LessOrEqual(t, held, portions, "one cursor per portion")
		if len(out) > 1 && out[0] != out[len(out)-1] {
			require.LessOrEqual(t, int64(len(out))*rowBytes, int64(bound), "one output part within the bound")
		}
		for _, k := range out {
			require.True(t, r.Contains(k))
		}
		merged = append(merged, out...)
	}
	require.Equal(t, all, merged, "every row once, in key order")
}

// TestPartitionCountsWhatKeysHoldBeyondTheirRows: a key that holds bytes beyond its rows (a node request's node)
// splits its prefix by them: 64 keys of one 32-byte row each fit one part of 4 KiB, and are one part alone; when
// each holds 1 KiB more, a part holds at most three of them (3 × 1,056 ≤ 4,096 < 4 × 1,056), and the parts still
// cover every key once, in order.
func TestPartitionCountsWhatKeysHoldBeyondTheirRows(t *testing.T) {
	t.Parallel()
	const rowBytes, bound, held = 32, 4096, 1024
	keys := make([]model.KeyHash, 64)
	for i := range keys {
		keys[i] = key(i)
	}
	sort.Slice(keys, func(i, j int) bool { return bytes.Compare(keys[i][:], keys[j][:]) < 0 })
	plain, _ := Partition([][]model.KeyHash{keys}, rowBytes, bound, nil)
	require.Equal(t, []KeyRange{{}}, plain)

	parts, _ := Partition([][]model.KeyHash{keys}, rowBytes, bound, func(r KeyRange) int64 {
		lo, hi := r.Rows(keys)
		return int64(hi-lo) * held
	})
	next := 0
	for _, r := range parts {
		lo, hi := r.Rows(keys)
		require.Equal(t, next, lo, "the parts cover the keys in order")
		require.Positive(t, hi-lo)
		require.LessOrEqual(t, hi-lo, 3)
		next = hi
	}
	require.Equal(t, len(keys), next)
	require.GreaterOrEqual(t, len(parts), 22, "64 keys, at most three a part")
}
