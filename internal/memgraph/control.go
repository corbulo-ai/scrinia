package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Families of control's values, joins of stored rows made at load, numbered in this file's fixed range 40–49
// (famCount bounds them) and registered in the init below:
//   - FamRecover: a panic's value → the recover op that can return it. A recover returns a panic only in a callable a
//     deferred call runs (a call row with AuxDefer into it): the panics are those of the deferring callable's own
//     panic exits (its EdgeCRecover rows to the deferred call), and one row per callee a call of it lets unwind (the
//     callee's exit block, or the dispatch node it calls, whose candidates are its unwound-from rows): the
//     deferring callable's own hops, never a set gathered below it. A row to a callee whose call's set is open
//     carries AuxOpenRow (openUnwindBit).
//   - FamYield: what an iterator passes its yield function → the loop target taking it: the range op's call rows
//     (AuxIterate) name the iterator, or, for a range over a function value made in the function, derive across's
//     function-value rows (valueCallees); a call in it of its first parameter (the yield function, by def→use)
//     passes argument i to the loop's IterKey (i 0) or IterElem (i 1). A function value resolved only across
//     functions (FlagIndirect on the range op) makes no row here: its iterators are the callee query's, per question
//     (yieldFromIterators, indirect_edges.go), and a yield call's argument goes to it per question too
//     (yieldIntoTargets, yield.go). A row's Slot is the yield position, its Compl the iterator's candidate set's.
const (
	FamRecover graphaccess.Family = 40 + iota
	FamYield
)

// FamUnwoundFrom is a callable's exit block → the exit block of each callee whose raise a call of it lets unwind into
// it (no spawn, not stopped by the library that runs it: notUnwinding), or the dispatch node it calls, which has
// rows of its own to each candidate's exit block (unwoundDispatchRows, once per node; a row to a callee whose call's
// set is open carries AuxOpenRow, openUnwindBit): what
// leaves a callee by a raise leaves its caller too, so what a recover receives from below its deferring callable is a
// trajectory over these rows and raises-out (caught.go), never a set gathered at load. Whether a call unwinds is
// read from stored facts: the call row's AuxSpawn and derive across's NoUnwind rows (notUnwinding).
const FamUnwoundFrom graphaccess.Family = 144

func init() {
	Families = append(Families, FamRecover, FamYield, FamUnwoundFrom)
	familyNames[FamRecover] = "recover"
	familyNames[FamYield] = "yield"
	familyNames[FamUnwoundFrom] = "unwound-from"
	familyDecls[FamUnwoundFrom] = famDecl{Fanout: PerSite, Pairs: []pair{{KindBlock, KindBlock}, {KindBlock, KindCallable}, {KindCallable, KindBlock}},
		AuxBits: map[string]uint32{"OpenRow": AuxOpenRow}}
}

// fnControlRows appends callable f's recover, caught (caught.go) and yield rows.
func (gr *Graph) fnControlRows(out []row, f *fnInfo, clock *famClock) []row {
	o := &f.b.Ops
	clock.mark(FamRecover)
	for i, k := range o.Kind {
		if k == model.OpRecover {
			out = gr.recoverRows(out, f.value(uint32(i)))
		}
	}
	clock.mark(FamUnwoundFrom)
	if len(o.Kind) > 0 {
		out = gr.unwoundFromRows(out, gr.Owner[f.value(0)], f)
	}
	clock.mark(FamCaught)
	out = gr.caughtRows(out, f)
	clock.mark(FamRaisesOut)
	out = gr.raisesOutRows(out, f)
	clock.mark(FamYield)
	for i, k := range o.Kind {
		if k != model.OpIterNext || model.IterSource(o.Sub[i]) != model.IterFunction {
			continue
		}
		targets := map[uint32]bool{} // the loop's targets by position
		var pos [2][]uint32
		for j, kk := range o.Kind {
			if (kk == model.OpIterKey || kk == model.OpIterElem) && uint32(o.A[j]) == uint32(i) && uint32(o.B[j]) < 2 {
				pos[o.B[j]] = append(pos[o.B[j]], f.value(uint32(j)))
			}
		}
		iterator := func(t uint32, compl model.Completeness) {
			if targets[t] {
				return
			}
			targets[t] = true
			for p := uint32(0); p < 2; p++ {
				gr.yieldArgs(gr.fns[t], p, func(a uint32) {
					for _, target := range pos[p] {
						out = append(out, row{from: a, to: target, fam: FamYield, slot: p, compl: compl})
					}
				})
			}
		}
		site := f.value(uint32(i))
		gr.callTargetsOf(site, func(t uint32) { iterator(t, model.CompletenessInvalid) })
		// a range over a function value made in f: the callables derive across's function-value rows name, through a
		// dispatch node to its candidates (a value resolved only across functions is the question's: yieldFromIterators)
		gr.valueCallees(site, func(t uint32, _ model.FuncRefForm, compl model.Completeness) {
			if gr.Fn(t) {
				iterator(t, compl)
				return
			}
			cand := model.CompletenessClosedSet // one candidate of the dispatch node's set
			if compl == model.CompletenessOpen {
				cand = compl
			}
			gr.callRows(&gr.Fwd, t, gr.codeAt(site), func(r uint32) {
				if c := gr.Fwd.To[r]; gr.Fn(c) {
					iterator(c, cand)
				}
			})
		})
	}
	return out
}

