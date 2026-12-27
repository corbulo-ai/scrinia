package memgraph

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Typed covers (model.BelowRecord's Typed rows): an op derive found covered by type filters (RecoverCoverTyped: the
// handlers around it stop a raise of a class one of their type tests names and raise any other again) is decided
// here, over the held generation, from the classes raised at or below it. A callable raises the class of each value
// its raise exits raise (a raise of the value its own handler caught passes on a raise already counted where it was
// raised); a node raises what it raises and what every callable below it does, over the call rows that are no spawn
// (the below run's components, bottom-up). What a node raises is not all known where it has no facts, makes an
// opaque call, calls through a function value or an open dispatch node, raises a value of no known class, or calls
// a library callee that never returns by raising (a raise whose class no rule states). A raised class is stopped
// when it is a filter's class or a subclass of one: its ancestors are the stored inherits rows from its repository
// type declaration; a library class's own bases are not in the generation.

// classID is a class as a body's type names it: its package, owner and name (a repository type's typeByKey key).
type classID struct{ pkg, recv, name string }

func (c classID) key() string {
	if c.recv != "" {
		return c.pkg + "." + c.recv + "." + c.name
	}
	return c.pkg + "." + c.name
}

// bodyClass is the class type t of body b is (or points to), when the body names it.
func bodyClass(b *model.Body, t model.TypeIx) (classID, bool) {
	ty := &b.Types
	for t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t]
	}
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance {
		return classID{}, false
	}
	s := ty.Sym[t]
	if s == model.NoSym || int(s) >= len(b.Syms.Name) {
		return classID{}, false
	}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return b.Strings.At(x)
	}
	c := classID{pkg: str(b.Syms.Pkg[s]), recv: str(b.Syms.Recv[s]), name: str(b.Syms.Name[s])}
	return c, c.pkg != "" && c.name != ""
}

// raises is what is raised at or below a node: the classes, and why it is not all known (ReasonInvalid: it is).
type raises struct {
	classes map[classID]bool
	why     model.Reason
}

func (r *raises) add(o raises) {
	for c := range o.classes {
		r.classes[c] = true
	}
	if r.why == model.ReasonInvalid {
		r.why = o.why
	}
}

// typedCovers decides the generation's Typed covers into rec over the below run's components s; work is the steps.
func (gr *Graph) typedCovers(s *callSCCs, rec *model.BelowRecord) (work int64) {
	n := len(gr.cl.Nodes.Unit)
	own := make([]raises, n)
	typed := false
	for x := 0; x < n; x++ {
		own[x] = raises{classes: map[classID]bool{}}
		if gr.openDispatch(uint32(x)) {
			own[x].why = model.ReasonOpenDispatch
		}
		if !gr.Fn(uint32(x)) {
			continue
		}
		f := gr.fns[x]
		if f.absent {
			own[x].why = gr.cl.Nodes.Reason[x]
			continue
		}
		work += int64(len(f.b.Ops.Kind) + len(f.b.Blocks.Exit))
		gr.ownRaises(f, &own[x])
		for _, k := range f.d.Covers.Kind {
			typed = typed || k == model.RecoverCoverTyped
		}
	}
	if !typed {
		return work
	}
	// bottom-up over the components: a component's set is its members' own and its successors'
	comp := make([]raises, len(s.members))
	for c, members := range s.members {
		r := raises{classes: map[classID]bool{}}
		for _, v := range members {
			r.add(own[v])
		}
		for _, d := range s.succs[c] {
			r.add(comp[d])
		}
		comp[c] = r
		work += int64(len(members) + len(s.succs[c]))
	}
	below := func(x uint32) raises { return comp[s.comp[x]] }
	anc := newAncestry(gr)
	for x := 0; x < n; x++ {
		if !gr.Fn(uint32(x)) || gr.fns[x].absent {
			continue
		}
		f := gr.fns[x]
		cv := &f.d.Covers
		for k, kind := range cv.Kind {
			if kind != model.RecoverCoverTyped {
				continue
			}
			work++
			op := uint32(cv.Op[k])
			var filters []model.TypeIx
			if k < len(cv.Filters) {
				sp := cv.Filters[k]
				filters = cv.FilterTypes[sp.Off : sp.Off+sp.N]
			}
			dk, why := gr.decideTyped(f, op, filters, below, anc)
			rec.TypedNode, rec.TypedOp = append(rec.TypedNode, uint32(x)), append(rec.TypedOp, op)
			rec.TypedKind, rec.TypedReason = append(rec.TypedKind, dk), append(rec.TypedReason, why)
		}
	}
	return work + anc.work
}

// raiseClass is the class of the value raise exit blk of b raises. passedOn: it raises the value its handler caught
// again, whose class is where it was raised. ok false: the body names no class for the value.
func raiseClass(b *model.Body, blk int) (c classID, passedOn, ok bool) {
	sp := b.Blocks.Args[blk]
	if sp.N == 0 {
		return classID{}, false, false
	}
	v := b.Operands[sp.Off]
	if int(v) < len(b.Ops.Kind) && b.Ops.Kind[v] == model.OpCatch {
		return classID{}, true, false
	}
	c, ok = bodyClass(b, b.Ops.Type[v])
	return c, false, ok
}

