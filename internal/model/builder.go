package model

import (
	"errors"
	"fmt"
)

// OpHead is the part of an op row every kind shares, given to the generated op builders.
type OpHead struct {
	Site   Site       // function-relative anchor
	Prov   Provenance // evidence
	Type   TypeIx     // type of the value the op yields; NoType for an op that yields none
	Panics MayPanic   // implicit panics this op can raise
	Flags  OpFlags    // flags
}

// BodyBuilder assembles one Body. Blocks are reserved with NewBlock, then filled one at a time: StartBlock opens a
// block, op builders append to it, and an exit method (Jump, Branch, Return, Panic, Select, NoReturn) closes it.
// Misuse is recorded and reported by Finish; the builder never panics.
type BodyBuilder struct {
	body    Body
	strings *Interner
	cur     BlockIx
	started []bool
	errs    []error
	// openWithoutReason is set by AllowOpenWithoutReason.
	openWithoutReason bool
	// expansions numbers the front end's expansion keys in the order of their first row (AddExpansion)
	expansions map[uint32]uint32
}

// NewBodyBuilder returns an empty builder.
func NewBodyBuilder() *BodyBuilder {
	b := &BodyBuilder{cur: NoBlock}
	b.strings = NewInterner(&b.body.Strings)
	return b
}

// String interns s in the body's string pool.
func (b *BodyBuilder) String(s string) StrIx { return b.strings.Intern(s) }

func (b *BodyBuilder) fail(format string, args ...any) {
	b.errs = append(b.errs, fmt.Errorf(format, args...))
}

// NewBlock reserves a block row and returns its index. The first reserved block is the entry block.
func (b *BodyBuilder) NewBlock() BlockIx {
	bl := &b.body.Blocks
	ix := BlockIx(len(bl.Exit))
	bl.Ops = append(bl.Ops, Span{})
	bl.Exit = append(bl.Exit, ExitInvalid)
	bl.Args = append(bl.Args, Span{})
	bl.Succs = append(bl.Succs, Span{})
	bl.Site = append(bl.Site, Site{})
	bl.Prov = append(bl.Prov, Provenance{})
	bl.Try = append(bl.Try, NoRegion)
	bl.Flags = append(bl.Flags, 0)
	b.started = append(b.started, false)
	return ix
}

// NewRecoveredBlock reserves the callable's recovered-return block (BlockRecovered).
func (b *BodyBuilder) NewRecoveredBlock() BlockIx {
	ix := b.NewBlock()
	b.body.Blocks.Flags[ix] = BlockRecovered
	return ix
}

// StartBlock opens block x; following ops are appended to it until its exit is set.
func (b *BodyBuilder) StartBlock(x BlockIx) {
	switch {
	case b.cur != NoBlock:
		b.fail("start block %d: block %d is still open", x, b.cur)
	case int(x) >= len(b.started):
		b.fail("start block %d: not reserved", x)
	case b.started[x]:
		b.fail("start block %d: started twice", x)
	default:
		b.started[x] = true
		b.body.Blocks.Ops[x] = Span{Off: uint32(len(b.body.Ops.Kind))}
		b.cur = x
	}
}

func (b *BodyBuilder) operands(vals []Operand) Span {
	sp := Span{Off: uint32(len(b.body.Operands)), N: uint32(len(vals))}
	b.body.Operands = append(b.body.Operands, vals...)
	return sp
}

// ErrUnsetValue is a value operand given the no-value sentinel (NoOp, 4294967295) where its slot takes a value: a
// front end lowered an expression that yields nothing (a valueless conditional arm, a statement-only expression, a
// name that resolved to nothing) into a place that reads one. The builder refuses it when the op is written, naming
// the op and the slot, so the callable's unit fails named instead of a body that reads a value no op made.
var ErrUnsetValue = errors.New("an unset value (no op made it) where the op reads one")

