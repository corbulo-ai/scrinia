package memgraph

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The held-write mark (spec 8 §5.1, R5 forward completeness): what a library call writes through a pointer
// (json.Unmarshal(data, &v)) is read only where R5's rows (FamLibCell) and the memory rows reach, when the written
// object never leaves the calling function but as the value of a written allocation held in place: reach steps from
// what the library writes to that value (lib-written, made: a C++ temporary a constructor fills) and follows the
// value wherever it goes — an argument passed by value into the callee's parameter, a stored or returned aggregate —
// so the object's content is carried into the callees it is passed to. The mark states that fact on the node
// reach's break tests — the value of the row's source operand — from the function's own stored rows and the
// load-time marks of its own ops and the call layer's rows of its calls (no callee's facts are composed onto it). A
// hand-over of the objects themselves by reference (a pointer to them, a C array decayed) as an argument of a call
// whose every callee the memory follow enters (followEnters: closed static rows into repository code) keeps the
// mark: the follow carries the library-written cell into the callee on each of its variables (entryCells) and holds
// the callee to the same conditions there (calleeKept), breaking where a callee hands the object on. A pointer
// inside the objects, or a call the follow does not enter, leaves the mark unset. Every condition that cannot be
// shown leaves the node unmarked: an unmarked node keeps the break, an open answer.

// heldWhy is why a library call's write through an operand is, or is not, held in its function.
type heldWhy uint8

// The outcomes of writeHeld: heldYes, or the first condition of spec 8 §5.1 that failed.
const (
	heldYes            heldWhy = iota // (a)–(d) hold
	heldWrittenOpen                   // (a) the written operand has no origin row, or its set is Open or empty
	heldWrittenNotHere                // (a) a member of the written set is not created here (or of a kind not known)
	heldWrittenExposed                // (a) the written objects were exposed before the call (Before is not ExposureNone)
	heldLeavesByOrigin                // (b) another origin row of the function may hold a related object
	heldLeavesByReturn                // (b) a return may hold a related object
	heldCallGap                       // (c) the call has a gap row: its rule is not complete
	heldCallHandsOn                   // (c) the library hands the written operand itself on (a PassValue row from it: a result, or code the call layer names)
	heldOpenRead                      // (d) a read of the function has an Open base
	heldUnmodelled                    // (d) the function has an op not modelled
	heldReadAside                     // (e) a read of a written object hops onto no other-code node: no step reaches it
)

// libWriteHeldMarks sets FlagLibWriteHeld on every value node that is the source operand of a library call's memory
// write (AcrossLibrary EndMemory, From set: the node reach's break tests) when every such write from it is held.
// Serial over callables: each reads one function's stored rows and only its library calls' EndMemory rows, a cost
// linear in its origin rows per written operand (memoised per call and operand).
func (gr *Graph) libWriteHeldMarks() {
	for _, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		x, b := f.x, f.b
		l := &x.Library
		nops := uint32(len(b.Ops.Kind))
		memo := map[[2]uint32]bool{}
		held := map[uint32]bool{} // per source value node: every EndMemory row from it held so far
		for n := range l.Call {
			if l.End[n] != model.EndMemory || l.From[n] == model.NoIndex {
				continue
			}
			c := uint32(l.Call[n])
			a, ok := b.CallOperand(l.Call[n], l.From[n])
			if !ok || uint32(a) >= nops {
				continue // no FamLibrary row is stored for it (rows.go): no break tests the node
			}
			k := [2]uint32{c, l.To[n]}
			h, done := memo[k]
			if model.PartStore(l.End[n], l.Flags[n]) {
				// into the elements or keys of the object: a part store whose definitions the memory rows reach
				// (partStoreRows); none made (the base's type states no such cells) keeps the break
				h, done = len(callbackDefs(f, c, n)) > 0, true
			}
			if !done {
				h = writeHeld(b, x, c, l.To[n], heldLayer{
					named:     func(s uint32) bool { return gr.invokesNamed(f, c, s) },
					heldValue: func(op uint32) bool { return gr.Flags[f.value(op)]&FlagHeldInPlace != 0 },
					enters:    func(op uint32) bool { return gr.followEnters(f, op) },
					passedOn:  func(op, c uint32) bool { return gr.passedOnly(f, op, c) },
					library:   func(c uint32) bool { return gr.libraryOnly(f, c) },
				}) == heldYes
				memo[k] = h
			}
			v := f.value(uint32(a))
			prev, seen := held[v]
			held[v] = h && (prev || !seen)
		}
		for v, h := range held {
			if h {
				gr.Flags[v] |= FlagLibWriteHeld
			}
		}
	}
}

