package memgraph

import (
	"sort"
)

// callSCCs are the call layer's strongly connected components over its call rows that are no spawn (a spawned callee
// runs beside its caller, not below it), for the below run (BelowRun): nodes that reach each other share one set.
type callSCCs struct {
	comp    []uint32   // call-layer node → its component
	succs   [][]uint32 // component → the components its call rows name directly, in first-named order
	members [][]uint32 // component → its call-layer nodes, in completion order
	level   []uint32   // component → its level: 0 for a component reaching no other, else 1 + its successors' highest
}

// condensation is the call layer's condensation over its call rows that are no spawn and the closed calls through a
// function value the graph holds (belowSuccs): built once for what the graph holds, and again only after that changes
// (holdValueCalls holding other callee sets, joinReach holding the reach record), never per pass.
func (gr *Graph) condensation() *callSCCs {
	gr.condMu.Lock()
	defer gr.condMu.Unlock()
	if gr.cond == nil {
		gr.cond = gr.sccs(func(v uint32, visit func(w uint32)) { gr.belowSuccs(v, false, visit) })
		gr.prof.Count("call-layer condensations built", 1)
		gr.condBytes = gr.cond.bytes()
		gr.lifeGrew(gr.condBytes) // held for what the graph holds: a lifetime cache (life_charge.go)
	}
	return gr.cond
}

// dropCondensation forgets the condensation: the call rows or the held closed calls it was built over changed.
func (gr *Graph) dropCondensation() {
	gr.condMu.Lock()
	gr.cond = nil
	gr.lifeGrew(-gr.condBytes) // returned at the next charge
	gr.condBytes = 0
	gr.condMu.Unlock()
}

// bytes is what the condensation holds: its per-node and per-component columns and each component's lists.
func (cs *callSCCs) bytes() int64 {
	n := 4*int64(cap(cs.comp)+cap(cs.level)) + sliceHeadBytes*int64(cap(cs.succs)+cap(cs.members))
	for _, l := range cs.succs {
		n += 4 * int64(cap(l))
	}
	for _, l := range cs.members {
		n += 4 * int64(cap(l))
	}
	return n
}

// sccs are the strongly connected components of the call-layer nodes over succ (Tarjan's algorithm, iterative),
// numbered bottom-up as callSCCs's.
func (gr *Graph) sccs(succ func(v uint32, visit func(w uint32))) *callSCCs {
	return sccsOf(len(gr.cl.Nodes.Unit), succ)
}

// sccsOf are the strongly connected components of vertices 0…n-1 over succ (Tarjan's algorithm, iterative),
// numbered bottom-up: a component's number is above every component it reaches.
func sccsOf(n int, succ func(v uint32, visit func(w uint32))) *callSCCs {
	const none = ^uint32(0)
	index, low := make([]uint32, n), make([]uint32, n)
	comp := make([]uint32, n)
	for i := range index {
		index[i], comp[i] = none, none
	}
	onStack := make([]bool, n)
	var stack []uint32
	var next uint32
	var comps [][]uint32 // members per component, in completion order
	type frame struct {
		v     uint32
		succs []uint32
		i     int
	}
	for root := 0; root < n; root++ {
		if index[root] != none {
			continue
		}
		var call []frame
		push := func(v uint32) {
			index[v], low[v] = next, next
			next++
			stack = append(stack, v)
			onStack[v] = true
			var ws []uint32
			succ(v, func(w uint32) { ws = append(ws, w) })
			call = append(call, frame{v: v, succs: ws})
		}
		push(uint32(root))
		for len(call) > 0 {
			f := &call[len(call)-1]
			if f.i < len(f.succs) {
				w := f.succs[f.i]
				f.i++
				switch {
				case index[w] == none:
					push(w)
				case onStack[w]:
					low[f.v] = min(low[f.v], index[w])
				}
				continue
			}
			v := f.v
			call = call[:len(call)-1]
			if len(call) > 0 {
				p := call[len(call)-1].v
				low[p] = min(low[p], low[v])
			}
			if low[v] != index[v] {
				continue
			}
			c := uint32(len(comps))
			var members []uint32
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				comp[w] = c
				members = append(members, w)
				if w == v {
					break
				}
			}
			comps = append(comps, members)
		}
	}
	succs := make([][]uint32, len(comps))
	last := make([]uint32, len(comps)) // component → 1 + the last component that listed it as a successor
	for c, members := range comps {
		for _, v := range members {
			succ(v, func(w uint32) {
				if d := comp[w]; d != uint32(c) && last[d] != uint32(c)+1 {
					last[d] = uint32(c) + 1
					succs[c] = append(succs[c], d)
				}
			})
		}
	}
	// numbered bottom-up: a component's successors are numbered below it, so one pass in number order sets the levels
	level := make([]uint32, len(comps))
	for c := range comps {
		for _, d := range succs[c] {
			level[c] = max(level[c], level[d]+1)
		}
	}
	return &callSCCs{comp: comp, succs: succs, members: comps, level: level}
}

// mergeSorted is the union of ascending a and b, ascending.
func mergeSorted(a, b []uint32) []uint32 {
	if len(a) == 0 {
		return b
	}
	if len(b) == 0 {
		return a
	}
	out := make([]uint32, 0, len(a)+len(b))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] < b[j]:
			out = append(out, a[i])
			i++
		case a[i] > b[j]:
			out = append(out, b[j])
			j++
		default:
			out = append(out, a[i])
			i, j = i+1, j+1
		}
	}
	return append(append(out, a[i:]...), b[j:]...)
}

// sortU32 sorts s ascending.
func sortU32(s []uint32) { sort.Slice(s, func(a, b int) bool { return s[a] < s[b] }) }
