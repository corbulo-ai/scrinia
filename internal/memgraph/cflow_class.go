package memgraph

import (
	"sort"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A handler's class test, decided per raise while the control-flow rows are built (cflow.go). A Handler that names a
// class begins with the language's test of the raised object's class (classTested): the side the object passes is
// the handler's body, the other side tests the next named class or raises the object again. Where the stored rows
// name the class a raise raises, the raise's row ends where that class goes instead of at the test: the start of the
// body whose test stops it, or what runs when no test does. A class is stopped by a test as the stored recover
// cover decides it (belowrun_typed.go's ancestry.stopped, over the stored inherits rows): it is the tested class or
// a subclass of it; it passes only where its every base is a repository type. Anything else is not decided, and the
// row ends at the test (an own raise) or at the call (a callee's raise), where a cflow break says so: the class of
// the raise is not stored, a base of it is a library class whose own bases the generation does not hold, or a
// handler names a class the body does not name.
//
// A decision rests on the stored type of the raised value being the raised object's class, as the recover cover's
// does.

// handlerClasses is what the load holds while it decides class tests: the ancestry (its type index built once, read
// only afterwards) and, per callee asked, the classes that leave it.
type handlerClasses struct {
	once   sync.Once
	ident  map[uint32]string
	raised sync.Map // callable → *raisedSet
}

// raisedSet are the classes of the raises that leave a callable through its exit block; known is false where its
// own stored rows do not name them all.
type raisedSet struct {
	classes []classID
	known   bool
}

// ancestry is a reader of the stored inherits rows for one caller (its step count is its own).
func (hc *handlerClasses) ancestry(gr *Graph) *ancestry {
	hc.once.Do(func() { hc.ident = newAncestry(gr).ident })
	return &ancestry{gr: gr, ident: hc.ident}
}

// classRoute is where a raised object of class c that reaches class-tested Handler block h of f goes: the block
// that runs once the tests on its way are decided. ok is false where one of them is not.
func (f *fnInfo) classRoute(h model.BlockIx, c classID, anc *ancestry) (to model.BlockIx, ok bool) {
	b := f.b
	nb := len(b.Blocks.Exit)
	t := h
	for range nb { // each turn moves to a later test: no more turns than blocks
		if int(t) >= nb || !classTested(b, t) {
			return 0, false
		}
		test, _ := b.AsTypeAssert(model.OpIx(b.Operands[b.Blocks.Args[t].Off]))
		tested, named := bodyClass(b, test.Asserted())
		yes, yesOK := f.successor(t, model.EdgeCTrue)
		no, noOK := f.successor(t, model.EdgeCFalse)
		if !named || !yesOK || !noOK {
			return 0, false
		}
		stopped, allKnown := anc.stopped(c, []classID{tested})
		switch {
		case stopped:
			return yes, true
		case !allKnown:
			return 0, false
		}
		if classTested(b, no) {
			t = no // the handler names a further class
			continue
		}
		// the side that takes no object is an empty block leading to the next handler's test, or to what runs when
		// no handler takes the object (the raise again)
		if b.Blocks.Exit[no] != model.ExitJump || b.Blocks.Ops[no].N != 0 {
			return 0, false
		}
		next, nextOK := f.successor(no, model.EdgeCNext)
		if !nextOK {
			return 0, false
		}
		if !classTested(b, next) {
			return next, true
		}
		t = next
	}
	return 0, false
}

// successor is block blk's one successor of kind kind.
func (f *fnInfo) successor(blk model.BlockIx, kind model.EdgeKind) (model.BlockIx, bool) {
	b := f.b
	if int(blk) >= len(b.Blocks.Succs) {
		return 0, false
	}
	sp := b.Blocks.Succs[blk]
	var to model.BlockIx
	n := 0
	for i := sp.Off; i < sp.Off+sp.N && int(i) < len(b.Succs.Kind); i++ {
		if b.Succs.Kind[i] == kind && int(b.Succs.To[i]) < len(b.Blocks.Exit) {
			to = b.Succs.To[i]
			n++
		}
	}
	return to, n == 1
}

// ownRaiseRoute is where the raise of f's raise exit x, which the stored rows send to class-tested Handler block h,
// goes by its class. ok false: not decided.
func (gr *Graph) ownRaiseRoute(f *fnInfo, x, h model.BlockIx) (model.BlockIx, bool) {
	hc := gr.classes
	if hc == nil {
		return 0, false
	}
	c, passedOn, ok := raiseClass(f.b, int(x))
	if !ok || passedOn {
		return 0, false // no class stored for the raised value, or a caught object raised again: its class is where it was raised
	}
	return f.classRoute(h, c, hc.ancestry(gr))
}

// siteRaiseRoute is where a raise of the callees of call op i of f, which stands under class-tested Handler block h,
// goes: decided where every class that leaves every callee goes to the same block. It speaks only where the stored
// recover cover of the call can (decideTyped): a plain call whose callees the call rows name, each with every class
// it lets out named by its own stored rows.
func (gr *Graph) siteRaiseRoute(f *fnInfo, i uint32, h model.BlockIx) (model.BlockIx, bool) {
	hc := gr.classes
	o := &f.b.Ops
	v := f.value(i)
	if hc == nil || o.Kind[i] != model.OpCall || o.Panics[i] != 0 || o.Flags[i]&model.OpOverloadable != 0 {
		return 0, false
	}
	known := true
	f.outsideValueCalls(func(call uint32) { known = known && call != i }) // its callees are no call row's
	var classes []classID
	add := func(t uint32) {
		rs := gr.raisedBy(hc, t)
		known = known && rs.known
		classes = append(classes, rs.classes...)
	}
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || gr.Kinds[x] != KindCallable {
			return
		}
		if gr.Fn(x) {
			add(x)
			return
		}
		known = known && !gr.openDispatch(x)
		gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) {
			if t := gr.Fwd.To[r]; gr.Fn(t) {
				add(t)
			}
		})
	})
	if !known || len(classes) == 0 {
		return 0, false
	}
	anc := hc.ancestry(gr)
	var to model.BlockIx
	for n, c := range classes {
		x, ok := f.classRoute(h, c, anc)
		if !ok || n > 0 && x != to {
			return 0, false
		}
		to = x
	}
	return to, true
}