// heldLayer is what writeHeld reads of the held graph beyond the function's own stored rows: stored call-layer rows
// and load-time marks of the function's own ops, never a callee's facts.
type heldLayer struct {
	// named reports whether the call layer names a callable the library may invoke through the call's operand slot s.
	named func(s uint32) bool
	// heldValue reports whether the value of creation op op holds the object it creates in place (FlagHeldInPlace).
	heldValue func(op uint32) bool
	// enters reports whether the memory follow enters every callee of call op op (followEnters); nil: none.
	enters func(op uint32) bool
	// passedOn reports whether the value of op is used only as an argument of call c or of calls the follow enters
	// (passedOnly); nil: none is.
	passedOn func(op, c uint32) bool
	// library reports whether call op c runs library code alone under a complete rule (libraryOnly); nil: none does.
	library func(c uint32) bool
	// identity asks whether the objects themselves may stay reachable after the call (the callee escape summary,
	// belowrun_escape.go), not whether what a library wrote into them is read where no step reaches: a copy of an
	// aggregate hands on no address (Origins.Copy), and an operand naming the objects or aggregates held in place in
	// them, handed to a call the follow enters, is a hand-over the callee's own summary decides (identityHanded)
	identity bool
	// ownReturn: a return of the objects themselves is the callable's result, not a hand-over (a fresh result)
	ownReturn bool
	// leaves, when set, takes each op handing on an object instead of the first one deciding, and no return is asked
	leaves func(op uint32)
	// runOnly reports whether method value op (an OpFuncRef binding a receiver) is only run by the function itself:
	// its value is no operand but the function a call or a range over a function runs, each such op one whose callees
	// the follow enters (runSites); nil: none is
	runOnly func(op uint32) bool
}

// boundRun reports whether origin row (op, slot, set) of a function (body b, facts x) hands objs on, in the identity
// rule, only to a method bound to them that the function runs itself (heldLayer.runOnly): the receiver operand of
// such a method value, or a value naming only such method values (the call or range running it). The method runs
// with them as its receiver, which its own summary decides (escapeOf binds them to its receiver parameter).
func boundRun(b *model.Body, x *model.AcrossFacts, op model.OpIx, slot uint32, s model.SetID, objs []uint32, cl heldLayer) bool {
	if !cl.identity || cl.runOnly == nil || x.Sets.Reason[s] != model.ReasonInvalid {
		return false
	}
	bound := func(f model.OpIx) bool {
		if b.Ops.Kind[f] != model.OpFuncRef || model.FuncRefForm(b.Ops.Sub[f]) != model.FuncRefMethodValue || !cl.runOnly(uint32(f)) {
			return false
		}
		rs, ok := cellbind.OriginSet(x, uint32(f), cellbind.SlotB)
		return ok && handedIn(x, rs, objs)
	}
	if slot == cellbind.SlotB && bound(op) {
		return true
	}
	return cellbind.AllMembers(x, s, func(m uint32) bool { return x.Objects.Kind[m] == model.ObjBound && bound(x.Objects.Op[m]) })
}

