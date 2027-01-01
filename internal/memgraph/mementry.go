package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The entry decision (spec 8 §2.1a): what a question decides of a cell's state at its function's entry, when its
// follow reaches the entry (memcaller.go entryAt). Nothing of it is computed at load.

// notBuilt is the decision of a fact carrying no read at an entry: no read says which cell's state it is. covered is a
// caller's cell's at the entry of a whole variable that may hold it: its own variable's and the other-code chain
// state the cell there, so this chain ends with no answer of its own.
var (
	notBuilt = &callerEntry{reason: model.ReasonNotBuilt}
	covered  = &callerEntry{}
)

// readEntry decides, for read carried on f's other-code chain, its cells at f's entry together (Open with the first
// Open cell's reason; the entry inputs of every cell): a read of no closed cell is Open with its rows' reason, or
// NotBuilt.
func (r *run) readEntry(f *fnInfo, read uint32) *callerEntry {
	if d, ok := r.ce.raw[read]; ok {
		return d
	}
	gr, x := r.gr, f.x
	owner := gr.Owner[read]
	o := r.objFn(owner)
	d := &callerEntry{}
	some := false
	path := "" // the read's own cells' path for the value it reads (ownCellPath of a fact carrying none)
	if r.members && r.d.Direction == query.Backward {
		path = r.backPath(gr.enteredPath(read, ""))
	}
	for _, rc := range o.reads[read] {
		v := cellbind.VarOf(x, rc.part)
		if !slices.Contains(o.own[read], v) {
			continue
		}
		some = true
		c := cellKey{owner: owner, set: rc.set, v: v, read: read, path: path}
		id := gr.cellOf(c)
		one, ok := r.ce.at[id]
		if !ok {
			one = r.callerEntry(f, c)
			r.ce.at[id] = one
		}
		d.open(one.reason)
		if d.unruled.n == 0 {
			d.unruled = one.unruled
		}
		d.in = append(d.in, one.in...)
		d.params, d.made, d.library = d.params || one.params, d.made || one.made, d.library || one.library
	}
	if !some {
		d.open(model.ReasonNotBuilt)
		if gr.Kinds[read] == KindValue {
			op := read - f.off[0]
			for rd, u := range x.Reads.Op {
				if uint32(u) == op && x.Reads.Compl[rd] == model.CompletenessOpen {
					d.reason = x.Reads.Reason[rd]
				}
			}
		}
	}
	r.ce.raw[read] = d
	return d
}

