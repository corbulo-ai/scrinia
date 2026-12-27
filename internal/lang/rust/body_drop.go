package rust

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Drop (Reference, "Destructors"). A local whose type has a Drop impl the unit reads (the crate's, std's: a
// MutexGuard's release, a stub's), or holds such a value by value in a struct field (drop glue), is dropped where its scope ends: <T as std::ops::Drop>::drop(&mut x), an implicit
// call, the locals of a scope in reverse declaration order, on every exit of the scope (its end, a return, a
// break or continue leaving it, `?`), not after the value was moved out. While a panic unwinds, the locals still
// owned are dropped too: each droppable local opens a finaliser region (model/region.go: a resource scope is a
// finaliser region whose cleanup holds the release calls) from its binding to its scope's end, whose cleanup
// drops it and raises again; normal exits get the same calls inline. Go's CallDefer/OpCleanup run at the
// callable's exit, not at a block's end or a loop iteration's: they are not Rust's drop.

// ownState is whether a droppable local still owns its value on the path being translated.
type ownState uint8

const (
	owned      ownState = iota // owns it: dropped at the scope's exits
	movedOut                   // moved out on this path: not dropped
	maybeMoved                 // moved on some path reaching here: dropped Open (rustc's drop flag decides)
)

// dropStep is one implicit drop call of a value's drop glue: the Drop impl's members' Recv, reached through the
// fields path from the local.
type dropStep struct {
	fields []translate.SymSpec
	recv   string
	pkg    string // the crate declaring the Drop impl
}

// dropLocal is a droppable local of a scope.
type dropLocal struct {
	l       local
	glue    []dropStep
	at      treesitter.Node
	state   ownState
	everOut bool // moved out somewhere in its scope: its unwinding drop is Open
	region  int  // its finaliser region (index into x.tries)
	cond    int  // the conditional depth it was bound at
}

// dscope is a scope's droppable locals, in declaration order.
type dscope struct {
	node   treesitter.Node
	locals []*dropLocal
}

// tryRegion is a finaliser region opened by a droppable local.
type tryRegion struct {
	head, end, after, finally model.BlockIx
	site                      model.Site
	parentLocal               int // the region of the scope's previous droppable local (-1: the enclosing one)
}

// dropGlue is the drop calls a value of type t needs (its own Drop impl's, then its fields' in declaration order);
// why is set when whether t needs drops is not known (a generic or unknown type, glue this stage does not model).
func (x *bx) dropGlue(t *rt, seen map[string]bool) (steps []dropStep, why model.Reason) {
	steps, why, _ = x.glueOf(t, seen)
	return steps, why
}

// glueAnswer is a type's drop glue as dropGlue found it; cut is set when the cycle guard cut it short (a type of
// the crate met again below itself adds nothing there).
type glueAnswer struct {
	steps []dropStep
	why   model.Reason
	cut   bool
}

// glueOf is dropGlue kept per type for the body, so a type shared by many fields (a DAG of types) is read once,
// not once per path to it. An answer the guard did not cut reads no type of seen (a type of seen it reached would
// reach itself: its own guard would have cut it), so it is every asker's; a cut one is kept only as the answer to
// an ask with nothing seen, and is reused only there: it is never the answer below another type, where the guard
// may cut it elsewhere, nor in place of the full answer.
func (x *bx) glueOf(t *rt, seen map[string]bool) (steps []dropStep, why model.Reason, cut bool) {
	k := rtKey(t)
	if a, ok := x.glue[k]; ok && (!a.cut || len(seen) == 0) {
		return slices.Clip(a.steps), a.why, a.cut
	}
	steps, why, cut = x.glueOnce(t, seen)
	if !cut || len(seen) == 0 {
		if x.glue == nil {
			x.glue = map[string]glueAnswer{}
		}
		x.glue[k] = glueAnswer{steps: steps, why: why, cut: cut}
	}
	return slices.Clip(steps), why, cut
}

// glueOnce reads type t's drop glue (dropGlue), its parts' through glueOf; cut is set when the cycle guard cut it
// or a part's.
func (x *bx) glueOnce(t *rt, seen map[string]bool) (steps []dropStep, why model.Reason, cut bool) {
	x.glues++
	t = x.expand(t)
	switch {
	case t == nil || t.kind == model.TypeUnresolved:
		return nil, model.ReasonMissingType, false
	case t.kind == model.TypeParam:
		return nil, model.ReasonMissingType, false
	case t.kind == model.TypeTuple || t.kind == model.TypeArray:
		for _, e := range append([]*rt{t.elem}, membersOf(t)...) {
			if e == nil {
				continue
			}
			s, w, c := x.glueOf(e, seen)
			cut = cut || c
			if len(s) > 0 || w == model.ReasonNotBuilt {
				return nil, model.ReasonNotBuilt, cut // elements' glue is not modelled
			}
		}
		return nil, model.ReasonInvalid, cut
	case t.kind != model.TypeNamed && t.kind != model.TypeInstance:
		return nil, model.ReasonInvalid, false
	}
	s := t.sym
	te := x.envOf(s.Pkg)
	if s.Pkg != x.unitID {
		// a type of another crate: its own Drop impl when one the unit reads states it (std's MutexGuard, a
		// stub's), never its private fields' glue (std's glue, R12)
		for _, r := range x.implsOf(x.langTrait("ops::Drop")) {
			if te != nil && newBinding(r.vars).unify(r.pat, t) {
				return []dropStep{{recv: r.recv(), pkg: r.crate}}, model.ReasonInvalid, false
			}
		}
		for _, a := range t.args() {
			g, w, c := x.glueOf(a, seen)
			cut = cut || c
			if len(g) > 0 || w == model.ReasonNotBuilt {
				return nil, model.ReasonMissingDependency, cut // a container of droppable values: its crate's glue
			}
		}
		return nil, model.ReasonInvalid, cut
	}
	id := s.Pkg + "::" + s.Name
	if seen[id] {
		return nil, model.ReasonInvalid, true
	}
	seen[id] = true
	defer delete(seen, id)
	// the type's own Drop impl: its drop runs first, then the fields' glue
	for _, r := range x.implsOf(x.langTrait("ops::Drop")) {
		if newBinding(r.vars).unify(r.pat, t) {
			steps = append(steps, dropStep{recv: r.recv(), pkg: r.crate})
			break
		}
	}
	if len(te.variants[s.Name]) > 0 {
		for _, v := range te.variants[s.Name] {
			for _, f := range te.fields[s.Name+"."+v] {
				g, w, c := x.glueOf(f.t, seen)
				cut = cut || c
				if len(g) > 0 || w == model.ReasonNotBuilt {
					return steps, model.ReasonNotBuilt, cut // a payload's glue depends on the variant: not modelled
				}
			}
		}
		return steps, model.ReasonInvalid, cut
	}
	o, ok := x.ownerOfType(t)
	if !ok {
		return steps, model.ReasonInvalid, cut
	}
	for _, f := range te.fields[o.key] {
		ft := x.fieldTypeOf(o, f.name, t)
		g, w, c := x.glueOf(ft, seen)
		cut = cut || c
		if w == model.ReasonNotBuilt || w == model.ReasonMissingDependency {
			return steps, w, cut
		}
		for _, st := range g {
			st.fields = append([]translate.SymSpec{fieldSym(o.crate, o.key, f.name)}, st.fields...)
			steps = append(steps, st)
		}
	}
	return steps, model.ReasonInvalid, cut
}

// membersOf are a tuple's element types.
func membersOf(t *rt) []*rt {
	var out []*rt
	for _, m := range t.mems {
		out = append(out, m.t)
	}
	return out
}

// bindDrop registers a local just bound: a droppable one joins its scope and opens its finaliser region; one whose
// need of drops is not known is recorded (an unresolved callee "drop": no drop guessed).
func (x *bx) bindDrop(l local, at treesitter.Node, role model.LocalRole) {
	if role != model.LocalVar && role != model.LocalParam && role != model.LocalReceiver || len(x.dscopes) == 0 {
		return
	}
	if x.held != nil {
		*x.held = append(*x.held, heldDrop{l: l, at: at, role: role})
		return
	}
	glue, why := x.dropGlue(l.t, map[string]bool{})
	if why != model.ReasonInvalid && (len(glue) == 0 || why != model.ReasonMissingType) {
		if role != model.LocalReceiver { // a receiver is &self or self of the impl's type: its own glue, known
			x.b.Unresolved(model.UnresolvedCallee, "drop", why, x.site(at), model.NoSym, model.NoOp)
		}
		if len(glue) == 0 || why == model.ReasonNotBuilt {
			return
		}
	}
	if len(glue) == 0 {
		return
	}
	d := &dropLocal{l: l, glue: glue, at: at, region: -1, cond: len(x.conds)}
	sc := x.dscopes[len(x.dscopes)-1]
	if x.b.Live() {
		head := x.b.Block()
		x.b.Ops().Jump(x.site(at), syn, model.EdgeCNext, head)
		parent := -1
		if len(sc.locals) > 0 {
			parent = sc.locals[len(sc.locals)-1].region
		}
		x.tries = append(x.tries, tryRegion{head: head, end: model.NoBlock, after: model.NoBlock, finally: model.NoBlock,
			site: x.site(at), parentLocal: parent})
		d.region = len(x.tries) - 1
		x.start(head) // the region is open: its head is protected by it
	}
	sc.locals = append(sc.locals, d)
	x.droppable[l.ix] = d
}

// moveOut records that local l's value is moved out on this path.
func (x *bx) moveOut(l local) {
	d, ok := x.droppable[l.ix]
	if !ok || x.noMove > 0 {
		return
	}
	d.state, d.everOut = movedOut, true
	if len(x.conds) > d.cond {
		x.conds[len(x.conds)-1][d] = true
	}
}

// enterCond opens a conditional part (a branch, an arm, a loop body, a short-circuit right side): a move in it is
// a move on some paths only once it closes.
func (x *bx) enterCond() { x.conds = append(x.conds, map[*dropLocal]bool{}) }

// leaveCond closes a conditional part: what it moved out of locals bound outside it is maybe moved.
func (x *bx) leaveCond() {
	top := x.conds[len(x.conds)-1]
	x.conds = x.conds[:len(x.conds)-1]
	for d := range top {
		if d.cond <= len(x.conds) {
			d.state = maybeMoved
			if len(x.conds) > d.cond {
				x.conds[len(x.conds)-1][d] = true
			}
		}
	}
}

// dropsFrom emits, before an exit at at, the drops of every scope from depth on (innermost first, each in reverse
// declaration order) of the locals still owned.
func (x *bx) dropsFrom(depth int, at treesitter.Node) {
	if !x.b.Live() {
		return
	}
	for i := len(x.dscopes) - 1; i >= depth; i-- {
		ls := x.dscopes[i].locals
		for k := len(ls) - 1; k >= 0; k-- {
			switch ls[k].state {
			case owned:
				x.dropCall(at, ls[k], typed)
			case maybeMoved:
				x.dropCall(at, ls[k], open(model.ReasonNotBuilt))
			case movedOut:
			}
		}
	}
}

// dropCall is a droppable local's glue at at: each Drop impl's drop called implicitly with the address of the
// value or field it drops, where its storage ends (OpStorageEnd: drop's &mut self cannot outlive the call).
func (x *bx) dropCall(at treesitter.Node, d *dropLocal, p model.Provenance) {
	for _, st := range d.glue {
		x.b.Mark(d.l.ix, model.LocalAddressTaken)
		addr := x.typedV(x.b.Ops().AddrLocal(x.head(at, ptrOf(d.l.t)), d.l.ix), ptrOf(d.l.t))
		for _, f := range st.fields {
			addr = x.b.Ops().AddrField(x.headP(at, nil, p), addr, x.b.Sym(f))
		}
		sym := translate.SymSpec{Kind: model.SymMethod, Pkg: st.pkg, Recv: st.recv, Name: "drop"}
		callee := x.b.Ops().FuncRef(x.headP(at, nil, p), model.FuncRefMethod, x.b.Sym(sym), addr)
		h := x.headP(at, tupleT(), p)
		h.Flags = model.OpImplicit | model.OpStorageEnd // the drop ends the storage: it hands on what it holds
		x.b.Ops().Call(h, model.CallPlain, callee, addr)
	}
}

// openScope opens a scope: its bindings and its droppable locals.
func (x *bx) openScope(n treesitter.Node) {
	x.scopes = append(x.scopes, map[string]local{})
	x.dscopes = append(x.dscopes, &dscope{node: n})
}

// closeScope ends a scope where control falls out of it: its owned locals are dropped, then its finaliser regions
// end (each cleanup block dropping its local and raising again).
func (x *bx) closeScope() {
	sc := x.dscopes[len(x.dscopes)-1]
	x.dropsFrom(len(x.dscopes)-1, sc.node)
	var regions []*dropLocal
	for _, d := range sc.locals {
		if d.region >= 0 {
			regions = append(regions, d)
		}
	}
	if len(regions) > 0 {
		after := model.NoBlock
		if x.b.Live() {
			after = x.b.Block()
			x.b.Ops().Jump(x.site(sc.node), syn, model.EdgeCNext, after)
		}
		for k := len(regions) - 1; k >= 0; k-- {
			d := regions[k]
			f := x.b.Block()
			r := &x.tries[d.region]
			r.after, r.finally = after, f
			if r.end == model.NoBlock || f < r.end {
				r.end = f
			}
			for _, o := range regions {
				if x.tries[o.region].end == model.NoBlock {
					x.tries[o.region].end = f
				}
			}
			x.start(f)
			caught := x.b.Ops().Catch(model.OpHead{Site: x.site(d.at), Prov: syn, Type: x.tyOf(nil)})
			p := typed
			if d.everOut {
				p = open(model.ReasonNotBuilt) // whether it still owns its value when the panic comes is the path's
			}
			x.dropCall(d.at, d, p)
			x.b.Ops().Panic(x.site(d.at), syn, caught)
		}
		if after != model.NoBlock {
			x.start(after)
		}
	}
	for _, d := range sc.locals {
		delete(x.droppable, d.l.ix)
	}
	x.scopes = x.scopes[:len(x.scopes)-1]
	x.dscopes = x.dscopes[:len(x.dscopes)-1]
}

// addTries adds the finaliser regions when the body is complete: outer ones first (a region's parent has a smaller
// row), each protecting the blocks started while it was the innermost open region (start); a cleanup block is
// protected by the region of its scope's previous droppable local, or by the region enclosing the scope.
func (x *bx) addTries() {
	order := make([]int, len(x.tries))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return x.tries[order[a]].head < x.tries[order[b]].head })
	row := map[int]model.RegionIx{}
	enclosing := func(blk model.BlockIx, self int) int {
		best := -1
		for i, t := range x.tries {
			if i != self && t.head <= blk && blk < t.end && (best < 0 || t.head > x.tries[best].head) {
				best = i
			}
		}
		return best
	}
	for _, i := range order {
		t := x.tries[i]
		parent := model.NoRegion
		if p := t.parentLocal; p >= 0 {
			parent = row[p]
		} else if p := enclosing(t.head, i); p >= 0 {
			parent = row[p]
		}
		row[i] = x.b.Ops().AddTryRegion(model.TrySpec{Head: t.head, After: t.after, Handler: model.NoBlock, Finally: t.finally, Parent: parent,
			Flags: model.RegionImplicit, Site: t.site})
	}
	cleanup := map[model.BlockIx]bool{}
	for _, t := range x.tries {
		cleanup[t.finally] = true
	}
	blocks := make([]model.BlockIx, 0, len(x.startTry))
	for blk := range x.startTry {
		blocks = append(blocks, blk)
	}
	slices.Sort(blocks)
	for _, blk := range blocks {
		if i := x.startTry[blk]; i >= 0 && !cleanup[blk] {
			x.b.Ops().Protect(blk, row[i])
		}
	}
	for _, i := range order {
		t := x.tries[i]
		owner := t.parentLocal
		if owner < 0 {
			owner = enclosing(t.finally, i)
		}
		if owner >= 0 {
			x.b.Ops().Protect(t.finally, row[owner])
		}
	}
}

// isPlaceExpr reports a place expression (a local, a field, an element, a deref).
func (x *bx) isPlaceExpr(n treesitter.Node) bool {
	switch x.w.kind(n) {
	case "identifier", "self", "field_expression", "index_expression":
		return true
	case "unary_expression":
		return x.token(n) == "*"
	}
	return false
}

// dropTemp drops a temporary value of a droppable type at once (`let _ = value;`): held in a temporary slot, its
// glue called with the slot's address.
func (x *bx) dropTemp(at treesitter.Node, v model.ValIx) {
	t := x.typeOf(v)
	glue, why := x.dropGlue(t, map[string]bool{})
	if len(glue) == 0 || why != model.ReasonInvalid || v == model.NoOp || !x.b.Live() {
		return
	}
	tmp := x.temp(t, at)
	x.b.Ops().Define(x.stmt(at, syn), x.semantics(t), tmp.ix, v)
	x.dropCall(at, &dropLocal{l: tmp, glue: glue, at: at}, typed)
}