// writeHeld decides spec 8 §5.1's fact for library call c of a function (body b, facts x) writing what operand t
// points at: every read of the written cells is reached — a place read of this function by its memory rows or R5's,
// or a read of the value of a written object held in place, which reach steps to (lib-written, made) and follows on.
func writeHeld(b *model.Body, x *model.AcrossFacts, c, t uint32, cl heldLayer) heldWhy {
	// (a) the written set: closed, every member created here, none exposed before the call
	row, ok := cellbind.OriginRow(x, c, t)
	if !ok {
		return heldWrittenOpen
	}
	set := x.Origins.Set[row]
	if x.Sets.Reason[set] != model.ReasonInvalid {
		return heldWrittenOpen
	}
	written := cellbind.Members(x, set)
	if len(written) == 0 {
		return heldWrittenOpen
	}
	for _, m := range written {
		if !createdHere(x.Objects.Kind[m]) {
			return heldWrittenNotHere
		}
	}
	if x.Origins.Before[row] != model.ExposureNone && !allHeldInPlace(b, x, written, cl) && !allStorage(x, written) {
		// an object held in place is exposed only through its value (an aggregate handed by value), and reach steps
		// from what the library writes to that value and follows every use of it, before the call or after
		// (lib-written, made); a local's storage is exposed through its address (a C++ object handed to its
		// constructor, a member call run on it), each hand-over a row (b) decides: it holds the rest of the
		// function to that
		return heldWrittenExposed
	}
	// (b) no other row of the function may hold an object related to a written one
	if why := objectsKept(b, x, written, c, cl); why != heldYes {
		return why
	}
	// (c) the call's rule is complete and does not hand the operand itself on: no PassValue row from it into a result
	// or a cell; a method or callback row counts only where the call layer names a callable for the operand the
	// library invokes (spec 8 §5.1, "Decision on condition (c)")
	for _, op := range x.Gaps.Op {
		if uint32(op) == c {
			return heldCallGap
		}
	}
	l := &x.Library
	lo, hi := cellbind.LibRows(x, c)
	for n := lo; n < hi; n++ {
		if l.From[n] != t || l.Pass[n] != model.PassValue {
			continue
		}
		if s, code := invokedOperand(l, n); !code || cl.named(s) {
			return heldCallHandsOn
		}
	}
	// (d) no read through an Open base, no op not modelled
	if why := readsModelled(b, x); why != heldYes {
		return why
	}
	// (e) every read of a written object here is one the follow can reach: it hops onto the other-code chain, where
	// the library's write is carried
	return readsOnOtherCode(b, x, c, relatedObjects(x, written), cl)
}

// readsOnOtherCode is condition (e) for library call c writing objects related: every read of the function but
// c's own whose base set may name a related object has a hop row onto the other-code chain, or is a value handed
// only as an argument to c or to calls the follow enters (cl.passedOn: a C array's decay, whose objects the follow
// carries the write into). A read that hops only onto a variable's own node (a local array the library fills, read
// after the call: the stored rows give the call no definition of the array's elements) is reached by no step from
// the write (heldReadAside).
func readsOnOtherCode(b *model.Body, x *model.AcrossFacts, c uint32, related map[uint32]bool, cl heldLayer) heldWhy {
	for rd, op := range x.Reads.Op {
		if uint32(op) == c || cl.passedOn != nil && cl.passedOn(uint32(op), c) {
			continue
		}
		at, slot := cellbind.ReadBase(b, uint32(op))
		set, ok := cellbind.OriginSet(x, at, slot)
		if !ok {
			return heldReadAside // a read whose base the rows do not state
		}
		meets := x.Sets.Reason[set] != model.ReasonInvalid
		for _, m := range cellbind.Members(x, set) {
			meets = meets || related[m]
		}
		if !meets {
			continue
		}
		sp, onOther := x.Reads.Hops[rd], false
		for h := sp.Off; h < sp.Off+sp.N; h++ {
			onOther = onOther || x.Partitions.Kind[x.Hops.Partition[h]] == model.PartitionOtherCode
		}
		if !onOther {
			return heldReadAside
		}
	}
	return heldYes
}