// callerEntry decides cell c of f at f's entry by its objects' kinds (spec 8 §2.1a), each member decided:
//   - an object rooted at a package variable: the writes in any function that may set the cell (memglobal.go);
//   - a parameter's object: by the callers in turn (paramCallers: a call that binds nothing is Open, its reason);
//   - a call's result: by what its callees return (closed return sets of repository callees);
//     A field a read names, of what a library call makes: by its rule, where that states the field (madeByLibrary);
//   - an interior object: by its parent's members, the interior's member entered on the cell's path;
//   - a read object (what a read of a cell gives that f did not write): when the read's declarations' closed writer
//     sets do not state a read's own cell, by the read's value at the cell's path (readObjectEntry, FamReadEntry),
//     for a read's own cell and a caller's alike; Open where the members of the path may be written behind a
//     reference no follow walks (memrefwrites.go);
//   - an object f makes: for a read's own cell, the read holds what the creation gave the cell (made), proven only
//     for an object never exposed (ObjPrivate: every write of its cells is on its own variables' chains) whose
//     creation states a value, and whose read's own value names no object read from state of that base
//     (readsFromState: OutsideCode); an exposed object may be written by a route no stored chain names (NoPointsTo).
//     A read's own cell of a local's storage whose declaration writes it whole (a by-value parameter's, a
//     definition's) needs no decision: the declaration's write is on the storage variable's chain the read reaches.
//     For a caller's cell it is decided when it is private and its creation states a value, or a whole write of it
//     alone replaces its storage (a value local's definition): its own variables' chains hold every write of it;
//   - for a read's own cell, a package variable by the read's declarations (declsClosed: only a closed writer set
//     decides); for a caller's cell it is Open: the caller names the cell by no variable stating what it held;
//   - a captured variable read itself by its capture rows when nothing else writes it (captureEntry); any other cell of
//     a captured object by its makers' states where the closure runs (captureMakers, memcapture.go);
//   - any other kind is Open (no entry rule).
//
// A read's own cell of a cell passed to a library callback (KindLibPassed) is its own node's, never decided here; a
// library call's read of a field for its own use (roleField) is decided as the program's own reads of the field are.
//
// Besides, a read's own cell of a parameter's object at the member a payload row enters (payloadEntry) takes that
// row's data: what another program sent the function (made FamPayload edges, read in).
func (r *run) callerEntry(f *fnInfo, c cellKey) *callerEntry {
	gr, x := r.gr, f.x
	d := &callerEntry{}
	own := c.role == cellOwn
	if own {
		r.payloadEntry(f, c, d)
	}
	if own && gr.Kinds[c.read] == KindLibPassed {
		if _, field := gr.roleField(c.read); !field {
			d.open(model.ReasonNotBuilt)
			return d
		}
	}
	seen := map[uint32]bool{}
	// member decides member m of the objects the cell's objects are inside, the cell lying at path in m (the cell's
	// own path for one of its objects; an interior object's member entered before it for its parent's)
	var member func(m uint32, path string)
	member = func(m uint32, path string) {
		if seen[m] {
			return
		}
		seen[m] = true
		if r.gr.globalRooted(f, m) && r.globalMember(f, c, m, d) {
			return // a package variable's object: the writes in any function that may set the cell (memglobal.go)
		}
		switch x.Objects.Kind[m] {
		case model.ObjParam:
			d.params = true
			pc := c
			pc.path = path
			r.paramCallers(f, pc, uint32(x.Objects.Op[m]), d)
		case model.ObjResult:
			op := uint32(x.Objects.Op[m])
			if own && gr.siteValueRead(f, c.read, cellbind.ResultCall(f.b, model.OpIx(op))) {
				return // a call-site state's value: its payload rows are every source of the cell
			}
			if own && path == c.path {
				// with neither, no rule states what the callee leaves in the field
				if made := gr.madeByLibrary(f, op, c.read); made == model.EffectMadeUnset || made == model.EffectMadeOwn {
					d.made, d.library = d.made || made == model.EffectMadeUnset, d.library || made == model.EffectMadeOwn
					return
				}
			}
			d.open(gr.resultEntry(f, op))
		case model.ObjInterior:
			if p := x.Objects.Parent[m]; p != model.SetID(model.NoIndex) {
				up := ""
				if r.members {
					up = r.backPath(gr.enteredPath(f.value(uint32(x.Objects.Op[m])), path))
				}
				for _, pm := range cellbind.Members(x, p) {
					member(pm, up)
				}
			} else {
				d.open(model.ReasonNotBuilt)
			}
		case model.ObjAlloc, model.ObjStorage, model.ObjClosure:
			op := uint32(x.Objects.Op[m])
			stated := op < uint32(len(f.b.Ops.Kind)) && gr.madeEnd(f.value(op))
			private := x.Objects.Flags[m]&model.ObjPrivate != 0
			if own && op < uint32(len(f.b.Ops.Kind)) && f.b.Ops.Kind[op] == model.OpConstructObject {
				if open, made := gr.constructedByLibrary(f, op, c.read); made {
					// a library's constructor put there what the member holds: the read's own rows say from what (constructedMembers)
					if open {
						d.open(model.ReasonOutsideCode)
					}
					return
				}
			}
			switch {
			case own && private && c.v.Kind == model.PartitionChanElem && op < uint32(len(f.b.Ops.Kind)) && f.b.Ops.Kind[op] == model.OpChanMake:
				// a channel this function makes and never hands on holds no element when made: a receive takes what
				// a send on its own chain sent (a close's zero value is a write of its own), never a made element
			case own && gr.Kinds[c.read] == KindValue && declaredWhole(f, m, gr.Local(c.read)):
				// a local's storage its declaration writes whole (a by-value parameter's, a definition's): the write is
				// on the storage variable the read also reaches; no object is the storage before its declaration, so
				// no read sees its cells as they stood at the entry
			case own && !stated:
				d.open(model.ReasonNotBuilt)
			case own && !private:
				d.open(model.ReasonNoPointsTo)
			case own && gr.Kinds[c.read] == KindValue && readsFromState(x, c.read-f.off[0], c.set):
				d.open(model.ReasonOutsideCode)
			case own:
				d.made = true
			case (!private || !stated) && !wholeWritten(f, m):
				d.open(model.ReasonNotBuilt)
			}
		case model.ObjRead:
			why := model.ReasonNotBuilt // a caller names the cell by no variable stating what it held when read
			if own {
				if why = gr.declsClosed(c.read); why == model.ReasonInvalid {
					return // the read's declarations' closed writer sets state the cell
				}
			}
			head := model.KeyHash{}
			if path == c.path && c.v.Kind == model.PartitionElem {
				head = c.v.Key
			}
			if !r.readObjectEntry(f, m, path, head, d) {
				d.open(why) // what the entry's read gives, if any, is a candidate beside the reason
				if own {
					r.globalPointee(f, c, m, d)
				}
			}
		case model.ObjGlobal:
			if !own {
				d.open(model.ReasonNotBuilt)
				return
			}
			d.open(gr.declsClosed(c.read))
		case model.ObjCapture:
			op := uint32(x.Objects.Op[m])
			if own && path == "" && readsVariable(f, op) {
				d.open(gr.captureEntry(f.value(op))) // the variable itself: its definitions
				return
			}
			mc := c
			mc.path = path
			r.captureMakers(f, mc, op, d)
		case model.ObjFunction, model.ObjBound, model.ObjUnbound, model.ObjInvalid:
			d.open(model.ReasonNotBuilt) // a function, a method value, no object: no entry rule for the kind
		default:
			d.open(model.ReasonNotBuilt)
		}
	}
	objects := cellbind.Members(x, c.set)
	for _, m := range objects {
		member(m, c.path)
	}
	if len(objects) == 0 && !gr.loadsPlain(c.read) {
		d.open(model.ReasonNoPointsTo) // the base names no object: nothing says what the cell holds, never that it holds nothing
	}
	return d
}

