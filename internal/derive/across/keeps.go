package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// keptBy is what a call whose rules state what it keeps does with its operands, by operand slot
// (Origins.Operand numbering).
type keptBy struct {
	memory map[uint32]bool     // carried into memory below an input
	result map[uint32][]uint32 // held by the call's results: per slot, the results that may hold it
	writes map[uint32]bool     // whose memory the call writes
}

// libraryKeeps records, per call whose every callee is a library callee with a complete rule stating no callback, no
// event, no wiring and no per-site state, the operand slots its rules retain: a slot a flow carries into memory below
// an input is given to other code by the call, and so is one holding the address of an object's member whose memory
// they write (std::mem::replace(&mut s.note, v)): the write is of a member no row names; one carried into a result
// that may hold it is given with that result (heldGiven). Such a call gives no other operand to other
// code (an operand of a call, other than a library callee whose complete rule states no
// retention, callback or event): what it does with them is its rule's rows. A dispatch node, an Open callee or a
// callee without such a rule leaves the call out: every operand is exposed (exposes).
func (a *fn) libraryKeeps(calls Calls, lib *Library) {
	a.keeps = map[int]*keptBy{}
	o := &a.b.Ops
	for i, k := range o.Kind {
		a.w.Add(1)
		op := model.OpIx(i)
		if k != model.OpCall || !a.live[i] || model.CallMode(o.Sub[i]) == model.CallDefer || calls.Dispatch[op] ||
			len(calls.Open[op]) > 0 || len(calls.LibCall[op]) == 0 {
			continue
		}
		kept, ok := &keptBy{memory: map[uint32]bool{}, result: map[uint32][]uint32{}, writes: map[uint32]bool{}}, true
		for _, key := range calls.LibCall[op] {
			a.w.Add(1)
			c, found := calls.Callees[key]
			if !found {
				ok = false
				break
			}
			rule, _ := lib.Rule(c.Name)
			if rule == nil || lib.Unapplied(c.Name) || !keepsNothingElse(rule) {
				ok = false
				break
			}
			// content: what is written there comes from an operand or from outside the program, into memory that no declared cell names: the
			// write is the call's own (other code), and an object only this function's accesses are seen of would not show it
			keep := func(e catalog.Endpoint, written, content bool) {
				for _, s := range a.operandSlots(i, e, rule.Summary) {
					a.w.Add(1)
					if written {
						kept.writes[s] = true
					}
					if x := a.operand(i, s); !written || content && !a.declaredCell(lib, e) && !a.justMade(i, e, x) || uint32(x) < uint32(len(o.Kind)) && o.Kind[x] == model.OpAddrField {
						kept.memory[s] = true
					}
				}
			}
			for _, f := range rule.Summary.Flows {
				a.w.Add(1)
				if f.To.Kind != model.PositionResult {
					keep(f.From, false, false)
					keep(f.To, true, true)
					continue
				}
				if !a.mayHold(a.resultType(i, int(f.To.Index))) {
					continue // a result that can hold no address: a number, a text
				}
				for _, s := range a.operandSlots(i, f.From, rule.Summary) {
					a.w.Add(1)
					if !a.resultIs(i, s, f) {
						kept.result[s] = append(kept.result[s], uint32(f.To.Index))
					}
				}
			}
			for _, x := range rule.Summary.Externals {
				a.w.Add(1)
				if x.To.Kind != model.PositionResult {
					keep(x.To, true, true)
				}
			}
			for _, e := range rule.Summary.Writes {
				a.w.Add(1)
				if e.Kind != model.PositionResult {
					keep(e, true, false)
				}
			}
			for _, k := range rule.Summary.Conditional {
				a.w.Add(1)
				if k.Write != nil && k.Write.Kind != model.PositionResult {
					keep(*k.Write, true, false)
				}
			}
		}
		if ok {
			a.keeps[i] = kept
		}
	}
}

