package memgraph

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Calls through one value var: calls whose callee value is one var of the run — n reads
// of a package variable's slice of callbacks, each calling what it reads — run the same callables. Each binding each
// callable made n×m argument and result edges for n calls and m callables. Calls of one var and one shape are a
// group: the group watches the var once and meets its callables through one var per argument position and result
// slot (n + m edges per position). What each call passes reaches each callable and each call takes what any returns,
// as the calls' own bindings did: the answer is the same. A group of one call binds as before.

// vfGroupKey is a group's var and its calls' shape (shapeKey).
type vfGroupKey struct {
	on    int32
	shape string
}

// vfGroup is the calls through one value var of one shape.
type vfGroup struct {
	sites  []int32
	shapes []callShape
	bound  map[uint32]bool  // the callables bound, every call's
	args   map[uint32]int32 // argument position (NoIndex: the receiver) → its var
	rets   map[uint32]int32 // result slot → its var
	binds  []vfGroupBind    // the parameters bound, per callable
	// unchecked: the callee value's type is not established (a language that states none, Ruby's g.call): an object
	// may be the callee too, and calling it runs a method of its class the run does not bind (uncheckedCallee)
	unchecked bool
}

// vfGroupBind is a callable's parameter pos bound from the group's argument position j (NoIndex: the receiver).
type vfGroupBind struct{ callee, pos, j uint32 }

// shapeKey states what positionalBindings reads of a call's shape, without its operand slots: calls of one key bind
// a callable's parameters from the same argument positions.
func shapeKey(sh *callShape) string {
	spread := slices.Sorted(maps.Keys(sh.spread))
	return fmt.Sprint(sh.recv == noSlot, sh.recvOp == model.NoOperand, len(sh.args), spread, sh.first, sh.keyword, sh.yield, sh.back, sh.invalid)
}

// callSite adds call op i of f (node v) through a function value: to the group of its callee value's var and shape.
func (vf *valueFlow) callSite(f *fnInfo, i, v uint32) {
	on := vf.varOfExpr(vf.operand(f, i, 0))
	sh := shapeOf(f.b, i, false)
	key := vfGroupKey{on: on, shape: shapeKey(&sh)}
	si := int32(len(vf.sites))
	g, ok := vf.groups[key]
	if !ok {
		g = &vfGroup{bound: map[uint32]bool{}, args: map[uint32]int32{}, rets: map[uint32]int32{}}
		vf.groups[key] = g
		vf.bytes += 160
	}
	g.unchecked = g.unchecked || uncheckedCallee(f.b, i)
	vf.sites = append(vf.sites, vfSite{f: f, i: i, v: v, kind: model.ValueSiteCall, bound: g.bound, on: on, group: g})
	g.sites, g.shapes = append(g.sites, si), append(g.shapes, sh)
	vf.bytes += vfSiteBytes + 64
	if !ok {
		vf.vars[on].watch = append(vf.vars[on].watch, si) // the group watches its var once
		vf.bytes += 4
		vf.push(on)
	}
}

// groupOpen applies open (a site's results open for why) to every call of site si's group.
func (vf *valueFlow) groupOpen(si int32, why model.Reason) {
	for _, m := range vf.sites[si].group.sites {
		vf.openSite(m, why)
	}
}

// groupAll makes every call of site si's group run code outside the repository: its callee value is open.
func (vf *valueFlow) groupAll(si int32) {
	for _, m := range vf.sites[si].group.sites {
		if s := &vf.sites[m]; !s.all {
			s.all = true
			vf.outside(s.f, s.i, model.ReasonOpenDispatch)
		}
	}
}