// loadsPlain reports whether read is a library call that takes what its operands point at, each a pointer to a plain
// value (a text, a number: it has no members of its own). Such an operand naming no object is a constant, a text in the
// source: the call's row gives the constant itself, and nothing else stands behind it.
func (gr *Graph) loadsPlain(read uint32) bool {
	if gr.Kinds[read] != KindValue || gr.Op[read] != model.OpCall {
		return false
	}
	f, call := gr.fns[gr.Owner[read]], gr.Local(read)
	loads := libLoads(f.x, call)
	for _, ld := range loads {
		plain := false
		model.ValueOperands(f.b, int(call), func(v model.OpIx, slot uint32) {
			t := &f.b.Types
			if p := f.b.Ops.Type[v]; slot == f.x.Library.From[ld.row] && p != model.NoType && t.Kind[p] == model.TypePointer && t.Elem[p] != model.NoType {
				e := t.Elem[p]
				plain = t.Kind[e] == model.TypeBasic && plainBasics[t.Basic[e]]
			}
		})
		if !plain {
			return false
		}
	}
	return len(loads) > 0
}

// plainBasics are the basic types whose values are no object and hold none.
var plainBasics = map[model.BasicKind]bool{model.BasicBool: true, model.BasicInt: true, model.BasicUint: true,
	model.BasicFloat: true, model.BasicComplex: true, model.BasicString: true}

// readObjectEntry adds to d the made FamReadEntry edge from the read that gave read object m of f (its Op, the first
// read with its base object, key and memory nodes) to the entry, carrying the member fact of path: the cell's state
// at the entry is that of what the read's value refers to, which the follow takes from the read's value at path, the
// cell's place in m. false when that is not all: m names no op of f, or the members path names are written
// behind a reference where the follow names no write (behindHolds; head: the element key of path's first member). The
// empty path is the whole of what a pointer points at (`*q.Ptr`), taken where that is a plain value (pointsAtPlain): the
// follow goes on from the pointer at the member derefMember. There the step is taken where such writes cannot be ruled out
// too, and d.unruled counts them: what the pointee held when the function was called is one value it may hold. At a member
// it is not: a later step that forgets the member would follow the whole object, whose origins are not the member's.
func (r *run) readObjectEntry(f *fnInfo, m uint32, path string, head model.KeyHash, d *callerEntry) bool {
	op := uint32(f.x.Objects.Op[m])
	if !r.members || op >= uint32(len(f.b.Ops.Kind)) || path == "" && !pointsAtPlain(f, op) {
		return false
	}
	open := openWrites{}
	if path == "" {
		open, path = r.gr.refWritten().unknown, pathEnter(derefMember, "")
		if d.unruled.n == 0 {
			d.unruled = open
		}
	} else if !r.gr.behindHolds(path, head) {
		return false
	}
	v := f.value(op)
	a := &r.ce.in
	d.reads = append(d.reads, uint32(len(a.To)))
	a.To, a.Fam, a.Kind = append(a.To, v), append(a.Fam, FamReadEntry), append(a.Kind, model.EdgeKStatic)
	a.Compl, a.Reason, a.Flag = append(a.Compl, model.CompletenessExact), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
	a.Slot, a.Aux = append(a.Slot, v), append(a.Aux, r.gr.memberFact(path))
	return open.n == 0
}

