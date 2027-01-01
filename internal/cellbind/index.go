package cellbind

import (
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Index is one function's origin sets as a question's object predicate asks them, call after call: whether two sets
// may name one object (MayName), and how an operand holds a cell (Relate).
//
// A set's closure under Parent is every object reachable from its members through their parents' members. Expanded
// object by object, one closure is as large as every set above it, and the join asks it per read and per write of
// a chain: on sets of n members read by n ops that is n³ (measured on the forced shapes of the derive-across cost
// tests: closure members visited grew 8× per doubling of n). The index answers over the stored tries instead, whose
// subtrees many sets share: a graph of trie nodes and objects (a branch → its two sides, a leaf → its object, an
// object → the root of its parent set when that set is closed), condensed once into strongly connected components
// (the parents form cycles through a loop's back edge). A closure is then the objects reachable from a set's root;
// what it holds (a foreign object, an exposed one, a foreign one that is no package variable) is a per-component
// summary; and two closures meet exactly when the two roots reach a common component (every trie node reaches an
// object below it, so a common node is a common object). Whether a set reaches what set b reaches is kept per b and
// component, so asking b against every write of a chain walks each component once. Relate pairs an operand's
// members with a cell's only where the two closures meet (a binding is a member inside, equal to or holding the
// other), over members and ancestors listed once per set and object.
//
// The answers are the definitions' (index_test.go states them member by member and checks them). An Index is safe
// for concurrent use: a callee's index is asked from its callers' units. Work counts the steps it took.
type Index struct {
	x    *model.AcrossFacts
	mu   sync.Mutex
	work int64
	// sink, when set (Sink), is a counter the index adds its steps to as it takes them: a question summing the work of
	// every index it made reads one counter instead of visiting each index
	sink *atomic.Int64

	built bool
	comp  []uint32                        // per graph node (trie nodes, then objects): its component
	off   []uint32                        // per component: its successors' run in succ
	succ  []uint32                        // the components' successor components
	holds []holding                       // per component: what the objects it reaches hold
	meets map[model.SetID]map[uint32]bool // per set b: per component, whether it reaches a component b reaches

	members   map[model.SetID][]uint32
	ancestors map[uint32]Ancestry
	// same are, per object, the objects of x that are it by a fact beyond x's own rows (NewIndexSame): the graph has
	// an edge each way between them, so their closures are one, and Relate binds them as one object
	same map[uint32][]uint32
	// byName: the language has no value that is the address of a variable (ByName), so a package variable is no object that another
	// value may be, but for those of addressed, whose own object the code names as a value (a module)
	byName    bool
	addressed map[uint32]bool
	// relations are, per operand set and cell set, how their members stand to each other (relationsOf): found once
	relations map[[2]model.SetID]relations
	results   map[model.OpIx]uint32 // per call, or OpExtract of its slot, the object its result points at (resultObject)
	// held is the heap its tables and memos hold, stated as they grow (each table as the runtime lays it out:
	// capacity.MapBytes, capacity.AllocBytes), and heldSink a counter it adds them
	// to as well (SinkBytes)
	held     atomic.Int64
	heldSink atomic.Pointer[atomic.Int64]
}

// SinkBytes has the index add the heap it holds to s, what it holds now and every growth from now on (s is shared
// by the indexes one question makes: its charge reads one counter instead of visiting each index).
func (ix *Index) SinkBytes(s *atomic.Int64) {
	ix.heldSink.Store(s)
	s.Add(ix.held.Load())
}

// grow states that the index holds n bytes more.
func (ix *Index) grow(n int64) {
	ix.held.Add(n)
	if s := ix.heldSink.Load(); s != nil {
		s.Add(n)
	}
}

// grew states that map m of slot bytes per entry gained one entry (now n).
func (ix *Index) grew(n int, slot int64) {
	ix.grow(capacity.MapBytes(n, slot) - capacity.MapBytes(n-1, slot))
}

// NewIndexSame is the index of x's sets with each pair of objects in pairs one object: a fact the function's own rows
// cannot state (a call's result that every callee returns as one package variable's address is that variable's
// storage) and its reader composes from stored rows.
func NewIndexSame(x *model.AcrossFacts, pairs [][2]uint32) *Index {
	ix := NewIndex(x)
	for _, p := range pairs {
		if ix.same == nil {
			ix.same = map[uint32][]uint32{}
		}
		ix.same[p[0]] = append(ix.same[p[0]], p[1])
		ix.same[p[1]] = append(ix.same[p[1]], p[0])
	}
	if ix.same != nil {
		ix.grow(capacity.HeapBytes(ix.same, nil))
	}
	return ix
}

// isSame reports whether objects a and b are one by the index's pairs.
func (ix *Index) isSame(a, b uint32) bool {
	for _, o := range ix.same[a] {
		if o == b {
			return true
		}
	}
	return false
}

// holding is what the objects a component reaches hold.
type holding uint8

const (
	holdsForeign    holding = 1 << iota // an object not created here (Foreign)
	holdsExposed                        // an object other code may reach (ObjExposed)
	holdsNamed                          // a foreign object that is no package variable
	holdsOpenParent                     // an object whose stored parent set is Open: inside what is unknown
)

// NewIndex is the index of x's sets, built on its first question.
func NewIndex(x *model.AcrossFacts) *Index {
	ix := &Index{x: x, meets: map[model.SetID]map[uint32]bool{}, members: map[model.SetID][]uint32{},
		ancestors: map[uint32]Ancestry{}, relations: map[[2]model.SetID]relations{}}
	ix.held.Store(capacity.AllocBytes(capacity.SizeOf[Index]()) + 4*capacity.MapHeadBytes)
	return ix
}

// ByName states, before the index's first question, that in the function's language a variable is reached by its name alone
// (model.VariableAddressNever); addressed are the package variables that stand for an object the code takes as a value.
func (ix *Index) ByName(addressed map[uint32]bool) { ix.byName, ix.addressed = true, addressed }

// Sink has the index add every step it takes from now on to s as well (s is shared by the indexes one question
// makes).
func (ix *Index) Sink(s *atomic.Int64) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.sink = s
}

