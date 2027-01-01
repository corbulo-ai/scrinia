package memgraph

import (
	"fmt"
	"time"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// unitRows are one build unit's edges, and the declaration ends they name that are not numbered yet.
type unitRows struct {
	rows    []row
	pending []DeclKey
	index   map[DeclKey]uint32
	// extKeys are the identity keys of the external declarations the unit's link rows name (externalDeclKey)
	extKeys map[DeclKey]string
	// published are the published names of the callables the unit's link rows name (model.LinkPublished)
	published map[uint32]string
	// overloads are those of them that share their name with others (model.LinkNames.Overload)
	overloads map[uint32]overload
	// standard are those of them that the language or its standard library declares (model.LinkNames.Tier)
	standard map[uint32]bool
	tables   int
	clock    *famClock
}

// famClock charges the time between marks to the family marked last (a profile's; nil: no clock).
type famClock struct {
	now  func() time.Time
	cost map[graphaccess.Family]time.Duration
	cur  graphaccess.Family
	last time.Time
}

func newFamClock(now func() time.Time) *famClock {
	if now == nil {
		return nil
	}
	return &famClock{now: now, cost: map[graphaccess.Family]time.Duration{}, last: now()}
}

// mark charges the time since the last mark to the family marked then, and starts f.
func (c *famClock) mark(f graphaccess.Family) {
	if c == nil {
		return
	}
	t := c.now()
	c.cost[c.cur] += t.Sub(c.last)
	c.cur, c.last = f, t
}

func (c *famClock) addTo(m map[graphaccess.Family]time.Duration) {
	if c == nil {
		return
	}
	for f, d := range c.cost {
		m[f] += d
	}
}

func (ur *unitRows) add(r row) { ur.rows = append(ur.rows, r) }

// pend is the pending end of declaration key k (numbered at the unit's commit).
func (ur *unitRows) pend(k DeclKey) uint32 {
	if ur.index == nil {
		ur.index = map[DeclKey]uint32{}
	}
	if i, ok := ur.index[k]; ok {
		return i | pendingBit
	}
	i := uint32(len(ur.pending))
	ur.index[k] = i
	ur.pending = append(ur.pending, k)
	return i | pendingBit
}

// roleOf is the role of operand slot s (UseTable.Slot numbering) of op i: what its kind's schema gives, but the
// ranged value of a range over a function, which the iteration calls (spec 5 row 25: its source is the callee, as a
// call's operand A is; the iteration's own value is the loop's yield function, never the ranged value).
func roleOf(o *model.Ops, i int, s uint32) model.OperandRole {
	if s == 0 && o.IteratesFunction(i) {
		return model.RoleCallee
	}
	sc, ok := model.OpSchemaOf(o.Kind[i])
	if !ok {
		return model.OperandRoleInvalid
	}
	switch s {
	case 0:
		return sc.A.Role
	case 1:
		return sc.B.Role
	case 2:
		return sc.C.Role
	}
	return sc.Extra.Role
}

// setLeaves are the members of set s of trie t.
func setLeaves(t *model.SetTable, s model.SetID) []uint32 {
	if int(s) >= len(t.Root) || t.Root[s] == model.NoIndex {
		return nil
	}
	var out []uint32
	stack := []uint32{t.Root[s]}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if t.Left[x] == model.NoIndex {
			out = append(out, t.Key[x])
			continue
		}
		stack = append(stack, t.Left[x], t.Right[x])
	}
	return out
}

// callableRows are callable c's own rows (localRows); none for a callable the graph holds no facts of.
func (gr *Graph) callableRows(ur *unitRows, c uint32) error {
	if f := gr.fns[c]; f != nil {
		if err := gr.localRows(ur, f); err != nil {
			return fmt.Errorf("memgraph: callable %d: %w", c, err)
		}
	}
	return nil
}

