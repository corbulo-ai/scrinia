package memgraph

import (
	"sync"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Writes behind a reference (memmember.go, "The member path of a backward follow"): a backward follow that goes from a
// reference to what the object it refers to holds — from a read object's cell at its reader's entry to the read's
// value (FamReadEntry), from an allocation's value to its own writes of the object (made, MemberInside) — names the
// writes of that object its allocating function makes, and those the follow's own chains walk. Any other code holding
// a reference to the object may write its members between, through an object of its own (a read object, a
// parameter's): no chain the follow walks holds such a write. So the step is taken only where the program writes no
// member the path names that way:
//   - an element (a member of a collection's elements, model.PartitionElem): every write of an element variable of
//     the key (the element type's) is an element write into objects its own function makes (an allocation, a local's
//     storage), which the allocation's own writes or the chains of its function name;
//   - a field: every write of a field variable is a field write naming the field into such objects;
//   - and no code writes memory the index does not decide: a callable without facts, a library row writing memory, a
//     store through a pointer, an op with no rule or not modelled, a copy or an append into elements (each a write the
//     member ops do not name).
//
// The summary is the program's, made once on the first question that needs it.

// refWrites is the program's member writes that are no write into an object the writing function makes.
type refWrites struct {
	unknown openWrites             // the writes of memory that are no member write the index decides (see above)
	elem    map[model.KeyHash]bool // element keys some write of which is not into the writer's own objects
	anyElem bool                   // some element key's
	field   map[string]bool        // field names some write of which is not into the writer's own objects
}

// openWrites are writes a question does not decide: how many, and the first of them in the program's order (a value
// node, or a callable without facts).
type openWrites struct {
	n     int
	first uint32
}

// add counts the write at node n.
func (w *openWrites) add(n uint32) {
	if w.n == 0 {
		w.first = n
	}
	w.n++
}

// refWriteState is the graph's summary and its once.
type refWriteState struct {
	once sync.Once
	w    *refWrites
}

// refWritten is the program's summary of the member writes behind a reference.
func (gr *Graph) refWritten() *refWrites {
	gr.refw.once.Do(func() { gr.refw.w = gr.refWritesOf() })
	return gr.refw.w
}

// refWritesOf makes the summary (see refWrites).
func (gr *Graph) refWritesOf() *refWrites {
	w := &refWrites{elem: map[model.KeyHash]bool{}, field: map[string]bool{}}
	for c, f := range gr.fns {
		if f == nil {
			continue
		}
		if f.absent {
			w.unknown.add(uint32(c))
			continue
		}
		for i, k := range f.b.Ops.Kind {
			switch {
			case k == model.OpStore, k == model.OpOpaqueCall, k == model.OpOpaqueStmt, libraryStores(f, uint32(i)), gr.noRule(f, uint32(i)):
				w.unknown.add(f.value(uint32(i)))
			}
		}
		x := f.x
		for _, mk := range f.keys {
			if mk.kind != model.MemDef || int(mk.ref) >= len(f.b.Ops.Kind) {
				continue
			}
			op := f.b.Ops.Kind[mk.ref]
			switch pk := x.Partitions.Kind[mk.part]; {
			case freshDefs[op]:
				// a definition of the function's own storage or a made object, or a call (its callees' writes are
				// their own ops'; an opaque call is unknown above)
			case pk == model.PartitionElem:
				if op != model.OpElemWrite || !ownWrite(f, mk.ref) {
					w.elem[x.Partitions.Key[mk.part]], w.anyElem = true, true
				}
			case pk == model.PartitionField:
				name, ok := gr.memberName(f.value(mk.ref))
				switch {
				case op != model.OpFieldWrite || !ok:
					w.unknown.add(f.value(mk.ref)) // a field variable written by no field write naming it
				case !ownWrite(f, mk.ref):
					w.field[name] = true
				}
			}
		}
	}
	return w
}

// libraryStores reports whether a library row of op i of f writes memory.
func libraryStores(f *fnInfo, i uint32) bool {
	lo, hi := cellbind.LibRows(f.x, i)
	for n := lo; n < hi; n++ {
		if f.x.Library.End[n] == model.EndMemory {
			return true
		}
	}
	return false
}

// ownWrite reports whether the write at op w of f writes only objects f makes: its write set is stored and closed and
// every member an allocation or a local's storage.
func ownWrite(f *fnInfo, w uint32) bool {
	ws, ok := cellbind.WriteSet(f.b, f.x, w)
	if !ok || f.x.Sets.Reason[ws] != model.ReasonInvalid {
		return false
	}
	ms := cellbind.Members(f.x, ws)
	for _, m := range ms {
		if k := f.x.Objects.Kind[m]; k != model.ObjAlloc && k != model.ObjStorage {
			return false
		}
	}
	return len(ms) > 0
}

// behindHolds reports whether the members path names, below a reference, are written only where the follow names the
// writes (see refWrites): head, when not the zero key, is the element key of path's first member (an element of a
// collection of that element type); any other element member is of no key known. The empty path (any member) and a
// member of no name hold nowhere.
func (gr *Graph) behindHolds(path string, head model.KeyHash) bool {
	w := gr.refWritten()
	if w.unknown.n > 0 || path == "" || path == pathUnknown {
		return false
	}
	first := true
	for p := path; p != ""; first = false {
		m, rest, ok := pathHead(p)
		if !ok {
			return false
		}
		switch {
		case m == elemMember && first && head != (model.KeyHash{}):
			if w.elem[head] {
				return false
			}
		case m == elemMember:
			if w.anyElem {
				return false
			}
		case m == "" || isKeyMember(m) || m == keysMember:
			return false
		default:
			if w.field[m] {
				return false
			}
		}
		p = rest
	}
	return true
}

// pointsAtPlain reports whether the value op of f is a pointer to a plain value.
func pointsAtPlain(f *fnInfo, op uint32) bool {
	t := &f.b.Types
	p := f.b.Ops.Type[op]
	if p == model.NoType || t.Kind[p] != model.TypePointer || t.Elem[p] == model.NoType {
		return false
	}
	e := t.Elem[p]
	for t.Kind[e] == model.TypeNamed && t.Elem[e] != model.NoType && t.Elem[e] != e {
		e = t.Elem[e]
	}
	return t.Kind[e] == model.TypeBasic && plainBasics[t.Basic[e]]
}

// insideHolds reports whether a backward fact on creation value n at member path p may step to
// the object n makes and name its own writes of it as all that is written there (behindHolds, the head the element
// key of n's own element writes into its objects).
func (r *run) insideHolds(n uint32, p string) bool {
	f, _, ok := r.gr.opOf(n)
	return ok && r.gr.behindHolds(p, r.gr.madeElemKey(f, n))
}

// detailBehind is the detail of insideBreak's break.
const detailBehind = "a member of an object other code may write through another reference to it: those writes are not followed"

// insideBreak records, for backward fact f on a creation value whose object it does not hold in place, at a known
// path into the object, the break of a step the follow does not take from the value to the object's writes: the one
// insideHolds refuses (memberHolds: what other code writes there is not followed). named (an end of the query names the
// value, origins' allocation) excuses only an aggregate held in place: naming the allocation does not give its member.
// It reports whether it broke (the fact's answer is named: no dead end).
func (r *run) insideBreak(f fact, named bool) bool {
	gr, n := r.gr, f.node
	if r.d.Direction != query.Backward || !r.madeRule(MemberInside, false) || gr.Kinds[n] != KindValue || gr.wholeValue(f.read) {
		return false
	}
	made := false
	gr.Fwd.Edges(n, FamMade, func(uint32) { made = true })
	if !made {
		return false
	}
	p := gr.memberPath(f.read)
	if gr.Flags[n]&FlagHeldInPlace != 0 {
		// held in place: the made step (the pathed one insideHolds gates, memberHolds) names its members, or an end
		// names the aggregate
		if named || !r.madeRule(MemberKeep, true) || r.insideHolds(n, p) {
			return false
		}
	} else if p == "" || p == pathUnknown || r.insideHolds(n, p) {
		return false
	}
	if r.subTabulation() {
		r.log.broke(f.id, model.ReasonNoPointsTo, "accessor_set")
		return true
	}
	r.brkKey("", ResBreak{At: n, Kind: "accessor_set", Reason: model.ReasonNoPointsTo, Detail: detailBehind, Far: n, NoneStored: true})
	return true
}

// madeRule reports whether the question has a made rule of member step m (MemberInside: to an object a value refers
// to), pathed when pathed is set (callee-values' aggregate rules: a made object held in place entered only for a
// fact at a known path, MemberKeep).
func (r *run) madeRule(m MemberStep, pathed bool) bool {
	for i := range r.d.Rules {
		if ru := &r.d.Rules[i]; (ru.Pathed || !pathed) && ru.Fam == FamMade && ru.Member == m {
			return true
		}
	}
	return false
}

// madeElemKey is the element key of the objects creation value v of f makes, as f's element writes into them name it
// (the zero key: none of them, or two keys).
func (gr *Graph) madeElemKey(f *fnInfo, v uint32) model.KeyHash {
	made := map[uint32]bool{}
	for k := range f.x.Objects.Kind {
		if f.value(uint32(f.x.Objects.Op[k])) == v {
			made[uint32(k)] = true
		}
	}
	var key model.KeyHash
	some := false
	for _, mk := range f.keys {
		if mk.kind != model.MemDef || f.x.Partitions.Kind[mk.part] != model.PartitionElem || f.b.Ops.Kind[mk.ref] != model.OpElemWrite {
			continue
		}
		ws, ok := cellbind.WriteSet(f.b, f.x, mk.ref)
		if !ok {
			continue
		}
		for _, m := range cellbind.Members(f.x, ws) {
			if !made[m] {
				continue
			}
			k := f.x.Partitions.Key[mk.part]
			if some && k != key {
				return model.KeyHash{}
			}
			key, some = k, true
		}
	}
	return key
}