// justMade reports whether call op i is a constructor's, on the object that operand x makes at endpoint e: what it writes there is how the
// object begins, and no other code has the object yet.
func (a *fn) justMade(i int, e catalog.Endpoint, x model.Operand) bool {
	return e.Kind == model.PositionReceiver && a.valid(x) && a.b.Ops.Kind[x] == model.OpConstructObject && a.b.Ops.B[i] == x
}

// declaredCell reports whether endpoint e names a cell the catalogue declares, whose writes are its own variable's (cellAccesses).
func (a *fn) declaredCell(lib *Library, e catalog.Endpoint) bool {
	field, _ := catalog.FieldKey(e, e)
	_, declared := lib.cells[field]
	return declared
}

// heldGiven reports whether call op i gives the operand in slot s to other code: its rules carry it into memory, or
// into a result that is given away itself: exposed or copied, or one something was read out of that is, or one written
// through (givenBack: slices.Clip(v)[0] = 7 writes v's array).
// A result that stays in the function, and whatever is only looked at in it, gives nothing.
func (a *fn) heldGiven(i int, s uint32) bool {
	kept := a.keeps[i]
	if kept.memory[s] {
		return true
	}
	for _, r := range kept.result[s] {
		a.w.Add(1)
		at, ok := a.resultOp(i, r)
		if !ok {
			at = uint32(i) // no op takes the result out of the call's results: they go together
		}
		v := a.org.val[at]
		if _, open := a.org.ss.isOpen(v); open || a.hasFlag(v, model.ObjExposed|model.ObjCopied) {
			return true
		}
		for _, m := range a.org.ss.at(v) {
			a.w.Add(1)
			if a.org.back[m] {
				return true
			}
		}
	}
	return false
}

// givenBack records that the objects of set s hand on what is in them: something read out of them was given to other
// code, or something was written through them, by an op of this function or a library call whose rule says it writes
// what it is handed. What they hold may be that very object, so an operand one of them holds is given with it
// (heldGiven). An object read from state or an interior one passes it to the objects it was read out of. Each set is
// recorded once.
func (a *fn) givenBack(s setID) {
	o := a.org
	if len(a.keeps) == 0 || o.backDone[s] {
		return
	}
	o.backDone[s] = true
	if _, open := o.ss.isOpen(s); open {
		return
	}
	for _, m := range o.ss.at(s) {
		a.w.Add(1)
		if o.back[m] {
			continue
		}
		o.back[m] = true
		o.epoch++
		if r := o.os.rows[m]; r.kind == model.ObjRead || r.kind == model.ObjInterior {
			a.givenBack(r.base)
		}
	}
}

// mayHold reports whether a value of type t may hold an address in it or be one, from the type alone (tracked asks the
// solve too, which has not begun): a pointer or what is like one, a struct, an array, a variant's values.
func (a *fn) mayHold(t model.TypeIx) bool {
	k := a.kind(t)
	return a.pointerLike(t) || k == model.TypeStruct || k == model.TypeArray || k == model.TypeVariant
}

// resultIs reports whether flow f of call op i into a result makes the result operand slot s itself, or what a copy
// from below it reads, or the address of a declared cell below it (libraryAliases): the result's origins are then
// those, and where it goes they go.
func (a *fn) resultIs(i int, s uint32, f catalog.Flow) bool {
	for _, e := range a.aliases[[2]uint32{uint32(i), uint32(f.To.Index)}] {
		a.w.Add(1)
		if e.result || e.slot != s {
			continue
		}
		if e.points {
			// the address the contract states, where a load reaches its level (pointsAt): else the result is the
			// object the callee gives, and what is in it is not known
			return e.depth <= 1 || a.underOf(i, s, e.depth) != 0
		}
		if f.How == catalog.HowCopy || !e.below && !e.hasCell {
			return true
		}
	}
	return false
}

