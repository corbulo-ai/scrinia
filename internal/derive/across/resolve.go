package across

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// resolve writes x.Resolve and x.FuncValues: per live indirect call, its callee
// value's origin set split into the callable values made in the function (a FuncValues row to each) and the kinds of
// every other origin. Nothing is read of another function: an origin from outside is only named by its kind, and the
// query follows it across functions.
func (a *fn) resolve(x *model.AcrossFacts, calls Calls) {
	o, ops := a.org, &a.b.Ops
	for i := range ops.Kind {
		a.w.Add(1)
		if !a.live[i] || !ops.IndirectCall(i) || calls.Narrowed[model.OpIx(i)] {
			continue // a narrowed member call's callees are link's rows (Calls.Narrowed)
		}
		set := a.of(ops.A[i])
		var kinds model.ResolveKinds
		reason := model.ReasonInvalid
		if r, open := o.ss.isOpen(set); open {
			reason = r
		}
		var made []model.OpIx
		for _, r := range o.ss.at(set) {
			a.w.Add(1)
			if ob := o.os.rows[r]; madeKinds[ob.kind] {
				kinds |= model.ResolveLocal
				made = append(made, model.OpIx(ob.op))
				continue
			}
			k, why := a.originKind(r, calls, map[uint32]bool{})
			kinds |= k
			if why != model.ReasonInvalid && reason == model.ReasonInvalid {
				reason = why
			}
		}
		sort.Slice(made, func(p, q int) bool { return made[p] < made[q] })
		for _, m := range made {
			a.w.Add(1)
			x.FuncValues.Call, x.FuncValues.Made = append(x.FuncValues.Call, model.OpIx(i)), append(x.FuncValues.Made, m)
		}
		x.Resolve.Call, x.Resolve.Kinds, x.Resolve.Reason = append(x.Resolve.Call, model.OpIx(i)), append(x.Resolve.Kinds, kinds), append(x.Resolve.Reason, reason)
	}
}

// madeKinds are the objects that are a callable value made in the function: its op is the value's creation.
var madeKinds = map[model.ObjectKind]bool{model.ObjClosure: true, model.ObjFunction: true, model.ObjBound: true, model.ObjUnbound: true}

// originKinds are how an object given from outside the function reaches it, by its kind.
var originKinds = map[model.ObjectKind]model.ResolveKinds{model.ObjParam: model.ResolveParam, model.ObjCapture: model.ResolveCapture,
	model.ObjGlobal: model.ResolveGlobal}

// readKinds are how a read from state reaches the function, by the kind of the key it is read by; a whole cell's
// read (a dereference) is what the objects it is read from are.
var readKinds = map[model.PartitionKind]model.ResolveKinds{model.PartitionField: model.ResolveField, model.PartitionElem: model.ResolveElement,
	model.PartitionMapVal: model.ResolveElement, model.PartitionMapKey: model.ResolveElement, model.PartitionChanElem: model.ResolveElement}

// madeHere are the objects made in the function that are no callable value: read below as a whole cell, the cell is
// the function's own (storage); called themselves, no hop names a callable of them.
var madeHere = map[model.ObjectKind]bool{model.ObjStorage: true, model.ObjAlloc: true, model.ObjInterior: true}

// originKind is how object r, an origin of a callee value that was not made in the function, reaches it; NotBuilt
// for an object made here that is no callable value. seen guards a cycle of reads.
func (a *fn) originKind(r uint32, calls Calls, seen map[uint32]bool) (model.ResolveKinds, model.Reason) {
	o, ops := a.org, &a.b.Ops
	a.w.Add(1)
	ob := o.os.rows[r]
	if k, ok := originKinds[ob.kind]; ok {
		return k, model.ReasonInvalid
	}
	if madeHere[ob.kind] {
		return 0, model.ReasonNotBuilt
	}
	if ob.kind == model.ObjResult {
		call := ob.op
		if ops.Kind[call] == model.OpExtract {
			call = uint32(ops.A[call])
		}
		if calls.Library[model.OpIx(call)] {
			return model.ResolveLibrary, model.ReasonInvalid
		}
		return model.ResolveResult, model.ReasonInvalid
	}
	if ob.kind != model.ObjRead {
		return 0, model.ReasonInvalid
	}
	if k, ok := readKinds[ob.key.kind]; ok {
		return k, model.ReasonInvalid
	}
	if seen[r] {
		return 0, model.ReasonInvalid
	}
	seen[r] = true
	if why, open := o.ss.isOpen(ob.base); open {
		return 0, why
	}
	var kinds model.ResolveKinds
	reason := model.ReasonInvalid
	for _, p := range o.ss.at(ob.base) {
		a.w.Add(1)
		k, why := model.ResolveStorage, model.ReasonInvalid
		if !madeHere[o.os.rows[p].kind] {
			k, why = a.originKind(p, calls, seen)
		}
		kinds |= k
		if why != model.ReasonInvalid && reason == model.ReasonInvalid {
			reason = why
		}
	}
	return kinds, reason
}
