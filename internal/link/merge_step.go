package link

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// structure is a generation-wide structure merged from the link units' portions.
type structure uint8

const (
	structMethods   structure = iota // method postings
	structValues                     // value postings
	structRequests                   // node requests
	structIndex                      // the value index: posting key → units
	structLayouts                    // layout postings: type key → the types it holds in place
	structConsts                     // constant postings
	structHierarchy                  // hierarchy postings: a declaration → its subtypes, overrides, completeness
	structCount
)

var structNames = [structCount]string{"method postings", "value postings", "node requests", "value index", "layout postings", "constant postings", "hierarchy postings"}

// rowBytes are the bytes of one row of each structure's range part at worst, the row size its parts are sized
// with: its fixed columns (strings, the unit table and an interface request's methods come on top, at most a
// constant per row and bounded by the portions' own).
var rowBytes = [structCount]int64{
	3*int64(len(model.KeyHash{})) + 7*4 + 1,
	2*int64(len(model.KeyHash{})) + 4,
	2*int64(len(model.KeyHash{})) + 1 + 5*4 + 2 + 8,
	int64(len(model.KeyHash{})) + 1 + 4 + 4 + 4, // a key of its own: key, kind, first and count, and the unit entry
	2*int64(len(model.KeyHash{})) + 1,
	2*int64(len(model.KeyHash{})) + 4 + 3,
	3*int64(len(model.KeyHash{})) + 4 + 3,
}

// Range is one merge unit of MergeStep: a key range of one structure, and the link units whose portions have rows in
// it.
type Range struct {
	kind    structure
	r       store.KeyRange
	sources []int // units whose portions have rows in r, in units order
}

// Merged is what MergeStep's units produced: per structure its ranges in key order, and per range the address of
// its part (zero for a failed range unit, with its reason).
type Merged struct {
	Ranges [structCount][]store.KeyRange
	Parts  [structCount][]store.Addr
	Absent [structCount][]model.Reason
}

