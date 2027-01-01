package link

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// canon is a unit's position in the canonical order every link output shares: repository units by their row of
// the lookup record (unit-table order), then external units by (kind, path).
type canon struct {
	ext  bool
	repo uint32
	kind model.LinkUnitKind
	path string
}

func canonLess(a, b canon) bool {
	if a.ext != b.ext {
		return !a.ext
	}
	if !a.ext {
		return a.repo < b.repo
	}
	if a.kind != b.kind {
		return a.kind < b.kind
	}
	return a.path < b.path
}

// canonOf maps a link output's unit rows to canonical positions.
func canonOf(units *model.LinkUnits, strs *model.Strings, repoRow func(unitID) (uint32, bool)) []canon {
	out := make([]canon, len(units.Path))
	for i := range units.Path {
		id := unitID{path: strs.At(units.Path[i]), config: strs.At(units.Config[i]), variant: strs.At(units.Variant[i]), dir: strs.At(units.Dir[i]), kind: units.Kind[i]}
		if r, ok := repoRow(id); ok && id.kind == model.LinkUnitRepo {
			out[i] = canon{repo: r}
			continue
		}
		out[i] = canon{ext: true, kind: id.kind, path: id.path}
	}
	return out
}

func refLess(ca, cb canon, a, b model.FullRef) int {
	if canonLess(ca, cb) {
		return -1
	}
	if canonLess(cb, ca) {
		return 1
	}
	if c := bytes.Compare(a.Key[:], b.Key[:]); c != 0 {
		return c
	}
	switch {
	case a.Sub < b.Sub:
		return -1
	case a.Sub > b.Sub:
		return 1
	}
	return 0
}

// edgeCmp orders edges by (source, kind, target, aux) or, bySrc false, by (target, kind, source, aux).
func edgeCmp(cs []canon, a, b *edge, bySrc bool) int {
	pa, pb, qa, qb := a.src, b.src, a.dst, b.dst
	if !bySrc {
		pa, pb, qa, qb = a.dst, b.dst, a.src, b.src
	}
	if c := refLess(cs[pa.Unit], cs[pb.Unit], pa, pb); c != 0 {
		return c
	}
	if a.kind != b.kind {
		if a.kind < b.kind {
			return -1
		}
		return 1
	}
	if c := refLess(cs[qa.Unit], cs[qb.Unit], qa, qb); c != 0 {
		return c
	}
	switch {
	case a.aux < b.aux:
		return -1
	case a.aux > b.aux:
		return 1
	}
	return 0
}

// stableSorted is rows in the order of cmp, equal ones as they were. It sorts their positions, by position where cmp is
// even: a stable sort in place moves the rows many times over.
func stableSorted[T any](rows []T, cmp func(a, b *T) int) []T {
	at := make([]int, len(rows))
	for i := range at {
		at[i] = i
	}
	slices.SortFunc(at, func(i, j int) int {
		if c := cmp(&rows[i], &rows[j]); c != 0 {
			return c
		}
		return i - j
	})
	out := make([]T, len(rows))
	for i, x := range at {
		out[i] = rows[x]
	}
	return out
}

// repoRow returns the repository row of a unit identity.
func (lk *lookup) repoRow(id unitID) (uint32, bool) {
	if lk.byID == nil {
		lk.byID = map[unitID]uint32{}
		for i := 0; i < len(lk.r.Units.Path); i++ {
			if lk.r.Units.Kind[i] == model.LinkUnitRepo {
				lk.byID[lk.unitID(uint32(i))] = uint32(i)
			}
		}
	}
	r, ok := lk.byID[id]
	return r, ok
}