// unsetValues records each value slot of the op being written (kind k, sub-kind sub, row ix) that holds the
// no-value sentinel though its slot takes a value (OperandVal; OperandOptVal allows none), a binary operator's
// second operand (its slot is optional for the unary operators), and each Merge incoming value that does.
func (b *BodyBuilder) unsetValues(k OpKind, sub uint8, ix OpIx, a, bb, c Operand, extra []Operand) {
	s, ok := OpSchemaOf(k)
	if !ok {
		return // Validate names an undefined kind
	}
	if k == OpOperator && OperatorKind(sub).Binary() && bb == Operand(NoOp) {
		b.fail("op %d (%v %v) B (Y): %w", ix, k, OperatorKind(sub), ErrUnsetValue)
	}
	for _, sl := range []struct {
		name string
		slot OperandSlot
		v    Operand
	}{{"A", s.A, a}, {"B", s.B, bb}, {"C", s.C, c}} {
		if sl.slot.Kind == OperandVal && sl.v == Operand(NoOp) {
			b.fail("op %d (%v) %s (%s): %w", ix, k, sl.name, sl.slot.Name, ErrUnsetValue)
		}
	}
	if s.Extra.Kind == OperandVal {
		for j, v := range extra {
			if v == Operand(NoOp) {
				b.fail("op %d (%v) extra %d (%s): %w", ix, k, j, s.Extra.Name, ErrUnsetValue)
			}
		}
	}
	if s.Extra.Kind == OperandIncoming {
		for j := 1; j < len(extra); j += 2 {
			if extra[j] == Operand(NoOp) {
				b.fail("op %d (%v) incoming %d (from block %d): %w", ix, k, j/2, extra[j-1], ErrUnsetValue)
			}
		}
	}
}

// appendOp is the one place op rows are written; the generated builders call it.
func (b *BodyBuilder) appendOp(k OpKind, sub uint8, h OpHead, a, bb, c Operand, extra []Operand) OpIx {
	ix := OpIx(len(b.body.Ops.Kind))
	b.unsetValues(k, sub, ix, a, bb, c, extra)
	if b.cur == NoBlock {
		b.fail("op %d (kind %d): no open block", ix, k)
	} else {
		b.body.Blocks.Ops[b.cur].N++
	}
	o := &b.body.Ops
	o.Kind = append(o.Kind, k)
	o.Sub = append(o.Sub, sub)
	o.Flags = append(o.Flags, h.Flags)
	o.Panics = append(o.Panics, h.Panics)
	o.Prov = append(o.Prov, h.Prov)
	o.Type = append(o.Type, h.Type)
	o.Site = append(o.Site, h.Site)
	o.A = append(o.A, a)
	o.B = append(o.B, bb)
	o.C = append(o.C, c)
	o.Extra = append(o.Extra, b.operands(extra))
	return ix
}

// Succ is one successor of a block exit.
type Succ struct {
	To   BlockIx  // successor block
	Kind EdgeKind // family-C edge kind
}

func (b *BodyBuilder) exit(e ExitKind, site Site, prov Provenance, args []Operand, succs []Succ) {
	if b.cur == NoBlock {
		b.fail("exit %d: no open block", e)
		return
	}
	for j, a := range args {
		if a == Operand(NoOp) {
			b.fail("block %d (%v) arg %d: %w", b.cur, e, j, ErrUnsetValue)
		}
	}
	bl := &b.body.Blocks
	bl.Exit[b.cur] = e
	bl.Site[b.cur] = site
	bl.Prov[b.cur] = prov
	bl.Args[b.cur] = b.operands(args)
	bl.Succs[b.cur] = Span{Off: uint32(len(b.body.Succs.To)), N: uint32(len(succs))}
	for _, s := range succs {
		b.body.Succs.To = append(b.body.Succs.To, s.To)
		b.body.Succs.Kind = append(b.body.Succs.Kind, s.Kind)
	}
	b.cur = NoBlock
}

