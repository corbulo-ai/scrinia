package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// predBuilder builds typed predicates from branch conditions through definitions.
type predBuilder struct {
	b       *model.Body
	s       *ssa
	opens   map[model.OpIx]model.DefUseReason
	opBlock []int   // block of every op
	succ    [][]int // successors of every block (the block graph's)
	t       model.PredTable
	w       *work
	built   map[predKey]uint32 // condition value (and context) → its predicate row, built once per body and shared
	sem     model.UnitSemantics
}

var comparisons = map[model.OperatorKind]model.OperatorKind{model.OperatorEq: model.OperatorEq,
	model.OperatorNe: model.OperatorNe, model.OperatorLt: model.OperatorGt, model.OperatorLe: model.OperatorGe,
	model.OperatorGt: model.OperatorLt, model.OperatorGe: model.OperatorLe, model.OperatorLooseEq: model.OperatorLooseEq,
	model.OperatorLooseNe: model.OperatorLooseNe} // op → op with swapped operands

func (p *predBuilder) row(k model.PredKind) uint32 {
	t := &p.t
	t.Kind = append(t.Kind, k)
	t.Op, t.Subject, t.Origin = append(t.Op, model.OperatorInvalid), append(t.Subject, model.NoIndex), append(t.Origin, model.OriginInvalid)
	t.Other, t.Lit, t.Type = append(t.Other, model.NoIndex), append(t.Lit, model.NoLit), append(t.Type, model.NoType)
	t.Children, t.Reason = append(t.Children, model.Span{}), append(t.Reason, model.ReasonInvalid)
	t.Covers = append(t.Covers, model.CoverInvalid)
	t.LenTrue, t.LenFalse = append(t.LenTrue, model.NoBound), append(t.LenFalse, model.NoBound)
	t.Merge = append(t.Merge, model.NoIndex)
	t.Read = append(t.Read, model.NoIndex)
	return uint32(len(t.Kind) - 1)
}

func (p *predBuilder) children(r uint32, kids ...uint32) {
	p.t.Children[r] = model.Span{Off: uint32(len(p.t.Child)), N: uint32(len(kids))}
	p.t.Child = append(p.t.Child, kids...)
}

func (p *predBuilder) subject(r, v uint32) {
	p.t.Subject[r], p.t.Origin[r] = v, p.origin(v)
	if p.t.Origin[r] == model.OriginField {
		p.t.Read[r] = p.fieldRead(v)
	}
	p.t.Covers[r] = p.covers(p.t.Kind[r], v)
}

// exactDef returns the one exact, non-merge definition of a Use, if any.
func (p *predBuilder) exactDef(v uint32) (uint32, bool) {
	d, ok := p.reachingDef(v)
	if !ok || d >= p.s.nops {
		return 0, false
	}
	return d, true
}

// reachingDef is the single exact reaching definition of a use, an op or a merge.
func (p *predBuilder) reachingDef(v uint32) (uint32, bool) {
	if v >= p.s.nops || p.b.Ops.Kind[v] != model.OpUse {
		return 0, false
	}
	if _, open := p.opens[model.OpIx(v)]; open {
		return 0, false
	}
	d, ok := p.s.useDef[model.OpIx(v)]
	if !ok || d == model.NoIndex {
		return 0, false
	}
	return d, true
}

// isError reports whether value v has the predeclared error type (a fact of the language: TypeError).
func isError(b *model.Body, v uint32) bool {
	t := b.Ops.Type[v]
	return t != model.NoType && int(t) < len(b.Types.Kind) && b.Types.Flags[t]&model.TypeError != 0
}

// fieldRead is the field read op value v is through its exact definitions (origin classified it OriginField: the
// same chain ends at the read).
func (p *predBuilder) fieldRead(v uint32) uint32 {
	o := &p.b.Ops
	for steps := 0; v < p.s.nops && o.Kind[v] == model.OpUse && steps < len(o.Kind); steps++ {
		p.w.Add(1)
		d, ok := p.exactDef(v)
		if !ok {
			return model.NoIndex
		}
		v = d
	}
	if v < p.s.nops && o.Kind[v] == model.OpFieldRead {
		return v
	}
	return model.NoIndex
}