// count adds n steps.
func (ix *Index) count(n int64) {
	ix.work += n
	if ix.sink != nil {
		ix.sink.Add(n)
	}
}

// Work is the steps taken over the index's facts so far: graph nodes and edges built, components walked, members
// listed, operand and cell members paired, ancestors found, one per question.
func (ix *Index) Work() int64 {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	return ix.work
}

// MayName reports whether sets a and b may name one object: an Open set may be any object; closed under Parent they
// share a member; or one holds a foreign object that is no package variable and the other a foreign or an exposed
// one. A package variable is the object its declaration names: it may be another set's object only where that set
// holds a foreign object that is no package variable (a pointer some code gave), never another variable or an object
// created here. b is the set asked against repeatedly (a read's base set against each write of its chain).
func (ix *Index) MayName(a, b model.SetID) bool { return ix.MeetOf(a, b) != MeetNone }

// MayNameAny is MayName of a set of exactly objects objs (no stored set need hold them: what is left of a write's
// base set once later writes replaced some of its objects) against set b: b is Open, the closure under Parent of one
// of objs meets b's, or one side holds a foreign object that is no package variable and the other a foreign or an
// exposed one. No objects name nothing.
func (ix *Index) MayNameAny(objs []uint32, b model.SetID) bool {
	return ix.MeetAny(objs, b) != MeetNone
}

// Unnamed is Latest's place of an object no set asked may name.
const Unnamed = int32(-1)