// yieldArgs calls visit with the value node of each argument at position p (0 or 1) iterator callable tf passes its
// yield function (its first parameter): operand p of each call in tf whose callee is that parameter (callsOf).
func (gr *Graph) yieldArgs(tf *fnInfo, p uint32, visit func(a uint32)) {
	if tf == nil || tf.absent {
		return
	}
	y, ok := tf.params[0]
	if !ok {
		return
	}
	for _, c := range gr.callsOf(tf, y) {
		if a, ok := tf.b.CallOperand(model.OpIx(c), 3+p); ok && uint32(a) < uint32(len(tf.b.Ops.Kind)) {
			visit(tf.value(uint32(a)))
		}
	}
}

// callTargetsOf calls visit with each callable with facts call node v's call rows name, through dispatch nodes to
// their candidates.
func (gr *Graph) callTargetsOf(v uint32, visit func(t uint32)) {
	gr.callTargetsVia(v, func(t uint32, _ bool) { visit(t) })
}

// callTargetsVia is callTargetsOf saying how each target is reached: dispatch when it is a candidate of a dispatch
// node the row names (one of the implementers the call may run), not the callable the row names itself.
func (gr *Graph) callTargetsVia(v uint32, visit func(t uint32, dispatch bool)) {
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		x := gr.Fwd.To[k]
		if !callKinds[gr.Fwd.Kind[k]] || gr.Kinds[x] != KindCallable {
			return
		}
		if gr.Fn(x) {
			visit(x, false)
			return
		}
		gr.callRows(&gr.Fwd, x, gr.codeAt(v), func(r uint32) {
			if t := gr.Fwd.To[r]; gr.Fn(t) {
				visit(t, true)
			}
		})
	})
}

// callsOf are the call ops of f whose callee operand is the value of op p, directly or by a def→use row from it.
func (gr *Graph) callsOf(f *fnInfo, p uint32) []uint32 {
	o := &f.b.Ops
	var out []uint32
	for c, k := range o.Kind {
		if k != model.OpCall {
			continue
		}
		u := uint32(o.A[c])
		if u >= uint32(len(o.Kind)) {
			continue
		}
		hit := u == p
		gr.Rev.Edges(f.value(u), graphaccess.FamDefUse, func(e uint32) {
			hit = hit || gr.Rev.To[e] == f.value(p)
		})
		if hit {
			out = append(out, uint32(c))
		}
	}
	return out
}

// recoverRows appends the rows of recover op r: each deferring callable's own recovered panics, and the hop to each
// callee whose raise unwinds into it after the defer (what lies below arrives there by unwound-from and raises-out).
func (gr *Graph) recoverRows(out []row, r uint32) []row {
	c := gr.Owner[r]
	gr.deferSites(c, func(fn, site uint32) {
		// the deferring callable's own panic exits recovered at this deferred call
		ff := gr.fns[fn]
		e := &ff.d.Edges
		for i, k := range e.Kind {
			if k == model.EdgeCRecover && ff.value(e.To[i]) == site && e.From[i] != model.NoIndex {
				out = gr.panicRows(out, ff, e.From[i], r)
			}
		}
		// what its callees raise: one row from each callee a call of it lets unwind (notUnwinding), only the
		// calls that may run after the defer is registered, from its exit block or from the dispatch node it calls.
		// What lies further below arrives there by stored rows (unwound-from, raises-out): the question follows them,
		// nothing gathers it here.
		early := gr.callsBeforeDefer(ff, site)
		stays := gr.notUnwinding(ff)
		code := gr.codeAt(site)
		gr.unwindingCallees(fn, code, func(t uint32) bool { return stays[t] || early[t] }, func(t uint32, open bool) {
			from := t // a dispatch node: its candidates' exit blocks are its own unwound-from rows (unwoundDispatchRows)
			if gr.Fn(t) {
				from = gr.fns[t].block(model.NoBlock)
			}
			out = append(out, row{from: from, to: r, fam: FamRecover, aux: openUnwindBit(open), compl: model.CompletenessClosedSet})
		})
	})
	return out
}