// part returns the index of the range of structure s holding key k, or -1.
func (m *Merged) part(s structure, k model.KeyHash) int {
	rs := m.Ranges[s]
	lo, hi := 0, len(rs)
	for lo < hi {
		mid := (lo + hi) / 2
		if rs[mid].Contains(k) {
			return mid
		}
		if string(rs[mid].Prefix[:]) < string(k[:]) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return -1
}

// portionKeys are the sorted keys of one structure of a portion view.
func portionKeys(v *portionView, s structure) []model.KeyHash {
	switch s {
	case structMethods:
		return v.methods.Key
	case structValues:
		return v.values.Sig
	case structRequests:
		return v.reqs.Key
	case structIndex:
		return v.keys.Key
	case structLayouts:
		return v.layouts.Type
	case structConsts:
		return v.consts.Type
	case structHierarchy:
		return v.hier.Key
	case structCount:
	}
	return nil
}

// linkPortions maps the portions of every link unit that did not fail (nil for a failed one); release closes them.
func linkPortions(ctx context.Context, rd store.Reader, links []run.Result) ([]*portionView, func() error, error) {
	views := make([]*portionView, len(links))
	release := func() error {
		var errs []error
		for _, v := range views {
			if v != nil {
				errs = append(errs, v.close())
			}
		}
		return errors.Join(errs...)
	}
	for i, r := range links {
		if r.State == run.StateFailed {
			continue
		}
		o, err := readOutput(r.Output)
		if err != nil {
			return nil, nil, errors.Join(fmt.Errorf("%s: %w", r.ID.Name, err), release())
		}
		v, err := openPortions(ctx, rd, o.Portions)
		if err != nil {
			return nil, nil, errors.Join(fmt.Errorf("%s: %w", r.ID.Name, err), release())
		}
		if v.methods == nil || v.values == nil || v.reqs == nil || v.keys == nil || v.taken == nil || v.digests == nil || v.layouts == nil ||
			v.hier == nil {
			return nil, nil, errors.Join(fmt.Errorf("%w: %s: portions incomplete", store.ErrCorrupt, r.ID.Name), release())
		}
		for s := structure(0); s < structCount; s++ {
			if len(digestsOf(v, s)) != len(portionKeys(v, s))+1 {
				return nil, nil, errors.Join(fmt.Errorf("%w: %s: %s digests differ from its rows", store.ErrCorrupt, r.ID.Name, structNames[s]), release())
			}
		}
		views[i] = v
	}
	return views, release, nil
}

// MergeStep plans the merges of the link units' portions (links[i] is unit i's link result): per structure (method
// postings, value postings, node requests, the value index) one unit per key-range part, the parts the leaves of the
// prefix trie at PartBytes (store.Partition: a function of the key set; the node requests' also of the posting keys
// their fallback nodes read, fallbackReadSizes, since a range of requests is also the range of its nodes). The
// value-posting parts are published as the generation's value sets (Merged.table). A range unit's key lists, per link unit with
// rows in the range, the unit's identity and the digest of those rows, read from the portion's cumulative digests
// without reading a row (model.PortionDigests): it re-runs only when one of them changed. A
// value-index part names units by their generation unit number, so its key holds each source's number too.
func MergeStep(ctx context.Context, in Input, links []run.Result) (run.Step, []Range, error) {
	stamp, err := stamp()
	if err != nil {
		return run.Step{}, nil, err
	}
	views, release, err := linkPortions(ctx, in.Reader, links)
	if err != nil {
		return run.Step{}, nil, err
	}
	st := run.Step{Stage: model.StageLink, Phase: "merge", Memory: capacity.ResolveMemory}
	var plan []Range
	bound := capacity.Constant(capacity.PartBytes)
	for s := structure(0); s < structCount; s++ {
		keys := make([][]model.KeyHash, len(views))
		for i, v := range views {
			if v != nil {
				keys[i] = portionKeys(v, s)
			}
		}
		var extra func(store.KeyRange) int64
		if s == structRequests {
			extra = fallbackReadSizes(views)
		}
		ranges, _ := store.Partition(keys, rowBytes[s], bound, extra)
		for _, r := range ranges {
			rg := Range{kind: s, r: r}
			parts := append([][]byte{[]byte("link merge " + structNames[s]), r.Prefix[:], {r.Depth}, capacity.KeyOf(capacity.PartBytes)}, stamp...)
			var cost int64
			for i, v := range views {
				if v == nil {
					continue
				}
				lo, hi := r.Rows(keys[i])
				if lo == hi {
					continue
				}
				rg.sources = append(rg.sources, i)
				parts = append(parts, []byte(in.Units[i].Name), rangeDigest(v, s, lo, hi))
				if s == structIndex {
					parts = append(parts, []byte(fmt.Sprint(i)))
				}
				cost += int64(hi-lo) * rowBytes[s]
			}
			key := run.KeyOf(parts...)
			plan = append(plan, rg)
			st.Units = append(st.Units, run.Spec{
				ID:   run.UnitID{Step: model.StageLink, Kind: run.UnitPart, Name: rangeName(s, r)},
				Cost: 2 * cost,
				Key:  func([]run.Result) (run.Key, error) { return key, nil },
				Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
					return mergeRange(ctx, in, links, rg)
				},
				Reuse: storedCheck(in.Reader, mergeHolds),
				Holds: mergeHolds,
			})
		}
	}
	return st, plan, release()
}

// mergeHolds is what a merge unit's output names that its reuse reads: the merged range part it is the address of.
func mergeHolds(out []byte) ([][32]byte, error) { return blobsHeld(store.Addr(out)), nil }

// rangeName names a range unit: its structure and its prefix (hex, then the depth in bits).
func rangeName(s structure, r store.KeyRange) string {
	return fmt.Sprintf("%s %s/%d", structNames[s], hex.EncodeToString(r.Prefix[:(int(r.Depth)+7)/8]), r.Depth)
}

