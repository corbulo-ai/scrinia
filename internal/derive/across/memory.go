package across

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// memory is one function's memory SSA over its variables: per live op the
// variables it uses and defines, the merges derive's placement placed, and the node reaching every use.
type memory struct {
	uses  []int          // per use its variable (Partitions row), each op's run in order: its reads' first, own variable first
	reach []uint32       // per use the placed value reaching it: a definition's op, base + a merge's row, or NoIndex
	ops   []opUses       // per op its run of uses
	acc   [][]access     // per op its accesses (accesses)
	defs  []opDef        // per definition, block by block (a later block may hold lower ops); one op's are adjacent
	defAt map[[2]int]int // (op, variable) → its definition
	pl    derive.Placement
	base  uint32    // a merge's value is base + its row
	calls *callFlow // the call sets (callsets.go): per other-code op the variables written since the other-code node before it, with their nodes
	pos   []int     // per write op, its use of the other-code variable (its position among other code); -1 for none
	// blockOther is, per block with several predecessors or a catcher, its use of the other-code variable at its
	// start (the recovered-return block's too).
	blockOther map[int]int
}

// opUses is op i's run of uses: off, n; the first nRead are its reads' (zero for an op that reads nothing).
type opUses struct{ off, n, nRead uint32 }

// opDef is one definition: the op, the variable, its use of that variable (the node before it), and the access of
// the op that defines it (its index in the op's accesses; -1 for the other-code variable an op defines).
type opDef struct {
	op, v int
	use   int
	acc   int
	cover bool // a part variable the whole write at acc covers (covered), not its own
}

// memSource is the memory accesses as placement's variables (derive.VarSource): per block, per live op in order,
// its uses then its definitions. A use's site is its op and its row of uses; a definition's value is its op.
type memSource struct {
	nvars  int
	blocks [][]derive.Access
}

func (m memSource) Vars() int { return m.nvars }

func (m memSource) Accesses(v int, w derive.Charge, visit func(derive.Access)) {
	for _, x := range m.blocks[v] {
		w.Add(1)
		visit(x)
	}
}

// opPlan is one live op's variables before placement: its uses (its reads' first, nRead of them, own variable
// first; then its writes'), its definitions with the access defining each (-1 for the other-code variable), whether
// it is an other-code op and whether it writes (it uses the other-code variable for its position, A2).
type opPlan struct {
	uses   []int
	nRead  int
	defs   []int
	defAcc []int
	cover  []bool // per definition: a part its access's whole write covers
	other  bool
	writes bool
}