// origin classifies where value v comes from, through exact definitions of locals. It follows the definition chain
// in a loop (no recursion); a chain is at most the body's ops long, since every step reaches an earlier definition.
func (p *predBuilder) origin(v uint32) model.SubjectOrigin {
	o := &p.b.Ops
	for steps := 0; ; steps++ {
		p.w.Add(1)
		if v >= p.s.nops {
			return model.OriginLocal
		}
		k := o.Kind[v]
		if k == model.OpUse {
			if d, ok := p.exactDef(v); ok && steps < len(o.Kind) {
				v = d
				continue
			}
			return model.OriginLocal
		}
		if k == model.OpCall || (k == model.OpExtract && o.Kind[o.A[v]] == model.OpCall) {
			if isError(p.b, v) {
				return model.OriginCallError
			}
			return model.OriginCallResult
		}
		if k == model.OpOperator {
			if r, ok := measureOrigins[model.OperatorKind(o.Sub[v])]; ok {
				return r
			}
			return model.OriginValue
		}
		if r, ok := subjectOrigins[k]; ok {
			return r
		}
		return model.OriginValue
	}
}

// subjectOrigins classifies a predicate subject by its defining op (uses, calls and operators are decided in
// origin); a capture is the closure's input.
var subjectOrigins = map[model.OpKind]model.SubjectOrigin{
	model.OpParam: model.OriginParam, model.OpCaptureIn: model.OriginParam, model.OpFieldRead: model.OriginField,
	model.OpElemRead: model.OriginElem, model.OpGlobalRead: model.OriginGlobal, model.OpLiteral: model.OriginConstant,
	model.OpOpaqueValue: model.OriginOpaque, model.OpOpaqueCall: model.OriginOpaque,
}

// measureOrigins are the operators whose result is a length predicate's measure (D-08).
var measureOrigins = map[model.OperatorKind]model.SubjectOrigin{model.OperatorLen: model.OriginLen, model.OperatorCap: model.OriginCap}

// predKey is a condition value and whether it is tested by the language's coercion to a boolean:
// below a coercion every operand of a short circuit is itself coerced (ToBoolean(a && b) is ToBoolean(a) &&
// ToBoolean(b)), so a value without structure there is a Truthy row, not a Truth row.
type predKey struct {
	v       uint32
	coerced bool
}

// predFrame is a predicate row waiting for its children while build evaluates them: a negation (row allocated,
// before its child, as the recursive form allocated it), or a short circuit (left, then right, then its row).
type predFrame struct {
	v     predKey        // the condition value the frame builds
	kind  model.PredKind // PredNot, or PredAnd / PredOr
	r     uint32         // the negation's row
	right predKey        // the short circuit's right operand
	left  uint32         // the short circuit's left row, once built
	got   bool           // the left row is built
}

// build returns the predicate row of condition value v. It is iterative (an explicit stack of frames:
// no hidden recursion cap): a condition nested to any depth derives with a flat goroutine stack, each step
// charged to the group's work fuse; rows are numbered as a recursive descent numbers them. Each value's predicate
// is built once per body and shared: a left-nested a && b && c … branches on every prefix of the chain, and each
// prefix's row is the left child of the next (rows refer to it), so the chain's rows and work are linear in it.
func (p *predBuilder) build(cond uint32) uint32 {
	if p.built == nil {
		p.built = map[predKey]uint32{}
	}
	var stack []predFrame
	v := predKey{v: cond}
	for {
		r, ok := p.built[v]
		if ok {
			p.w.Add(1)
		} else {
			var sub predKey
			var push *predFrame
			r, sub, push = p.step(v)
			if push != nil {
				push.v = v
				stack = append(stack, *push)
				v = sub
				continue
			}
			p.built[v] = r
		}
		for {
			if len(stack) == 0 {
				return r
			}
			f := &stack[len(stack)-1]
			if f.kind == model.PredNot {
				p.children(f.r, r)
				r = f.r
				p.built[f.v] = r
				stack = stack[:len(stack)-1]
				continue
			}
			if !f.got {
				f.left, f.got = r, true
				v = f.right
				break
			}
			row := p.row(f.kind)
			p.children(row, f.left, r)
			r = row
			p.built[f.v] = r
			stack = stack[:len(stack)-1]
		}
	}
}