// bindGroup binds the calls of group g to callee tf (shift: a method expression's receiver is its first argument). A
// dispatch hub's calls (nodes: the dispatch nodes they name) hand tf the objects of src, their receiver var, that run
// it (recvInto).
func (vf *valueFlow) bindGroup(g *vfGroup, tf *fnInfo, shift uint32, src int32, nodes []uint32) {
	if len(g.sites) == 1 {
		s := &vf.sites[g.sites[0]]
		vf.bind(s.f, s.i, &g.shapes[0], tf, shift, src, nodes)
		return
	}
	callee := vf.gr.Owner[tf.value(0)]
	sh := &g.shapes[0]
	slot := map[uint32]uint32{}
	for j, x := range sh.args {
		slot[x] = uint32(j)
	}
	own := vfGroupOwn{} // position → the group's argument position binding it alone (-1: otherwise)
	positionalBindings(sh, tf, shift, func(pos, s, elem uint32, candidate bool) {
		a := vf.groupArg(g, slot[s])
		if elem != 0 {
			vf.flow(a, vf.escTo(model.ReasonNoPointsTo)) // an element of a rest parameter: not followed
			own[pos] = -1
			return
		}
		vf.flow(a, vf.v(tf.value(tf.params[pos])))
		g.binds = append(g.binds, vfGroupBind{callee: callee, pos: pos, j: slot[s]})
		own.bind(pos, int64(slot[s]), candidate)
	})
	for _, si := range g.sites { // the calls of a group may name other parameters
		s := &vf.sites[si]
		namedBindings(s.f, s.i, sh, tf, shift, func(j, op uint32) { vf.intoNamed(vf.groupArg(g, j), tf, op) })
	}
	if tf.recv != model.NoIndex {
		// the receiver: a method expression's first argument, else the call's receiver operand (as bind)
		j, ok := uint32(0), shift == 1 && len(sh.args) > 0
		if !ok && sh.recv != noSlot {
			j, ok = model.NoIndex, true
		}
		if ok {
			if len(nodes) > 0 {
				vs := make([]uint32, len(g.sites))
				for k, si := range g.sites {
					vs[k] = vf.sites[si].v
				}
				vf.recvInto(src, tf, nodes, vs) // a dispatch hub's: its calls' receiver var's objects that run tf
				for k, si := range g.sites {
					// each call's own receiver var, which its results (ownResults) and argument rows (groupArgs) read
					s := &vf.sites[si]
					vf.argVar(s.f, s.i, g.memberSlot(k, j))
				}
			} else {
				vf.flow(vf.groupArg(g, j), vf.v(tf.value(tf.recv)))
			}
			g.binds = append(g.binds, vfGroupBind{callee: callee, pos: model.NoIndex, j: j})
			own.bind(model.NoIndex, int64(j), false)
		}
	}
	vf.bytes += 12 * int64(len(g.binds))
	if sh.back {
		vf.openCallable(callee, model.ReasonOutsideCode) // as bind: the library's arguments and results
		return
	}
	if tf.x == nil {
		return
	}
	for row, s := range tf.x.Returns.Slot {
		vf.flow(vf.retVar(tf, row), vf.groupRet(g, s))
		if len(vf.retParams[[2]uint32{tf.value(0), uint32(row)}]) == 0 {
			continue
		}
		// the parameters the row returns as entered: each call takes its own argument (one level of context)
		for k, si := range g.sites {
			args := vfOwnArgs{}
			for pos, j := range own {
				args[pos] = -1
				if j >= 0 {
					args[pos] = vf.argVars[[2]uint32{vf.sites[si].v, g.memberSlot(k, uint32(j))}]
				}
			}
			vf.gr.callTakers(vf.sites[si].v, s, func(c uint32) { vf.ownResults(tf, row, args, vf.v(c)) })
		}
	}
}

// vfGroupOwn is vfOwnArgs for a group: the group's argument position (NoIndex: the receiver) binding each parameter
// position alone, -1 where it is bound otherwise.
type vfGroupOwn map[uint32]int64

func (o vfGroupOwn) bind(pos uint32, j int64, candidate bool) {
	if _, seen := o[pos]; seen || candidate {
		j = -1
	}
	o[pos] = j
}

// memberSlot is the operand slot of the group's call k at argument position j (NoIndex: the receiver).
func (g *vfGroup) memberSlot(k int, j uint32) uint32 {
	if j == model.NoIndex {
		return g.shapes[k].recv
	}
	return g.shapes[k].args[j]
}

// groupArg is group g's var of argument position j, which every call's argument there flows into.
func (vf *valueFlow) groupArg(g *vfGroup, j uint32) int32 {
	if a, ok := g.args[j]; ok {
		return a
	}
	a := vf.anon()
	g.args[j] = a
	for k, si := range g.sites {
		s := &vf.sites[si]
		vf.flow(vf.argVar(s.f, s.i, g.memberSlot(k, j)), a)
	}
	return a
}

// groupRet is group g's var of result slot j, which flows to every call's takers of the slot.
func (vf *valueFlow) groupRet(g *vfGroup, j uint32) int32 {
	if r, ok := g.rets[j]; ok {
		return r
	}
	r := vf.anon()
	g.rets[j] = r
	for _, si := range g.sites {
		vf.gr.callTakers(vf.sites[si].v, j, func(c uint32) { vf.flow(r, vf.v(c)) })
	}
	return r
}

// groupArgs are the argument rows of the groups bound through their vars: per call, callable and parameter, the
// call's own argument var (the rows each call's own binding made).
func (vf *valueFlow) groupArgs(out []vfArg) []vfArg {
	all := slices.Collect(maps.Values(vf.groups))
	hubs := len(all)
	for gi, g := range append(all, vf.dhubs...) {
		if len(g.sites) == 1 {
			continue
		}
		for k, si := range g.sites {
			s := &vf.sites[si]
			for _, b := range g.binds {
				a := vfArg{site: s.v, callee: b.callee, pos: b.pos, x: vf.argVars[[2]uint32{s.v, g.memberSlot(k, b.j)}]}
				if gi >= hubs && b.pos == model.NoIndex {
					// a dispatch hub's receiver: the objects of the calls' receiver var (their own vars hold the same)
					// that run the callee (valueflow_recv.go)
					a.x, a.nodes = s.on, vf.siteNodes(s)
				}
				out = append(out, a)
			}
		}
	}
	return out
}