// planMemory lists every live op's uses and definitions (accesses, touch, otherCode), places the memory merges
// over the variables with derive's placement and records the node reaching every use. An op's uses are its reads'
// (own variable first), then its writes', then the variables it defines; each variable once per op, so no op
// defines one variable twice. A write also uses the
// other-code variable for its position among other code (A2) even where its base is not exposed; a block with
// several predecessors uses it at its start, for its merges' other-code node.
func (a *fn) planMemory() *memory {
	nops := len(a.b.Ops.Kind)
	m := &memory{ops: make([]opUses, nops), acc: make([][]access, nops), defAt: map[[2]int]int{}, base: uint32(nops),
		pos: make([]int, nops), blockOther: map[int]int{}}
	plans := make([]opPlan, nops)
	oc := a.pt.intern(otherCodeVar)
	for i := range a.b.Ops.Kind {
		a.w.Add(1)
		if a.live[i] {
			a.opAccesses(i, m)
		}
	}
	parts := a.partVars(m.acc)
	for i := range a.b.Ops.Kind {
		a.w.Add(1)
		if a.live[i] {
			plans[i] = a.planOp(i, m, oc, parts)
		}
	}
	m.calls = a.callSets(plans, oc)
	starts := m.calls.mergeUses() // per block, the variables whose merge there a call set names
	src := memSource{blocks: make([][]derive.Access, len(a.b.Blocks.Ops))}
	catcher := map[int]bool{} // a catcher's merges take their other-code node at its start, as a join's do
	for _, c := range a.flow.Catchers {
		a.w.Add(1)
		catcher[c.Block] = true
	}
	for blk, sp := range a.b.Blocks.Ops {
		a.w.Add(1)
		if blk == a.recovered {
			continue // no edge enters it: its memory is its own (recoveredMemory)
		}
		if len(a.flow.Pred[blk]) > 1 || catcher[blk] {
			u := len(m.uses)
			m.uses = append(m.uses, oc)
			m.blockOther[blk] = u
			src.blocks[blk] = append(src.blocks[blk], derive.Access{Var: oc, Site: derive.Site{Op: model.NoIndex, Pos: uint32(u)}})
		}
		for _, v := range starts[blk] { // the merge a call set names is placed: its variable is used at the block's start
			a.w.Add(1)
			src.blocks[blk] = append(src.blocks[blk], derive.Access{Var: v, Site: derive.Site{Op: model.NoIndex, Pos: uint32(len(m.uses))}})
			m.uses = append(m.uses, v)
		}
		for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
			a.w.Add(1)
			m.pos[i] = -1
			if !a.live[i] {
				continue
			}
			pl := &plans[i]
			m.ops[i].off = uint32(len(m.uses))
			at := map[int]int{} // variable → its use of op i
			use := func(v int) int {
				if u, ok := at[v]; ok {
					return u
				}
				u := len(m.uses)
				at[v] = u
				m.uses = append(m.uses, v)
				src.blocks[blk] = append(src.blocks[blk], derive.Access{Var: v, Site: derive.Site{Op: uint32(i), Pos: uint32(u)}})
				return u
			}
			for _, v := range pl.uses {
				a.w.Add(1)
				if u := use(v); v == oc && pl.writes {
					m.pos[i] = u
				}
			}
			m.ops[i].nRead = uint32(pl.nRead)
			first := len(m.defs)
			for n, v := range pl.defs {
				a.w.Add(1)
				u := use(v)
				if !m.defines(i, v) {
					m.defAt[[2]int{i, v}] = len(m.defs)
					m.defs = append(m.defs, opDef{op: i, v: v, use: u, acc: pl.defAcc[n], cover: pl.cover[n]})
				}
			}
			for _, d := range m.defs[first:] {
				a.w.Add(1)
				src.blocks[blk] = append(src.blocks[blk], derive.Access{Var: d.v, Def: true, Value: uint32(i)})
			}
			m.ops[i].n = uint32(len(m.uses)) - m.ops[i].off
		}
	}
	src.nvars = len(a.pt.rows)
	m.pl = derive.PlaceMerges(a.flow, src, m.base, a.w)
	m.reach = make([]uint32, len(m.uses))
	for u := range m.reach {
		a.w.Add(1)
		m.reach[u] = model.NoIndex
	}
	for _, r := range m.pl.Uses {
		a.w.Add(1)
		m.reach[r.Site.Pos] = r.Value
	}
	a.recoveredMemory(m, plans, oc)
	return m
}

// opAccesses lists live op i's accesses (accesses), each with its exposure and owner, as m.acc[i].
func (a *fn) opAccesses(i int, m *memory) {
	xs := a.accesses(i)
	for xi := range xs {
		a.w.Add(1)
		if a.exp == nil && a.first != nil {
			// privacy assumed before the first solve (private_first.go): an assumed private literal's access is its own
			xs[xi].owner = a.firstOwner(xs[xi])
			xs[xi].exposed = xs[xi].owner == 0
			continue
		}
		xs[xi].exposed = a.exposedAccess(i, xi)
		xs[xi].owner = a.ownerAccess(i, xi)
		if a.exp != nil {
			if k, ok := a.exp.field[i][xi]; ok {
				xs[xi].field, xs[xi].key = true, k
			}
		}
	}
	m.acc[i] = xs
}