// localRows are the rows of a callable's own tables, in each family's stored direction (graphaccess Forward).
func (gr *Graph) localRows(ur *unitRows, f *fnInfo) error {
	b := f.b
	o := &b.Ops
	nops := uint32(len(o.Kind))
	ur.clock.mark(FamLocalDef)
	// local-def: a Define or Assign of a local → each address of that local
	addrs, uses := map[model.Operand][]uint32{}, map[model.Operand][]uint32{}
	for i, k := range o.Kind {
		if k == model.OpAddrLocal {
			addrs[o.A[i]] = append(addrs[o.A[i]], uint32(i))
		}
		if k == model.OpUse {
			uses[o.A[i]] = append(uses[o.A[i]], uint32(i))
		}
	}
	for i, k := range o.Kind {
		if k == model.OpDefine || k == model.OpAssign {
			for _, a := range addrs[o.A[i]] {
				ur.add(row{from: f.value(uint32(i)), to: f.value(a), fam: FamLocalDef})
			}
		}
		if k == model.OpCaptureIn || k == model.OpParam {
			for _, u := range uses[o.A[i]] {
				ur.add(row{from: f.value(uint32(i)), to: f.value(u), fam: FamLocalEntry})
			}
		}
		if k == model.OpParam {
			// a parameter is its local's definition at entry: an address taken of it (Rust's take(&c) of a
			// parameter c) is of that value as a Define's is
			for _, a := range addrs[o.A[i]] {
				ur.add(row{from: f.value(uint32(i)), to: f.value(a), fam: FamLocalDef})
			}
		}
	}
	ur.clock.mark(FamReturn)
	// return: a return exit's operand → the result slot
	for blk, e := range b.Blocks.Exit {
		if e != model.ExitReturn {
			continue
		}
		sp := b.Blocks.Args[blk]
		for k := uint32(0); k < sp.N; k++ {
			if v := uint32(b.Operands[sp.Off+k]); v < nops {
				ur.add(row{from: f.value(v), to: f.off[7] + k, fam: FamReturn, slot: k, aux: uint32(blk), flag: uint8(b.Blocks.Flags[blk])})
			}
		}
	}
	if f.d.Head.Status == model.DeriveComplete {
		ur.clock.mark(graphaccess.FamOperand)
		u := &f.d.Uses
		user := func(r int) uint32 {
			if u.Op[r] != model.NoOp {
				return f.value(uint32(u.Op[r]))
			}
			return f.block(u.Block[r])
		}
		last := map[uint32]uint32{} // each user's last operand position (the slotIsLast flag)
		for r := range u.Value {
			to := user(r)
			last[to] = max(last[to], u.Slot[r])
		}
		for r := range u.Value {
			to, role := user(r), model.RoleFlow
			if u.Op[r] != model.NoOp {
				role = roleOf(o, int(u.Op[r]), u.Slot[r])
			}
			var isLast uint8
			if u.Slot[r] == last[to] {
				isLast = 1
			}
			ur.add(row{from: f.value(uint32(u.Value[r])), to: to, fam: graphaccess.FamOperand, slot: u.Slot[r], aux: uint32(role), flag: isLast})
		}
		ur.clock.mark(graphaccess.FamDefUse)
		t := &f.d.DefUse
		for r := range t.From {
			ur.add(row{from: f.value(t.From[r]), to: f.value(uint32(t.To[r])), fam: graphaccess.FamDefUse, compl: t.Prov[r].Compl, aux: uint32(t.Reason[r])})
		}
		ur.clock.mark(graphaccess.FamMerge)
		m, in := &f.d.Merges, &f.d.In
		for r := range m.Block {
			sp := m.In[r]
			for k := sp.Off; k < sp.Off+sp.N; k++ {
				if in.Value[k] != model.NoIndex {
					ur.add(row{from: f.value(in.Value[k]), to: f.value(nops + uint32(r)), fam: graphaccess.FamMerge, slot: k - sp.Off, aux: uint32(in.From[k])})
				}
			}
		}
	}
	if f.x.Head.Status != model.DeriveComplete {
		return nil
	}
	x := f.x
	ur.clock.mark(graphaccess.FamOrigins)
	for r := range x.Origins.Op {
		ur.add(row{from: f.value(uint32(x.Origins.Op[r])), to: f.off[4] + uint32(x.Origins.Set[r]), fam: graphaccess.FamOrigins, slot: x.Origins.Operand[r]})
	}
	ur.clock.mark(graphaccess.FamMembers)
	for s := range x.Sets.Root {
		for _, m := range setLeaves(&x.Sets, model.SetID(s)) {
			ur.add(row{from: f.off[4] + uint32(s), to: f.off[3] + m, fam: graphaccess.FamMembers})
		}
	}
	// control (block successors) and parent (an object's parent set) are read by no question: not held
	ur.clock.mark(FamMade)
	for r, k := range x.Objects.Kind {
		if k == model.ObjAlloc && uint32(x.Objects.Op[r]) < nops {
			ur.add(row{from: f.value(uint32(x.Objects.Op[r])), to: f.off[3] + uint32(r), fam: FamMade})
		}
	}
	ur.clock.mark(graphaccess.FamHops)
	h := &x.Hops
	for r := range h.Use {
		ur.add(row{from: f.value(uint32(h.Use[r])), to: f.memNode(h.Kind[r], h.Ref[r], h.Partition[r]), fam: graphaccess.FamHops, flag: h.Definite[r], aux: uint32(h.Given[r])})
	}
	ur.clock.mark(graphaccess.FamPrev)
	p := &x.Prev
	ordered := len(p.Order) > 0 // empty: a generation written before Order rows were stored, every row a definition
	if ordered && len(p.Order) != len(p.Def) {
		return fmt.Errorf("%w: memory rows: %d Order flags for %d Prev rows", store.ErrCorrupt, len(p.Order), len(p.Def))
	}
	for r := range p.Def {
		def := f.memNode(model.MemDef, uint32(p.Def[r]), p.Partition[r])
		if !ordered || p.Order[r] == 0 { // an Order row's op defines no such variable: nothing it stores is there
			ur.add(row{from: f.value(uint32(p.Def[r])), to: def, fam: FamMemDef, slot: p.Partition[r]})
		}
		ur.add(row{from: def, to: f.memNode(p.Kind[r], p.Ref[r], p.Partition[r]), fam: graphaccess.FamPrev, flag: p.Strong[r]})
	}
	ur.clock.mark(graphaccess.FamMemMerge)
	mm, mi := &x.MemMerges, &x.MemIn
	for r := range mm.Block {
		sp := mm.In[r]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			ur.add(row{from: f.memNode(model.MemMerge, uint32(r), mm.Partition[r]), to: f.memNode(mi.Kind[k], mi.Ref[k], mm.Partition[r]),
				fam: graphaccess.FamMemMerge, slot: k - sp.Off, aux: uint32(mi.From[k])})
		}
	}
	ur.clock.mark(graphaccess.FamCallEffects)
	cp := &x.CallPairs
	pairs := func(from uint32, s model.SetID, fam graphaccess.Family) {
		for _, r := range setLeaves(&x.CallSets, s) {
			ur.add(row{from: from, to: f.memNode(cp.Kind[r], cp.Ref[r], cp.Partition[r]), fam: fam})
		}
	}
	for r := range x.Calls.Op {
		pairs(f.value(uint32(x.Calls.Op[r])), x.Calls.Set[r], graphaccess.FamCallEffects)
	}
	for r := range x.Exits.Block {
		pairs(f.block(x.Exits.Block[r]), x.Exits.Set[r], graphaccess.FamExits)
	}
	ur.clock.mark(graphaccess.FamLibrary)
	l := &x.Library
	for r := range l.Call {
		if l.Pass[r] == model.PassIndex && !l.MemberPart(r) {
			// the index object the call makes in result To's elements (its KindLibPassed node): what the call made
			// there, named by the call (a promise's fulfilled value the library settles it to, await.go)
			if p, ok := f.passedNode(uint32(l.Call[r]), l.To[r], model.PassIndex, -1); ok {
				ur.add(row{from: f.value(uint32(l.Call[r])), to: p, fam: graphaccess.FamLibrary, slot: model.NoIndex,
					aux: uint32(l.End[r])<<24 | l.To[r]&auxLibTo | AuxLibPart, compl: model.CompletenessExact})
			}
			continue
		}
		if l.From[r] == model.NoIndex || l.Pass[r] == model.PassAbsent {
			continue // no source operand: the call value's flags say what the result is (columns.go)
		}
		if l.End[r] == model.EndCallback && l.InvokesMember(r) {
			// the function the library invokes is a member's value under the operand: the row names the member's
			// load (its KindLibPassed node), never the operand; a load whose read is not stated names nothing
			if p, ok := f.passedNode(uint32(l.Call[r]), l.From[r], l.Pass[r], r); ok {
				ur.add(row{from: f.value(uint32(l.Call[r])), to: p, fam: graphaccess.FamLibrary, slot: l.From[r],
					aux: uint32(l.End[r])<<24 | l.To[r]&auxLibTo, compl: model.CompletenessExact})
			}
			continue
		}
		// a row passing from a position reads every argument from it on, each a candidate (argrows.go)
		sources := 0
		librarySources(b, uint32(l.Call[r]), l.From[r], l.Pass[r], func(s uint32, candidate bool) {
			a, ok := b.CallOperand(l.Call[r], s)
			if !ok || uint32(a) >= nops {
				return
			}
			sources++
			aux := uint32(l.End[r])<<24 | l.To[r]&auxLibTo
			if model.PartStore(l.End[r], l.Flags[r]) {
				aux |= AuxLibPart
			}
			if l.Pass[r] == model.PassElement || l.Pass[r] == model.PassKey || model.ElemOfElem(l.Pass[r]) {
				aux |= AuxLibElement
			}
			ur.add(row{from: f.value(uint32(l.Call[r])), to: f.value(uint32(a)), fam: graphaccess.FamLibrary, slot: s,
				aux: aux, compl: candidateCompl(model.CompletenessExact, candidate)})
		})
		if sources == 0 {
			// derive stores an argument the call does not pass as PassAbsent: a row naming no operand is a defect
			return fmt.Errorf("%w: library row %d of call op %d names operand slot %d (%s), which the call does not have",
				store.ErrCorrupt, r, l.Call[r], l.From[r], l.Pass[r])
		}
	}
	ur.clock.mark(graphaccess.FamWiring)
	w, wi := &x.Wiring, &x.WiringMergeIn
	prev := func(k model.WiringPrev, ref uint32) (uint32, bool) {
		switch k {
		case model.WiringPrevItem:
			return f.off[5] + ref, true
		case model.WiringPrevMerge:
			return f.off[6] + ref, true
		case model.WiringPrevInvalid, model.WiringPrevEntry:
		}
		return 0, false
	}
	for r := range w.Op {
		if to, ok := prev(w.PrevKind[r], w.Prev[r]); ok {
			ur.add(row{from: f.off[5] + uint32(r), to: to, fam: graphaccess.FamWiring})
		}
	}
	for r, sp := range x.WiringMerges.In {
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			if to, ok := prev(wi.Kind[k], wi.Ref[k]); ok {
				ur.add(row{from: f.off[6] + uint32(r), to: to, fam: graphaccess.FamWiring, slot: k - sp.Off})
			}
		}
	}
	ur.clock.mark(graphaccess.FamNarrow)
	nw := &x.Narrow
	for i := range nw.Op {
		for _, t := range nw.Type[nw.Types[i].Off : nw.Types[i].Off+nw.Types[i].N] {
			ur.add(row{from: f.value(uint32(nw.Op[i])), to: ur.pend(DeclKey{Unit: model.NoIndex, Key: t, Plane: KindType}), fam: graphaccess.FamNarrow})
		}
	}
	classRows(ur, f)
	return nil
}
