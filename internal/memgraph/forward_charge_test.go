package memgraph

import (
	"reflect"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestForwardBytes_countsEveryTable: each table of the forward follow is charged by its length: one entry more in any of
// them is more bytes. A table added to forwardEdges and not to forwardBytes fails here.
func TestForwardBytes_countsEveryTable(t *testing.T) {
	t.Parallel()
	tables := 0
	ft := reflect.TypeFor[forwardEdges]()
	for i := range ft.NumField() {
		if ft.Field(i).Type.Kind() != reflect.Map {
			continue
		}
		tables++
		fw := &forwardEdges{}
		empty := forwardBytes(fw)
		m := reflect.MakeMap(ft.Field(i).Type)
		m.SetMapIndex(reflect.New(ft.Field(i).Type.Key()).Elem(), reflect.New(ft.Field(i).Type.Elem()).Elem())
		reflect.NewAt(ft.Field(i).Type, reflect.ValueOf(fw).Elem().Field(i).Addr().UnsafePointer()).Elem().Set(m)
		require.Greater(t, forwardBytes(fw), empty, "table %s is not charged", ft.Field(i).Name)
	}
	require.Greater(t, tables, 20, "control: the tables are read")
}

// TestForwardBytes_isTheLiveHeap: what the tables of the objects package variables and other objects hold are charged
// (tabTables) is the live heap they add, within the band every charge is held to (0.9 to 2.5): the ways and stops of
// functions reading a variable down a chain of members, the ways objects are held by, their texts, and the breaks.
// Before, none of it was charged.
func TestForwardBytes_isTheLiveHeap(t *testing.T) {
	const n = 700
	kinds, h := variableChain(n)
	kinds[0] = model.ObjParam // the chain's first object is a root of holdingsOf too
	runs := make([]*run, 8)
	fns := make([]*fnInfo, len(runs))
	for i := range runs {
		runs[i], fns[i] = oneFunctionRun(kinds, h)
	}
	charged := func() (n int64) {
		for _, r := range runs {
			n += tabTables(r)
		}
		return n
	}
	was, base := charged(), liveAfterGC()
	for i, r := range runs {
		r.stopsOf(fns[i])
		for o := uint32(1); o <= 60; o++ {
			held, _ := r.holdingsOf(fns[i], o)
			for _, e := range held {
				r.fw.holds.textOf(e.ways)
			}
		}
		for k := range uint32(5000) {
			r.forwardBreak(k, k, model.ReasonNotBuilt, detailHeldMember)
		}
	}
	live, got := liveAfterGC()-base, charged()-was
	runtime.KeepAlive(runs)
	t.Logf("charged %d, live %d (%.2f)", got, live, float64(got)/float64(live))
	require.Greater(t, live, int64(1<<20), "the tables hold enough to measure")
	require.GreaterOrEqual(t, float64(got), 0.9*float64(live))
	require.LessOrEqual(t, float64(got), 2.5*float64(live))
}

// TestCellTable_chargeIsItsLiveHeap: the cell table is charged what it holds just after a growth of its map and well
// after one, within 0.95 to 1.3 of the live heap, for cells with and without the strings a cell may carry. (Just before a
// growth some of the map's tables have split and others not: MapBytes states them all as before it.) Before, a cell was
// charged 184 bytes, measured when its key was smaller.
func TestCellTable_chargeIsItsLiveHeap(t *testing.T) {
	for _, n := range []int{8_000, 12_000, 17_000, 65_000, 100_000} {
		for _, text := range []int{0, 40} {
			gr := &Graph{}
			base := liveAfterGC()
			for i := range n {
				gr.cellOf(cellKey{owner: uint32(i), role: cellHeld, path: string(make([]byte, text)), way: string(make([]byte, 2*text)), gone: string(make([]byte, text/10*4))})
			}
			live := liveAfterGC() - base
			charged := gr.LifeBytes()
			runtime.KeepAlive(gr)
			t.Logf("n=%d, text %d: charged %d, live %d (%.2f)", n, text, charged, live, float64(charged)/float64(live))
			require.GreaterOrEqual(t, float64(charged), 0.95*float64(live))
			require.LessOrEqual(t, float64(charged), 1.3*float64(live))
		}
	}
}
