package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// switchStmt evaluates its discriminant once and tests the cases in source order with strict equality (===),
// default skipped: no case matching goes to default wherever it stands, else out. Bodies are laid out in source
// order and fall through to the next one unless they leave (ECMA-262 CaseBlockEvaluation), in every dialect.
func (f *fn) switchStmt(n nid, label string) {
	s := f.s
	f.kindRow(n)
	head := f.b.Current()
	tag := f.expr(s.child(n, "value"))
	sb := s.child(n, "body")
	f.kindRow(sb)
	if sc, ok := f.m.b.scopeAt[sb]; ok {
		f.hoist(sc, sb)
	}
	clauses := s.children(sb)
	bodies := make([]model.BlockIx, len(clauses))
	for i := range clauses {
		bodies[i] = f.block()
	}
	f.push(frame{kind: frBreak, label: label, brk: model.NoBlock, cont: model.NoBlock, sw: true})
	var flags model.RegionFlags
	dflt := model.NoBlock
	var cases []int
	for i, c := range clauses {
		f.kindRow(c)
		if s.k(c) == "switch_default" {
			dflt = bodies[i]
			flags |= model.RegionHasDefault
			continue
		}
		cases = append(cases, i)
	}
	otherwise := func() model.BlockIx {
		if dflt != model.NoBlock {
			return dflt
		}
		return f.breakTarget(len(f.frames) - 1)
	}
	if len(cases) == 0 {
		f.jump(n, model.EdgeCNext, otherwise())
	}
	for k, i := range cases {
		v := s.child(clauses[i], "value")
		x := f.expr(v)
		cond := f.typed(f.b.Ops().Operator(f.head(v, f.boolean(), syntaxExact), model.OperatorEq, tag, x), f.boolean())
		next := model.BlockIx(0)
		if k+1 < len(cases) {
			next = f.block()
		} else {
			next = otherwise()
		}
		f.branch(v, cond, bodies[i], next)
		if k+1 < len(cases) {
			f.b.Start(next)
		}
	}
	for i, c := range clauses {
		f.b.Start(bodies[i])
		f.stmts(s.all(c, "body"))
		if !f.b.Live() {
			continue
		}
		if i+1 < len(clauses) {
			flags |= model.RegionFallthrough
			f.jump(c, model.EdgeCFallthrough, bodies[i+1])
			continue
		}
		f.jump(c, model.EdgeCNext, f.breakTarget(len(f.frames)-1))
	}
	after := f.pop()
	f.region(model.RegionSwitch, head, after, label, flags, n)
	if after != model.NoBlock {
		f.b.Start(after)
	}
}
