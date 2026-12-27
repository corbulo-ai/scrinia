package link

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// fuseFixture is a parameter graph over three units: unit 0's f takes its parameter from `heavy` caller sites in
// unit 2, each passing class A; unit 1's g from one site in unit 2 passing class B; unit 1's h from one site in f's
// body passing f's own parameter on. Its seeds are the three parameters.
func fuseFixture(heavy int) (*callerGraph, []demand, map[string]demand) {
	key := func(s string) (k model.KeyHash) {
		copy(k[:], s)
		return k
	}
	f, g, h := demand{unit: 0, key: key("f")}, demand{unit: 1, key: key("g")}, demand{unit: 1, key: key("h")}
	caller := &unitFacts{calls: map[callOp]*argCall{}}
	inF := &unitFacts{calls: map[callOp]*argCall{}}
	gr := &callerGraph{closed: map[demand]int{}, byValue: map[demand]int{}, sites: map[demand][]callSite{},
		creations: map[demand][]callSite{}, regs: map[demand][]ruleReg{}, facts: []*unitFacts{inF, {}, caller}}
	pass := func(fx *unitFacts, unit int, body model.KeyHash, op uint32, to demand, arg argForm) {
		fx.calls[callOp{body: body, op: op}] = &argCall{Args: []argForm{arg}}
		gr.sites[to] = append(gr.sites[to], callSite{unit: unit, body: body, op: op})
		gr.closed[to]++
	}
	for i := range heavy {
		pass(caller, 2, key(fmt.Sprintf("c%d", i)), 1, f, argForm{Classes: []className{{Pkg: "p", Name: "A"}}})
	}
	pass(caller, 2, key("main"), 1, g, argForm{Classes: []className{{Pkg: "p", Name: "B"}}})
	pass(inF, 0, f.key, 7, h, argForm{Params: []uint32{0}})
	return gr, []demand{f, g, h}, map[string]demand{"f": f, "g": g, "h": h}
}

// TestParamClasses_fuseHitScopedToUnit: the ParamClassWork fuse is each unit's. Unit 0's f charges one
// work unit per caller site and reaches the lowered fuse; f is open by the fuse (an index defect on unit 0 alone)
// and unit 0 is reported tripped. Unit 1's g, whose callers are in unit 2, keeps the class they pass (B): a fuse hit
// of unit 0 opens no parameter of another unit by itself. Unit 1's h takes from f, so it is open through f's reason,
// stated as taken from a caller's parameter. Fifty runs give the same answer.
func TestParamClasses_fuseHitScopedToUnit(t *testing.T) {
	old := paramClassWork
	paramClassWork = 4
	t.Cleanup(func() { paramClassWork = old })
	pr := &paramRun{repo: map[string]bool{"p": true}}
	var first string
	for i := range 50 {
		gr, seeds, ds := fuseFixture(8)
		fuse := newParamFuse(nil, 3)
		states := pr.expand(seeds, gr, fuse)
		fuse.chargeSettle(states)
		settle(states)
		require.Equal(t, []bool{true, false, false}, fuse.tripped, "only unit 0 reaches its fuse")
		require.Equal(t, paramFused, states[ds["f"]].why())
		require.Equal(t, "", states[ds["g"]].why(), "a parameter of another unit is not opened by unit 0's fuse")
		require.Equal(t, []classRef{{Pkg: "p", Name: "B", Repo: true}}, sortedClasses(states[ds["g"]].classes))
		require.Equal(t, "a caller's parameter is open ("+paramFused+")", states[ds["h"]].why())
		got := settled(states, ds)
		if i == 0 {
			first = got
			continue
		}
		require.Equal(t, first, got, "run %d", i)
	}
}

// TestParamClasses_fuseUnderItsWork: with the fuse at the fixture's work, no unit trips and f holds class A, g class
// B and h class A (taken from f).
func TestParamClasses_fuseUnderItsWork(t *testing.T) {
	old := paramClassWork
	paramClassWork = 8
	t.Cleanup(func() { paramClassWork = old })
	pr := &paramRun{repo: map[string]bool{"p": true}}
	gr, seeds, ds := fuseFixture(8)
	fuse := newParamFuse(nil, 3)
	states := pr.expand(seeds, gr, fuse)
	fuse.chargeSettle(states)
	settle(states)
	require.Equal(t, []bool{false, false, false}, fuse.tripped)
	require.Equal(t, []int64{8, 3, 0}, fuse.work, "one per caller site (f 8; g and h one each) and one per parameter taken from (h from f)")
	for nm, cls := range map[string]string{"f": "A", "g": "B", "h": "A"} {
		require.Equal(t, "", states[ds[nm]].why(), nm)
		require.Equal(t, []classRef{{Pkg: "p", Name: cls, Repo: true}}, sortedClasses(states[ds[nm]].classes), nm)
	}
}