// Latest is, per object of x, the latest place (at[i] of closed set sets[i]) at which a set whose closure under
// Parent meets the object's is asked (MayNameAny's first route, and Relate's only one); Unnamed when none is. Open
// sets name every object, and the foreign route (Outside) is not a closure's: both are the caller's. Two passes over
// the components: a set's place reaches every component its root reaches, and an object's is the latest place of a
// component its own reaches.
func (ix *Index) Latest(sets []model.SetID, at []int32) []int32 {
	x := ix.x
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.build()
	nc := len(ix.holds)
	up := make([]int32, nc)
	for c := range up {
		up[c] = Unnamed
	}
	for i, s := range sets {
		ix.count(1)
		if r := x.Sets.Root[s]; r != model.NoIndex && x.Sets.Reason[s] == model.ReasonInvalid {
			c := ix.comp[r]
			up[c] = max(up[c], at[i])
		}
	}
	// a component's successors are numbered before it: from the highest, each place is final before it is handed on
	for c := nc - 1; c >= 0; c-- {
		for _, d := range ix.succ[ix.off[c]:ix.off[c+1]] {
			ix.count(1)
			up[d] = max(up[d], up[c])
		}
	}
	// then each component takes the latest place of what it reaches (in place: a successor's is final first)
	down := up
	for c := range nc {
		for _, d := range ix.succ[ix.off[c]:ix.off[c+1]] {
			ix.count(1)
			down[c] = max(down[c], down[d])
		}
	}
	tries := uint32(len(x.Sets.Key))
	out := make([]int32, len(x.Objects.Kind))
	for o := range out {
		ix.count(1)
		out[o] = down[ix.comp[tries+uint32(o)]]
	}
	return out
}

// Outside is what MayName's foreign route reads of closed set s's closure (an object's: the set of it alone, ObjOutside):
// whether it holds a foreign or an exposed object, and whether it holds a foreign object that is no package
// variable. Two closures may name one object by that route when one holds the second and the other the first.
func (ix *Index) Outside(s model.SetID) (outside, named bool) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.count(1)
	ix.build()
	return outsideOf(ix.holdsOf(s))
}

// ObjOutside is Outside of object o's closure.
func (ix *Index) ObjOutside(o uint32) (outside, named bool) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.count(1)
	ix.build()
	return outsideOf(ix.holds[ix.comp[uint32(len(ix.x.Sets.Key))+o]])
}

func outsideOf(h holding) (outside, named bool) {
	return h&(holdsForeign|holdsExposed) != 0, h&holdsNamed != 0
}

// holdsOf is what closed set s's closure holds.
func (ix *Index) holdsOf(s model.SetID) holding {
	r := ix.x.Sets.Root[s]
	if r == model.NoIndex {
		return 0
	}
	return ix.holds[ix.comp[r]]
}

// meet reports whether the closures of closed sets a and b share an object: a's root reaches a component b's root
// reaches.
func (ix *Index) meet(a, b model.SetID) bool {
	ra := ix.x.Sets.Root[a]
	m := ix.reachedBy(b)
	if ra == model.NoIndex || m == nil {
		return false
	}
	return ix.reaches(m, ix.comp[ra])
}

// reachedBy are the components closed set b's root reaches (nil: b is empty), marked on b's first question; each
// component's answer for b is kept in it.
func (ix *Index) reachedBy(b model.SetID) map[uint32]bool {
	rb := ix.x.Sets.Root[b]
	if rb == model.NoIndex {
		return nil
	}
	m, ok := ix.meets[b]
	if !ok {
		m = map[uint32]bool{}
		todo := []uint32{ix.comp[rb]}
		m[ix.comp[rb]] = true
		for len(todo) > 0 {
			c := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			ix.count(1)
			for _, d := range ix.succ[ix.off[c]:ix.off[c+1]] {
				if !m[d] {
					m[d] = true
					todo = append(todo, d)
				}
			}
		}
		ix.meets[b] = m
		ix.grew(len(ix.meets), capacity.SlotOf[model.SetID, map[uint32]bool]())
		ix.grow(capacity.MapBytes(len(m), capacity.SlotOf[uint32, bool]()))
	}
	return m
}

// reaches reports whether component c reaches a component of m's (true there), keeping each answer in m; the
// components form a DAG, so a finished answer is final.
func (ix *Index) reaches(m map[uint32]bool, c uint32) bool {
	if r, ok := m[c]; ok {
		return r
	}
	ix.count(1)
	r := false
	for _, d := range ix.succ[ix.off[c]:ix.off[c+1]] {
		if ix.reaches(m, d) {
			r = true
			break
		}
	}
	m[c] = r
	ix.grew(len(m), capacity.SlotOf[uint32, bool]())
	return r
}

