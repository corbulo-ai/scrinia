package memgraph

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestAddPrograms_ofAnOlderFile: a file an older version stored says nothing of how its programs are run, also inside a
// generation of today: what it runs is not known. One of today that runs nothing leaves nothing open.
func TestAddPrograms_ofAnOlderFile(t *testing.T) {
	t.Parallel()
	for version, open := range map[uint32]bool{programsSince - 1: true, programsSince: false} {
		var e envRows
		e.addPrograms(&model.FileFragment{Stamp: model.Stamp{Model: version}}, "compose.yaml")
		require.Equal(t, open, e.runsOpen, "model %d", version)
		require.Empty(t, e.programs)
	}
}

// TestJoinChanges_ofManyDropIns: each drop-in of a service adds what it states, in their order, and takes the place of the
// default of that property alone.
func TestJoinChanges_ofManyDropIns(t *testing.T) {
	t.Parallel()
	unit := query.Program{Name: "a.service", Part: model.DataScopeService.String(), Path: "a.service",
		Properties: []query.RunProperty{{Property: "Restart", Default: true}, {Property: "User", Default: true}}}
	e := envRows{programs: []query.Program{unit}}
	want := []query.RunProperty{{Property: "User", Default: true}}
	for i := range 5000 {
		ch := unit
		ch.Path = fmt.Sprintf("a.service.d/%d.conf", i)
		ch.Properties = []query.RunProperty{{Property: "Restart", Path: ch.Path}}
		e.changes, want = append(e.changes, ch), append(want, ch.Properties...)
	}
	e.joinChanges()
	require.Len(t, e.programs, 1)
	require.Equal(t, want, e.programs[0].Properties)
}

// TestJoinChanges_growth: joining a service's drop-ins compares each property the service states itself once, however many
// drop-ins there are. Compared anew for each of them, with what the ones before had added, it is the square of their number.
// The bytes allocated grow with their number too.
func TestJoinChanges_growth(t *testing.T) {
	joined := func(n int) (compared int, bytes uint64) {
		unit := query.Program{Name: "a.service", Part: model.DataScopeService.String(), Path: "a.service",
			Properties: []query.RunProperty{{Property: "Restart", Default: true}, {Property: "User", Default: true}}}
		e := envRows{programs: []query.Program{unit}}
		for range n {
			ch := unit
			ch.Properties = []query.RunProperty{{Property: "Restart"}}
			e.changes = append(e.changes, ch)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		e.joinChanges()
		runtime.ReadMemStats(&after)
		require.Len(t, e.programs[0].Properties, n+1)
		return e.compared, after.TotalAlloc - before.TotalAlloc
	}
	few, small := joined(1250)
	many, large := joined(10000)
	t.Logf("%d compared, %d bytes; eight times: %d, %d", few, small, many, large)
	require.Equal(t, 2, few)
	require.Equal(t, 2, many)
	require.LessOrEqual(t, large, 20*small)
}