// finish writes the unit's links blobs — per body part its outgoing blob (every edge its bodies produced), per
// (target unit, part) an incoming blob (the edges whose other end is in that unit) — and its portion blob (its
// portions, its tables with the call rows for the call layer, its incoming list), then encodes its output head: the
// parts' blob addresses, the portion blob's and the counters. A lookup outside the unit's touches fails it.
func (l *linker) finish(ctx context.Context, rd store.Reader, name string, scan *model.LinkScan, parts int) ([]byte, error) {
	for _, e := range l.edges {
		if e.kind.Implicit() {
			// An implicit kind is a column of another table (its reverse is built from it), never an edge row.
			return nil, fmt.Errorf("%w: link produced an edge row of implicit kind %v", store.ErrCorrupt, e.kind)
		}
	}
	cs := canonOf(&l.out.Units, &l.out.Strings, l.lk.repoRow)
	ids := make([]unitID, len(l.out.Units.Path))
	for i := range ids {
		u := &l.out.Units
		ids[i] = unitID{path: l.out.Strings.At(u.Path[i]), config: l.out.Strings.At(u.Config[i]), variant: l.out.Strings.At(u.Variant[i]),
			dir: l.out.Strings.At(u.Dir[i]), kind: u.Kind[i]}
	}
	l.edges = stableSorted(l.edges, func(a, b *edge) int { return edgeCmp(cs, a, b, true) })
	var dedup []edge
	for i := range l.edges {
		if i > 0 && edgeCmp(cs, &l.edges[i], &l.edges[i-1], true) == 0 && l.edges[i].part == l.edges[i-1].part {
			continue
		}
		dedup = append(dedup, l.edges[i])
	}
	l.edges = dedup
	outs := make([][]edge, parts)
	type inKey struct{ target, part uint32 }
	byTarget := map[inKey][]edge{}
	for _, e := range l.edges {
		if int(e.part) < parts {
			outs[e.part] = append(outs[e.part], e)
		}
		other := e.dst.Unit
		if other == 0 {
			other = e.src.Unit
		}
		if other != 0 && ids[other].kind == model.LinkUnitRepo {
			k := inKey{other, e.part}
			byTarget[k] = append(byTarget[k], e)
		}
		if layerRow(e.kind) {
			c := &l.out.Calls
			c.Kind, c.Src, c.Dst, c.Aux = append(c.Kind, e.kind), append(c.Src, e.src), append(c.Dst, e.dst), append(c.Aux, e.aux)
			c.Prov, c.Reason, c.Part = append(c.Prov, e.prov), append(c.Reason, e.reason), append(c.Part, e.part)
		}
	}
	nameKeys := make([][2]any, 0, len(l.names))
	for k := range l.names {
		nameKeys = append(nameKeys, k)
	}
	sort.Slice(nameKeys, func(i, j int) bool {
		a, b := nameKeys[i], nameKeys[j]
		if a[0].(uint32) != b[0].(uint32) {
			return a[0].(uint32) < b[0].(uint32)
		}
		ka, kb := a[1].(model.KeyHash), b[1].(model.KeyHash)
		return bytes.Compare(ka[:], kb[:]) < 0
	})
	for _, k := range nameKeys {
		n := &l.out.Names
		v := l.names[k]
		n.Unit, n.Key, n.Recv, n.Name = append(n.Unit, k[0].(uint32)), append(n.Key, k[1].(model.KeyHash)), append(n.Recv, l.in.Intern(v.recv)), append(n.Name, l.in.Intern(v.name))
		n.Overload = append(n.Overload, optStr(l.in, v.overload))
		n.Tier = append(n.Tier, l.tiers[k])
	}
	for p := 0; p < parts; p++ {
		as, err := l.shards(ctx, rd, ids[0], ids, outs[p])
		if err != nil {
			return nil, err
		}
		l.head.Parts.Links = append(l.head.Parts.Links, as...)
		l.head.Parts.LinkShards = append(l.head.Parts.LinkShards, uint32(len(as)))
	}
	keys := make([]inKey, 0, len(byTarget))
	for k := range byTarget {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if canonLess(cs[a.target], cs[b.target]) || canonLess(cs[b.target], cs[a.target]) {
			return canonLess(cs[a.target], cs[b.target])
		}
		return a.part < b.part
	})
	var ins []inBlob
	for _, k := range keys {
		es := stableSorted(byTarget[k], func(a, b *edge) int { return edgeCmp(cs, a, b, false) })
		as, err := l.shards(ctx, rd, ids[k.target], ids, es)
		if err != nil {
			return nil, err
		}
		for sh, a := range as {
			ins = append(ins, inBlob{target: ids[k.target], part: k.part, shard: uint32(sh), addr: a})
		}
	}
	l.counts.Add(run.CountLinkRows, "", int64(len(l.edges)))
	var err error
	if l.head.Portions, err = l.putPortions(ctx, rd, scan, incomingList(ids[0], ins)); err != nil {
		return nil, err
	}
	if l.head.Aggregate, err = l.putAggregate(ctx, rd); err != nil {
		return nil, err
	}
	if err := l.lk.touchErr(name); err != nil {
		return nil, run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%v", err)
	}
	rows, err := store.CounterRowsOf(l.counts, model.NewInterner(&l.head.Strings))
	if err != nil {
		return nil, err
	}
	l.head.Counts = rows
	b := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	if err := b.Add(store.SecLinkOutput, 0, 0, &l.head); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// ShardRows is the link-row shard bound (capacity.LinkShardRows, partitioning). Only tests change it (not in
// parallel: TestShardsNeverDrop lowers it for its duration); a change is a change of the stored output's
// partitioning only, never of its rows.
var ShardRows = int(capacity.Constant(capacity.LinkShardRows))

// shards writes the sorted rows es as links blobs of at most ShardRows rows each, contiguous in key order, every row
// in exactly one shard (nothing is dropped for size), and returns their addresses; no rows still write one empty
// shard, so every part and target has a blob. Each shard has its own unit, key and name tables (row 0 is self).
func (l *linker) shards(ctx context.Context, rd store.Reader, self unitID, ids []unitID, es []edge) ([]store.Addr, error) {
	var out []store.Addr
	for lo := 0; lo == 0 || lo < len(es); lo += ShardRows {
		hi := min(lo+ShardRows, len(es))
		t := newTable(self)
		for _, e := range es[lo:hi] {
			t.add(e, ids, l.names, l.tiers, l.published)
		}
		data, err := t.bytes()
		if err != nil {
			return nil, err
		}
		a, err := l.put(ctx, rd, store.KindLinks, data)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
		l.counts.Add(run.CountLinkShards, "", 1)
		l.counts.Add(run.CountLargestShardRows, "", int64(hi-lo))
	}
	return out, nil
}

// readOutput views a unit's link output.
func readOutput(out []byte) (*store.LinkOutput, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecLinkOutput)
	if !ok {
		return nil, store.ErrCorrupt
	}
	var o store.LinkOutput
	return &o, b.View(i, store.SecLinkOutput, &o)
}