// step evaluates condition value key one level: a row (push nil), or a frame waiting for the row of sub.
func (p *predBuilder) step(key predKey) (row uint32, sub predKey, push *predFrame) {
	v, coerced := key.v, key.coerced
	truth := model.PredTruth
	for {
		p.w.Add(1)
		if coerced {
			truth = model.PredTruthy
		}
		if v >= p.s.nops {
			r := p.row(truth)
			p.subject(r, v)
			return r, sub, nil
		}
		o := &p.b.Ops
		k, src := o.Kind[v], uint32(o.A[v])
		op := model.OperatorKind(o.Sub[v])
		_, cmp := comparisons[op]
		pair := k == model.OpExtract && o.B[v] == 1 && src < p.s.nops && commaOk(p.b, src)
		switch {
		case k == model.OpConvert && p.coercesToBool(v):
			v, coerced = src, true
			continue
		case k == model.OpMerge && model.MergeKind(o.Sub[v]) == model.MergeShortCircuit:
			if left, right, kind, ok := p.shortCircuit(v); ok {
				return 0, predKey{left, coerced}, &predFrame{kind: kind, right: predKey{right, coerced}}
			}
		case k == model.OpOperator && op == model.OperatorNot:
			return 0, predKey{v: src}, &predFrame{kind: model.PredNot, r: p.row(model.PredNot)}
		case k == model.OpOperator && cmp:
			return p.compare(op, src, uint32(o.B[v])), sub, nil
		case k == model.OpTypeAssert && model.AssertForm(o.Sub[v]) == model.AssertTest:
			r := p.row(model.PredTypeTest)
			p.subject(r, src)
			p.t.Type[r] = model.TypeIx(o.B[v])
			return r, sub, nil
		case pair && o.Kind[src] == model.OpTypeAssert:
			r := p.row(model.PredTypeTest)
			p.subject(r, uint32(o.A[src]))
			p.t.Type[r] = model.TypeIx(o.B[src])
			return r, sub, nil
		case pair:
			r := p.row(model.PredCommaOk)
			p.subject(r, src)
			return r, sub, nil
		case k == model.OpIterNext:
			r := p.row(model.PredIterMore)
			p.subject(r, src)
			return r, sub, nil
		case k == model.OpUse:
			if d, ok := p.exactDef(v); ok && p.shaped(d) {
				v = d
				continue
			}
		case k == model.OpOpaqueValue || k == model.OpOpaqueCall:
			r := p.row(model.PredUntyped)
			p.subject(r, v)
			p.t.Reason[r] = p.b.Opaques.Reason[src]
			return r, sub, nil
		}
		r := p.row(truth)
		p.subject(r, v)
		return r, sub, nil
	}
}

// coercesToBool reports op v is the language's implicit coercion of its operand to the boolean basic type: a truth
// test of a value that need not be a boolean. Go emits none.
func (p *predBuilder) coercesToBool(v uint32) bool {
	o, ts := &p.b.Ops, &p.b.Types
	if model.ConvertKind(o.Sub[v]) != model.ConvertCoerce {
		return false
	}
	t := o.Type[v]
	return t != model.NoType && int(t) < len(ts.Kind) && ts.Kind[t] == model.TypeBasic && ts.Basic[t] == model.BasicBool
}

// shaped reports whether op d yields a condition with structure (a comparison, negation, short circuit, type
// test, comma-ok, iteration or opaque value); a use of anything else stays a Truth row on the use itself.
func (p *predBuilder) shaped(d uint32) bool {
	o := &p.b.Ops
	k := o.Kind[d]
	_, cmp := comparisons[model.OperatorKind(o.Sub[d])]
	return k == model.OpMerge && model.MergeKind(o.Sub[d]) == model.MergeShortCircuit ||
		k == model.OpOperator && (cmp || model.OperatorKind(o.Sub[d]) == model.OperatorNot) ||
		k == model.OpTypeAssert && model.AssertForm(o.Sub[d]) == model.AssertTest ||
		k == model.OpExtract && o.B[d] == 1 && uint32(o.A[d]) < p.s.nops && commaOk(p.b, uint32(o.A[d])) ||
		k == model.OpIterNext || k == model.OpOpaqueValue || k == model.OpOpaqueCall || k == model.OpUse ||
		k == model.OpConvert && p.coercesToBool(d)
}