// siteValueRead reports whether read value node rd of f reads the value member of the call-site state library call op
// c's rows state (an EndResult PassSiteState row's member, readMember) and receives the site's sources as payload rows
// (network_sitestate.go: the initial value and every write, an open row where the writers are not all known): the
// result object's cell there holds nothing else, so its state at f's entry is decided by those rows.
func (gr *Graph) siteValueRead(f *fnInfo, rd, c uint32) bool {
	if gr.Kinds[rd] != KindValue || gr.Owner[rd] != gr.callableOf(f) || !gr.hasIn(rd, FamPayload) {
		return false
	}
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, c)
	for n := lo; n < hi; n++ {
		if l.End[n] == model.EndResult && l.Pass[n] == model.PassSiteState {
			if k := siteKey(l, n); k != (model.KeyHash{}) && gr.readMember(f, rd, k) {
				return true
			}
		}
	}
	return false
}

// endNode is where end rule er names fact f's end, and false where it does not hold for f: the fact's node, or, for an
// EntryMade or EntryLibrary end, the read whose cell's entry decision is that it holds what its made object held when made.
func (r *run) endNode(f fact, er *EndRule) (uint32, bool) {
	if !er.EntryMade && !er.EntryLibrary {
		return f.node, true
	}
	if at := r.gr.libraryMadeAt(f.read, f.node); at != model.EffectRoleInvalid {
		return r.gr.readOf(f.read), er.EntryMade && at == model.EffectMadeUnset || er.EntryLibrary && at == model.EffectMadeOwn
	}
	if d, _ := r.entryAt(f.node, f.read); d != nil && (er.EntryMade && d.made || er.EntryLibrary && d.library) {
		return r.gr.readOf(f.read), true
	}
	return 0, false
}

// payloadEntry adds to d, for read c's own cell at f's entry, the made FamPayload edge from each payload row's data
// into f whose receiving value's object the cell's objects hold — the parameter's, or the receiving call's result —
// and whose member the cell is (readMember): the data another program sends arrives there (payload_held.go).
func (r *run) payloadEntry(f *fnInfo, c cellKey, d *callerEntry) {
	gr, x := r.gr, f.x
	in := gr.payload.into[c.owner]
	if len(in) == 0 {
		return
	}
	var params []uint32    // the OpParam ops whose objects the cell's set holds
	var calls []model.OpIx // the calls whose results the cell's set holds
	for _, m := range cellbind.Members(x, c.set) {
		switch x.Objects.Kind[m] {
		case model.ObjParam:
			params = append(params, uint32(x.Objects.Op[m]))
		case model.ObjResult:
			calls = append(calls, model.OpIx(gr.resultOf(f, uint32(x.Objects.Op[m]))))
		case model.ObjInvalid, model.ObjAlloc, model.ObjBound, model.ObjCapture, model.ObjClosure, model.ObjFunction,
			model.ObjGlobal, model.ObjInterior, model.ObjRead, model.ObjStorage, model.ObjUnbound:
			// no value another program delivers: a payload row names a parameter or a receiving call's result
		}
	}
	for _, p := range in {
		held := p.call == noOp && slices.Contains(params, p.param) || p.call != noOp && slices.Contains(calls, p.call)
		if !held || !gr.readMember(f, c.read, p.member) {
			continue
		}
		a := &r.ce.in
		d.payload = append(d.payload, uint32(len(a.To)))
		a.To, a.Fam, a.Kind = append(a.To, p.from), append(a.Fam, FamPayload), append(a.Kind, model.EdgeKStatic)
		a.Compl, a.Reason, a.Flag = append(a.Compl, model.CompletenessClosedSet), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
		a.Slot, a.Aux = append(a.Slot, p.from), append(a.Aux, 0)
	}
}

// readMember reports whether read node n of f reads member key k of its objects: a field read of the field it
// names (fieldKey of its name), a tuple's element at a constant index (memberKey), a load of a declared cell by a library row (its KindLibPassed node's LibFieldFrom
// row, or a load row of the call or its Extract, libLoads) naming k as its Field.
func (gr *Graph) readMember(f *fnInfo, n uint32, k model.KeyHash) bool {
	l := &f.x.Library
	if gr.Kinds[n] == KindLibPassed {
		p := f.passed[n-f.off[8]]
		if name, ok := gr.roleField(n); ok {
			return fieldKey(name) == k
		}
		return p.row >= 0 && l.Field[p.row] == k // (a member's part names its member in Member, never in Field: no member read)
	}
	if acc, name := gr.accessOf(n); acc == accessMember {
		return fieldKey(name) == k
	}
	g, op, ok := gr.opOf(n)
	if !ok {
		return false
	}
	if g.b.Ops.Kind[op] == model.OpElemRead {
		mk, ok := memberKey(g, op) // a tuple's element at a constant index: its member of that name
		return ok && mk == k
	}
	if o := &g.b.Ops; o.Kind[op] == model.OpExtract && int(o.A[op]) < len(o.Kind) {
		op = uint32(o.A[op])
	}
	for _, ld := range libLoads(f.x, op) {
		if l.Field[ld.row] == k {
			return true
		}
	}
	return false
}