// objectsKept is condition (b) of spec 8 §5.1 for objects of a function (body b, facts x): no row of the function
// but call op c's own (NoIndex: none) may hold an object related to one of them, but an access of the object
// itself (a place base), the value of an allocation among them held in place (reach steps to it: lib-written) and
// an argument naming them alone handed to a call the memory follow enters (cl.enters: the follow carries the cell
// into the callee, where it holds the callee to the same condition, calleeKept).
func objectsKept(b *model.Body, x *model.AcrossFacts, objs []uint32, c uint32, cl heldLayer) heldWhy {
	related := relatedObjects(x, objs)
	inPlace := map[uint32]bool{} // the creation ops of written allocations whose value holds the object in place
	var inPlaceObjs []uint32     // those allocations
	for _, m := range objs {
		if x.Objects.Kind[m] != model.ObjAlloc {
			continue
		}
		if op := uint32(x.Objects.Op[m]); op < uint32(len(b.Ops.Kind)) && cl.heldValue(op) {
			inPlace[op] = true
			inPlaceObjs = append(inPlaceObjs, m)
		}
	}
	held := map[model.SetID]bool{} // the closed sets decided: the rows name the same interned sets again and again
	holds := func(s model.SetID) bool {
		if x.Sets.Reason[s] != model.ReasonInvalid {
			return true // an Open set may be any object
		}
		h, ok := held[s]
		if !ok {
			h = cellbind.AnyMember(x, s, func(m uint32) bool { return related[m] })
			held[s] = h
		}
		return h
	}
	og := &x.Origins
	var other map[uint32]bool // the ops whose value is used but as the function a call or a range runs (otherUses), made when a bound member's row is met
	for r := range og.Op {
		if uint32(og.Op[r]) == c || og.Operand[r] == model.OperandSelf ||
			og.Operand[r] == 0 && placeBase(b.Ops.Kind[og.Op[r]]) {
			continue
		}
		if len(inPlace) > 0 {
			if a, ok := b.CallOperand(og.Op[r], og.Operand[r]); ok && inPlace[uint32(a)] {
				continue // the value of a written object held in place: reach carries what was written along it (lib-written)
			}
			if handedIn(x, og.Set[r], inPlaceObjs) {
				continue // that value again, through the locals it was defined into (a C++ object `T s(...); f(s)`)
			}
		}
		if handedIn(x, og.Set[r], objs) && og.Operand[r] >= cellbind.SlotB && og.Operand[r] != 2 && cl.enters != nil &&
			b.Ops.Kind[og.Op[r]] == model.OpCall && cl.enters(uint32(og.Op[r])) {
			continue // the objects themselves handed to a callee the follow enters (calleeKept holds it there)
		}
		if handedIn(x, og.Set[r], objs) && og.Operand[r] >= cellbind.SlotB && og.Operand[r] != 2 &&
			b.Ops.Kind[og.Op[r]] == model.OpCall && keptByLibrary(x, uint32(og.Op[r]), og.Operand[r], cl) {
			continue // the objects handed to library code whose rule keeps nothing of them (a member run on them)
		}
		if handedIn(x, og.Set[r], objs) && og.Operand[r] == cellbind.SlotB && b.Ops.Kind[og.Op[r]] == model.OpFuncRef {
			if other == nil {
				other = otherUses(b)
			}
			if !other[uint32(og.Op[r])] && boundCallsKept(b, x, uint32(og.Op[r]), cl) {
				continue // the objects a member is bound to, the member called on them at once by calls that keep them
			}
		}
		if cl.identity && (og.Copy[r] != 0 || identityHanded(b, x, og.Op[r], og.Operand[r], og.Set[r], objs, cl) ||
			boundRun(b, x, og.Op[r], og.Operand[r], og.Set[r], objs, cl)) {
			continue // a copy, or a hand-over the callee's summary decides
		}
		if holds(og.Set[r]) {
			if cl.leaves == nil {
				return heldLeavesByOrigin
			}
			cl.leaves(uint32(og.Op[r]))
		}
	}
	if cl.leaves != nil {
		return heldYes
	}
	for _, s := range x.Returns.Set {
		if handedIn(x, s, inPlaceObjs) {
			continue // the returned value is a written object held in place: reach carries it to the callers (ret)
		}
		if cl.ownReturn && handedIn(x, s, objs) {
			continue // the objects themselves are the result
		}
		if holds(s) {
			return heldLeavesByReturn
		}
	}
	return heldYes
}