func commaOk(b *model.Body, v uint32) bool {
	o := &b.Ops
	k := o.Kind[v]
	return k == model.OpElemRead && model.ElemAccess(o.Sub[v]) == model.ElemMapIndexOk ||
		k == model.OpTypeAssert && model.AssertForm(o.Sub[v]) == model.AssertCommaOk ||
		k == model.OpChanRecv && model.RecvForm(o.Sub[v]) == model.RecvCommaOk
}

func (p *predBuilder) compare(k model.OperatorKind, x, y uint32) uint32 {
	t, absence := absenceTests[k]
	lit, subj := p.absentLit(y), x
	if lit == model.LitInvalid {
		lit, subj = p.absentLit(x), y
	}
	if absence && lit != model.LitInvalid {
		kind := t.nil
		if lit == model.LitUndefined {
			kind = t.undefined
		}
		n := p.row(kind)
		p.subject(n, subj)
		if t.negated {
			r := p.row(model.PredNot)
			p.children(r, n)
			return r
		}
		return n
	}
	o := &p.b.Ops
	r := p.row(model.PredCompare)
	switch {
	case y < p.s.nops && o.Kind[y] == model.OpLiteral:
		p.t.Op[r], p.t.Lit[r] = k, model.LitIx(o.A[y])
		p.subject(r, x)
	case x < p.s.nops && o.Kind[x] == model.OpLiteral:
		p.t.Op[r], p.t.Lit[r] = comparisons[k], model.LitIx(o.A[x])
		p.subject(r, y)
	default:
		p.t.Op[r], p.t.Other[r] = k, y
		p.subject(r, x)
	}
	p.lengthBounds(r)
	return r
}

// testsItself reports whether block blk branches on value v itself or on v's coercion to a boolean: the left
// operand of && or ||. A merge whose left block tests something else of v (?? tests v == null) is no && or ||: its
// value's truth is not the conjunction or disjunction of its operands' truths.
func (p *predBuilder) testsItself(blk int, v uint32) bool {
	sp := p.b.Blocks.Args[blk]
	if sp.N == 0 {
		return false
	}
	c := uint32(p.b.Operands[sp.Off])
	return c == v || c < p.s.nops && p.b.Ops.Kind[c] == model.OpConvert && p.coercesToBool(c) && uint32(p.b.Ops.A[c]) == v
}

// shortCircuit reads a && or || merge: its first input is the left operand from the block that branched on it;
// when that branch's false edge goes to the join the operator is &&, when its true edge does it is ||.
func (p *predBuilder) shortCircuit(v uint32) (left, right uint32, kind model.PredKind, ok bool) {
	sp := p.b.Ops.Extra[v]
	in := p.b.Operands[sp.Off : sp.Off+sp.N]
	if len(in) != 4 {
		return 0, 0, 0, false
	}
	leftBlock := int(in[0])
	join := p.opBlock[v]
	succ := p.succ[leftBlock]
	if p.b.Blocks.Exit[leftBlock] != model.ExitBranch || len(succ) != 2 || !p.testsItself(leftBlock, uint32(in[1])) {
		return 0, 0, 0, false
	}
	kind = model.PredAnd
	switch join {
	case succ[1]:
	case succ[0]:
		kind = model.PredOr
	default:
		return 0, 0, 0, false
	}
	return uint32(in[1]), uint32(in[3]), kind, true
}

// mergeRoots states the predicate of every short-circuit Merge (&&, ||) of a reached block that no cut removes,
// whether or not a branch tests its value (ok := a && b): the merge's row (build, shared with a branch on it) records
// the merge in Merge. A merge shortCircuit cannot read as && or || (?? tests absence, not truth) states none.
func (p *predBuilder) mergeRoots(g *graph) {
	o := &p.b.Ops
	for v := range o.Kind {
		if o.Kind[v] != model.OpMerge || model.MergeKind(o.Sub[v]) != model.MergeShortCircuit {
			continue
		}
		if _, _, _, ok := p.shortCircuit(uint32(v)); !ok {
			continue
		}
		blk := p.opBlock[v]
		if _, cut := g.cut[blk]; g.rpoNum[blk] < 0 || cut {
			continue
		}
		r := p.build(uint32(v))
		p.t.Merge[r] = uint32(v)
	}
}