// build condenses the graph of trie nodes and objects into components (Tarjan's algorithm, iterative), with each
// component's successors and what the objects it reaches hold.
func (ix *Index) build() {
	if ix.built {
		return
	}
	ix.built = true
	x := ix.x
	tries := uint32(len(x.Sets.Key))
	n := tries + uint32(len(x.Objects.Kind))
	// edges of node v, visited in order
	edges := func(v uint32, visit func(w uint32)) {
		if v < tries {
			if x.Sets.Left[v] == model.NoIndex {
				visit(tries + x.Sets.Key[v])
				return
			}
			visit(x.Sets.Left[v])
			visit(x.Sets.Right[v])
			return
		}
		p := x.Objects.Parent[v-tries]
		if p != model.SetID(model.NoIndex) && x.Sets.Reason[p] == model.ReasonInvalid && x.Sets.Root[p] != model.NoIndex {
			visit(x.Sets.Root[p])
		}
		for _, o := range ix.same[v-tries] {
			visit(tries + o)
		}
	}
	const none = ^uint32(0)
	index := make([]uint32, n)
	low := make([]uint32, n)
	ix.comp = make([]uint32, n)
	for v := range index {
		index[v], ix.comp[v] = none, none
	}
	var stack []uint32
	onStack := make([]bool, n)
	next := uint32(0)
	ncomp := uint32(0)
	type frame struct {
		v     uint32
		succs []uint32
		i     int
	}
	var members [][]uint32 // per component, its nodes
	for root := range n {
		if index[root] != none {
			continue
		}
		var frames []frame
		push := func(v uint32) {
			index[v], low[v] = next, next
			next++
			stack = append(stack, v)
			onStack[v] = true
			var succs []uint32
			edges(v, func(w uint32) { succs = append(succs, w) })
			ix.count(1 + int64(len(succs)))
			frames = append(frames, frame{v: v, succs: succs})
		}
		push(root)
		for len(frames) > 0 {
			f := &frames[len(frames)-1]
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
			frames = frames[:len(frames)-1]
			if len(frames) > 0 {
				u := frames[len(frames)-1].v
				low[u] = min(low[u], low[v])
			}
			if low[v] != index[v] {
				continue
			}
			// v roots a component: its nodes are the stack down to v; every component they reach is numbered
			var nodes []uint32
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				ix.comp[w] = ncomp
				nodes = append(nodes, w)
				if w == v {
					break
				}
			}
			members = append(members, nodes)
			ncomp++
		}
	}
	// successors and holdings, in numbering order: a component's successors were numbered before it
	ix.off = make([]uint32, ncomp+1)
	ix.holds = make([]holding, ncomp)
	stamp := make([]uint32, ncomp)
	for c := range stamp {
		stamp[c] = none
	}
	for c, nodes := range members {
		cc := uint32(c)
		var h holding
		for _, v := range nodes {
			if v >= tries {
				m := v - tries
				variable := ix.byName && x.Objects.Kind[m] == model.ObjGlobal && !ix.addressed[m]
				f := Foreign(x, m) && !variable
				if f {
					h |= holdsForeign
				}
				if x.Objects.Flags[m]&model.ObjExposed != 0 && !variable {
					h |= holdsExposed
				}
				if f && named(x, m) {
					h |= holdsNamed // a fresh library result is made at its call: no object named before it is it
				}
				if p := x.Objects.Parent[m]; p != model.SetID(model.NoIndex) && x.Sets.Reason[p] != model.ReasonInvalid {
					h |= holdsOpenParent
				}
			}
			edges(v, func(w uint32) {
				d := ix.comp[w]
				if d == cc || stamp[d] == cc {
					return
				}
				stamp[d] = cc
				ix.succ = append(ix.succ, d)
				h |= ix.holds[d]
			})
		}
		ix.holds[cc] = h
		ix.off[cc+1] = uint32(len(ix.succ))
	}
	ix.grow(capacity.AllocBytes(4*int64(cap(ix.comp))) + capacity.AllocBytes(4*int64(cap(ix.off))) +
		capacity.AllocBytes(4*int64(cap(ix.succ))) + capacity.AllocBytes(int64(cap(ix.holds))))
}