// openUnwindBit is AuxOpenRow for a recover or unwound-from row to a callee whose call's callee set is open
// (unwindingCallees), 0 otherwise: the raises reaching the row are those of the candidates the index knows, and
// what else the call may run, and raise, is not stated (the open_dispatch break of origins.json).
func openUnwindBit(open bool) uint32 {
	if open {
		return AuxOpenRow
	}
	return 0
}

// unwindingCallees visits each call-layer node a call of callable x lets unwind into x: its callees (a repository
// callable, or a dispatch node) by call rows that are no spawn and that skip does not exclude, each once, with
// whether the set the call runs is open: a call row stored Open, or a dispatch node whose candidate set is open
// (openDispatch).
func (gr *Graph) unwindingCallees(x uint32, code Code, skip func(t uint32) bool, visit func(t uint32, open bool)) {
	seen := map[uint32]bool{}
	open := map[uint32]bool{}
	var order []uint32
	gr.callRows(&gr.Fwd, x, code, func(k uint32) {
		t := gr.Fwd.To[k]
		if gr.Fwd.Aux[k]&model.AuxSpawn != 0 || skip(t) {
			return
		}
		open[t] = open[t] || gr.Fwd.Compl[k] == model.CompletenessOpen
		if !seen[t] {
			seen[t] = true
			order = append(order, t)
		}
	})
	for _, t := range order {
		visit(t, open[t] || !gr.Fn(t) && gr.openDispatch(t))
	}
}

// unwindingTargets visits the repository callables call-layer node t runs: t itself, or each candidate of a dispatch
// node by its call rows that are no spawn.
func (gr *Graph) unwindingTargets(t uint32, code Code, visit func(g *fnInfo)) {
	if gr.Fn(t) {
		visit(gr.fns[t])
		return
	}
	seen := map[uint32]bool{}
	gr.callRows(&gr.Fwd, t, code, func(k uint32) {
		if u := gr.Fwd.To[k]; gr.Fwd.Aux[k]&model.AuxSpawn == 0 && !seen[u] && gr.Fn(u) {
			seen[u] = true
			visit(gr.fns[u])
		}
	})
}

// unwoundDispatchRows are the FamUnwoundFrom rows of every dispatch node a call lets unwind through: the node → each
// candidate's exit block, once per node (a caller's row reaches the node, never each candidate: no site × candidates).
func (gr *Graph) unwoundDispatchRows() []row {
	var out []row
	for t := range gr.fns {
		if gr.fns[t] != nil || gr.Kinds[t] != KindCallable {
			continue
		}
		gr.unwindingTargets(uint32(t), WithTestCode, func(g *fnInfo) {
			out = append(out, row{from: uint32(t), to: g.block(model.NoBlock), fam: FamUnwoundFrom})
		})
	}
	return out
}

// unwoundFromRows appends the FamUnwoundFrom rows of callable c (fnInfo f): c's exit block → the exit block of each
// callee whose raise a call of c lets unwind into c (unwindingCallees, notUnwinding). Test code's candidates
// are included: a question that leaves test code out does not hop into it.
func (gr *Graph) unwoundFromRows(out []row, c uint32, f *fnInfo) []row {
	stays := gr.notUnwinding(f)
	exit := f.block(model.NoBlock)
	gr.unwindingCallees(c, WithTestCode, func(t uint32) bool { return stays[t] }, func(t uint32, open bool) {
		to := t // a dispatch node: its candidates are its own rows (unwoundDispatchRows)
		if gr.Fn(t) {
			to = gr.fns[t].block(model.NoBlock)
		}
		if to != exit {
			out = append(out, row{from: exit, to: to, fam: FamUnwoundFrom, aux: openUnwindBit(open)})
		}
	})
	return out
}