// mergeRange merges range rg of its structure from the portions of its source units into one part blob, puts it
// and returns its address.
func mergeRange(ctx context.Context, in Input, links []run.Result, rg Range) ([]byte, error) {
	src := make([]run.Result, len(links))
	for i := range src {
		src[i] = run.Result{State: run.StateFailed} // only the range's sources are read
	}
	for _, i := range rg.sources {
		src[i] = links[i]
	}
	views, release, err := linkPortions(ctx, in.Reader, src)
	if err != nil {
		return nil, err
	}
	keys := make([][]model.KeyHash, len(views))
	vs := make([]*portionView, len(views))
	for i, v := range views {
		if v != nil {
			keys[i], vs[i] = portionKeys(v, rg.kind), v
		}
	}
	kind := store.KindPortion
	if rg.kind == structIndex {
		kind = store.KindIndex
	}
	b := store.NewBuilder(kind, store.NewStamps(0))
	var aerr error
	switch rg.kind {
	case structMethods:
		aerr = b.Add(store.SecMethodPostings, 0, 0, mergeMethods(vs, keys, rg.r))
	case structValues:
		aerr = b.Add(store.SecValuePostings, 0, 0, mergeValues(vs, keys, rg.r))
	case structRequests:
		aerr = b.Add(store.SecNodeRequests, 0, 0, mergeRequests(vs, keys, rg.r))
	case structIndex:
		aerr = b.Add(store.SecGenIndex, 0, 0, mergeIndex(vs, keys, rg.r))
	case structLayouts:
		aerr = b.Add(store.SecLayoutPostings, 0, 0, mergeLayouts(vs, keys, rg.r))
	case structConsts:
		aerr = b.Add(store.SecConstPostings, 0, 0, mergeConsts(vs, keys, rg.r))
	case structHierarchy:
		aerr = b.Add(store.SecHierarchyPostings, 0, 0, mergeHierarchy(vs, keys, rg.r))
	case structCount:
		aerr = fmt.Errorf("merge of an invalid structure")
	}
	if err := errors.Join(aerr, release()); err != nil {
		return nil, err
	}
	data, err := b.Bytes()
	if err != nil {
		return nil, err
	}
	a, _, err := putBlob(ctx, in.Reader, data)
	if err != nil {
		return nil, err
	}
	return a[:], nil
}

// Table is structure s's range parts as the manifest lists them.
func (m *Merged) table(s structure) store.RangeTable {
	var t store.RangeTable
	for i, r := range m.Ranges[s] {
		t.Prefix, t.Depth = append(t.Prefix, r.Prefix), append(t.Depth, r.Depth)
		t.Addr, t.Absent = append(t.Addr, m.Parts[s][i]), append(t.Absent, m.Absent[s][i])
	}
	return t
}

// MergedOf reads MergeStep's results into the merged structures' parts: a failed range unit's part is absent with
// its reason.
func MergedOf(plan []Range, res []run.Result) (*Merged, error) {
	if len(plan) != len(res) {
		return nil, fmt.Errorf("%d merge ranges but %d results", len(plan), len(res))
	}
	m := &Merged{}
	for i, rg := range plan {
		var a store.Addr
		reason := model.ReasonInvalid
		switch {
		case res[i].State == run.StateFailed:
			reason = res[i].Err.Reason
		case len(res[i].Output) != len(a):
			return nil, fmt.Errorf("%w: %s: output is not a part address", store.ErrCorrupt, res[i].ID.Name)
		default:
			copy(a[:], res[i].Output)
		}
		s := rg.kind
		m.Ranges[s], m.Parts[s], m.Absent[s] = append(m.Ranges[s], rg.r), append(m.Parts[s], a), append(m.Absent[s], reason)
	}
	return m, nil
}