// Dispatch calls on one receiver var: n calls dispatching on what one var holds (a method called on the values a
// package variable's slice holds, in n functions) each took every creation of it: n×m arrivals. The calls of one var
// are a group: the group watches the var once, and the creations of one set of types arrive at its calls once (what a
// call binds and whether it runs code outside the repository depend on the creation's types alone). A conversion
// giving a held creation a new type binds it at every call of the groups holding the creation.

// vfDispatch is the dispatch calls on one receiver var.
type vfDispatch struct {
	sites []int32
	sigs  map[string]bool        // the type sets of the creations that arrived
	hubs  map[string]*vfGroup    // the calls of one nodes and shape key (dispatchHub)
	done  map[model.KeyHash]bool // the types a conversion bound at every call
}

// dispatchSite adds dispatch site s, its receiver e: to the group of e's var.
func (vf *valueFlow) dispatchSite(s vfSite, e vfExpr) {
	on := vf.varOfExpr(e)
	s.on = on
	si := int32(len(vf.sites))
	g, ok := vf.dispatches[on]
	if !ok {
		g = &vfDispatch{sigs: map[string]bool{}, hubs: map[string]*vfGroup{}, done: map[model.KeyHash]bool{}}
		vf.dispatches[on] = g
		vf.bytes += 96
	}
	s.dgroup = g
	vf.sites = append(vf.sites, s)
	g.sites = append(g.sites, si)
	vf.bytes += vfSiteBytes + 4
	if !ok {
		vf.vars[on].watch = append(vf.vars[on].watch, si) // the group watches its var once
		vf.bytes += 4
		vf.push(on)
	}
}

// arrives reports whether creation c is the first of its set of types (or the first of no stated type) to reach
// group g.
func (g *vfDispatch) arrives(vf *valueFlow, c uint32) bool {
	ts := vf.types[c]
	if len(ts) == 0 && c != vfHeld && vf.untyped[c] {
		// an object of no stated type (vfOther, a holder): the one signature "u", kept without making its key
		if g.sigs["u"] {
			return false
		}
		g.sigs["u"] = true
		vf.bytes += 17
		return true
	}
	var b strings.Builder
	switch {
	case c == vfHeld:
		b.WriteByte('h') // any candidate
	case vf.untyped[c]:
		b.WriteByte('u')
	case len(vf.selfOf[c]) > 0:
		// a closure of its own type (valueflow_selves.go): no other creation runs what it runs
		b.WriteByte('s')
		b.Write([]byte{byte(c >> 24), byte(c >> 16), byte(c >> 8), byte(c)})
	}
	for _, t := range ts {
		b.Write(t[:])
	}
	k := b.String()
	if g.sigs[k] {
		return false
	}
	g.sigs[k] = true
	vf.bytes += int64(16 + len(k))
	return true
}

// dispatchHub is the group of dispatch site si's calls on its receiver var that name its nodes with its shape: they take
// the same creations and run the same candidates, so they meet each candidate through one var per argument position
// and result slot (bindGroup), not each call per candidate.
func (vf *valueFlow) dispatchHub(si int32) *vfGroup {
	key := func(m int32) string {
		s := &vf.sites[m]
		sh := s.shape()
		return fmt.Sprint(shapeKey(&sh), vf.siteNodes(s))
	}
	d := vf.sites[si].dgroup
	k := key(si)
	if g, ok := d.hubs[k]; ok {
		return g
	}
	g := &vfGroup{bound: map[uint32]bool{}, args: map[uint32]int32{}, rets: map[uint32]int32{}}
	for _, m := range d.sites {
		if key(m) == k {
			s := &vf.sites[m]
			g.sites, g.shapes = append(g.sites, m), append(g.shapes, s.shape())
		}
	}
	d.hubs[k] = g
	vf.dhubs = append(vf.dhubs, g)
	vf.bytes += 160 + 64*int64(len(g.sites))
	return g
}

// objectCalled records that an object reaches call site si's callee value, whose type the language does not check
// (uncheckedCallee): every call of its group runs that object's call method, code the run binds nothing to. What the
// calls are handed escapes and what they return is open (outside), and a site no other reason opens is open for
// UncheckedType in the record; a site open for another reason keeps it.
func (vf *valueFlow) objectCalled(si int32) {
	for _, m := range vf.sites[si].group.sites {
		if s := &vf.sites[m]; !s.objCalled {
			s.objCalled = true
			vf.outside(s.f, s.i, model.ReasonUncheckedType)
		}
	}
}

// uncheckedCallee reports whether the callee value of call op i of b has no established type (TypeUnresolved, or the
// kit's unknown basic type): the language does not check that it is a function value, so an object reaching it is
// called too (Ruby: an object whose class answers call; Python: an instance with __call__). A callee of a stated
// function type holds function values only.
func uncheckedCallee(b *model.Body, i uint32) bool {
	v, held := b.CallOperand(model.OpIx(i), 0)
	if !held || uint32(v) >= uint32(len(b.Ops.Type)) {
		return false
	}
	t := b.Ops.Type[v]
	if t == model.NoType || int(t) >= len(b.Types.Kind) {
		return true
	}
	return b.Types.Kind[t] == model.TypeUnresolved || b.Types.Kind[t] == model.TypeBasic && b.Types.Basic[t] == model.BasicUnknown
}