// libraryLocks records the calls that only take or give back a lock: a plain call (not deferred, no dispatch, no
// Open callee) whose every callee is a library callee whose rules state lock events and nothing that runs or writes
// other code's state (lockOnly). Such a call writes the lock's own state, which no read of the program names; and
// in a race-free run another goroutine's write cannot land between two reads of one cell by this goroutine with only
// a synchronisation between them (it would race with one of the two reads), so a read after the call reads what
// the same read before it read (readValue: the state-read object's memory nodes).
func (a *fn) libraryLocks(calls Calls, lib *Library) {
	a.locks = map[int]bool{}
	o := &a.b.Ops
	for i, k := range o.Kind {
		a.w.Add(1)
		op := model.OpIx(i)
		if k != model.OpCall || !a.live[i] || model.CallMode(o.Sub[i]) == model.CallDefer || calls.Dispatch[op] ||
			len(calls.Open[op]) > 0 || len(calls.LibCall[op]) == 0 {
			continue
		}
		ok := true
		for _, key := range calls.LibCall[op] {
			a.w.Add(1)
			c, found := calls.Callees[key]
			if !found {
				ok = false
				break
			}
			rule, _ := lib.Rule(c.Name)
			if rule == nil || lib.Unapplied(c.Name) || !lockOnly(rule, a.w) {
				ok = false
				break
			}
		}
		if ok {
			a.locks[i] = true
		}
	}
}

// beforeLocks is the other-code node n with the lock calls defining it passed over (libraryLocks): the node before
// each, until one that is no lock call's definition (another op's, a merge, the entry).
func (a *fn) beforeLocks(n uint32) uint32 {
	m := a.m
	oc, ok := a.pt.byP[otherCodeVar]
	if !ok {
		return n
	}
	for n != model.NoIndex && n < m.base && a.locks[int(n)] {
		a.w.Add(1)
		d, ok := m.def(int(n), oc)
		if !ok {
			return n
		}
		n = m.reach[d.use]
	}
	return n
}

// lockOnly reports whether rule states only lock events: at least one event, each taking or giving back a lock
// or a read lock; no wiring; and a summary, when it has one, that invokes nothing, reflects nothing, keeps no
// per-site state and writes only the lock (each write, flow into memory and conditional write names the object of
// one of its events: sync.Mutex.Lock writes what its receiver points at, the mutex).
func lockOnly(rule *Rule, w *work) bool {
	if len(rule.Events) == 0 || len(rule.Wiring) > 0 {
		return false
	}
	lock := func(e catalog.Endpoint) bool {
		for _, ev := range rule.Events {
			w.Add(1)
			if o := ev.Object; e.Kind == o.Kind && e.Index == o.Index && e.Field == "" && o.Field == "" && e.Depth <= 1 &&
				e.Part == catalog.PartWhole {
				return true
			}
		}
		return false
	}
	for _, e := range rule.Events {
		w.Add(1)
		if !lockEvents[e.Kind] {
			return false
		}
	}
	s := rule.Summary
	if s == nil {
		return true
	}
	if s.Reflects || len(s.Invokes) > 0 || len(s.Callbacks) > 0 || len(s.SiteStates) > 0 {
		return false
	}
	for _, e := range s.Writes {
		w.Add(1)
		if !lock(e) {
			return false
		}
	}
	for _, f := range s.Flows {
		w.Add(1)
		if f.To.Kind != model.PositionResult && !lock(f.To) {
			return false
		}
	}
	for _, c := range s.Conditional {
		w.Add(1)
		if c.Write != nil && !lock(*c.Write) {
			return false
		}
	}
	return true
}

// lockEvents are the events of taking or giving back a lock.
var lockEvents = map[catalog.EventKind]bool{catalog.EventLockAcquire: true, catalog.EventLockRelease: true,
	catalog.EventRLockAcquire: true, catalog.EventRLockRelease: true, catalog.EventLockTryAcquire: true,
	catalog.EventRLockTryAcquire: true}

// keepsNothingElse reports whether rule states everything its callee does with its operands besides its flows: a
// complete summary with no callback or invoked input, no event, no wiring and no state kept per call site.
func keepsNothingElse(rule *Rule) bool {
	s := rule.Summary
	return s != nil && s.Complete && !s.Reflects && len(s.Invokes) == 0 && len(s.Callbacks) == 0 && len(s.SiteStates) == 0 &&
		len(rule.Events) == 0 && len(rule.Wiring) == 0
}