// panicRows appends the row from panic exit blk's value of f to recover op r.
func (gr *Graph) panicRows(out []row, f *fnInfo, blk, r uint32) []row {
	if int(blk) >= len(f.b.Blocks.Exit) || f.b.Blocks.Exit[blk] != model.ExitPanic {
		return out
	}
	sp := f.b.Blocks.Args[blk]
	if sp.N > 0 {
		if v := uint32(f.b.Operands[sp.Off]); v < uint32(len(f.b.Ops.Kind)) {
			// a candidate: the pairing orders a call's panic against the defer by the deferring callable's blocks
			// (callsBeforeDefer), not by path, so a panic paired here may still unwind before the defer on the
			// path it is raised on (an over-approximation, never exact)
			out = append(out, row{from: f.value(v), to: r, fam: FamRecover, compl: model.CompletenessClosedSet})
		}
	}
	return out
}

// deferSites calls visit with each (callable, call op node) whose deferred call row runs callable c.
func (gr *Graph) deferSites(c uint32, visit func(fn, site uint32)) {
	gr.Rev.Edges(c, graphaccess.FamLink, func(k uint32) {
		s := gr.Rev.To[k]
		if fl := callFlags(gr.Rev.Kind[k], gr.Rev.Aux[k]); !callKinds[gr.Rev.Kind[k]] || fl&model.AuxDefer == 0 || fl&model.AuxCreation != 0 ||
			gr.Kinds[s] != KindValue || !gr.Fn(gr.Owner[s]) {
			return
		}
		visit(gr.Owner[s], s)
	})
}

// controlFlags sets the flags control's questions read: a literal folded from a declaration outside the
// repository, a recover op a deferred call runs.
func (gr *Graph) controlFlags() error {
	repo := map[string]bool{}
	for u := 0; u < gr.g.UnitCount(); u++ {
		p, _, err := gr.g.UnitName(uint32(u))
		if err != nil {
			return err
		}
		repo[p] = true
	}
	for c, f := range gr.fns {
		if f == nil {
			continue
		}
		if f.x.Head.Status == model.DeriveComplete {
			w := &f.x.Wiring
			for r, k := range w.Kind {
				if w.Reason[r] == model.ReasonDynamicName && k != model.ItemConfigBind && k != model.ItemNamedCode {
					gr.Flags[f.off[5]+uint32(r)] |= FlagDynamicName
				}
				if k != model.ItemConfigBind || uint32(w.Op[r]) >= uint32(len(f.b.Ops.Kind)) {
					continue
				}
				switch {
				case w.Path[r] != model.NoStr:
					gr.Flags[f.value(uint32(w.Op[r]))] |= FlagConfigKey
				case w.TagKey[r] == model.NoStr: // a struct bind names its keys in its fields' tags: no key of its own
					gr.Flags[f.value(uint32(w.Op[r]))] |= FlagConfigDynamic
				}
			}
		}
		gr.noValueFlags(f)
		o, sy := &f.b.Ops, &f.b.Syms
		for i, k := range o.Kind {
			switch {
			case k == model.OpLiteral && o.B[i] != model.NoOperand:
				s := model.SymIx(o.B[i])
				if s != model.NoSym && int(s) < len(sy.Kind) && sy.Pkg[s] != model.NoStr && !repo[f.b.Strings.At(sy.Pkg[s])] {
					gr.Flags[f.value(uint32(i))] |= FlagLibConst
				}
			case k == model.OpRecover:
				gr.deferSites(uint32(c), func(uint32, uint32) { gr.Flags[f.value(uint32(i))] |= FlagDeferred })
			case k == model.OpCall && model.CallMode(o.Sub[i]) == model.CallDefer:
				v := f.value(uint32(i))
				if gr.Flags[v]&(FlagIndirect|FlagOpenDispatch) != 0 {
					// a deferred function value whose callees the question resolves (some origin of it comes from
					// outside the function) or an open set's candidate: the code it runs may recover, and no row
					// stated at load says it does not
					gr.flagPanicsBelow(uint32(c))
				}
				gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
					if x := gr.Fwd.To[e]; callKinds[gr.Fwd.Kind[e]] && gr.Kinds[x] == KindCallable && !gr.Fn(x) &&
						(gr.openDispatch(x) || gr.Flags[v]&FlagBodilessCandidate != 0) {
						gr.flagPanicsBelow(uint32(c))
					}
				})
			}
		}
	}
	return nil
}

// flagPanicsBelow marks callable fn's exit block as one a deferred call through an open dispatch may recover at: what
// reaches it (its own raises, raises-out; its callees', unwound-from) a question breaks on there, the trajectory over
// stored rows, never a mark set on every panic below by a walk.
func (gr *Graph) flagPanicsBelow(fn uint32) {
	if f := gr.fns[fn]; f != nil && f.b != nil {
		gr.Flags[f.block(model.NoBlock)] |= FlagRecoverOpen
	}
}
