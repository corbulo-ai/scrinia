package memgraph

import (
	"cmp"
	"math"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A written cell on its function's other-code chain is asked about at every node the chain goes through: whether a
// read there takes it, whether the call after the node is handed it, whether a write the call's set lists replaces
// one of its objects. Each asks a set of the function that may name one of the cell's objects. Past the last place
// any such set is asked, nothing of the cell is ever asked again: the follow only goes on along the chain to its
// end, the same steps for every such cell. So a cell there is carried as its function's one spent cell (cellKey
// spent), and the chain's rest is followed once for all of them, within a question and across the asks of one
// tabulation (the reach run's). The answer is the same: a spent cell takes the chain's steps every such cell takes
// (memory before, memory merge), and none a cell's objects decide.

// chainLater is, for one function, where on its other-code chain the sets that may name a written cell's objects
// are asked: each chain node's place (a node reachable from another along the chain has a place no smaller: the
// chain's strongly connected components in topological order), per object the latest place a set whose closure
// meets its own is asked (cellbind.Index.Latest), the latest place an open set is asked, and, per variable key, the
// latest place a read's base set lets the foreign route name a foreign or exposed object (out) or a named one
// (named): a read takes a variable's written cell by MayNameAny; a call's operands and captures (Relate), the writes
// its set lists (one exact object) and a read of a library-written cell (Relate first) only through closures that
// meet.
type chainLater struct {
	place      map[uint32]int32
	latest     []int32
	open       int32
	out, named map[varKey]int32
	spent      uint32 // the function's spent cell
	// unnamed is the latest place of an op, no call, that runs code no row names, which may read any cell other code can
	// reach
	unnamed int32
	// asks are the sets asked on the chain with what asks them
	asks []laterAsk
}

// laterAsk is one set asked on a function's other-code chain: at its place, by a read or a listed write of a
// variable, or by a call's operand or closure capture.
type laterAsk struct {
	set   model.SetID
	place int32
	kind  askKind
	v     cellbind.Var // a read's or a write's variable
	call  uint32       // the op, a call or one running code of an operand's own
}

type askKind uint8

const (
	askRead askKind = iota
	askWrite
	askCall
)

// varKey is a variable identity without its flavour: a read's variable meets a cell's of its key (varMeets) only.
type varKey struct {
	kind model.PartitionKind
	key  [16]byte
}

// spentAt is the cell a fact carrying id carries at memory node n: id, unless id is a written cell of n's function,
// n is on the function's other-code chain, no set asked at n's place or later may name an object of the cell's
// set (its every object, not only those left: an operand's binding relates the whole set), and no op but a call runs code
// there that no row names while other code reaches such an object by a route of its own — then the function's spent cell. A cell holding a parameter's object, or an object a return hands back, is never spent: the callers see
// it at the exit (callersAfter). Nor is one holding an object a package variable leads to: the functions reading the
// variable see it there (heldReads).
func (r *run) spentAt(id, n uint32) uint32 {
	gr := r.gr
	c, ok := gr.cellAt(id)
	if !ok || c.role != cellWritten || c.spent || gr.Kinds[n] != KindMemory || !gr.otherCode(n) || gr.Owner[n] != c.owner {
		return id
	}
	l := r.chainLater(c.owner)
	p, ok := l.place[n]
	if !ok {
		return id
	}
	if l.open >= p {
		return id
	}
	ix := r.objFn(c.owner).ix
	vk := varKey{c.v.Kind, c.v.Key}
	held := r.heldBy(gr.fns[c.owner])
	carried := gr.carriedOf(gr.fns[c.owner])
	for _, o := range cellbind.Members(gr.fns[c.owner].x, c.set) {
		if carried.held[o] || len(r.copiesOf(c.owner, []uint32{o})) > 0 {
			return id
		}
		if l.latest[o] >= p || !elementsCell(c) && (c.lib != 0 || !besideMember(c.v)) && len(held.under[o]) > 0 {
			return id
		}
		if c.lib != 0 {
			continue // a read takes a library-written cell only where Relate binds it: through closures that meet
		}
		if out, named := ix.ObjOutside(o); named && placeOf(l.out, vk) >= p || out && placeOf(l.named, vk) >= p {
			return id
		}
		if out, _ := ix.ObjOutside(o); out && !c.refs && c.lib == 0 && l.unnamed >= p && !gr.globalRooted(gr.fns[c.owner], o) &&
			(cellbind.Foreign(gr.fns[c.owner].x, o) || r.everKept(gr.fns[c.owner], o)) {
			return id
		}
	}
	return l.spent
}

// placeOf is m's place of k (cellbind.Unnamed: none).
func placeOf(m map[varKey]int32, k varKey) int32 {
	if p, ok := m[k]; ok {
		return p
	}
	return cellbind.Unnamed
}

// chainLater is owner's chainLater, made on its first use in the question.
func (r *run) chainLater(owner uint32) *chainLater {
	r.forwardTables()
	if l, ok := r.fw.later[owner]; ok {
		return l
	}
	gr := r.gr
	f := gr.fns[owner]
	x := f.x
	// the chain's nodes, and each node's next ones (memory before and memory merge, read in)
	var nodes []uint32
	for i := range f.keys {
		if n := f.off[2] + uint32(i); gr.otherCode(n) {
			nodes = append(nodes, n)
		}
	}
	next := func(n uint32, fam graphaccess.Family, visit func(m uint32)) {
		gr.eachEdge(gr.adj(In), n, fam, func(a *Adj, k uint32) {
			r.fw.work++
			if m := a.To[k]; gr.Owner[m] == owner && gr.otherCode(m) {
				visit(m)
			}
		})
	}
	l := &chainLater{open: cellbind.Unnamed, out: map[varKey]int32{}, named: map[varKey]int32{},
		unnamed: cellbind.Unnamed,
		spent:   gr.cellOf(cellKey{owner: owner, role: cellWritten, spent: true})}
	l.place = r.chainPlaces(nodes, func(n uint32, visit func(m uint32)) {
		next(n, graphaccess.FamPrev, visit)
		next(n, graphaccess.FamMemMerge, visit)
	})
	// an op that is no call asks at the place of the state before it: standing between two calls it takes nothing from what
	// the second one asks
	between := func(c uint32) bool {
		k := f.b.Ops.Kind[c]
		return k != model.OpCall && k != model.OpOpaqueCall && !f.b.Ops.IteratesFunction(int(c)) && gr.otherCodeOp(f, c)
	}
	slices.SortFunc(nodes, func(a, b uint32) int { return cmp.Or(cmp.Compare(l.place[a], l.place[b]), cmp.Compare(a, b)) })
	for _, n := range nodes {
		if mk := f.keys[n-f.off[2]]; mk.kind == model.MemDef && between(mk.ref) {
			gr.eachEdge(gr.adj(Out), n, graphaccess.FamPrev, func(a *Adj, k uint32) {
				if p, ok := l.place[a.To[k]]; ok {
					l.place[n] = min(l.place[n], p)
				}
			})
		}
	}
	o := r.objFn(owner)
	var sets []model.SetID
	var places []int32
	ask := func(s model.SetID, p int32, d laterAsk) bool {
		r.fw.work++
		d.set, d.place = s, p
		l.asks = append(l.asks, d)
		if x.Sets.Reason[s] != model.ReasonInvalid {
			l.open = max(l.open, p)
			return false
		}
		sets, places = append(sets, s), append(places, p)
		return true
	}
	or := &x.Origins
	for _, n := range nodes {
		p := l.place[n]
		// the reads hopping onto n: memory read, a library load's read (otherCodeTakes)
		reads := func(a *Adj, k uint32) {
			r.fw.work++
			rcs := o.reads[a.To[k]]
			for _, u := range o.untyped[a.To[k]] {
				rcs = append(slices.Clip(rcs), u.readCell)
			}
			for _, rc := range rcs {
				v := cellbind.VarOf(x, rc.part)
				if !ask(rc.set, p, laterAsk{kind: askRead, v: v}) {
					continue
				}
				vk := varKey{v.Kind, v.Key}
				if out, named := o.ix.Outside(rc.set); out {
					l.out[vk] = max(placeOf(l.out, vk), p)
					if named {
						l.named[vk] = max(placeOf(l.named, vk), p)
					}
				}
			}
		}
		gr.eachEdge(gr.adj(In), n, graphaccess.FamHops, reads)
		gr.eachEdge(gr.adj(Out), n, FamLibLoad, reads)
		mk := f.keys[n-f.off[2]]
		if mk.kind != model.MemDef {
			continue
		}
		// n is the state after op c, asked from the node before it: the call's operands and its callee's captures
		// (calleesEntered), and the writes its set lists (opReplaced)
		c := mk.ref
		if between(c) {
			if runsUnstated(f.b, c) || gr.implicitUnknown(f.value(c)) {
				l.unnamed = max(l.unnamed, p)
			}
			lo, hi := cellbind.OriginRows(x, c)
			for k := lo; k < hi; k++ {
				if or.Operand[k] != model.OperandSelf {
					ask(or.Set[k], p, laterAsk{kind: askCall, call: c}) // what an op hands the code it runs (handed)
				}
			}
		}
		if k := f.b.Ops.Kind[c]; k == model.OpCall || k == model.OpOpaqueCall {
			for k := sort.Search(len(or.Op), func(i int) bool { return uint32(or.Op[i]) >= c }); k < len(or.Op) && uint32(or.Op[k]) == c; k++ {
				if s := int(or.Operand[k]); s >= cellbind.SlotB && s != 2 {
					ask(or.Set[k], p, laterAsk{kind: askCall, call: c})
				}
			}
			if cs, ok := cellbind.OriginSet(x, c, 0); ok {
				for _, m := range cellbind.Members(x, cs) {
					if x.Objects.Kind[m] != model.ObjClosure {
						continue
					}
					mc := uint32(x.Objects.Op[m])
					for k := range or.Op {
						if uint32(or.Op[k]) == mc && or.Operand[k] >= cellbind.SlotExtra {
							ask(or.Set[k], p, laterAsk{kind: askCall, call: c})
						}
					}
				}
			}
		}
		for e, op := range x.Calls.Op {
			if uint32(op) != c {
				continue
			}
			cellbind.ForPairs(x, x.Calls.Set[e], func(k uint32) {
				if x.CallPairs.Kind[k] != model.MemDef {
					return
				}
				if ws, ok := cellbind.WriteSet(f.b, x, x.CallPairs.Ref[k]); ok && x.Sets.Reason[ws] == model.ReasonInvalid {
					ask(ws, p, laterAsk{kind: askWrite, v: cellbind.VarOf(x, x.CallPairs.Partition[k])})
				}
			})
		}
	}
	l.latest = o.ix.Latest(sets, places)
	// what the function's exits hand its callers is named at every place: a parameter's object, a returned one
	for m := range x.Objects.Kind {
		if x.Objects.Kind[m] == model.ObjParam {
			l.latest[m] = math.MaxInt32
		}
	}
	for _, rs := range x.Returns.Set {
		r.fw.work++
		if x.Sets.Reason[rs] == model.ReasonInvalid {
			for _, m := range cellbind.Members(x, rs) {
				l.latest[m] = math.MaxInt32
			}
		}
	}
	r.fw.later[owner] = l
	r.fw.made += capacity.AllocBytes(capacity.SizeOf[chainLater]()) + mapBytes(l.place) + sliceHeld(l.latest) + mapBytes(l.out) + mapBytes(l.named) + sliceHeld(l.asks)
	return l
}

// chainPlaces are the places of a chain's nodes (next: a node's next ones): its strongly connected components
// (Tarjan's algorithm, iterative), numbered in topological order, so a node reachable from another has a place no
// smaller.
func (r *run) chainPlaces(nodes []uint32, next func(n uint32, visit func(m uint32))) map[uint32]int32 {
	const none = ^uint32(0)
	ix := make(map[uint32]uint32, len(nodes)) // node → its index in nodes
	for i, n := range nodes {
		ix[n] = uint32(i)
	}
	index, low, comp := make([]uint32, len(nodes)), make([]uint32, len(nodes)), make([]uint32, len(nodes))
	for i := range index {
		index[i], comp[i] = none, none
	}
	onStack := make([]bool, len(nodes))
	var stack []uint32
	var clock, ncomp uint32
	type frame struct {
		v    uint32
		next []uint32
		i    int
	}
	for root := range nodes {
		if index[root] != none {
			continue
		}
		var frames []frame
		push := func(v uint32) {
			index[v], low[v] = clock, clock
			clock++
			stack = append(stack, v)
			onStack[v] = true
			var ws []uint32
			next(nodes[v], func(m uint32) { ws = append(ws, ix[m]) })
			frames = append(frames, frame{v: v, next: ws})
		}
		push(uint32(root))
		for len(frames) > 0 {
			fr := &frames[len(frames)-1]
			if fr.i < len(fr.next) {
				w := fr.next[fr.i]
				fr.i++
				switch {
				case index[w] == none:
					push(w)
				case onStack[w]:
					low[fr.v] = min(low[fr.v], index[w])
				}
				continue
			}
			v := fr.v
			frames = frames[:len(frames)-1]
			if len(frames) > 0 {
				u := frames[len(frames)-1].v
				low[u] = min(low[u], low[v])
			}
			if low[v] != index[v] {
				continue
			}
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				comp[w] = ncomp
				if w == v {
					break
				}
			}
			ncomp++
		}
	}
	// Tarjan completes a component after every component it reaches: the reverse of its numbering is topological
	place := make(map[uint32]int32, len(nodes))
	for i, n := range nodes {
		r.fw.work++
		place[n] = int32(ncomp - 1 - comp[i])
	}
	return place
}