// allStorage reports whether every object of objs, at least one, is a local's storage.
func allStorage(x *model.AcrossFacts, objs []uint32) bool {
	for _, m := range objs {
		if x.Objects.Kind[m] != model.ObjStorage {
			return false
		}
	}
	return len(objs) > 0
}

// keptByLibrary reports whether call c runs library code alone under a complete rule (cl.library) that keeps
// nothing of what operand slot s holds and moves none of it where the follow does not go: every rule row from the
// operand writes below the operand itself (a member writing its own object), loads what lies below it into a result
// (a library load the follow takes, libload.go), copies what lies below it into another operand's objects (a copy
// constructor's source, libraryCarried), or writes a value it computes from the operand (HowDerived: a string's
// characters made from a count or a character; never the operand itself). A row handing the operand on (unchanged, or
// through code with no summary) or invoking code is a route no step takes.
func keptByLibrary(x *model.AcrossFacts, c, s uint32, cl heldLayer) bool {
	if cl.library == nil || !cl.library(c) {
		return false
	}
	lo, hi := cellbind.LibRows(x, c)
	l := &x.Library
	for n := lo; n < hi; n++ {
		if l.From[n] != s {
			continue
		}
		own := l.End[n] == model.EndMemory && l.To[n] == s
		load := l.End[n] == model.EndResult && l.Pass[n] == model.PassBelow && l.Flags[n]&model.LibBelowResult == 0
		computed := (l.End[n] == model.EndMemory || l.End[n] == model.EndResult) && l.Pass[n] == model.PassValue && l.How[n] == model.HowDerived
		copied := false
		if copiedBelow(l, n) {
			a, ok := cellbind.LibBase(x, c, n, l.To[n])
			copied = ok && x.Sets.Reason[a] == model.ReasonInvalid && allCreatedHere(x, a) // objects the follow carries the copy into
		}
		if !own && !load && !computed && !copied {
			return false
		}
	}
	return true
}

// boundCallsKept reports whether the member reference fr, whose value is used only as the function a call or a range
// runs (the caller checks otherUses), binds its receiver (operand B) only to be called on it: it is run, each run a
// call (runSites) passing that same receiver whose callees keep nothing of it (library code under a complete rule that
// hands it on in no row, keptByLibrary) or which the follow enters (cl.enters: calleeKept holds the callee to the same
// condition).
func boundCallsKept(b *model.Body, x *model.AcrossFacts, fr uint32, cl heldLayer) bool {
	o := &b.Ops
	recv := o.B[fr]
	sites := runSites(b, fr)
	for _, i := range sites {
		if o.Kind[i] != model.OpCall || o.B[i] != recv || model.CallMode(o.Sub[i]) != model.CallPlain {
			return false
		}
		if !keptByLibrary(x, i, cellbind.SlotB, cl) && (cl.enters == nil || !cl.enters(i)) {
			return false
		}
	}
	return len(sites) > 0
}

// libraryOnly reports whether call op c of f runs library code alone under a complete rule: no across gap row (a
// call of code the index has no facts or rule of has one), and call-layer rows, at least one, all static closed rows
// into callables the index holds no facts of (never repository code, which the follow enters instead).
func (gr *Graph) libraryOnly(f *fnInfo, c uint32) bool {
	if f.b.Ops.Kind[c] != model.OpCall || hasGap(f.x, c) {
		return false
	}
	site := f.value(c)
	if gr.hasFallback(site) {
		return false
	}
	some, all := false, true
	gr.Fwd.Edges(site, graphaccess.FamLink, func(e uint32) {
		if !callKinds[gr.Fwd.Kind[e]] {
			return
		}
		t := gr.Fwd.To[e]
		if gr.Fwd.Kind[e] != model.EdgeKStatic || gr.openCallRow(e) || gr.Fn(t) {
			all = false
			return
		}
		some = true
	})
	return some && all
}

