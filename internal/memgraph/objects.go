package memgraph

import (
	"bytes"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Objects carried by a forward question's facts (run.stored). A fact names the object it follows: the node of the
// op through which that object entered, here an op whose made object's type the stored facts state (an
// allocation's FamMade object type, Objects.Type, or a ConvertToInterface box's operand type), stored as node+1;
// noObj when it is not known. At a dispatch call whose receiver is the followed value itself, a fact with a known
// object takes only the candidates whose implementer type (DispatchCandidates.Recv) is the object's type; a fact with
// no object known is decided as any other (subquery.go narrowed).
//
// Where an object is set, kept and dropped:
//   - set at a start whose made object's type is stated, and at a ConvertToInterface box whose operand's type is a
//     named type (through one pointer) whose values are never nil: the dynamic value is the operand;
//   - kept along the steps whose arriving value is the followed value itself: def→use, merge input, the value a local
//     is given, a local's entry value, the value of a local
//     written once, captured by a closure (capturedOnce), argument → parameter, returned value, result → caller, a conversion that keeps
//     the dynamic value (ConvertToInterface, ConvertTypeOnly), a type assertion that yields the value, and slot 0 of a
//     comma-ok assertion's tuple;
//   - dropped (noObj) on every other step: an operator, a call's result from a library, a store into a container, a
//     step into or through memory (a reach question holds no member path: a value reached through memory may be a part
//     of the object or the object holding it), a step through a hub.
//
// An object is a fact's key: two objects reaching one node are two facts, and a callee entered for an object is that
// object's entry (its summary serves only later entries for the same object). A backward question carries none: its
// receiver's object is not known until its origins are.
const noObj uint32 = 0

// startObject is the object start s names: s itself when the stored facts state the type of what it makes.
func (r *run) startObject(s uint32) uint32 {
	if !r.objects {
		return noObj
	}
	return r.objectAt(s)
}

// objectAt is the object value node n makes, where the stored facts state its type: n itself; noObj when no type is
// stated.
func (r *run) objectAt(n uint32) uint32 {
	if _, ok := r.objTypes(n); !ok {
		return noObj
	}
	return n + 1
}

// typesKey is a set of type keys as one map key.
func typesKey(ts []model.KeyHash) string {
	ks := slices.Clone(ts)
	slices.SortFunc(ks, func(a, b model.KeyHash) int { return bytes.Compare(a[:], b[:]) })
	ks = slices.Compact(ks)
	var b []byte
	for _, k := range ks {
		b = append(b, k[:]...)
	}
	return string(b)
}

// enteredBit marks an entered object: the object of the types enteredTypes[obj&^enteredBit] a
// callee entry was given, standing for every creation of those types that enters it.
const enteredBit = uint32(1) << 31

// enteredObj is the object a callee entered by a Push for object obj is entered with: the entered object of obj's
// types, so creations of one type share the callee's tabulation.
func (r *run) enteredObj(obj uint32) uint32 {
	if obj == noObj || obj&enteredBit != 0 {
		return obj
	}
	ts, ok := r.typesOfObj(obj)
	if !ok {
		return noObj
	}
	k := typesKey(ts)
	i, ok := r.enteredIdx[k]
	if !ok {
		if r.enteredIdx == nil {
			r.enteredIdx = map[string]uint32{}
		}
		i = uint32(len(r.enteredTypes))
		r.enteredTypes = append(r.enteredTypes, ts)
		r.enteredIdx[k] = i
		r.idTypes += int64(len(k)) // the key's string (its types' bytes); ts is objTyped's list, held there
	}
	return enteredBit | i
}

// typesOfObj are the types of object obj (a fact's): an entered object's, or the types its node makes (objTypes).
func (r *run) typesOfObj(obj uint32) ([]model.KeyHash, bool) {
	if obj&enteredBit != 0 {
		return r.enteredTypes[obj&^enteredBit], true
	}
	return r.objTypes(obj - 1)
}

// objTypes are the types of the objects value node n makes, where the stored facts state them: an allocation's
// stored object types (FamMade, Objects.Type), or, for a ConvertToInterface box, its operand's type (the dynamic value
// is the operand: a pointer's pointee, or a named type whose values are never nil). Kept per node for the question.
func (r *run) objTypes(n uint32) ([]model.KeyHash, bool) {
	if ts, ok := r.objTyped[n]; ok {
		return ts, ts != nil
	}
	ts := r.objTypesOf(n)
	if r.objTyped == nil {
		r.objTyped = map[uint32][]model.KeyHash{}
	}
	r.objTyped[n] = ts
	r.idTypes += int64(cap(ts)) * capacity.SizeOf[model.KeyHash]()
	return ts, ts != nil
}

func (r *run) objTypesOf(n uint32) []model.KeyHash {
	gr := r.gr
	if gr.Kinds[n] != KindValue {
		return nil
	}
	if ts, ok := gr.createdTypes(n); ok {
		return ts
	}
	f, i, ok := gr.opOf(n)
	if !ok || f.b.Ops.Kind[i] != model.OpConvert || model.ConvertKind(f.b.Ops.Sub[i]) != model.ConvertToInterface {
		return nil
	}
	b := &f.b.Types
	a := f.b.Ops.A[i]
	if uint32(a) >= uint32(len(f.b.Ops.Type)) {
		return nil
	}
	t := f.b.Ops.Type[a]
	if int(t) >= len(b.Kind) {
		return nil
	}
	if b.Kind[t] == model.TypePointer {
		t = b.Elem[t]
		if int(t) >= len(b.Kind) {
			return nil
		}
	} else if b.Flags[t]&model.TypeNoNil == 0 {
		return nil // a value of the type may be nil: it may be an interface, whose dynamic type is not its static one
	}
	if k := b.Kind[t]; k != model.TypeNamed && k != model.TypeInstance {
		return nil
	}
	if r.typeKeys == nil {
		r.typeKeys = map[*fnInfo]*model.TypeKeys{}
	}
	tk := r.typeKeys[f]
	if tk == nil {
		tk = model.NewTypeKeys(&f.b.Syms, &f.b.Types, &f.b.TypeMembers, &f.b.Strings, &f.b.Lits)
		r.typeKeys[f] = tk
	}
	return []model.KeyHash{tk.Key(t)}
}

// carried is the object the fact reached by rule ru's step n → m follows, from fact f, arriving with read: f's object
// on a step that keeps the value, the box m allocates on a ConvertToInterface, else noObj.
func (r *run) carried(ru *Rule, f fact, n, m, read uint32) uint32 {
	if !r.objects || f.obj == noObj && r.gr.Kinds[m] != KindValue || f.lane != 0 {
		return noObj
	}
	gr := r.gr
	if gr.Kinds[n] == KindMemory || gr.Kinds[m] == KindMemory {
		return r.carriedMemory(ru, f, n, m)
	}
	if read != noRead || f.read != noRead {
		return noObj
	}
	switch ru.Fam {
	case graphaccess.FamDefUse, graphaccess.FamMerge, FamLocalEntry, FamArg, FamReturn, FamRet:
		if ru.Fam == FamArg && ru.Label != Push {
			return noObj
		}
		return f.obj
	case FamCapture:
		if !gr.capturedOnce(m) {
			return noObj
		}
		return f.obj
	case graphaccess.FamOperand:
	default:
		return noObj
	}
	if gr.Kinds[m] != KindValue || gr.Kinds[n] != KindValue {
		return noObj
	}
	fm, i, ok := gr.opOf(m)
	if !ok {
		return noObj
	}
	ops := &fm.b.Ops
	k := ops.Kind[i]
	if k == model.OpDefine || k == model.OpAssign {
		return f.obj
	}
	if k == model.OpConvert {
		if c := model.ConvertKind(ops.Sub[i]); c == model.ConvertToInterface {
			if o := r.objectAt(m); o != noObj {
				return o
			}
			return f.obj
		} else if c == model.ConvertTypeOnly {
			return f.obj
		}
		return noObj
	}
	if k == model.OpTypeAssert {
		if model.AssertForm(ops.Sub[i]) == model.AssertTest {
			return noObj
		}
		return f.obj
	}
	if k == model.OpExtract {
		// slot 0 of a comma-ok assertion's tuple is the asserted value
		fn, j, ok := gr.opOf(n)
		if ok && fn.b.Ops.Kind[j] == model.OpTypeAssert && model.AssertForm(fn.b.Ops.Sub[j]) == model.AssertCommaOk && ops.B[i] == 0 {
			return f.obj
		}
	}
	return noObj
}

// capturedOnce reports whether the captured local at capture op m has one definition: the closure then holds the value
// that definition gives, whenever it runs. A closure captures the variable: of a local written again, which write's
// value the closure reads depends on when it runs.
func (gr *Graph) capturedOnce(m uint32) bool {
	n := 0
	gr.Rev.Edges(m, FamCapture, func(uint32) { n++ })
	return n == 1
}

// carriedMemory is the object a step n → m into, along or out of memory keeps: a whole local's write (its memory def
// at a Param, Define or Assign) of the followed value, the local's chain (memory before, a memory merge), and a Use
// reading the local back. A field, element or pointer write holds the value as a part of another object, and a read
// of it may give the holder: either drops the object.
func (r *run) carriedMemory(ru *Rule, f fact, n, m uint32) uint32 {
	gr := r.gr
	switch {
	case gr.Kinds[n] == KindValue && gr.Kinds[m] == KindMemory:
		if ru.Fam != FamMemValue {
			return noObj
		}
		mk, ref, part, _ := gr.MemNode(m)
		fm := gr.fns[gr.Owner[m]]
		if mk != model.MemDef || part != model.PartitionDeref || fm == nil || ref >= uint32(len(fm.b.Ops.Kind)) {
			return noObj
		}
		if k := fm.b.Ops.Kind[ref]; k == model.OpParam || k == model.OpDefine || k == model.OpAssign {
			return f.obj
		}
	case gr.Kinds[n] == KindMemory && gr.Kinds[m] == KindMemory:
		if ru.Fam == graphaccess.FamPrev || ru.Fam == graphaccess.FamMemMerge {
			return f.obj
		}
	case gr.Kinds[n] == KindMemory && gr.Kinds[m] == KindValue:
		if ru.Fam == graphaccess.FamHops && gr.Op[m] == model.OpUse {
			return f.obj
		}
	}
	return noObj
}

// carriedPop is the object a Pop rule ru's return from Pop fact pa to m follows: pa's on a result → caller step.
func (r *run) carriedPop(ru *Rule, pa popAt, m, read uint32) uint32 {
	if !r.objects || ru.Fam != FamRet || read != noRead || pa.read != noRead || pa.lane != 0 || r.gr.Kinds[m] != KindValue {
		return noObj
	}
	return pa.obj
}

// objectDecides reports whether the fact being expanded decides FamArg edge k of a (from the call's receiver operand at
// a dispatch site to a candidate's receiver), and if so whether it takes it: it follows a known object as the value
// itself; it takes the candidates stored for the object's type, and none when no candidate is (an object of a type
// that does not implement the method never reaches the receiver).
func (r *run) objectDecides(a *Adj, k uint32) (decided, takes bool) {
	if !r.objects || r.factObj == noObj || r.factRead != noRead || a.Fam[k] != FamArg || a.rev {
		return false, false
	}
	gr := r.gr
	to := a.To[k]
	callee := gr.Owner[to]
	if callee == model.NoIndex || !gr.Fn(callee) {
		return false, false
	}
	tf := gr.fns[callee]
	if tf == nil || tf.recv == model.NoIndex || tf.value(tf.recv) != to {
		return false, false // an argument other than the receiver: its callee depends on the receiver's object
	}
	site := a.Slot[k]
	if gr.hubs == nil || gr.hubs.site[site] == nil {
		return false, false
	}
	if a.Kind[k] == model.EdgeKCallback && gr.callsBackItself(site, callee) {
		return false, false // the row names the method a library calls: no candidate is chosen
	}
	types, ok := r.typesOfObj(r.factObj)
	if !ok {
		return false, false
	}
	some := false
	gr.Fwd.Edges(site, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || !gr.dispatchNode(x) {
			return
		}
		gr.Fwd.Edges(x, graphaccess.FamCall, func(c uint32) {
			cand := gr.Fwd.To[c]
			match := gr.candUntyped[[2]uint32{x, cand}]
			for _, t := range gr.candRecv[[2]uint32{x, cand}] {
				match = match || containsKey(types, t)
			}
			some = some || match
			takes = takes || match && cand == callee
		})
	})
	if !some {
		// no candidate is stored for the object's type: an object of that type cannot be the receiver (link stores a
		// candidate for every repository type implementing the method; an assertion to the interface fails first).
		// The trajectory takes none. A candidate stated with no type (candUntyped) matches any object
		r.byIdentity++
		return true, false
	}
	r.byIdentity++
	return true, takes
}

