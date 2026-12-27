package link

import (
	"bytes"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// fallbackReadBytes are the stored bytes of one value-posting key a fallback node reads, from the node portion's row
// layout (model.FallbackReads): the node's row 4, the key, the methods flag 1.
const fallbackReadBytes = 4 + int64(len(model.KeyHash{})) + 1

// fallbackReadSizes are the stored bytes the fallback nodes of a key range of node requests take beyond their
// request rows: per distinct fallback request of the link units' portions, fallbackReadBytes for every posting key
// its node reads (fallbackPostings: one for a signature or an argument count, two with a member name).
// The ranges of node requests are cut by this size too, since a range of requests is also the range of its nodes.
// It is read from the request rows alone, the same at every width and claim.
func fallbackReadSizes(views []*portionView) func(store.KeyRange) int64 {
	size := map[model.KeyHash]int64{}
	for _, v := range views {
		if v == nil {
			continue
		}
		r := v.reqs
		for q, k := range r.Key {
			if _, seen := size[k]; seen || r.Kind[q] != model.RequestFallback {
				continue
			}
			reads := fallbackPostings(k, fallbackReq{basis: r.Basis[q], arity: r.Arity[q], name: optAt(&r.Strings, r.Name[q])})
			size[k] = int64(len(reads)) * fallbackReadBytes
		}
	}
	keys := make([]model.KeyHash, 0, len(size))
	for k := range size {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return bytes.Compare(keys[i][:], keys[j][:]) < 0 })
	upTo := make([]int64, len(keys)+1) // upTo[i]: the size of keys[:i]
	for i, k := range keys {
		upTo[i+1] = upTo[i] + size[k]
	}
	return func(r store.KeyRange) int64 {
		lo, hi := r.Rows(keys)
		return upTo[hi] - upTo[lo]
	}
}