// allHeldInPlace reports whether every object of objs is an allocation whose creation's value holds it in place.
func allHeldInPlace(b *model.Body, x *model.AcrossFacts, objs []uint32, cl heldLayer) bool {
	for _, m := range objs {
		op := uint32(x.Objects.Op[m])
		if x.Objects.Kind[m] != model.ObjAlloc || op >= uint32(len(b.Ops.Kind)) || !cl.heldValue(op) {
			return false
		}
	}
	return len(objs) > 0
}

// identityHanded reports whether origin row (op, slot, set s) is, for the escape summary, a hand-over of objects of
// objs or of aggregates held in place in them (inPlaceOf) as an argument of a call the follow enters (cl.enters): the
// callee's own summary decides whether it keeps them.
func identityHanded(b *model.Body, x *model.AcrossFacts, op model.OpIx, slot uint32, s model.SetID, objs []uint32, cl heldLayer) bool {
	return slot >= cellbind.SlotB && slot != 2 && slot != model.OperandSelf && cl.enters != nil &&
		b.Ops.Kind[op] == model.OpCall && model.CallMode(b.Ops.Sub[op]) == model.CallPlain && inPlaceOf(x, s, objs) &&
		cl.enters(uint32(op))
}

// inPlaceOf reports whether closed set s holds, at least one, only objects of objs and aggregates held in place in
// them (interior objects whose parents, climbed, are objects of objs).
func inPlaceOf(x *model.AcrossFacts, s model.SetID, objs []uint32) bool {
	if x.Sets.Reason[s] != model.ReasonInvalid {
		return false
	}
	seen := map[uint32]bool{}
	var in func(m uint32) bool
	in = func(m uint32) bool {
		if slices.Contains(objs, m) {
			return true
		}
		p := x.Objects.Parent[m]
		if seen[m] || x.Objects.Kind[m] != model.ObjInterior || p == model.SetID(model.NoIndex) || x.Sets.Reason[p] != model.ReasonInvalid {
			return false // seen: a chain of interior objects that comes back to m names no object of objs
		}
		seen[m] = true
		return cellbind.AllMembers(x, p, in)
	}
	return cellbind.AllMembers(x, s, in)
}

// handedIn reports whether closed set s holds objects of objs alone, at least one: an operand naming them, not an
// object inside or around one, which the follow binds as the same object (cellbind.BindSame).
func handedIn(x *model.AcrossFacts, s model.SetID, objs []uint32) bool {
	if x.Sets.Reason[s] != model.ReasonInvalid {
		return false
	}
	return cellbind.AllMembers(x, s, func(m uint32) bool { return slices.Contains(objs, m) })
}

// readsModelled is condition (d) of spec 8 §5.1 for a function: no read through an Open base, no op not modelled.
func readsModelled(b *model.Body, x *model.AcrossFacts) heldWhy {
	for _, cm := range x.Reads.Compl {
		if cm == model.CompletenessOpen {
			return heldOpenRead
		}
	}
	for _, k := range b.Ops.Kind {
		if k == model.OpOpaqueValue || k == model.OpOpaqueStmt || k == model.OpOpaqueCall {
			return heldUnmodelled
		}
	}
	return heldYes
}