// objectEdge is holdsEdgeTo's test of edge k of a by the object the fact being expanded follows (objectDecides):
// false for a candidate of another type; true, with no sub-query asked, for a candidate of the object's type at a
// dispatch whose candidate set is closed and that no stored narrowing decides (there the callee query's answer takes
// every candidate: it names function values only, and a receiver whose type is a stated named type whose values are
// never nil is none). ok is false where the object decides nothing, or where the question's own test still decides.
func (r *run) objectEdge(a *Adj, k uint32) (holds, ok bool) {
	if holds, ok := r.objectArgEdge(a, k); ok {
		return holds, true
	}
	decided, takes := r.objectDecides(a, k)
	if !decided {
		return false, false
	}
	if !takes {
		return false, true
	}
	// the object's own candidate, at an open dispatch too: the object is known, whatever else may reach the receiver
	site := a.Slot[k]
	if _, narrow, _ := r.gr.narrowedTypes(a.Kind[k], site, r.gr.Owner[a.To[k]]); narrow {
		return false, false
	}
	return true, true
}

func containsKey(ks []model.KeyHash, k model.KeyHash) bool {
	for _, x := range ks {
		if x == k {
			return true
		}
	}
	return false
}

// objectArgEdge is holdsEdgeTo's test of edge k of a for a fact following a known object as
// the value itself: a FamArg edge into a dispatch candidate's parameter other than its receiver (the object is an
// argument: whichever candidate runs, it receives the object) is taken with no callee query, unless the call has
// stored narrowed types, which decide it; a FamRet edge of a Pop through a dispatch site the fact's entry was entered
// by (matchedPop) is taken, the Push having taken it. ok is false where it decides nothing.
func (r *run) objectArgEdge(a *Adj, k uint32) (holds, ok bool) {
	if r.factObj == noObj || r.factRead != noRead || a.rev {
		return false, false
	}
	gr := r.gr
	site := a.Slot[k]
	if gr.hubs == nil || gr.hubs.site[site] == nil {
		return false, false
	}
	switch a.Fam[k] {
	case FamArg:
		callee := gr.Owner[a.To[k]]
		if callee == model.NoIndex || !gr.Fn(callee) {
			return false, false
		}
		if tf := gr.fns[callee]; tf != nil && tf.recv != model.NoIndex && tf.value(tf.recv) == a.To[k] {
			return false, false // the receiver: objectDecides decides it by the object's type
		}
		takes, narrow, stored := gr.narrowedTypes(a.Kind[k], site, callee)
		if !stored {
			return false, false // the stored rows disagree: the question's own test records the defect
		}
		if narrow {
			return takes, true
		}
		r.storedTaken++
		return true, true
	case FamRet:
		if !r.matchedPop {
			return false, false
		}
		r.storedTaken++
		return true, true
	}
	return false, false
}

// storedOnly reports whether the run follows its facts' objects (run.stored, a forward or a backward question): a
// dispatch's candidates are the ones stored on its dispatch node, chosen by the fact's object where it is known
// (objectEdge, forward only) or by the value-flow record (flowAnswer).
func (r *run) storedOnly() bool { return r.stored }