// Jump closes the open block with one successor reached for the reason kind.
func (b *BodyBuilder) Jump(site Site, prov Provenance, kind EdgeKind, to BlockIx) {
	b.exit(ExitJump, site, prov, nil, []Succ{{To: to, Kind: kind}})
}

// Branch closes the open block with a two-way choice on cond.
func (b *BodyBuilder) Branch(site Site, prov Provenance, cond ValIx, ifTrue, ifFalse BlockIx) {
	b.exit(ExitBranch, site, prov, []Operand{Operand(cond)},
		[]Succ{{To: ifTrue, Kind: EdgeCTrue}, {To: ifFalse, Kind: EdgeCFalse}})
}

// Return closes the open block by leaving the callable with vals, one per result slot.
func (b *BodyBuilder) Return(site Site, prov Provenance, vals ...ValIx) {
	b.exit(ExitReturn, site, prov, toOperands(vals), nil)
}

// Panic closes the open block by raising a panic with val.
func (b *BodyBuilder) Panic(site Site, prov Provenance, val ValIx) {
	b.exit(ExitPanic, site, prov, []Operand{Operand(val)}, nil)
}

// Select closes the open block with a wait on the communication arms; dflt is the default arm or NoBlock.
func (b *BodyBuilder) Select(site Site, prov Provenance, arms []BlockIx, dflt BlockIx) {
	succs := make([]Succ, 0, len(arms)+1)
	for _, a := range arms {
		succs = append(succs, Succ{To: a, Kind: EdgeCSelectArm})
	}
	if dflt != NoBlock {
		succs = append(succs, Succ{To: dflt, Kind: EdgeCDefault})
	}
	b.exit(ExitSelect, site, prov, nil, succs)
}

// NoReturn closes the open block after a call that never returns.
func (b *BodyBuilder) NoReturn(site Site, prov Provenance) {
	b.exit(ExitNoReturn, site, prov, nil, nil)
}

// Finish checks that every reserved block was filled and closed, validates the body and returns it.
func (b *BodyBuilder) Finish() (*Body, error) {
	if b.cur != NoBlock {
		b.fail("block %d is still open", b.cur)
	}
	for i, s := range b.started {
		if !s {
			b.fail("block %d was reserved but never started", i)
		}
	}
	if err := errors.Join(b.errs...); err != nil {
		return nil, fmt.Errorf("building body: %w", err)
	}
	body := b.body
	if err := Validate(&body); err != nil {
		return nil, err
	}
	if !b.openWithoutReason {
		if err := errors.Join(unexplainedOps(&body)...); err != nil {
			return nil, fmt.Errorf("building body: %w", err)
		}
	}
	return &body, nil
}

// Incoming is one (predecessor block, value) pair of an OpMerge.
type Incoming struct {
	From  BlockIx // predecessor block control arrives from
	Value ValIx   // value the merge takes on that edge
}

func toOperands[T ~uint32](xs []T) []Operand {
	out := make([]Operand, len(xs))
	for i, x := range xs {
		out[i] = Operand(x)
	}
	return out
}

func fromOperands[T ~uint32](ops []Operand) []T {
	out := make([]T, len(ops))
	for i, o := range ops {
		out[i] = T(o)
	}
	return out
}

func incomingOperands(xs []Incoming) []Operand {
	out := make([]Operand, 0, 2*len(xs))
	for _, x := range xs {
		out = append(out, Operand(x.From), Operand(x.Value))
	}
	return out
}

func operandsIncoming(ops []Operand) []Incoming {
	out := make([]Incoming, len(ops)/2)
	for i := range out {
		out[i] = Incoming{From: BlockIx(ops[2*i]), Value: ValIx(ops[2*i+1])}
	}
	return out
}

// extra returns the variable-length operands of op i.
func (b *Body) extra(i OpIx) []Operand {
	sp := b.Ops.Extra[i]
	return b.Operands[sp.Off : sp.Off+sp.N]
}