// raisedBy are the classes of the raises that leave callable t through its exit block, read from t's own stored
// rows: the classes of its raise exits (ownRaises). Not known where those are not all named, where t raises a
// caught object again (its class is where it was raised), or where a callee's raise passes through t (raiseThrough).
func (gr *Graph) raisedBy(hc *handlerClasses, t uint32) *raisedSet {
	if rs, ok := hc.raised.Load(t); ok {
		return rs.(*raisedSet)
	}
	rs := &raisedSet{}
	if f := gr.fns[t]; !f.absent && f.d.Head.Status == model.DeriveComplete {
		r := raises{classes: map[classID]bool{}}
		gr.ownRaises(f, &r)
		rs.known = r.why == model.ReasonInvalid && !gr.raiseThrough(f, gr.raiseGets)
		// a call through a function value from outside t raises what no row of t names (the node flag ownRaises
		// reads is set after the flow rows)
		f.outsideValueCalls(func(uint32) { rs.known = false })
		for blk, e := range f.b.Blocks.Exit {
			if _, passedOn, _ := raiseClass(f.b, blk); e == model.ExitPanic && passedOn {
				rs.known = false
			}
		}
		for c := range r.classes {
			rs.classes = append(rs.classes, c)
		}
		sort.Slice(rs.classes, func(i, j int) bool { return rs.classes[i].key() < rs.classes[j].key() })
	}
	hc.raised.Store(t, rs)
	return rs
}