// planOp is live op i's variables (opPlan): its accesses' touch lists, a whole write's parts (covered), the
// other-code definition of an other-code op, and a write's position use of the other-code variable oc.
func (a *fn) planOp(i int, m *memory, oc int, parts map[partition][]partOf) opPlan {
	var pl opPlan
	seen := map[int]bool{}
	use := func(p partition) {
		if v := a.pt.intern(p); !seen[v] {
			seen[v] = true
			pl.uses = append(pl.uses, v)
		}
	}
	xs := m.acc[i]
	for _, read := range []bool{true, false} {
		a.w.Add(1)
		for xi, x := range xs {
			a.w.Add(1)
			if x.write == read {
				continue
			}
			pl.writes = pl.writes || x.write
			if creation(a.b, x) {
				// a creation defines the parts of the object it makes, and only those (they are new: no write before it
				// reaches them, so it uses only what it defines); a whole read of the object is not one of its parts. A
				// private object's parts are its own variables, whose entry state the reader ends at its creation
				// (FlagEntryMade): it defines none
				if x.owner != 0 {
					continue
				}
				for _, p := range a.covered(x, parts) {
					a.w.Add(1)
					use(p)
					pl.defs, pl.defAcc, pl.cover = append(pl.defs, a.pt.intern(p)), append(pl.defAcc, xi), append(pl.cover, true)
				}
				continue
			}
			us, ds := a.touch(x)
			for _, p := range us {
				a.w.Add(1)
				use(p)
			}
			for _, p := range ds {
				a.w.Add(1)
				pl.defs, pl.defAcc, pl.cover = append(pl.defs, a.pt.intern(p)), append(pl.defAcc, xi), append(pl.cover, false)
			}
			if !wholeCovers(a.b, x) {
				continue
			}
			for _, p := range a.covered(x, parts) {
				a.w.Add(1)
				pl.defs, pl.defAcc, pl.cover = append(pl.defs, a.pt.intern(p)), append(pl.defAcc, xi), append(pl.cover, true)
			}
		}
		if read {
			pl.nRead = len(pl.uses)
		}
	}
	if pl.writes {
		use(otherCodeVar)
	}
	if a.otherCode(i) {
		pl.other = true
		pl.defs, pl.defAcc, pl.cover = append(pl.defs, oc), append(pl.defAcc, -1), append(pl.cover, false)
	}
	return pl
}

// node is the memory node a placed value names.
func (m *memory) node(v uint32) (kind model.MemNodeKind, ref uint32) {
	switch {
	case v == model.NoIndex:
		return model.MemEntry, 0
	case v < m.base:
		return model.MemDef, v
	default:
		return model.MemMerge, v - m.base
	}
}

// defines reports whether op i defines variable v (once its definitions are listed).
func (m *memory) defines(i, v int) bool {
	_, ok := m.defAt[[2]int{i, v}]
	return ok
}

// def is the definition of variable v at op i; false when op i does not define v.
func (m *memory) def(i, v int) (opDef, bool) {
	j, ok := m.defAt[[2]int{i, v}]
	if !ok {
		return opDef{}, false
	}
	return m.defs[j], true
}

// useAt is op i's use of variable v; false when op i does not use v.
func (m *memory) useAt(i, v int, w *work) (int, bool) {
	ou := m.ops[i]
	for u := ou.off; u < ou.off+ou.n; u++ {
		w.Add(1)
		if m.uses[u] == v {
			return int(u), true
		}
	}
	return 0, false
}

// siblingUses are write op i's uses of a variable of a key it defines in the other of the whole and part flavours
// (a part write's use of the whole aggregates' variable, a whole write's of the parts'): its position among the
// writes of that variable, which orders a part write and a whole write of one aggregate (Q5).
func (a *fn) siblingUses(i int) []int {
	m := a.m
	ou := m.ops[i]
	var out []int
	for u := int(ou.off); u < int(ou.off+ou.n); u++ {
		a.w.Add(1)
		v := m.uses[u]
		pv := a.pt.rows[v]
		if pv.flavor != model.FlavorWhole && pv.flavor != model.FlavorPart || m.defines(i, v) {
			continue
		}
		sib := pv
		sib.flavor = model.FlavorWhole + model.FlavorPart - pv.flavor
		if sv, ok := a.pt.byP[sib]; ok && m.defines(i, sv) {
			out = append(out, u)
		}
	}
	return out
}

// defsByOp are the definitions' indexes in op order. They are listed block by block, and a function's blocks need
// not be in op order (an inner return of one branch is a later block holding lower ops); one op's stay in the order
// listed.
func (m *memory) defsByOp(w *work) []int {
	byOp := make([]int, len(m.defs))
	for n := range byOp {
		w.Add(1)
		byOp[n] = n
	}
	sort.SliceStable(byOp, func(x, y int) bool { return m.defs[byOp[x]].op < m.defs[byOp[y]].op })
	return byOp
}

// wholeCovers reports whether whole write x defines the parts it covers (covered): a write of a private object's
// whole cell (its variables are that object's own, so the definition replaces exactly its parts), other than a
// parameter's or capture's (their cells hold what was given on entry, as the entry state does); and a store through
// a pointer (*b = v), which writes every field and element of the object it names: on the type's shared part
// variables, so a forward follow of an earlier part write (b.n = 5) meets the store on its own chain, which replaces
// the part where the store's base is one run-time object (strong: a covered row) and passes it otherwise.
func wholeCovers(b *model.Body, x access) bool {
	k := b.Ops.Kind[x.op]
	return x.owner != 0 && k != model.OpParam && k != model.OpCaptureIn || x.form == formDeref && k == model.OpStore
}
