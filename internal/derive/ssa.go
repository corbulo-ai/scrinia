package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// ssa holds a body's reaching definitions of locals: merges, their inputs and, per use, its definition.
type ssa struct {
	nops   uint32
	merges model.MergeTable
	in     model.MergeInputs
	useDef map[model.OpIx]uint32 // Use op → its reaching definition value (NoIndex when none)
	capDef map[[2]uint32]uint32  // (Closure op, capture position) → the definition reaching the Closure op
}

// captures returns the locals a Closure op captures (its Extra operands).
func captures(b *model.Body, i int) []model.Operand {
	sp := b.Ops.Extra[i]
	return b.Operands[sp.Off : sp.Off+sp.N]
}

// defValue returns the local an op defines and the derived value of the definition (Param and CaptureIn are their
// own value; Define and Assign define the value they store).
func defValue(b *model.Body, i int) (model.LocalIx, uint32, bool) {
	o := &b.Ops
	k := o.Kind[i]
	if k == model.OpParam || k == model.OpCaptureIn {
		return model.LocalIx(o.A[i]), uint32(i), true
	}
	if k == model.OpDefine || k == model.OpAssign {
		return model.LocalIx(o.A[i]), uint32(o.B[i]), true
	}
	return 0, 0, false
}

func opsOf(b *model.Body, v int) (lo, hi int) {
	sp := b.Blocks.Ops[v]
	return int(sp.Off), int(sp.Off + sp.N)
}

// locals are a body's locals as placement's variables: Param and CaptureIn define a local as their own value,
// Define and Assign as the value they store; a Use uses it, and a Closure uses each local it captures (a capture
// reads the variable where the closure is created). A block cut by a call that never returns ends at that call: the
// ops after it never run, so they neither define nor use a local (no stored hop arrives at dead code).
type locals struct {
	b   *model.Body
	cut map[int]cutAt
}

func (l locals) Vars() int { return len(l.b.Locals.Role) }

func (l locals) Accesses(v int, w Charge, visit func(Access)) {
	b := l.b
	lo, hi := opsOf(b, v)
	if c, ok := l.cut[v]; ok {
		hi = c.op + 1
	}
	for i := lo; i < hi; i++ {
		w.Add(1)
		if x, val, ok := defValue(b, i); ok {
			visit(Access{Var: int(x), Def: true, Value: val})
		} else if b.Ops.Kind[i] == model.OpUse {
			visit(Access{Var: int(b.Ops.A[i]), Site: Site{Op: uint32(i), Pos: model.NoIndex}})
		} else if b.Ops.Kind[i] == model.OpClosure {
			for k, c := range captures(b, i) {
				visit(Access{Var: int(c), Site: Site{Op: uint32(i), Pos: uint32(k)}})
			}
		}
	}
}

// buildSSA places the locals' merges and connects every Use (and every capture of a Closure) to the definition
// reaching it (PlaceMerges over the locals).
func buildSSA(b *model.Body, f Flow, cut map[int]cutAt, w Charge) *ssa {
	s := &ssa{nops: uint32(len(b.Ops.Kind)), useDef: map[model.OpIx]uint32{}, capDef: map[[2]uint32]uint32{}}
	p := PlaceMerges(f, locals{b: b, cut: cut}, s.nops, w)
	for _, u := range p.Uses {
		if u.Site.Pos == model.NoIndex {
			s.useDef[model.OpIx(u.Site.Op)] = u.Value
		} else {
			s.capDef[[2]uint32{u.Site.Op, u.Site.Pos}] = u.Value
		}
	}
	for m, blk := range p.Block {
		s.merges.Block = append(s.merges.Block, model.BlockIx(blk))
		s.merges.Local = append(s.merges.Local, model.LocalIx(p.Var[m]))
		flags := model.MergeFlags(0)
		if p.From[m] != nil {
			flags = model.MergeRecovered // a catcher's entry merge: inputs from the head and the range's definitions
		}
		s.merges.Flags = append(s.merges.Flags, flags)
		s.merges.In = append(s.merges.In, model.Span{Off: uint32(len(s.in.From)), N: uint32(len(p.In[m]))})
		for pi, val := range p.In[m] {
			s.in.From = append(s.in.From, model.BlockIx(p.InBlock(f, m, pi)))
			s.in.Value = append(s.in.Value, val)
		}
	}
	return s
}