// ownRaises adds what callable f raises itself to r: the class of each raise exit's value (a re-raise of a value its
// handler caught adds nothing), and why that is not all known.
func (gr *Graph) ownRaises(f *fnInfo, r *raises) {
	b := f.b
	o := &b.Ops
	for blk, e := range b.Blocks.Exit {
		if e != model.ExitPanic {
			continue
		}
		c, passedOn, ok := raiseClass(b, blk)
		switch {
		case passedOn: // the caught raise goes on: counted where it was raised
		case !ok:
			r.why = firstReason(r.why, model.ReasonMissingType)
		default:
			r.classes[c] = true
		}
	}
	for i, k := range o.Kind {
		v := f.value(uint32(i))
		switch {
		case k == model.OpOpaqueCall:
			r.why = firstReason(r.why, nonZero(gr.Why[v], model.ReasonOutsideCode))
		case k == model.OpCall && gr.Flags[v]&FlagIndirect != 0:
			r.why = firstReason(r.why, model.ReasonOpenDispatch)
		}
	}
	cut := &f.d.Cuts
	for k, kind := range cut.Kind {
		if kind != model.LeavePanic && kind != model.LeaveMixed {
			continue
		}
		library := true
		gr.callTargetsOf(f.value(uint32(cut.Op[k])), func(uint32) { library = false })
		if library {
			r.why = firstReason(r.why, model.ReasonMissingType) // a library callee raising a class no rule states
		}
	}
}

// decideTyped is what filters do to every raise at op of f: Covered, Partial, or Unknown with its reason.
func (gr *Graph) decideTyped(f *fnInfo, op uint32, filters []model.TypeIx, below func(uint32) raises, anc *ancestry) (model.RecoverCoverKind, model.Reason) {
	o := &f.b.Ops
	if int(op) >= len(o.Kind) || o.Kind[op] != model.OpCall || o.Panics[op] != 0 || o.Flags[op]&model.OpOverloadable != 0 {
		// a raise of the language's own failure at the op (an implicit failure, an operator or accessor of the
		// operand's type): its class is not stated
		return model.RecoverCoverUnknown, model.ReasonMissingType
	}
	v := f.value(op)
	if gr.Flags[v]&FlagIndirect != 0 {
		return model.RecoverCoverUnknown, model.ReasonOpenDispatch
	}
	at := raises{classes: map[classID]bool{}}
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || gr.Kinds[x] != KindCallable {
			return
		}
		if gr.Fn(x) {
			at.add(below(x))
			return
		}
		if gr.openDispatch(x) {
			at.why = firstReason(at.why, model.ReasonOpenDispatch)
		}
		gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) {
			if t := gr.Fwd.To[r]; gr.Fn(t) {
				at.add(below(t))
			}
		})
	})
	if at.why != model.ReasonInvalid {
		return model.RecoverCoverUnknown, at.why
	}
	var known []classID
	unknownFilter := false
	for _, t := range filters {
		if c, ok := bodyClass(f.b, t); ok {
			known = append(known, c)
		} else {
			unknownFilter = true
		}
	}
	classes := make([]classID, 0, len(at.classes))
	for c := range at.classes {
		classes = append(classes, c)
	}
	sort.Slice(classes, func(i, j int) bool { return classes[i].key() < classes[j].key() })
	passes, unknown := false, false
	for _, c := range classes {
		stopped, allKnown := anc.stopped(c, known)
		switch {
		case stopped:
		case unknownFilter || !allKnown:
			unknown = true // a filter of no known class, or a base the generation does not hold, may stop it
		default:
			passes = true
		}
	}
	switch {
	case unknown:
		return model.RecoverCoverUnknown, model.ReasonMissingType
	case passes:
		return model.RecoverCoverPartial, model.ReasonInvalid
	}
	return model.RecoverCoverCovered, model.ReasonInvalid
}

// ancestry walks the stored inherits rows of repository type declarations.
type ancestry struct {
	gr    *Graph
	ident map[uint32]string // repository type declaration node → its typeByKey key
	work  int64
}

func newAncestry(gr *Graph) *ancestry {
	a := &ancestry{gr: gr, ident: make(map[uint32]string, len(gr.typeByKey))}
	for k, n := range gr.typeByKey {
		if n != noType {
			a.ident[n] = k
		}
	}
	return a
}

// stopped reports whether class c is one of filters or a subclass of one, and whether its ancestry is all known (a
// repository type whose every inherits row is exact and leads to a repository type).
func (a *ancestry) stopped(c classID, filters []classID) (stopped, allKnown bool) {
	keys := map[string]bool{}
	ext := map[DeclKey]bool{}
	for _, f := range filters {
		keys[f.key()] = true
		ext[DeclKey{Path: f.pkg, Key: model.StableKey{Package: f.pkg, Receiver: f.recv, Name: f.name}.Hash()}] = true
	}
	if keys[c.key()] {
		return true, true
	}
	n, ok := a.gr.typeByKey[c.key()]
	if !ok || n == noType {
		return false, false // a library class, or one no single repository declaration names: its bases are not held
	}
	allKnown = true
	seen := map[uint32]bool{n: true}
	queue := []uint32{n}
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		a.gr.Fwd.Edges(d, graphaccess.FamLink, func(e uint32) {
			a.work++
			if a.gr.Fwd.Kind[e] != model.EdgeTInherits {
				return
			}
			if a.gr.Fwd.Compl[e] == model.CompletenessOpen {
				allKnown = false
			}
			base := a.gr.Fwd.To[e]
			if seen[base] {
				return
			}
			seen[base] = true
			if id, repo := a.ident[base]; repo {
				stopped = stopped || keys[id]
				queue = append(queue, base)
				return
			}
			allKnown = false // a library base: its own bases are not in the generation
			if k, ok := a.gr.Decl(base); ok && ext[DeclKey{Path: k.Path, Key: k.Key}] {
				stopped = true
			}
		})
	}
	return stopped, allKnown
}

func firstReason(cur, why model.Reason) model.Reason {
	if cur != model.ReasonInvalid {
		return cur
	}
	return why
}

func nonZero(why, fallback model.Reason) model.Reason {
	if why == model.ReasonInvalid {
		return fallback
	}
	return why
}
