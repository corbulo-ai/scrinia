package memgraph

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A library call whose catalogue rule invokes a value it is handed (an EndCallback row to the operand's slot, not one
// invoking a member of it: the member's function, library code, is what runs) and keeps it nowhere (no EndMemory row
// from the slot) runs that value before it returns and no other code gets it: the value does not escape. The call is a site of the creations handed (model.ValueSiteInvoked): the callables they make are run
// by it. The library passes their arguments, so their parameters are open (OutsideCode), and what they return goes
// to the library: it escapes. A value the rule keeps escapes as any other operand of a library call does.

// invokedOperand handles operand slot of call op i of f, a call running code outside the repository: when the
// call's library rule invokes the value and keeps it nowhere it goes to the call's invoked site and true is returned;
// false leaves the operand to the caller.
func (vf *valueFlow) invokedOperand(f *fnInfo, i, slot uint32) bool {
	if f.x == nil {
		return false
	}
	invoked, kept := libraryHanded(f, i, slot)
	if !invoked || kept {
		return false
	}
	e := vf.operand(f, i, slot)
	vf.into(e, vf.sites[vf.invokedSite(f, i)].on)
	// the rule applies to a callee the call's row may not reach (a type the run time does not check, open for a
	// reason other than the library's own code) on a receiver other code gives this function: that callee may be any
	// object's, so who runs the value is not stated
	if why, open := rowOpen(vf.gr, f.value(i)); open && givenReceiver(f, i) {
		vf.into(e, vf.escTo(why))
	}
	return true
}

// invokedSite is the site of library call op i of f invoking the values it is handed, made once.
func (vf *valueFlow) invokedSite(f *fnInfo, i uint32) int32 {
	v := f.value(i)
	if si, ok := vf.invoked[v]; ok {
		return si
	}
	si := int32(len(vf.sites))
	on := vf.anon()
	vf.sites = append(vf.sites, vfSite{f: f, i: i, v: v, kind: model.ValueSiteInvoked, on: on, bound: map[uint32]bool{}})
	vf.vars[on].watch = append(vf.vars[on].watch, si)
	vf.invoked[v] = si
	vf.bytes += vfSiteBytes + 24
	return si
}

// growInvoked binds invoked site si to its new creations d: a function value's callables run there, their
// parameters what the library passes, their results the library's; any other creation (no function value the call
// can run) reaches the library as any operand of it does.
func (vf *valueFlow) growInvoked(si int32, d []uint32) {
	s := &vf.sites[si]
	for _, c := range d {
		if !vf.fnValue(c) {
			if c < vfHeld {
				vf.add(vf.escTo(callReason(vf.gr, s.v, model.ReasonOutsideCode)), c)
			}
			continue
		}
		vf.gr.creationTargets(c, func(t uint32, open bool) {
			if open {
				vf.openSite(si, model.ReasonOpenDispatch)
			}
			tf := vf.gr.fns[t]
			if tf == nil || tf.absent || s.bound[t] {
				return
			}
			s.bound[t] = true
			vf.paramsOpen(t, tf, model.ReasonOutsideCode)
			if tf.x != nil {
				vf.returnsEscape(tf, model.ReasonOutsideCode)
			}
		})
	}
}

// libraryHanded is what call op of f's library rule does with the value it is handed in operand slot: runs it (a
// callback row of the slot; a row invoking a member of it runs the member, library code, not the value), or keeps it
// (a memory row from the slot), as the below run reads it (runPass.handed).
func libraryHanded(f *fnInfo, op, slot uint32) (invoked, kept bool) {
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, op)
	for n := lo; n < hi; n++ {
		switch {
		case l.End[n] == model.EndCallback && l.To[n] == slot && !l.InvokesMember(n):
			invoked = true
		case l.End[n] == model.EndMemory && l.From[n] == slot:
			kept = true
		}
	}
	return invoked, kept
}

// givenReceiver reports whether the receiver of call op of f may be an object other code gives f (a parameter's, a
// read's, a capture's, a variable's): a member of its origin set from outside f other than a call's result (an
// object the library itself made is the library's).
func givenReceiver(f *fnInfo, op uint32) bool {
	or := &f.x.Origins
	for k := sort.Search(len(or.Op), func(j int) bool { return uint32(or.Op[j]) >= op }); k < len(or.Op) && uint32(or.Op[k]) == op; k++ {
		if or.Operand[k] != 1 {
			continue
		}
		if slices.ContainsFunc(cellbind.Members(f.x, or.Set[k]), func(m uint32) bool {
			return cellbind.Foreign(f.x, m) && f.x.Objects.Kind[m] != model.ObjResult
		}) {
			return true
		}
	}
	return false
}

// rowOpen is the least reason other than OutsideCode of call node v's open call rows to callables: why the call may
// not run the callee its row names; false when there is none.
func rowOpen(gr *Graph, v uint32) (model.Reason, bool) {
	least := model.ReasonInvalid
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		if !callKinds[gr.Fwd.Kind[e]] || callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation != 0 || gr.Kinds[gr.Fwd.To[e]] != KindCallable {
			return
		}
		if r := gr.Fwd.Reason[e]; gr.Fwd.Compl[e] == model.CompletenessOpen && r != model.ReasonInvalid && r != model.ReasonOutsideCode &&
			(least == model.ReasonInvalid || r < least) {
			least = r
		}
	})
	return least, least != model.ReasonInvalid
}

// libraryTargets visits the callables with no body held that creation c makes a value of and that no candidate row
// stands for (a library function's or method's value: sync.(*Mutex).Unlock from mtx.Unlock): a call through the value
// runs that callable.
func (vf *valueFlow) libraryTargets(c uint32, visit func(t uint32)) {
	gr := vf.gr
	gr.Fwd.Edges(c, graphaccess.FamLink, func(e uint32) {
		t := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation == 0 || gr.Kinds[t] != KindCallable || gr.Fn(t) {
			return
		}
		rows := false
		gr.callRows(&gr.Fwd, t, gr.codeAt(c), func(uint32) { rows = true })
		if !rows {
			visit(t)
		}
	})
}

// bindLibrary binds call group g to callable t, which holds no body here: the calls run code outside the repository
// (their arguments reach it, their results are its), named as their callee.
func (vf *valueFlow) bindLibrary(g *vfGroup, t uint32) {
	if g.bound[t] {
		return
	}
	g.bound[t] = true
	for _, m := range g.sites {
		ms := &vf.sites[m]
		vf.outside(ms.f, ms.i, model.ReasonOutsideCode)
	}
}