// calleeKept is the held-write fact for callee g, entered by the memory follow carrying a library-written cell at
// its object pm (a parameter's): what the library wrote is read in g only where the follow reaches, when no row of
// g hands pm on but accesses of it and arguments into callees the follow enters, and g reads and models everything
// (objectsKept, readsModelled: conditions (b) and (d), the callee's part of the caller's (b)). The fact is the callee
// escape summary's held half, stored by the below run (model.BelowRecord.Held, belowrun_escape.go); a generation
// written before it, or with no below facts, holds no object (the follow breaks: an open answer).
func (gr *Graph) calleeKept(g *fnInfo, pm uint32) heldWhy {
	r := gr.below.rec
	c := gr.callableOf(g)
	if r == nil || int(c) >= len(r.Held) {
		return heldLeavesByOrigin
	}
	sp := r.Held[c]
	objs := r.HeldObj[sp.Off : sp.Off+sp.N]
	if i := sort.Search(len(objs), func(i int) bool { return objs[i] >= pm }); i < len(objs) && objs[i] == pm {
		return heldYes
	}
	return heldLeavesByOrigin
}

// passedOnly reports whether the value of op of f has uses, each an argument (the receiver, or an argument from
// operand slot 3 on) of call op c or of a call the follow enters (followEnters).
func (gr *Graph) passedOnly(f *fnInfo, op, c uint32) bool {
	some, all := false, true
	v := f.value(op)
	gr.Fwd.Edges(v, graphaccess.FamOperand, func(e uint32) {
		site, s := gr.Fwd.To[e], gr.Fwd.Slot[e]
		if gr.Kinds[site] != KindValue || gr.Owner[site] != gr.Owner[v] || gr.Op[site] != model.OpCall ||
			s < cellbind.SlotB || s == 2 {
			all = false
			return
		}
		if k := gr.Local(site); k != c && !gr.followEnters(f, k) {
			all = false
			return
		}
		some = true
	})
	return some && all
}

// followEnters reports whether the memory follow enters every callable call op c of f may run, so a cell it hands
// over is followed there: a call (not opaque, no across gap) whose call-layer rows are all static, closed rows into
// repository callables with facts, at least one, and no function value it runs through (no fallback row).
func (gr *Graph) followEnters(f *fnInfo, c uint32) bool {
	if f.b.Ops.Kind[c] != model.OpCall || hasGap(f.x, c) {
		return false
	}
	site := f.value(c)
	if gr.hasFallback(site) {
		return false
	}
	some, all := false, true
	gr.Fwd.Edges(site, graphaccess.FamLink, func(e uint32) {
		if !callKinds[gr.Fwd.Kind[e]] {
			return
		}
		t := gr.Fwd.To[e]
		if gr.Fwd.Kind[e] != model.EdgeKStatic || gr.openCallRow(e) || !gr.Fn(t) || gr.fns[t] == nil || gr.fns[t].absent {
			all = false
			return
		}
		some = true
	})
	return some && all
}

// invokedOperand is, for library row n, the operand holding the code the library invokes when the row is a method or
// callback row (the method's receiver or the function value: To; for a callback's result, From); code is false for
// a row into a result or a cell, for a row invoking a member's value (Member: the operand itself is what the library
// keeps), and for a row end not known (lane rule 1).
func invokedOperand(l *model.AcrossLibrary, n int) (s uint32, code bool) {
	if l.InvokesMember(n) {
		return 0, false // the code is a member's value, read under the operand: the operand itself is handed on
	}
	switch l.End[n] {
	case model.EndMethod, model.EndCallback, model.EndCallbackParam:
		return l.To[n], true
	case model.EndCallbackResult:
		return l.From[n], true
	case model.LibraryEndInvalid, model.EndResult, model.EndMemory, model.EndIndex, model.EndRead:
		return 0, false
	}
	return 0, false
}

// invokesNamed reports whether the call layer may name a callable the library invokes through operand slot s of call
// c of f: link's callback row from the call for that operand (a method of the operand's value, in or outside the
// repository), or an operand whose origin set is Open, missing, or holds anything but objects created here
// (allocations, local storage: a function value, a parameter or a result may be callable code). Only an operand
// shown to hold created objects with no callback row names none.
func (gr *Graph) invokesNamed(f *fnInfo, c, s uint32) bool {
	named := false
	gr.Fwd.Edges(f.value(c), graphaccess.FamLink, func(k uint32) {
		if gr.Fwd.Kind[k] == model.EdgeKCallback && gr.Fwd.Aux[k] == s {
			named = true
		}
	})
	if named {
		return true
	}
	set, ok := cellbind.OriginSet(f.x, c, s)
	if !ok || f.x.Sets.Reason[set] != model.ReasonInvalid {
		return true
	}
	for _, m := range cellbind.Members(f.x, set) {
		if !createdHere(f.x.Objects.Kind[m]) {
			return true
		}
	}
	return false
}

