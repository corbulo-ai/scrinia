// Package cellbind is how a cell of memory is named across a call, read off derive across's stored rows of each
// function: which objects an origin set holds (closed under Parent), how one object stands
// to another (the same, inside it by a key path), a function's variables of a cell identity over a set of objects,
// and a variable's node at a call or at a function's exit. The reader's cell questions use it per question; the
// held graph's build (memgraph) uses it once per call site to derive the binding edges. One implementation of the
// decision, made the same way for both.
package cellbind

import (
	"bytes"
	"cmp"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Node is a memory node of a function: its kind and ref (a MemDef op, a MemMerges row, 0 for MemEntry).
type Node struct {
	Kind model.MemNodeKind
	Ref  uint32
}

// EntryNode is a variable's node at the function's entry.
var EntryNode = Node{Kind: model.MemEntry}

// KeyStep is one key below a parent object.
type KeyStep struct {
	Kind model.PartitionKind
	Key  model.KeyHash
}

// Var is the identity of a cell's variable across functions: its kind, key and flavour (spec 3 row 21: no key is
// translated, variables match by equality of stored keys).
type Var struct {
	Kind   model.PartitionKind
	Key    model.KeyHash
	Flavor model.PartitionFlavor
}

// BindKind is how a bound object stands to a cell.
type BindKind uint8

// The bindings.
const (
	BindSame  BindKind = iota + 1 // the operand points to the cell's object: the cell is its cell of the read's key
	BindExact                     // the operand points to the cell itself (an address naming exactly the read's cell)
	BindBelow                     // the operand points inside the cell: every cell it reaches is a part of the read's
	BindAbove                     // the cell's object is inside the operand's, by every walk of Above
)

// Binding is one way an operand holds a cell.
type Binding struct {
	Kind BindKind
	// Above, of BindAbove, is every walk down the stored field-of edges from an operand's object to a cell's object
	// inside it; nil is the empty walk (the cell is all of an object inside the operand's: no key names it below).
	Above *Descent
}

// Members are the Objects rows of closed set s.
func Members(x *model.AcrossFacts, s model.SetID) []uint32 {
	t := &x.Sets
	var out []uint32
	var walk func(node uint32)
	walk = func(node uint32) {
		if node == model.NoIndex {
			return
		}
		if t.Left[node] == model.NoIndex {
			out = append(out, t.Key[node])
			return
		}
		walk(t.Left[node])
		walk(t.Right[node])
	}
	walk(t.Root[s])
	return out
}

// AllMembers reports whether pred holds for every member of closed set s, at least one, in Members' order: it stops
// at the first member pred refuses, so a test of a large set against a few objects costs what the first miss does.
func AllMembers(x *model.AcrossFacts, s model.SetID, pred func(m uint32) bool) bool {
	root := x.Sets.Root[s]
	return root != model.NoIndex && eachLeaf(&x.Sets, root, pred)
}

// AnyMember reports whether pred holds for some member of closed set s, in Members' order: it stops at the first
// member pred accepts.
func AnyMember(x *model.AcrossFacts, s model.SetID, pred func(m uint32) bool) bool {
	root := x.Sets.Root[s]
	return root != model.NoIndex && !eachLeaf(&x.Sets, root, func(m uint32) bool { return !pred(m) })
}

// eachLeaf visits the leaves below set tree node node, left to right, while visit returns true; it reports whether
// every visit did.
func eachLeaf(t *model.SetTable, node uint32, visit func(m uint32) bool) bool {
	for t.Left[node] != model.NoIndex {
		if !eachLeaf(t, t.Left[node], visit) {
			return false
		}
		node = t.Right[node]
		if node == model.NoIndex {
			return true
		}
	}
	return visit(t.Key[node])
}

// Ancestry is object o's trajectory up its stored field-of edges (Ancestors): an interior or read object c is a field
// of each object b of its parent set, by c's key (Objects.Parent, KeyKind, Key).
type Ancestry struct {
	// Down are o and every object it is inside, each visited once, each with the visited objects directly inside it:
	// the field-of edges the trajectory crossed, read downward. A walk from b down these edges to o is a key path from
	// b to o; on a cycle of parents there are walks of every length, all of them read off the same edges.
	Down map[uint32][]uint32
	// Open: a parent set on the way is Open, so o may be inside objects Down does not name: a relation Down does not
	// show is unknown, never absent.
	Open bool
	of   uint32
	// steps are the objects visited and the parent members read: the trajectory's work
	steps int64
}

// Has reports whether o is b or inside b: b is on o's trajectory.
func (a Ancestry) Has(b uint32) bool {
	_, ok := a.Down[b]
	return ok
}

// FirstStep is how a walk from an object down to another starts: the key of its first step, and whether the walk is
// that step alone (Single) or longer.
type FirstStep struct {
	Step   KeyStep
	Single bool
}

// FirstSteps are the first steps of every walk down the stored field-of edges from b to the ancestry's object o,
// sorted: per object c of the trajectory directly inside b, c's key, alone when c is o, and longer when c is not o
// (c is inside b and o is inside c) or o is on a cycle (o has an object of its own trajectory directly inside it, so a
// walk leaves o and comes back). None when b is not on the trajectory, or is o itself on no cycle.
func (a Ancestry) FirstSteps(x *model.AcrossFacts, b uint32) []FirstStep {
	cycle := len(a.Down[a.of]) > 0
	var out []FirstStep
	add := func(f FirstStep) {
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	for _, c := range a.Down[b] {
		k := KeyStep{x.Objects.KeyKind[c], x.Objects.Key[c]}
		if c == a.of {
			add(FirstStep{k, true})
		}
		if c != a.of || cycle {
			add(FirstStep{k, false})
		}
	}
	slices.SortFunc(out, func(p, q FirstStep) int {
		if c := compareSteps(p.Step, q.Step); c != 0 {
			return c
		}
		switch {
		case p.Single == q.Single:
			return 0
		case p.Single:
			return -1
		}
		return 1
	})
	return out
}

// compareSteps orders key steps by kind, then key.
func compareSteps(p, q KeyStep) int {
	if p.Kind != q.Kind {
		return cmp.Compare(p.Kind, q.Kind)
	}
	return bytes.Compare(p.Key[:], q.Key[:])
}

// Ancestors is object o's trajectory up its stored field-of edges (Objects.Parent, KeyKind, Key): each object
// visited once, each parent set read once per object it is the parent set of; a cycle of parents is crossed once.
// Nothing is enumerated and nothing is cut: every key path from an ancestor down to o is a walk over Down.
func Ancestors(x *model.AcrossFacts, o uint32) Ancestry {
	a := Ancestry{Down: map[uint32][]uint32{o: nil}, of: o}
	todo := []uint32{o}
	for len(todo) > 0 {
		m := todo[0]
		todo = todo[1:]
		a.steps++
		p := x.Objects.Parent[m]
		if p == model.SetID(model.NoIndex) {
			continue
		}
		if x.Sets.Reason[p] != model.ReasonInvalid {
			a.Open = true
			continue
		}
		for _, b := range Members(x, p) {
			a.steps++
			in, seen := a.Down[b]
			a.Down[b] = append(in, m)
			if !seen {
				todo = append(todo, b)
			}
		}
	}
	return a
}

// MeetsAny reports whether closed set s holds any of objects.
func MeetsAny(x *model.AcrossFacts, s model.SetID, objects []uint32) bool {
	if x.Sets.Reason[s] != model.ReasonInvalid {
		return false
	}
	for _, m := range Members(x, s) {
		for _, o := range objects {
			if o == m {
				return true
			}
		}
	}
	return false
}

// InteriorsOf are the objects of x inside object m by key step.
func InteriorsOf(x *model.AcrossFacts, m uint32, step KeyStep) []uint32 {
	var out []uint32
	for o := range x.Objects.Kind {
		if x.Objects.Kind[o] == model.ObjInterior && (KeyStep{x.Objects.KeyKind[o], x.Objects.Key[o]}) == step &&
			MeetsAny(x, x.Objects.Parent[o], []uint32{m}) {
			out = append(out, uint32(o))
		}
	}
	return out
}

// VarOf is variable p of x as a Var.
func VarOf(x *model.AcrossFacts, p uint32) Var {
	return Var{Kind: x.Partitions.Kind[p], Key: x.Partitions.Key[p], Flavor: x.Partitions.Flavor[p]}
}

// CellVars are x's variables of identity c holding the cells of set's objects (spec 3 row 21: variables match by
// equality of stored keys): per member, its private variable of the identity, else the shared one; NoIndex alone
// when x has none (nothing of the function's own wrote the cell).
func CellVars(x *model.AcrossFacts, c Var, set model.SetID) []uint32 {
	shared := model.NoIndex
	private := map[uint32]uint32{}
	for r := range x.Partitions.Kind {
		if VarOf(x, uint32(r)) != c {
			continue
		}
		if o := x.Partitions.Owner[r]; o == model.NoIndex {
			shared = uint32(r)
		} else {
			private[o] = uint32(r)
		}
	}
	var out []uint32
	add := func(p uint32) {
		for _, q := range out {
			if q == p {
				return
			}
		}
		out = append(out, p)
	}
	for _, m := range Members(x, set) {
		p, ok := private[m]
		if !ok {
			p = shared
		}
		add(p)
	}
	if len(out) == 0 {
		out = append(out, shared)
	}
	return out
}

// OtherCodeVar is the Partitions row of x's other-code variable; NoIndex when it has none.
func OtherCodeVar(x *model.AcrossFacts) uint32 {
	for p, k := range x.Partitions.Kind {
		if k == model.PartitionOtherCode {
			return uint32(p)
		}
	}
	return model.NoIndex
}

// ForPairs visits the CallPairs rows of set s of the call and exit sets.
func ForPairs(x *model.AcrossFacts, s model.SetID, visit func(k uint32)) {
	t := &x.CallSets
	var walk func(r uint32)
	walk = func(r uint32) {
		if r == model.NoIndex {
			return
		}
		if t.Left[r] == model.NoIndex {
			visit(t.Key[r])
			return
		}
		walk(t.Left[r])
		walk(t.Right[r])
	}
	walk(t.Root[s])
}

// SetPairs are the pairs of call or exit set s, by variable.
func SetPairs(x *model.AcrossFacts, s model.SetID) map[uint32]Node {
	out := map[uint32]Node{}
	ForPairs(x, s, func(k uint32) {
		out[x.CallPairs.Partition[k]] = Node{x.CallPairs.Kind[k], x.CallPairs.Ref[k]}
	})
	return out
}

// SetPair is the node of variable p in call or exit set s: SetPairs(x, s)[p], read off the set's rows without
// making the map. A follow asks one variable of a callee's exit set at every call it gates, and building the set's
// whole map for each took half the time of a reach run (38 % in map inserts, measured on a 16-minute run).
func SetPair(x *model.AcrossFacts, s model.SetID, p uint32) (Node, bool) {
	var found Node
	ok := false
	ForPairs(x, s, func(k uint32) {
		if x.CallPairs.Partition[k] == p {
			found, ok = Node{x.CallPairs.Kind[k], x.CallPairs.Ref[k]}, true
		}
	})
	return found, ok
}

// ExitPair is the node of variable p at the join of x's normal returns: ExitPairs(x)[p].
func ExitPair(x *model.AcrossFacts, p uint32) (Node, bool) {
	for n, b := range x.Exits.Block {
		if b == model.NoBlock {
			return SetPair(x, x.Exits.Set[n], p)
		}
	}
	return Node{}, false
}

// CallPair is the node of variable p at other-code op c: its pair in c's call set; false when c lists none.
func CallPair(x *model.AcrossFacts, c, p uint32) (Node, bool) {
	if p == model.NoIndex {
		return Node{}, false
	}
	for n, op := range x.Calls.Op {
		if uint32(op) != c {
			continue
		}
		var found Node
		ok := false
		ForPairs(x, x.Calls.Set[n], func(k uint32) {
			if x.CallPairs.Partition[k] == p {
				found, ok = Node{x.CallPairs.Kind[k], x.CallPairs.Ref[k]}, true
			}
		})
		return found, ok
	}
	return Node{}, false
}

// ExitPairs are the pairs of x's exit set at the join of its normal returns, by variable.
func ExitPairs(x *model.AcrossFacts) map[uint32]Node { return ExitPairsAt(x, model.NoBlock) }

// ExitPairsAt are the pairs of the exit set of exit block blk (NoBlock: the join), by variable; the join's when blk
// has no row of its own (the only exit).
func ExitPairsAt(x *model.AcrossFacts, blk model.BlockIx) map[uint32]Node {
	for n, b := range x.Exits.Block {
		if b == blk {
			return SetPairs(x, x.Exits.Set[n])
		}
	}
	if blk != model.NoBlock {
		return ExitPairsAt(x, model.NoBlock)
	}
	return map[uint32]Node{}
}

// ReadRow is the Reads row of reading op r.
func ReadRow(x *model.AcrossFacts, r uint32) (int, bool) {
	rs := &x.Reads
	n := sort.Search(len(rs.Op), func(i int) bool { return uint32(rs.Op[i]) >= r })
	return n, n < len(rs.Op) && uint32(rs.Op[n]) == r
}

// PrevRow is the Prev row of definition op d for variable p.
func PrevRow(x *model.AcrossFacts, d, p uint32) (int, bool) {
	pr := &x.Prev
	for n := sort.Search(len(pr.Def), func(i int) bool { return uint32(pr.Def[i]) >= d }); n < len(pr.Def) && uint32(pr.Def[n]) == d; n++ {
		if pr.Partition[n] == p {
			return n, true
		}
	}
	return 0, false
}

// SortedRun is the run [lo, hi) of rows whose op is c among n rows in op order (at gives row i's op): two binary
// searches, so a question about one op reads a number of rows that grows with the logarithm of the function's rows
// and never with the rows themselves. The across facts' tables that are stated in op order are read through it
// (Origins, Resolve, FuncValues: model.AcrossFacts): a module's own code in a minified bundle holds tens of
// thousands of calls, and a scan of its rows per call asked is quadratic in the function.
func SortedRun(n int, at func(i int) uint32, c uint32) (lo, hi int) {
	lo = sort.Search(n, func(i int) bool { return at(i) >= c })
	hi = lo + sort.Search(n-lo, func(i int) bool { return at(lo+i) > c })
	return lo, hi
}

// OriginRows is the run of Origins rows of op, in operand order.
func OriginRows(x *model.AcrossFacts, op uint32) (lo, hi int) {
	o := x.Origins.Op
	return SortedRun(len(o), func(i int) uint32 { return uint32(o[i]) }, op)
}

// FuncValueRows is the run of FuncValues rows of indirect call c: the callable values made in the function its
// callee value can be.
func FuncValueRows(x *model.AcrossFacts, c uint32) (lo, hi int) {
	calls := x.FuncValues.Call
	return SortedRun(len(calls), func(i int) uint32 { return uint32(calls[i]) }, c)
}

// ResolveRow is the Resolve row of indirect call c; false when it has none (a call that is not live).
func ResolveRow(x *model.AcrossFacts, c uint32) (int, bool) {
	calls := x.Resolve.Call
	lo, hi := SortedRun(len(calls), func(i int) uint32 { return uint32(calls[i]) }, c)
	return hi - 1, hi > lo
}

// OriginSet is the origin set of operand slot of op (its Origins row).
func OriginSet(x *model.AcrossFacts, op, slot uint32) (model.SetID, bool) {
	o := &x.Origins
	for n := sort.Search(len(o.Op), func(i int) bool { return uint32(o.Op[i]) >= op }); n < len(o.Op) && uint32(o.Op[n]) == op; n++ {
		if o.Operand[n] == slot {
			return o.Set[n], true
		}
	}
	return 0, false
}

// OriginRow is the Origins row of operand slot of op.
func OriginRow(x *model.AcrossFacts, op, slot uint32) (int, bool) {
	o := &x.Origins
	for n := range o.Op {
		if uint32(o.Op[n]) == op && o.Operand[n] == slot {
			return n, true
		}
	}
	return 0, false
}
