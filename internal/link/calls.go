package link

import (
	"bytes"
	"compress/flate"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// callKinds are the edge kinds of calls.
var callKinds = map[model.EdgeKind]bool{model.EdgeKStatic: true, model.EdgeKInterface: true, model.EdgeKFuncValue: true, model.EdgeKFallback: true}

// end is a call-layer endpoint: a repository callable (generation unit position, unit-wide index) or an external
// declaration or node.
type end struct {
	unit int // repository unit position; -1 for an external end
	idx  uint32
	ext  extEnd
}

type extEnd struct {
	id   unitID
	key  model.KeyHash
	recv string
	name string
}

func endLess(a, b end) bool {
	if (a.unit < 0) != (b.unit < 0) {
		return a.unit >= 0
	}
	if a.unit >= 0 {
		return a.unit < b.unit || a.unit == b.unit && a.idx < b.idx
	}
	if a.ext.id.kind != b.ext.id.kind {
		return a.ext.id.kind < b.ext.id.kind
	}
	if a.ext.id.path != b.ext.id.path {
		return a.ext.id.path < b.ext.id.path
	}
	return bytes.Compare(a.ext.key[:], b.ext.key[:]) < 0
}

// callRow is one aggregated call row seen from one callable.
type callRow struct {
	other end
	kind  model.EdgeKind
	aux   uint32
	sites uint32
	exact bool
}

func rowKey(e end, kind model.EdgeKind, aux uint32) [3]any {
	if e.unit >= 0 {
		return [3]any{[2]int{e.unit, int(e.idx)}, kind, aux & model.AuxCreation}
	}
	return [3]any{[2]any{e.ext.id, e.ext.key}, kind, aux & model.AuxCreation}
}

// unitCalls is one unit's share of the call layer under construction: per callable its rows both ways and its
// caller-set facts.
type unitCalls struct {
	keys   []model.KeyHash
	at     map[model.KeyHash]uint32 // callable key → unit-wide index
	flags  []uint8
	compl  []model.Completeness
	reason []model.Reason
	open   []uint32
	fwd    map[uint32]map[[3]any]*callRow
	rev    map[uint32]map[[3]any]*callRow
}

func newUnitCalls(cs *model.ScanCallables) *unitCalls {
	n := len(cs.Key)
	c := &unitCalls{keys: cs.Key, at: make(map[model.KeyHash]uint32, n), flags: append([]uint8(nil), cs.Flags...),
		compl: make([]model.Completeness, n), reason: make([]model.Reason, n), open: make([]uint32, n),
		fwd: map[uint32]map[[3]any]*callRow{}, rev: map[uint32]map[[3]any]*callRow{}}
	for i, k := range cs.Key {
		c.at[k] = uint32(i)
		c.compl[i] = model.CompletenessExact
	}
	return c
}

func add(m map[uint32]map[[3]any]*callRow, i uint32, other end, kind model.EdgeKind, aux uint32, exact bool) {
	if m[i] == nil {
		m[i] = map[[3]any]*callRow{}
	}
	k := rowKey(other, kind, aux)
	r, ok := m[i][k]
	if !ok {
		r = &callRow{other: other, kind: kind}
		m[i][k] = r
	}
	r.aux |= aux
	r.sites++
	r.exact = r.exact || exact
}

// mark opens callable i's caller set with reason r unless it is already open.
func (c *unitCalls) mark(i uint32, r model.Reason) {
	if c.compl[i] == model.CompletenessExact {
		c.compl[i], c.reason[i] = model.CompletenessOpen, r
	}
}

// count adds the unit's call-layer counters.
func (c *unitCalls) count(counts run.Counts) {
	var exactPairs, openPairs int64
	for _, rows := range c.fwd {
		for _, r := range rows {
			if r.exact {
				exactPairs++
			} else {
				openPairs++
			}
		}
	}
	counts.Add(run.CountLayerPairsExact, "", exactPairs)
	counts.Add(run.CountLayerPairsOpen, "", openPairs)
	counts.Add(run.CountLayerCallables, "", int64(len(c.compl)))
	for i := range c.compl {
		if c.compl[i] == model.CompletenessExact {
			counts.Add(run.CountCallersClosed, "", 1)
		} else {
			counts.Add(run.CountCallersOpen, c.reason[i].String(), 1)
		}
	}
}

// portionBuilder encodes ends against a portion's own unit and external tables.
type portionBuilder struct {
	p    *model.CallPortion
	in   *model.Interner
	ids  []unitID // the generation's units by position
	rows map[unitID]uint32
	exts map[[2]any]uint32
}

func (b *portionBuilder) unit(id unitID) uint32 {
	if r, ok := b.rows[id]; ok {
		return r
	}
	u := &b.p.Units
	r := uint32(len(u.Path))
	u.Path, u.Config, u.Variant = append(u.Path, b.in.Intern(id.path)), append(u.Config, b.in.Intern(id.config)), append(u.Variant, b.in.Intern(id.variant))
	u.Dir, u.Kind = append(u.Dir, b.in.Intern(id.dir)), append(u.Kind, id.kind)
	b.rows[id] = r
	return r
}

func (b *portionBuilder) end(e end) (unit, idx uint32) {
	if e.unit >= 0 {
		return b.unit(b.ids[e.unit]), e.idx
	}
	k := [2]any{e.ext.id, e.ext.key}
	if r, ok := b.exts[k]; ok {
		return model.NoIndex, r
	}
	x := &b.p.Ext
	r := uint32(len(x.Key))
	x.Unit, x.Key, x.Recv, x.Name = append(x.Unit, b.unit(e.ext.id)), append(x.Key, e.ext.key), append(x.Recv, b.in.Intern(e.ext.recv)), append(x.Name, b.in.Intern(e.ext.name))
	b.exts[k] = r
	return model.NoIndex, r
}

// portions encodes the unit's forward (callees) call-layer portion, one blob, or its reverse (callers) portion as
// shards of at most ShardRows rows (the link-row shard bound, partitioning only): each shard holds a run of callables
// from its first, a callable whose rows pass the bound continuing in the next shard; every row is in exactly one
// shard and an empty portion is one empty shard. self is the unit's position.
func (c *unitCalls) portions(ids []unitID, self int, rev bool) ([][]byte, error) {
	m := c.fwd
	if rev {
		m = c.rev
	}
	var out [][]byte
	var b *portionBuilder
	open := func(i int) error {
		first, err := model.U32(i, "callables")
		if err != nil {
			return err
		}
		b = &portionBuilder{p: &model.CallPortion{Head: model.PortionHead{First: first}}, ids: ids, rows: map[unitID]uint32{},
			exts: map[[2]any]uint32{}}
		b.in = model.NewInterner(&b.p.Strings)
		b.unit(ids[self])
		return nil
	}
	closeShard := func() error {
		e := &b.p.Edges
		e.Off = append(e.Off, uint32(len(e.Unit)))
		data := store.NewBuilder(store.KindCallLayer, store.NewStamps(0))
		key := uint32(0)
		if rev {
			key = 1
		}
		if err := data.Add(store.SecCallLayer, 0, key, b.p); err != nil {
			return err
		}
		bs, err := data.Bytes()
		out = append(out, bs)
		return err
	}
	// node adds callable i to the open shard.
	node := func(i int) {
		nd, e := &b.p.Nodes, &b.p.Edges
		nd.Key, nd.Flags, nd.CallerCompl = append(nd.Key, c.keys[i]), append(nd.Flags, c.flags[i]), append(nd.CallerCompl, c.compl[i])
		nd.CallerReason, nd.CalleeOpen = append(nd.CallerReason, c.reason[i]), append(nd.CalleeOpen, c.open[i])
		e.Off = append(e.Off, uint32(len(e.Unit)))
	}
	if err := open(0); err != nil {
		return nil, err
	}
	for i := range c.keys {
		node(i)
		rows := make([]*callRow, 0, len(m[uint32(i)]))
		for _, r := range m[uint32(i)] {
			rows = append(rows, r)
		}
		sort.Slice(rows, func(a, b int) bool {
			x, y := rows[a], rows[b]
			if endLess(x.other, y.other) || endLess(y.other, x.other) {
				return endLess(x.other, y.other)
			}
			if x.kind != y.kind {
				return x.kind < y.kind
			}
			return x.aux < y.aux
		})
		for _, r := range rows {
			if e := &b.p.Edges; rev && len(e.Unit) == ShardRows {
				if err := closeShard(); err != nil {
					return nil, err
				}
				if err := open(i); err != nil {
					return nil, err
				}
				node(i)
			}
			unit, idx := b.end(r.other)
			compl := model.CompletenessOpen
			if r.exact {
				compl = model.CompletenessExact
			}
			e := &b.p.Edges
			e.Unit, e.Index, e.Kind, e.Aux = append(e.Unit, unit), append(e.Index, idx), append(e.Kind, r.kind), append(e.Aux, r.aux)
			e.Sites, e.Compl = append(e.Sites, r.sites), append(e.Compl, compl)
		}
	}
	if err := closeShard(); err != nil {
		return nil, err
	}
	return out, nil
}

// countBlob counts one blob of kind: number, raw and flate bytes, and the largest.
func countBlob(c run.Counts, kind store.Kind, data []byte) {
	c.Add(run.CountLinkBlobs, kind.String(), 1)
	c.Add(run.CountLinkBlobBytes, kind.String(), int64(len(data)))
	c.Add(run.CountLinkBlobFlate, kind.String(), flated(data))
	c.Add(run.CountLinkLargestBlob, kind.String(), int64(len(data)))
}

func flated(data []byte) int64 {
	var zb bytes.Buffer
	zw, err := flate.NewWriter(&zb, flate.BestSpeed)
	if err != nil {
		return 0
	}
	if _, err := zw.Write(data); err != nil {
		return 0
	}
	if err := zw.Close(); err != nil {
		return 0
	}
	return int64(zb.Len())
}