// createdHere reports whether an object of kind k is created by this function: an allocation, or a local's storage.
// Every other kind enters from elsewhere; a kind not known is not shown to be created here (lane rule 1).
func createdHere(k model.ObjectKind) bool {
	switch k {
	case model.ObjAlloc, model.ObjStorage:
		return true
	case model.ObjInvalid, model.ObjClosure, model.ObjFunction, model.ObjGlobal, model.ObjParam, model.ObjCapture,
		model.ObjResult, model.ObjRead, model.ObjInterior, model.ObjBound, model.ObjUnbound:
		return false
	}
	return false
}

// placeBase reports whether operand 0 of an op of kind k is the base of the op's own memory access (a local's or
// package variable's storage, the object a field or element is read or written in, the pointer a load or store goes
// through, the collection an iteration reads): a row that names the object accessed, not a value handed on. Any
// other kind, a kind not known included, is a hand-over (lane rule 1).
func placeBase(k model.OpKind) bool {
	switch k {
	case model.OpUse, model.OpDefine, model.OpAssign, model.OpParam, model.OpCaptureIn, model.OpGlobalRead,
		model.OpGlobalWrite, model.OpFieldRead, model.OpFieldWrite, model.OpElemRead, model.OpElemWrite,
		model.OpLoad, model.OpStore, model.OpInvalidate, model.OpIterNext:
		return true
	case model.OpInvalid, model.OpLiteral, model.OpZero, model.OpSlice, model.OpAppend, model.OpCopyElems, model.OpCall,
		model.OpExtract, model.OpOperator, model.OpConvert, model.OpTypeAssert, model.OpConstructObject,
		model.OpConstructCollection, model.OpChanMake, model.OpClosure, model.OpFuncRef, model.OpAddrLocal,
		model.OpAddrGlobal, model.OpAddrField, model.OpAddrElem, model.OpIterKey, model.OpIterElem, model.OpRecover,
		model.OpChanSend, model.OpChanRecv, model.OpChanClose, model.OpMerge, model.OpOpaqueValue, model.OpOpaqueStmt,
		model.OpOpaqueCall, model.OpCleanup, model.OpAwait, model.OpYield, model.OpCatch, model.OpCopyMembers,
		model.OpIterDerived:
		// a value handed on (a call's callee, an operator's operand, the value an iteration computes a key or
		// element from), a slice or append that may share the base's array, a channel, or an op with no operand-0
		// access row
		return false
	}
	return false
}

// relatedObjects are the written objects, every object each is inside (its stored parents, transitively) and every
// object below one of them (an object whose stored parent set holds a related object, transitively; an object whose
// parent set is Open may be below any of them). A written object whose ancestry is Open may be inside any object:
// every object is related.
func relatedObjects(x *model.AcrossFacts, written []uint32) map[uint32]bool {
	related := map[uint32]bool{}
	for _, m := range written {
		up := cellbind.Ancestors(x, m)
		if up.Open {
			for o := range x.Objects.Kind {
				related[uint32(o)] = true
			}
			return related
		}
		for a := range up.Down {
			related[a] = true
		}
	}
	for grown := true; grown; {
		grown = false
		for o, p := range x.Objects.Parent {
			if related[uint32(o)] || p == model.SetID(model.NoIndex) {
				continue
			}
			if x.Sets.Reason[p] != model.ReasonInvalid || cellbind.AnyMember(x, p, func(m uint32) bool { return related[m] }) {
				related[uint32(o)] = true
				grown = true
			}
		}
	}
	return related
}
