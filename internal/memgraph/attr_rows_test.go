package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// rowsGraph is a graph of one callable (node 0) of n blocks and n ops: every block heads a region and a loop, exits
// with a return row and branches on a predicate of two rows (a Not over a comparison), and every op is a call with a
// cut row. Nodes: the callable, then its n values, then its n blocks.
func rowsGraph(n int) *Graph {
	b, d := &model.Body{}, &model.Derived{}
	for i := range n {
		blk := model.BlockIx(i)
		b.Blocks.Exit = append(b.Blocks.Exit, model.ExitBranch)
		b.Ops.Kind = append(b.Ops.Kind, model.OpCall)
		b.Regions.Kind = append(b.Regions.Kind, model.RegionForLoop)
		b.Regions.Head = append(b.Regions.Head, blk)
		b.Regions.Flags = append(b.Regions.Flags, 0)
		d.Loops.Head = append(d.Loops.Head, blk)
		d.Loops.Dir = append(d.Loops.Dir, model.InductionUp)
		d.Returns.Exit = append(d.Returns.Exit, blk)
		d.Returns.Origin = append(d.Returns.Origin, model.ReturnOrigin(1))
		d.Cuts.Block = append(d.Cuts.Block, blk)
		d.Cuts.Op = append(d.Cuts.Op, model.OpIx(i))
		d.Cuts.Kind = append(d.Cuts.Kind, model.LeaveProcessExit)
		pt := &d.Preds
		root := uint32(len(pt.Kind))
		pt.Root = append(pt.Root, root)
		pt.Kind = append(pt.Kind, model.PredNot, model.PredCompare)
		pt.Subject = append(pt.Subject, model.NoIndex, 0)
		pt.Origin = append(pt.Origin, 0, 0)
		pt.Covers = append(pt.Covers, model.CoverInvalid, model.CoverInvalid)
		pt.Children = append(pt.Children, model.Span{Off: uint32(len(pt.Child)), N: 1}, model.Span{})
		pt.Child = append(pt.Child, root+1)
	}
	f := &fnInfo{b: b, d: d}
	f.off[0], f.n[0] = 1, uint32(n)
	f.off[1], f.n[1] = uint32(1+n), uint32(n)
	gr := &Graph{fns: []*fnInfo{f}, Kinds: []Kind{KindCallable}, Owner: []uint32{model.NoIndex}}
	for range n {
		gr.Kinds, gr.Owner = append(gr.Kinds, KindValue), append(gr.Owner, 0)
	}
	for range n {
		gr.Kinds, gr.Owner = append(gr.Kinds, KindBlock), append(gr.Owner, 0)
	}
	return gr
}

// rolesGraph is a graph of n callables of one unit, each with a body and a TestShapes row of role Test.
func rolesGraph(n int) *Graph {
	gr := &Graph{g: &store.Generation{}, cl: &model.CallLayer{}, aggs: []*model.AggregatePortion{{}}}
	ts := &gr.aggs[0].Tests
	for i := range n {
		gr.fns = append(gr.fns, &fnInfo{})
		gr.Kinds, gr.Owner = append(gr.Kinds, KindCallable), append(gr.Owner, model.NoIndex)
		gr.cl.Nodes.Unit = append(gr.cl.Nodes.Unit, 0)
		gr.cl.Nodes.Row = append(gr.cl.Nodes.Row, uint32(i))
		gr.cl.Nodes.Key = append(gr.cl.Nodes.Key, model.KeyHash{})
		ts.Callable = append(ts.Callable, uint32(i))
		ts.Role = append(ts.Role, model.RoleTestEntry)
	}
	return gr
}

// TestHeldAttrs_costLinearInTableRows: reading a block's returnOrigin, induction, region, regionFlags and
// pred, a value's noReturn, and a callable's callableRole on every node touches stored rows linear in the tables'
// rows: doubling the callable's blocks (or the unit's callables) at most doubles the work, and a node's read after
// the first touches no row of another node. Scanning the whole table per node made the work grow with its square.
func TestHeldAttrs_costLinearInTableRows(t *testing.T) {
	t.Parallel()
	blockAttrs := []string{"returnOrigin", "induction", "region", "regionFlags", "pred"}
	readAll := func(gr *Graph, n int) {
		for v := 1; v <= n; v++ {
			got := 0
			heldAttrs["noReturn"].Each(gr, uint32(v), func(uint32) { got++ })
			require.Equal(t, 1, got, "value %d has its cut's kind", v)
		}
		for blk := 1 + n; blk <= 2*n; blk++ {
			for _, a := range blockAttrs {
				got := 0
				heldAttrs[a].Each(gr, uint32(blk), func(uint32) { got++ })
				want := 1
				if a == "pred" {
					want = 2
				}
				require.Equal(t, want, got, "block node %d: %s", blk, a)
			}
		}
	}
	work := func(gr *Graph) *int64 {
		var w int64
		gr.rowWork = func(k int) { w += int64(k) }
		return &w
	}
	growth := func(name string, steps func(n int) int64) {
		var prev int64
		for _, n := range []int{64, 128, 256, 512} {
			s := steps(n)
			require.Positive(t, s)
			if prev > 0 {
				require.LessOrEqual(t, float64(s)/float64(prev), 2.5, "%s, n=%d: work %d after %d at half the size", name, n, s, prev)
			}
			prev = s
		}
	}
	growth("block and value attributes", func(n int) int64 {
		gr := rowsGraph(n)
		w := work(gr)
		readAll(gr, n)
		return *w
	})
	growth("callableRole", func(n int) int64 {
		gr := rolesGraph(n)
		w := work(gr)
		for c := range n {
			got := gr.rolesOf(uint32(c))
			require.Equal(t, []model.CallableRole{model.RoleTestEntry}, got, "callable %d", c)
		}
		return *w
	})
	// one node's read, once the callable's rows are held, touches the same rows whatever the other nodes are
	one := func(n int) int64 {
		gr := rowsGraph(n)
		readAll(gr, n)
		w := work(gr)
		for _, a := range blockAttrs {
			heldAttrs[a].Each(gr, uint32(1+n), func(uint32) {})
		}
		gr2 := rolesGraph(n)
		gr2.rolesOf(0)
		gr2.rowWork = gr.rowWork
		gr2.rolesOf(0)
		return *w
	}
	require.Equal(t, one(64), one(512), "a node's read does not grow with the other nodes")
}
