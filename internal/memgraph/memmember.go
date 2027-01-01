package memgraph

import (
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The member path of a forward follow: a value written into one member of an object is read back only through that
// member, or through a read of the whole object; a read of another member of the same object reads another cell.
// A forward fact carries, besides its node, where in the value it is on the followed value sits: the value itself
// (the empty path), under a path of members (outermost first), or at a place not known (pathUnknown).
//
//   - A path is entered where the value itself or a value of a known path is written into a member: a field write
//     stores it under its field (a rule of member "enter", from the write to the object its base names: the field,
//     then the stored value's path). A whole write (a local's definition or assignment, a store through a pointer, a
//     package variable's write, a parameter's spill, a member copy) keeps the stored value's path.
//   - A read of a member X of a value whose path starts with X takes the rest of the path; a read of another member
//     takes nothing (the follow stops there). A read of the whole value keeps the path.
//   - The elements of a value are one member (elemMember, pathAccessOf): an element write enters it, an element read
//     or a range's element takes it. A value held among the elements of an allocation is reached again through every
//     reference to it: from the object to its allocation's value the path is kept (a MemberInside step, only for a
//     path whose head is the elements; a value held in a field is reached through the field's declaration instead),
//     so a function value stored into a slice is followed into whatever holds the slice, by value or through a
//     pointer, and read back where its elements are read.
//   - Every other step, a read whose member identity is not stored (a reinterpretation, a read no field op names)
//     a member entered twice on one path (a recursive position), and a member of a struct type that already has a
//     member on the path (pathOwns: each member of a path carries its owning type) forget a path: the place is not
//     known.
//     A fact at a place not known takes every read, enters no member and names every end, as every fact did before
//     paths were followed; the value itself stays the value itself.
//
// Through memory (writtenOnto, cellRead) a written cell's path is its objects' for a whole write's cell, read only
// where the read's objects are the cell's own (cellbind.Index.Relate binds them only BindSame: a read of an object
// inside or around them names its member from another object). A field write's cell on the field's own variable
// (PartitionField) is that member's value: the variable names the member, its path is the stored value's, and a read
// of the variable is a read of that member. A field write's cells on the variables the struct type's fields share
// (FieldStore, Deref, PartWrite) hold the member, then the stored value's path. A written cell holding the value itself
// is at a place not known (writtenPath): a value read back from memory enters no member.
//
// A fact at a place not known, or at a proper prefix of a path, follows all a fact of the longer path would, at the
// same node, lane and entry: in a forward follow the longer path's fact is followed as that one (subsumed, entrySubsumed).
// A backward one follows every fact with its own path (ownPaths).
//
// The member path of a backward follow (origins): a fact on a value node carries where in that value the asked
// value lies: the empty path when it may be any of it, else a path of members. A copy of an aggregate is a whole
// write of the aggregate's value, so a field read of the copy is followed to the member of the value copied, never
// to every member's write:
//
//   - A cell read steps onto its memory chain (a rule of member "enter") with its cell carrying the path in the
//     read's objects: a read of member X of a value at path p reads X then p of its base's objects; a whole read p.
//     Every other operand step of "enter" is the same: a member read's base holds the value at the member, a whole
//     value's operand (a use, a conversion that keeps the value) at the same path; any other op forgets it.
//   - At a write on the chain (member "written", from the write's memory node to its stored value): a write of the
//     path's head through exactly the read's objects stores the rest, a write of another member is passed over as a
//     write to another object is (passed), a whole write stores the path. A write through objects inside or around
//     the read's leaves the path: what it stores is followed whole. A caller's cell is tested so as a read's own is.
//   - From an aggregate's own value to the writes of its members (made, held in, then "read" onto each write of the
//     object): a write of another member than the head is not taken. A query that never treats an aggregate it asks
//     about as its members (callee-values) takes these steps only for a fact at a known path (Rule.Pathed).
//   - Into a caller (memcaller.go bindSets) a cell keeps its path: the caller's objects the call binds hold the
//     followed value where the callee's did, so a caller's cell's writes are narrowed as a read's own cell's are
//     (backWritten). Up from an interior object to its parent's (mementry.go callerEntry) the interior's member is
//     entered on the path. Into a callee a cell of the same objects keeps its path, and a cell of what the member
//     points at the rest of it (memcall.go boundCells, resultCells); a write of a part of them is taken
//     at the member the path names, one of another member passed over.
//   - A read object's cell at its reader's entry (what a read of a member of a parameter's object gave: the array
//     a slice read through f.Hooks refers to) goes on from the read's value at the cell's path (FamReadEntry), and
//     an allocation's value at a path into its elements to its own writes of the object (made, member "inside").
//     Both name only the writes the follow reaches of what the reference refers to: each is taken only where the
//     program writes no member of the path through another reference (memrefwrites.go), else the entry stays Open
//     and the allocation breaks.
//
// In a backward follow a place not known is the empty path: a value that may hold the asked value anywhere is
// followed whole, and a member read of it holds it in that member alone.
//
// A member is named by its field symbol's name: one object holds one member of a name (a C union's members are
// translated as its one storage), and the name is the same whichever type the code reaching it states (a generic
// instantiation, a structural type). A path is held by the fact's read: a written cell's (cellKey.path), or on a
// value node a member fact's (cellMember), the cell table interning each path once.

// MemberStep is how a rule's step carries a forward fact's member path.
type MemberStep uint8

// Member steps.
const (
	MemberNone  MemberStep = iota // the step forgets the path
	MemberKeep                    // the value passes whole (def-use, merge, argument and result, held in, made): the path is kept
	MemberRead                    // the step reads the value (a part read of it, a read of the memory holding it): the path's head is tested
	MemberEnter                   // the step goes from a write to the object its base names: the written member is entered
	// MemberEdge: the step's edge names the member it enters (a payload row: the data → the receiving value, at the
	// member of it the data is; payload_held.go)
	MemberEdge
	// MemberInside is taken only by a fact whose path names a member: from an object to a reference to it (its
	// allocation's value), the followed value inside the object at that path is inside what the reference points at,
	// so the path is kept; the object itself, or a place not known in it, is no part of what the reference holds.
	// Backward, from an allocation's value at a known path to the object it makes, where insideHolds
	// proves no other code writes the path's members behind a reference (memrefwrites.go)
	MemberInside
	// MemberWritten (backward): the step from a write's memory node to the value the write stores, for a fact on the
	// chain of a cell read that carries the member path its value is at in the cell's objects (memmember.go, "The
	// member path of a backward follow"): a write of the path's head stores the rest, a whole write the path
	MemberWritten
	// MemberWhole is taken only by a fact on the followed value itself (or at a place not known): the operand states
	// the value as a whole and is held under no member of it (the length a collection is made with)
	MemberWhole
)

// memberStepOf is the member step a rule's "member" names.
func memberStepOf(name string) (MemberStep, error) {
	switch name {
	case "":
		return MemberNone, nil
	case "keep":
		return MemberKeep, nil
	case "read":
		return MemberRead, nil
	case "enter":
		return MemberEnter, nil
	case "edge":
		return MemberEdge, nil
	case "inside":
		return MemberInside, nil
	case "written":
		return MemberWritten, nil
	case "whole":
		return MemberWhole, nil
	}
	return 0, fmt.Errorf("member %q is not keep, read, enter, edge, inside, written or whole", name)
}

// A member a payload row enters is named by its key (catalog.Key of "field:" and the member's name: a field's name, or
// a declared cell's), as the stored row states it: keyMember writes it on a path, NUL-led so no field name is one. A
// read of a field names the member keyMember(fieldKey(name)) too; a library row loading a declared cell names its
// row's Field (keyHolds).

// edgeMember is the member rule ru's edge k of a enters: a payload row's (its Aux, an index into the held members),
// for a MemberEdge rule; "" for any other, and for a row entering no member (AuxWhole: an Aux past the members).
func (r *run) edgeMember(ru *Rule, a *Adj, k uint32) string {
	if ru.Fam == FamLibCell && a.Aux[k]&auxColumn != 0 {
		return columnMember(a.Aux[k]&auxColumn - 1)
	}
	if ru.Member != MemberEdge || ru.Fam != FamPayload || int(a.Aux[k]) >= len(r.gr.payload.members) {
		return ""
	}
	return keyMember(r.gr.payload.members[a.Aux[k]])
}

// keyMember is the path member of member key k.
func keyMember(k model.KeyHash) string { return "\x00" + string(k[:]) }

// fieldKey is the member key of the field named name (catalog.Key, as a rule names a field path or a cell).
func fieldKey(name string) model.KeyHash { return catalog.Key("field:" + name) }

// keyHolds reports whether path member head, of a payload row (keyMember), is member key k.
func keyHolds(head string, k model.KeyHash) bool {
	return len(head) == 1+len(k) && head[0] == 0 && head[1:] == string(k[:])
}

// isKeyMember reports whether path member head is one a payload row names by its key.
func isKeyMember(head string) bool { return head != "" && head[0] == 0 }

// elemMember is the one member every element of a value is: an element read, write or address, and a range's
// element, whatever the index or key (a path cannot tell one element from another). No field is named so: a name
// with a NUL byte is no identifier of any language, and a payload row's member (keyMember) is a NUL then a key hash.
const elemMember = "\x00elements"

// memberAccess is what a field op, read or write, does to a value's members.
type memberAccess uint8

const (
	accessOther  memberAccess = iota // an access whose member identity is not stored: the path is forgotten
	accessWhole                      // the whole value is read or written
	accessMember                     // one member, named
)

// accessOf is what the op of value node n accesses: one named member (a field read, write or address naming a field
// symbol with a name), the whole value (a local's use, definition or assignment, a load or store through a pointer, a
// package variable's read or write, a parameter's spill, a closure's capture of a value (the capture link carries
// the member path as a copy does), a member copy: copyExcludes names the members it leaves out; a conversion that keeps the value, into an interface, to another type of its representation or of the type
// alone, and a type assertion), or something else (a reinterpretation of the bits among them).
//
// A library call's read of a real field of a library type (EndRead: roleField) reads that member.
func (gr *Graph) accessOf(n uint32) (acc memberAccess, member string) {
	if gr.Kinds[n] == KindLibPassed {
		if name, ok := gr.roleField(n); ok {
			return accessMember, name
		}
		return accessOther, ""
	}
	f, i, ok := gr.opOf(n)
	if !ok {
		return accessOther, ""
	}
	switch f.b.Ops.Kind[i] {
	case model.OpFieldRead, model.OpFieldWrite, model.OpAddrField:
		if name, ok := gr.memberName(n); ok && name != "" {
			return accessMember, name
		}
	case model.OpUse, model.OpDefine, model.OpAssign, model.OpLoad, model.OpStore, model.OpGlobalRead, model.OpGlobalWrite, model.OpParam,
		model.OpCopyMembers, model.OpTypeAssert, model.OpCaptureIn:
		return accessWhole, ""
	case model.OpConvert:
		switch model.ConvertKind(f.b.Ops.Sub[i]) {
		case model.ConvertValue, model.ConvertToInterface, model.ConvertTypeOnly:
			return accessWhole, "" // the same value: boxed into an interface, or of another type of its representation
		case model.ConvertReinterpret, model.ConvertCoerce, model.ConvertBytesToString, model.ConvertIntToString,
			model.ConvertRunesToString, model.ConvertSliceToArray, model.ConvertSliceToArrayPointer,
			model.ConvertStringToBytes, model.ConvertStringToRunes:
			// a reinterpretation of the bits, a coercion, or a new value of another shape: no member path survives
		}
	case model.OpAddrElem, model.OpAddrGlobal, model.OpAddrLocal, model.OpAppend, model.OpAwait, model.OpCall,
		model.OpCatch, model.OpChanClose, model.OpChanMake, model.OpChanRecv, model.OpChanSend,
		model.OpCleanup, model.OpClosure, model.OpConstructCollection, model.OpConstructObject, model.OpCopyElems,
		model.OpElemRead, model.OpElemWrite, model.OpExtract, model.OpFuncRef, model.OpInvalidate, model.OpIterDerived,
		model.OpIterElem, model.OpIterKey, model.OpIterNext, model.OpLiteral, model.OpMerge, model.OpOpaqueCall,
		model.OpOpaqueStmt, model.OpOpaqueValue, model.OpOperator, model.OpRecover, model.OpSlice, model.OpYield, model.OpZero:
		// no access of a member or of the whole value through this op
	}
	return accessOther, ""
}

// pathAccessOf is accessOf for a member path: besides a field op's member, the elements of a value are one member
// (elemMember): an element read, write or address, a range's element, and a channel's: a send stores into its
// elements and a receive loads from them (the channel's element cell is an ordinary part, PartitionChanElem). A
// field's declaration readers (endmembers.go) read accessOf alone: the elements name no field declaration.
func (gr *Graph) pathAccessOf(n uint32) (acc memberAccess, member string) {
	if f, i, ok := gr.opOf(n); ok {
		switch k := f.b.Ops.Kind[i]; {
		case k == model.OpElemRead || k == model.OpElemWrite || k == model.OpAddrElem || k == model.OpIterElem ||
			k == model.OpChanSend || k == model.OpChanRecv:
			return accessMember, elemMember
		case k == model.OpIterKey:
			return accessMember, keysMember // a map's iteration binds its keys, never what its elements hold
		case k == model.OpIterNext && builtinIteration[model.IterSource(f.b.Ops.Sub[i])]:
			// a step of iterating a built-in collection reads it whole: its element or key op takes the member
			return accessWhole, ""
		}
	}
	return gr.accessOf(n)
}

// builtinIteration are the iteration sources whose step runs no code of the program: a slice's, an array's and a
// map's (an iteration by a protocol runs the iterated value's own code, which may give any member back).
var builtinIteration = map[model.IterSource]bool{model.IterSlice: true, model.IterArray: true, model.IterArrayPointer: true, model.IterMap: true}

// keysMember is the member a map's keys are: a key a store writes reaches its keys' memory (a value at no known place:
// writtenPath), never the elements' member, so a value held among a map's elements is no key an iteration of it binds.
const keysMember = "\x00keys"

// copyExcludes reports whether value node n is a member copy (OpCopyMembers) leaving out the member named name.
func (gr *Graph) copyExcludes(n uint32, name string) bool {
	f, i, ok := gr.opOf(n)
	if !ok || f.b.Ops.Kind[i] != model.OpCopyMembers {
		return false
	}
	v, _ := f.b.AsCopyMembers(model.OpIx(i))
	for _, s := range v.Except() {
		if s != model.NoSym && uint32(s) < uint32(len(f.b.Syms.Name)) && f.b.Syms.Name[s] != model.NoStr && f.b.Strings.At(f.b.Syms.Name[s]) == name {
			return true
		}
	}
	return false
}

// pathUnknown is the path of a place not known: one member of no name (a field op naming no name is no member,
// accessOf).
var pathUnknown = pathEnter("", "")

// forget is the path a step that does not carry path p leaves: the value itself stays itself, any other place is
// not known.
func forget(p string) string {
	if p == "" {
		return ""
	}
	return pathUnknown
}

// pathEnter is path with member prepended, a member of no struct type known (an element, a map's keys, a payload
// row's member, a member a declaration chain names).
func pathEnter(member, path string) string { return pathEnterOwned(member, "", path) }

// pathEnterOwned is path with member prepended, a member of the struct type owner ("" when none is known). Each
// member of a path is written with its owner: the member's name, then the owner's key, each after its length.
func pathEnterOwned(member, owner, path string) string {
	b := binary.AppendUvarint(nil, uint64(len(member)))
	b = append(b, member...)
	b = binary.AppendUvarint(b, uint64(len(owner)))
	return string(b) + owner + path
}

// pathHead is path's first member and the rest (false: path is empty or not one).
func pathHead(path string) (head, rest string, ok bool) {
	head, _, rest, ok = pathHeadOwned(path)
	return head, rest, ok
}

// pathHeadOwned is path's first member, the struct type it is a member of ("" when not known), and the rest (false:
// path is empty or not one).
func pathHeadOwned(path string) (head, owner, rest string, ok bool) {
	n, w := binary.Uvarint([]byte(path))
	if w <= 0 || uint64(len(path)-w) < n {
		return "", "", "", false
	}
	head, path = path[w:w+int(n)], path[w+int(n):]
	n, w = binary.Uvarint([]byte(path))
	if w <= 0 || uint64(len(path)-w) < n {
		return "", "", "", false
	}
	return head, path[w : w+int(n)], path[w+int(n):], true
}

// pathOwns reports whether path p holds a member of the struct type owner (never for no owner known).
//
// A member path that would enter a member of a struct type already on it is at a place not known (enteredPath,
// writtenPath; abovePath finds no path): the rule reads the fact's own path alone, so it holds whatever else a
// tabulation holds (order-independent), and a path holds at most one member of each struct type. Without it a value
// reached through the fields of one struct type over a recursion (a struct of closers whose Close closes each field
// through io.Closer, which dispatches to the struct's own Close) carried every ordering of those fields as a path of
// its own: a factorial count of facts once tabulations stopped subsuming (TestBelowCalleeQueryGrowsWithClosers, and
// the growth matrix's closers shapes, internal/shape/shapes.go).
func pathOwns(p, owner string) bool {
	if owner == "" {
		return false
	}
	for p != "" {
		_, o, rest, ok := pathHeadOwned(p)
		if !ok {
			return false
		}
		if o == owner {
			return true
		}
		p = rest
	}
	return false
}

// memberOwner is the key of the struct type whose field op n names ("" when the op names no field, or its field's
// owning type is not stored): the field symbol's package and owning type.
func (gr *Graph) memberOwner(n uint32) string {
	f, i, ok := gr.opOf(n)
	if !ok || !fieldOps[f.b.Ops.Kind[i]] {
		return ""
	}
	s := uint32(f.b.Ops.B[i])
	sy := &f.b.Syms
	if s >= uint32(len(sy.Recv)) || sy.Recv[s] == model.NoStr {
		return ""
	}
	pkg := ""
	if sy.Pkg[s] != model.NoStr {
		pkg = f.b.Strings.At(sy.Pkg[s])
	}
	return pkg + "." + f.b.Strings.At(sy.Recv[s])
}

// pathValid reports whether p is a non-empty member path: members each written as pathEnter writes them, or the
// place not known.
func pathValid(p string) bool {
	if p == "" {
		return false
	}
	for p != "" {
		_, rest, ok := pathHead(p)
		if !ok {
			return false
		}
		p = rest
	}
	return true
}

// elementPath is where an element of a value holds what the value holds at path p: not known unless p is in its elements.
func elementPath(p string) string {
	if h, rest, ok := pathHead(p); ok && h == elemMember {
		return rest
	}
	return forget(p)
}

// appendedPath is where operand m of append n holds what the append's slice holds at path p: the slice appended to and
// a spread one at p, an element below its elements. ok false for another op, or an operand that is both.
func (gr *Graph) appendedPath(n, m uint32, p string) (string, bool) {
	f, i, ok := gr.opOf(n)
	if !ok || f.b.Ops.Kind[i] != model.OpAppend {
		return "", false
	}
	v, _ := f.b.AsAppend(model.OpIx(i))
	spread := f.b.Ops.Flags[i]&model.OpSpread != 0
	elem := slices.ContainsFunc(v.Elems(), func(e model.ValIx) bool { return f.value(uint32(e)) == m })
	if elem && !spread && f.value(uint32(v.Slice())) != m {
		return elementPath(p), true
	}
	return p, !elem || spread && len(v.Elems()) == 1
}

// inElements reports whether path p's first member is the elements (elemMember).
func inElements(p string) bool {
	h, _, ok := pathHead(p)
	return ok && h == elemMember
}

// pathNames reports whether path p names member.
func pathNames(p, member string) bool {
	for p != "" {
		h, rest, ok := pathHead(p)
		if !ok {
			return false
		}
		if h == member {
			return true
		}
		p = rest
	}
	return false
}

// memberPath is the member path fact read id carries: a written cell's, a member fact's or (backward) a cell read's
// own cell's or a caller's cell's ("" for any other).
func (gr *Graph) memberPath(id uint32) string {
	if c, ok := gr.cellAt(id); ok && (c.role == cellWritten || c.role == cellMember || c.role == cellOwn || c.role == cellCaller || c.role == cellEntered) {
		return c.path
	}
	return ""
}

// backPath is p as a backward follow carries it: a place not known is the empty path (the value followed whole).
func (r *run) backPath(p string) string {
	if r.d.Direction == query.Backward && p == pathUnknown {
		return ""
	}
	return p
}

// ownCellPath is the path the cells a cell read at value node n reads carry when the fact f at n steps onto its
// memory chain by rule ru (backward, member "enter"): the read's access entered on f's path. "" for any other step.
func (r *run) ownCellPath(ru *Rule, f fact, n uint32) string {
	if !r.members || r.d.Direction != query.Backward || ru.Member != MemberEnter {
		return ""
	}
	return r.backPath(r.gr.enteredPath(n, r.gr.memberPath(f.read)))
}

// backWritten is what the write at memory node n stores of a backward fact's cell (a read's own, or a caller's: the
// path carried into the caller, memcaller.go bindSets): take false when the write is of another member of the cell's
// objects than its path's head (passed over), else the path the stored value holds the followed value at ("" for
// every write the path does not narrow: no path carried, a write through objects other than exactly the cell's, a
// node that is no write of the cell's function).
func (r *run) backWritten(read, n uint32) (take bool, rest string) {
	gr := r.gr
	c, ok := gr.cellAt(read)
	if ok && c.role == cellMember && gr.Kinds[n] == KindMemory {
		return true, r.backPath(gr.elementWritten(c.path, n)) // a store into a declaration's elements (FamElemsWrite)
	}
	if !ok || c.role != cellOwn && c.role != cellCaller && (c.role != cellEntered || c.path == "") || gr.Kinds[n] != KindMemory ||
		gr.Owner[n] != c.owner || !gr.Fn(c.owner) ||
		gr.fns[c.owner].absent {
		return true, ""
	}
	f := gr.fns[c.owner]
	if c.path == "" { // no member read off the cell: narrowed only where the cell is itself a member, by its address (*r)
		o, one := singleObject(f.x, c.set)
		if !one {
			return true, ""
		}
		if _, _, field := gr.fieldObject(f, o); !field {
			return true, ""
		}
	}
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef {
		return true, ""
	}
	ws, ok := cellbind.WriteSet(f.b, f.x, mk.ref)
	if !ok {
		return true, ""
	}
	if gr.memberReplacedAfter(f, c, mk, ws) {
		return false, "" // the read's member was written again since this whole write: what it stores there is gone
	}
	if take, rest, ok := gr.storedMember(f, c, mk.ref); ok {
		return take, r.backPath(rest)
	}
	path, bound, ok := r.pathWithin(f, ws, c)
	if !ok {
		// by the objects' own places: a part write's variable is related to the cell's in no way (cellbind.Relate)
		if path, ok = gr.belowPath(f, ws, c); ok && path == pathApart {
			return false, "" // a write inside another member of the cell's objects than the path goes on to
		}
	}
	if !ok && !bound {
		// the array an append writes may name the cell's object by no stored row; where the cell can only be held by
		// its object itself, that array's elements are another member of it than the path's
		if f.b.Ops.Kind[mk.ref] == model.OpAppend && !inElements(c.path) && onlyItself(f.x, c) {
			return false, ""
		}
		take, rest = gr.unrelatedWrite(c.path, f.x.Partitions.Kind[mk.part], f.value(mk.ref))
		return take, r.backPath(rest)
	}
	if !ok {
		return true, ""
	}
	if f.b.Ops.Kind[mk.ref] == model.OpAppend {
		if f.x.Partitions.Kind[mk.part] == model.PartitionElem {
			path = elementPath(path) // the values stored are the elements; else the slice holding them
		}
		return true, r.backPath(path)
	}
	take, rest = gr.readPath(f.value(mk.ref), path)
	return take, r.backPath(rest)
}

// elementWritten is where the value the store at memory node n puts into a declaration's elements holds what lies at
// path off the collection ("" not known).
func (gr *Graph) elementWritten(path string, n uint32) string {
	if !gr.Fn(gr.Owner[n]) || gr.fns[gr.Owner[n]].absent {
		return ""
	}
	f := gr.fns[gr.Owner[n]]
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef {
		return ""
	}
	_, rest := gr.unrelatedWrite(path, f.x.Partitions.Kind[mk.part], f.value(mk.ref))
	return rest
}

// unrelatedWrite is what writer w, on the chain of a cell of partition kind whose value lies at path, stores of it
// where no stored row relates w's object to the cell's: it may be any object on the path. A struct type is on a path
// once (pathOwns), so a write of a field of a type on it is at that type's place: of the path's own field the rest is
// stored, of another field none of it (take false). A write of a field of a type that shares no memory with any type on
// the path (typesApart) is of another object, and stores none of it either. A write of an element is at the path's elements
// where they are on it once. Every other write is at a place not known ("").
func (gr *Graph) unrelatedWrite(path string, kind model.PartitionKind, w uint32) (take bool, rest string) {
	acc, name := gr.pathAccessOf(w)
	element := acc == accessMember && name == elemMember || acc == accessWhole && (kind == model.PartitionElem || kind == model.PartitionMapVal)
	of := gr.memberOwner(w)
	if !element && (acc != accessMember || of == "") {
		return true, ""
	}
	elements, apart := 0, !element && path != ""
	for p := path; p != ""; {
		head, owner, below, ok := pathHeadOwned(p)
		switch {
		case !ok || p == pathUnknown:
			return true, ""
		case element && head == elemMember:
			elements++
			rest = below
		case !element && owner == of && !isKeyMember(head):
			return head == name, below
		}
		apart = apart && gr.typesApart(w, owner, of)
		p = below
	}
	if apart {
		return false, ""
	}
	if elements != 1 {
		return true, ""
	}
	return true, rest
}

// pathWithin is where an object of set ws holds the value cell c of f follows: at the cell's path where it is the
// cell's object, below the members from it down to them where it holds them (`rows[i].Item.State`). ok false when that
// is no one path: keys that name no member, members that differ between the ways, a part of the cell, or a binding the
// stored rows leave undecided. bound false when the set and the cell are related in no way.
func (r *run) pathWithin(f *fnInfo, ws model.SetID, c cellKey) (path string, bound, ok bool) {
	bs, open := r.objFn(c.owner).ix.Relate(ws, cellbind.Cell{Var: c.v, Set: c.set})
	if open || len(bs) == 0 {
		return "", open, false
	}
	for i, b := range bs {
		var p string
		switch b.Kind {
		case cellbind.BindSame:
			p = c.path
		case cellbind.BindAbove:
			keys, one := b.Above.Steps()
			if !one {
				return "", true, false
			}
			var named bool
			if p, named = r.gr.abovePath(f, c.set, keys, c.path); !named {
				return "", true, false
			}
		default:
			return "", true, false
		}
		if i > 0 && p != path {
			return "", true, false
		}
		path = p
	}
	return path, true, true
}

// onlyItself reports whether what holds cell c is its objects themselves: each is made on its own, inside no other
// object, and the cell has none below it.
func onlyItself(x *model.AcrossFacts, c cellKey) bool {
	for _, m := range cellbind.Members(x, c.set) {
		if x.Objects.Kind[m] != model.ObjAlloc || x.Objects.Parent[m] != model.SetID(model.NoIndex) {
			return false
		}
	}
	return c.v.Flavor == model.FlavorCell
}

// pathApart is belowPath's answer for objects under a member the path does not go through.
const pathApart = "\x00apart"

// belowPath is where the objects of set ws, each held in place inside the objects of cell c of f (`r.Pull` of r), hold
// the value c follows: the cell's path past the members from the cell's objects down to them, pathApart when it goes
// through another member. ok false when they name no one place: an object not inside the cell's by one parent each, a
// key that names no member, or objects that differ.
func (gr *Graph) belowPath(f *fnInfo, ws model.SetID, c cellKey) (string, bool) {
	x, within := f.x, cellbind.Members(f.x, c.set)
	found := ""
	for i, o := range cellbind.Members(x, ws) {
		var down []string
		for cur := o; !slices.Contains(within, cur); {
			if x.Objects.Kind[cur] != model.ObjInterior {
				return "", false
			}
			acc, name := gr.pathAccessOf(f.value(uint32(x.Objects.Op[cur])))
			up := x.Objects.Parent[cur]
			if acc != accessMember || isKeyMember(name) && name != elemMember || up == model.SetID(model.NoIndex) || x.Sets.Reason[up] != model.ReasonInvalid {
				return "", false
			}
			ps := cellbind.Members(x, up)
			if len(ps) != 1 {
				return "", false
			}
			down, cur = append(down, name), ps[0]
		}
		if len(down) == 0 {
			return "", false
		}
		p := c.path
		for j := len(down) - 1; j >= 0 && p != pathApart; j-- {
			head, rest, ok := pathHead(p)
			if !ok || isKeyMember(head) && head != elemMember {
				return "", false
			}
			if p = rest; head != down[j] {
				p = pathApart
			}
		}
		if p == "" || i > 0 && p != found {
			return "", false
		}
		found = p
	}
	return found, found != ""
}

// rearranged is where operand value m of the library call at memory node n holds what cell read follows, when the call
// only moves the elements of m among themselves (a sort: its rule copies what lies below the operand into the same
// operand): a member of an element is the same member of the element it was. ok false for any other call, or a place
// that is not in the elements.
func (r *run) rearranged(read, n, m uint32) (path string, ok bool) {
	gr := r.gr
	c, isCell := gr.cellAt(read)
	if !isCell || c.path == "" || gr.Owner[n] != c.owner {
		return "", false
	}
	f := gr.fns[c.owner]
	call, l := f.keys[n-f.off[2]].ref, &f.x.Library
	lo, hi := cellbind.LibRows(f.x, call)
	for k := lo; k < hi; k++ {
		if l.End[k] != model.EndMemory || l.Pass[k] != model.PassBelow || l.How[k] != model.HowCopy || l.From[k] != l.To[k] || l.Flags[k]&model.LibFieldFrom != 0 {
			continue
		}
		if v, held := f.b.CallOperand(model.OpIx(call), l.From[k]); !held || f.value(uint32(v)) != m {
			continue
		}
		a, held := cellbind.LibBase(f.x, call, k, l.To[k])
		if !held {
			return "", false
		}
		path, _, ok = r.pathWithin(f, a, c)
		return path, ok && inElements(path)
	}
	return "", false
}

// memberReplacedAfter reports whether the whole write at memory node mk (base set ws) of cell read c's object is
// followed, before the read, by a write of the head member of c's path through that object alone. An aggregate held
// in place is defined whole and then written member by member (a C struct defined in place, `struct P a = {v, 2}`:
// its definition is the fresh object, its fields are written in its storage after it), and a read of it takes the
// definition's node besides its member writes' chains: a whole read the part flavour's chain of the key, a member
// read the member's own variable. Walking such a chain back from the read, a write of the member before the
// definition is reached replaces what the definition stored there: the member's value is that write's, never the
// definition's. The order is the chain's own: the member's variable reaches the definition itself (a whole write
// defines the parts it covers), a part write's Order row names the whole flavour's node reaching it. A merge, the
// entry, a write through objects not exactly the read's single object, or a row not stated decides nothing (false).
func (gr *Graph) memberReplacedAfter(f *fnInfo, c cellKey, mk memKey, ws model.SetID) bool {
	x := f.x
	if len(x.Prev.Order) == 0 || x.Partitions.Flavor[mk.part] != model.FlavorWhole {
		return false
	}
	obj, ok := singleObject(x, ws)
	if !ok {
		return false
	}
	levels, ok := gr.memberLevels(f, c, obj)
	if !ok {
		return false
	}
	if gr.Kinds[c.read] != KindValue {
		return false
	}
	read := gr.Local(c.read)
	for rd, op := range x.Reads.Op {
		if uint32(op) != read {
			continue
		}
		sp := x.Reads.Hops[rd]
		for h := sp.Off; h < sp.Off+sp.N; h++ {
			if q := x.Hops.Partition[h]; q != mk.part && gr.chainWritesMember(f, q, x.Hops.Kind[h], x.Hops.Ref[h], mk, c, levels) {
				return true
			}
		}
	}
	return false
}

// memberOf is a member of one single object.
type memberOf struct {
	name string
	in   uint32
}

// memberLevels are the members cell c of f lies in, innermost first, up to the one of object obj: the head of its path
// read off its object (none for a load through a field's address, *r), then each field that object is in its own
// object. A write of any of them replaces the cell. ok false when the cell is not inside obj by single objects.
func (gr *Graph) memberLevels(f *fnInfo, c cellKey, obj uint32) (levels []memberOf, ok bool) {
	at, ok := singleObject(f.x, c.set)
	if !ok {
		return nil, false
	}
	if c.path != "" {
		head, _, named := pathHead(c.path)
		if !named || head == elemMember {
			return nil, false
		}
		levels = append(levels, memberOf{head, at})
	}
	for seen := map[uint32]bool{}; at != obj; {
		name, in, field := gr.fieldObject(f, at)
		if !field || seen[at] {
			return nil, false
		}
		seen[at] = true
		levels = append(levels, memberOf{name, in})
		at = in
	}
	return levels, len(levels) > 0
}

// membersDown are the members from object at down to member name of object o, outermost first (in, n for a write of
// s.in.n seen from s). false when o is not inside at by one object each.
func (gr *Graph) membersDown(f *fnInfo, at uint32, name string, o uint32) ([]string, bool) {
	names := []string{name}
	for seen := map[uint32]bool{}; o != at; {
		up, in, field := gr.fieldObject(f, o)
		if !field || seen[o] {
			return nil, false
		}
		seen[o] = true
		names, o = append(names, up), in
	}
	slices.Reverse(names)
	return names, true
}

// holdsPath reports whether member name of object o of f is on cell c's path: the members from c's object down to it
// begin the path (a write of s.in.n for a read of in.n off s).
func (gr *Graph) holdsPath(f *fnInfo, c cellKey, name string, o uint32) bool {
	at, ok := singleObject(f.x, c.set)
	if !ok {
		return false
	}
	names, ok := gr.membersDown(f, at, name, o)
	if !ok {
		return false
	}
	p := c.path
	for _, n := range names {
		head, rest, ok := pathHead(p)
		if !ok || head != n || head == elemMember {
			return false
		}
		p = rest
	}
	return true
}

// storedMember is what member write d (memberWritten) writes of cell c's path off the object the member is in: nothing
// when the path names another member (take false), else the path left below the written one. ok is false when d is no
// such write, or c has no known path off one object holding the member.
func (gr *Graph) storedMember(f *fnInfo, c cellKey, d uint32) (take bool, rest string, ok bool) {
	at, one := oneObject(f.x, c.set)
	name, o, _, member := gr.memberWritten(f, d)
	if c.path == "" || !one || !member {
		return false, "", false
	}
	names, inside := gr.membersDown(f, at, name, o)
	if !inside {
		return false, "", false
	}
	rest = c.path
	for _, n := range names {
		if rest == "" { // a part of what is read
			return true, "", true
		}
		head, below, named := pathHead(rest)
		if !named || rest == pathUnknown {
			return true, pathUnknown, true
		}
		if !headIs(head, n) {
			return false, "", true
		}
		rest = below
	}
	return true, rest, true
}

// reachedByWhole reports whether the node of part variable q's whole flavour (the same key and owner) reaching write op
// d is op w's: d's Order rows name it (siblingUses in derive across). A whole write of the key, or of a cell holding it
// (which defines the parts it covers), defines that variable.
func reachedByWhole(x *model.AcrossFacts, d, q, w uint32) bool {
	t := &x.Partitions
	r, ok := cellbind.FirstPrev(x, d)
	for ; ok && r < len(x.Prev.Def) && uint32(x.Prev.Def[r]) == d; r++ {
		p := x.Prev.Partition[r]
		if x.Prev.Order[r] != 0 && t.Flavor[p] == model.FlavorWhole && t.Kind[p] == t.Kind[q] && t.Key[p] == t.Key[q] && t.Owner[p] == t.Owner[q] {
			return x.Prev.Kind[r] == model.MemDef && x.Prev.Ref[r] == w
		}
	}
	return false
}

// chainWritesMember walks variable q's chain back from the node (kind, ref) and reports whether a write of one
// of levels, or of a member further on c's path (holdsPath), through its object alone comes before the whole write at
// mk is reached (see memberReplacedAfter).
func (gr *Graph) chainWritesMember(f *fnInfo, q uint32, kind model.MemNodeKind, ref uint32, mk memKey, c cellKey, levels []memberOf) bool {
	x := f.x
	part := x.Partitions.Flavor[q] == model.FlavorPart
	seen := false
	for kind == model.MemDef {
		d := ref
		if d == mk.ref {
			return seen
		}
		if part {
			// the whole flavour's node reaching a part write: d is after the definition only when it is that node
			if !reachedByWhole(x, d, q, mk.ref) {
				return seen
			}
		}
		if name, o, single, ok := gr.memberWritten(f, d); ok && single && (slices.Contains(levels, memberOf{name, o}) || gr.holdsPath(f, c, name, o)) {
			seen = true
		}
		pr, ok := cellbind.PrevRow(x, d, q)
		if !ok || x.Prev.Order[pr] != 0 {
			return false
		}
		kind, ref = x.Prev.Kind[pr], x.Prev.Ref[pr]
	}
	// the entry: on the part chain every write walked came after the definition (each Order row said so); a member's
	// own variable that never reached the definition orders nothing
	return part && kind == model.MemEntry && seen
}

// memberWritten is the member write op d of f writes and the one object it is of: a field or element write through that
// object alone, or a store through the address of the object's field or element (r := &s.n; *r = 7), which the op that
// took the address names. single reports that what is written is one cell of one run-time object.
func (gr *Graph) memberWritten(f *fnInfo, d uint32) (name string, obj uint32, single, ok bool) {
	k := f.b.Ops.Kind[d]
	if k != model.OpFieldWrite && k != model.OpElemWrite && k != model.OpStore {
		return "", 0, false, false
	}
	s, ok := cellbind.WriteSet(f.b, f.x, d)
	if !ok {
		return "", 0, false, false
	}
	o, one := oneObject(f.x, s)
	if !one {
		return "", 0, false, false
	}
	single = f.x.Objects.Flags[o]&model.ObjSingle != 0
	if k == model.OpStore {
		name, in, field := gr.fieldObject(f, o)
		return name, in, single, field
	}
	acc, name := gr.pathAccessOf(f.value(d))
	return name, o, single && name != elemMember, acc == accessMember
}

// fieldObject is the member interior object o of f is the address of, as the op that took the address names it, and the
// one object it lies in; ok false for any other object. A single object's is single.
func (gr *Graph) fieldObject(f *fnInfo, o uint32) (name string, in uint32, ok bool) {
	x := &f.x.Objects
	if x.Kind[o] != model.ObjInterior || x.Parent[o] == model.SetID(model.NoIndex) {
		return "", 0, false
	}
	in, ok = oneObject(f.x, x.Parent[o])
	if !ok {
		return "", 0, false
	}
	acc, name := gr.pathAccessOf(f.value(uint32(x.Op[o])))
	return name, in, acc == accessMember
}

// madeMember is what a fact on the value node of an object's creation holds when it holds the followed value at a
// member of the object (memberMade).
type madeMember uint8

const (
	madeNone     madeMember = iota // the value itself, a place not known, or no object made here held in place
	madeBuilt                      // a write of the ops building the object: the follow steps to it (made, held in, memory part)
	madeZero                       // the zero value the object's cells hold when made: no building op writes the member
	madeUnstated                   // an unset field, in a language that states no value for one (Graph.unsetField)
	madeCopied                     // the member of another object, copied into this one as it is made (copyInto): not followed
)

// memberMade is what a fact carrying read on value node n holds at a member (a known, non-empty path) of the object
// n creates, held in place: built when the ops building it write the member — every cell of an object they all write
// (InitWritten), or the path's head field written on the creation itself (a literal setting it: a field write whose
// base is n) of an object made with the zero value (InitZero) — and the zero value for another field of such an
// object whose literal sets some field. Either way the object itself is no origin of the member's value.
func (gr *Graph) memberMade(read, n uint32) madeMember {
	if gr.wholeValue(read) || gr.Flags[n]&FlagHeldInPlace == 0 {
		return madeNone
	}
	f, i, ok := gr.opOf(n)
	if !ok {
		return madeNone
	}
	x := f.x
	out := madeNone
	for m, k := range x.Objects.Kind {
		if k != model.ObjAlloc || uint32(x.Objects.Op[m]) != i {
			continue
		}
		var got madeMember
		switch x.Objects.Init[m] {
		case model.InitWritten:
			got = madeBuilt
		case model.InitZero:
			head, _, ok := pathHead(gr.memberPath(read))
			if !ok || head == "" || head == elemMember {
				return madeNone // an element, or a field of no name: which cells the literal writes is not decided
			}
			sets, some := gr.buildWrites(n, head)
			_, copied := gr.copyInto(n, head)
			switch {
			case sets:
				got = madeBuilt
			case copied:
				got = madeCopied
			case some:
				got = madeZero // a literal setting other fields: this one is left the zero value
			default: // no field is set on the creation: a declaration with no initialiser, or an empty literal
				switch gr.unsetField(n) {
				case store.UnsetZero:
					got = madeZero
				case store.UnsetUndetermined:
					return madeNone // the object as allocated is the origin: nothing states what its storage holds
				case store.UnsetInvalid, store.UnsetAbsent:
					got = madeUnstated
				}
			}
		case model.InitOperand, model.InitParent, model.InitGiven, model.ObjectInitInvalid:
			return madeNone // no literal of the creation's own states its cells
		}
		if out != madeNone && out != got {
			return madeNone
		}
		out = got
	}
	return out
}

// copyInto is the op copying another object's members, member among them, into the object value node n creates (Rust's
// S{a: x, ..old}).
func (gr *Graph) copyInto(n uint32, member string) (at uint32, ok bool) {
	gr.Fwd.Edges(n, graphaccess.FamOperand, func(k uint32) {
		u := gr.Fwd.To[k]
		if f, i, op := gr.opOf(u); op && f.b.Ops.Kind[i] == model.OpCopyMembers && f.value(uint32(f.b.Ops.A[i])) == n && !gr.copyExcludes(u, member) {
			at, ok = u, true
		}
	})
	return at, ok
}

// buildWrites reports whether a field write on creation value n itself (its base operand n: the literal setting the
// field) writes field member (sets), and whether any does (some).
func (gr *Graph) buildWrites(n uint32, member string) (sets, some bool) {
	gr.Fwd.Edges(n, graphaccess.FamOperand, func(k uint32) {
		if model.OperandRole(gr.Fwd.Aux[k]) != model.RoleBase {
			return
		}
		u := gr.Fwd.To[k]
		if f, i, ok := gr.opOf(u); !ok || f.b.Ops.Kind[i] != model.OpFieldWrite {
			return
		}
		some = true
		if acc, name := gr.accessOf(u); acc == accessMember && name == member {
			sets = true
		}
	})
	return sets, some
}

// singleObject is the one object closed set s holds, standing for one run-time object (ObjSingle).
func singleObject(x *model.AcrossFacts, s model.SetID) (uint32, bool) {
	o, ok := oneObject(x, s)
	return o, ok && x.Objects.Flags[o]&model.ObjSingle != 0
}

// oneObject is the one object closed set s holds; it may stand for several of the run time.
func oneObject(x *model.AcrossFacts, s model.SetID) (uint32, bool) {
	if x.Sets.Reason[s] != model.ReasonInvalid {
		return 0, false
	}
	ms := cellbind.Members(x, s)
	if len(ms) != 1 {
		return 0, false
	}
	return ms[0], true
}

// abovePath is path under the members keys name, outermost first, from an object holding the objects of set down to
// them: each key's member read off an object of the chain (the op it is first reached from its parent by names it).
// false when a key names no member (a dereference) or no object of set is reached by the keys.
func (gr *Graph) abovePath(f *fnInfo, set model.SetID, keys []cellbind.KeyStep, path string) (string, bool) {
	x := f.x
	for _, o := range cellbind.Members(x, set) {
		p, cur, ok := path, o, true
		for i := len(keys) - 1; i >= 0 && ok; i-- {
			if x.Objects.KeyKind[cur] != keys[i].Kind || x.Objects.Key[cur] != keys[i].Key {
				ok = false
				break
			}
			op := f.value(uint32(x.Objects.Op[cur]))
			acc, name := gr.pathAccessOf(op)
			if acc != accessMember || pathNames(p, name) || pathOwns(p, gr.memberOwner(op)) {
				ok = false
				break
			}
			p = pathEnterOwned(name, gr.memberOwner(op), p)
			if i == 0 {
				break
			}
			next, up := model.NoIndex, x.Objects.Parent[cur]
			if up == model.SetID(model.NoIndex) || x.Sets.Reason[up] != model.ReasonInvalid {
				ok = false
				break
			}
			for _, m := range cellbind.Members(x, up) {
				if x.Objects.KeyKind[m] == keys[i-1].Kind && x.Objects.Key[m] == keys[i-1].Key {
					next = m
					break
				}
			}
			cur, ok = next, next != model.NoIndex
		}
		if ok {
			return p, true
		}
	}
	return "", false
}

// wholeValue reports whether a fact carrying read may be on the followed value itself: its path is empty or the
// place is not known (an end that holds only for the value itself, EndRule.Whole).
func (gr *Graph) wholeValue(read uint32) bool {
	p := gr.memberPath(read)
	return p == "" || p == pathUnknown
}

// memberFact is the read a fact on a value node carries for member path p: none for the value itself.
func (gr *Graph) memberFact(p string) uint32 {
	if p == "" {
		return noRead
	}
	return gr.cellOf(cellKey{role: cellMember, path: p})
}

// enteredPath is the path a write at value node w gives the object its base names, for a stored value of path p: a
// field write the field, then p; a whole write p. A place not known is one inside the field; a member already on p, and
// any other write, forget it.
func (gr *Graph) enteredPath(w uint32, p string) string {
	switch acc, name := gr.pathAccessOf(w); acc {
	case accessMember:
		if pathNames(p, name) && (name != elemMember || inElements(p)) {
			// a member inside a value held at that member: a recursive position. The elements recur in a slice of
			// structs holding a slice: a named member between them bounds the path, as each name occurs once
			return pathUnknown
		}
		if pathOwns(p, gr.memberOwner(w)) {
			return pathUnknown // a member of a struct type already on the path (pathOwns)
		}
		return pathEnterOwned(name, gr.memberOwner(w), p)
	case accessWhole:
		return p
	}
	return forget(p)
}

// writtenPath is the path the write at value node w gives the cell it writes on a variable of identity v, for a
// stored value of path p. A whole write's cell holds p, on a field's variable what p names inside the field (otherField
// keeps it off every other field's). A field write's cell on the field's own variable holds the member's value at p; on a
// variable the type's fields share it holds that member, then p, so a read of another field does not take it. Every other
// cell, one holding the value itself, and one a longer path would enter twice, is at a place not known.
func (gr *Graph) writtenPath(w uint32, v cellbind.Var, p string) string {
	acc, name := gr.pathAccessOf(w)
	if acc == accessMember && v.Kind == model.PartitionMapKey {
		name = keysMember // a map write's cell on the map's keys: the key it stores, at the keys member
	}
	// the member's own variable: a field's, the elements' for an element write, the keys' for a map write's key
	field, named := gr.fieldOfVar(w, v) // the variable's field: one the written member is in, where it isn't the member
	memberVar := v.Kind == model.PartitionField && (!named || field == name) || name == elemMember && v.Kind == model.PartitionElem ||
		name == keysMember && v.Kind == model.PartitionMapKey
	if acc == accessMember && !memberVar && p != pathUnknown && !pathNames(p, name) && !pathOwns(p, gr.memberOwner(w)) {
		return pathEnterOwned(name, gr.memberOwner(w), p)
	}
	if p == "" && (acc == accessWhole && v.Kind != model.PartitionField || acc == accessMember && memberVar) {
		return "" // the value itself, read back as itself
	}
	if p != "" && p != pathUnknown && (acc == accessWhole || acc == accessMember && memberVar) {
		if acc == accessWhole && named {
			if head, rest, ok := pathHead(p); ok && headIs(head, field) {
				return rest // the variable of the path's first field holds the field's value
			}
			return pathUnknown
		}
		return p
	}
	return pathUnknown
}

// fieldOfVar is the name of the field whose variable v is, by the fields the function of value node w names (false: v is
// no field's, or the function names none of its key).
func (gr *Graph) fieldOfVar(w uint32, v cellbind.Var) (string, bool) {
	if v.Kind != model.PartitionField {
		return "", false
	}
	f, _, ok := gr.opOf(w)
	if !ok {
		return "", false
	}
	return gr.fieldNamed(f, v)
}

// fieldNamed is the name of the field whose variable v is, among the fields function f names.
func (gr *Graph) fieldNamed(f *fnInfo, v cellbind.Var) (string, bool) {
	sy, str := &f.b.Syms, func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.b.Strings.At(x)
	}
	for s, k := range sy.Kind {
		if k != model.SymField {
			continue
		}
		name := str(sy.Name[s])
		if (model.StableKey{Package: str(sy.Pkg[s]), Receiver: str(sy.Recv[s]), Name: name}).Hash() == v.Key || (model.StableKey{Name: name}).Hash() == v.Key {
			return name, true
		}
	}
	return "", false
}

// otherField reports whether the whole value w stores, holding the followed one at path p, is written at memory node m
// on the variable of another field than the path's first: what that field holds is not the followed value.
func (gr *Graph) otherField(w, m uint32, p string) bool {
	if p == "" || p == pathUnknown || gr.Kinds[m] != KindMemory || !gr.Fn(gr.Owner[m]) || gr.fns[gr.Owner[m]].absent {
		return false
	}
	f := gr.fns[gr.Owner[m]]
	mk := f.keys[m-f.off[2]]
	if mk.kind != model.MemDef {
		return false
	}
	at := f.value(mk.ref)
	if acc, _ := gr.pathAccessOf(at); acc != accessWhole {
		return false
	}
	name, named := gr.fieldOfVar(at, cellbind.VarOf(f.x, mk.part))
	head, _, ok := pathHead(p)
	return named && ok && !headIs(head, name)
}

// readPath is what read node m makes of path p, read from its own objects: whether it reads the followed value, and
// the path it holds it at. A read of another member than p's head reads nothing of it; a place not known is read by
// every read and stays not known.
func (gr *Graph) readPath(m uint32, p string) (take bool, rest string) {
	if p == "" || p == pathUnknown {
		return true, p
	}
	switch acc, name := gr.pathAccessOf(m); acc {
	case accessMember:
		head, rest, ok := pathHead(p)
		if !ok {
			return true, pathUnknown
		}
		if !headIs(head, name) {
			if gr.inUnion(m) {
				return true, pathUnknown // the members of a union share their place
			}
			return false, ""
		}
		return true, rest
	case accessWhole:
		if head, _, ok := pathHead(p); ok && gr.copyExcludes(m, head) {
			return false, "" // a member copy leaving out the member that holds the value
		}
		return true, p
	}
	return true, pathUnknown
}

// headIs reports whether a path's first member head is, or as a key member may hold, member name.
func headIs(head, name string) bool {
	return head == name || isKeyMember(head) && keyHolds(head, fieldKey(name))
}

// cellRead is what read node m makes of written cell wc's path, reading the cell through set read of its own
// function: on a field's own variable the read is of that member (a field op naming it, or a whole read of what
// an address of it points at) and holds the member's value, the cell's path; on any other variable readPath, when
// the read's objects are the cell's own (bound BindSame), or hold the cell's object by one way of named members
// (BindAbove). The path is forgotten otherwise.
func (r *run) cellRead(o *objFn, wc cellKey, read model.SetID, m uint32) (take bool, path string) {
	if r.otherMember(o, wc, read, m) || r.apart(o, wc, read) {
		return false, ""
	}
	if wc.path == "" || wc.path == pathUnknown {
		return true, wc.path
	}
	if wc.v.Kind == model.PartitionField {
		if acc, _ := r.gr.accessOf(m); acc != accessOther {
			return true, wc.path
		}
		return true, pathUnknown
	}
	bs, open := o.ix.Relate(read, cellbind.Cell{Var: wc.v, Set: wc.set})
	if !open && len(bs) == 0 && (r.otherNamed(wc, m) || r.besideWithin(wc, read)) {
		return false, ""
	}
	if open || len(bs) == 0 {
		if wc.lib == 0 && r.gr.readsOtherObject(m, wc.path) {
			return false, ""
		}
		return true, pathUnknown
	}
	path = wc.path
	for i, b := range bs {
		p := wc.path
		if b.Kind == cellbind.BindAbove { // the cell's object is inside the read's: the members down to it, then the path
			steps, one := b.Above.Steps()
			above, ok := "", false
			if one && len(steps) > 0 {
				above, ok = r.gr.abovePath(r.gr.fns[wc.owner], wc.set, steps, wc.path)
			}
			if !ok {
				return true, pathUnknown
			}
			p = above
		} else if b.Kind != cellbind.BindSame {
			return true, pathUnknown
		}
		if i > 0 && p != path {
			return true, pathUnknown // at one place in one object, at another in the next
		}
		path = p
	}
	return r.gr.readPath(m, path)
}

// apart reports whether the objects of set read are others than those written cell wc is in, by the ways the stored rows
// give: none is related to one of them, nothing is open, and each way up from a read object comes to an object that holds
// wc's too, by another named field than any way to wc's: s.blocks and all that is read out of it, where the value is in
// s.state. No where a way up ends before, or the field is of a type declared as no struct (inUnion).
func (r *run) apart(o *objFn, wc cellKey, read model.SetID) bool {
	if wc.lib != 0 {
		return false
	}
	gr := r.gr
	f := gr.fns[wc.owner]
	x := f.x
	if bs, open := o.ix.Relate(read, cellbind.Cell{Var: wc.v, Set: wc.set}); open || len(bs) > 0 {
		return false
	}
	// per object that holds the cell's, itself included: the fields its ways to the cell's objects begin with
	holds := map[uint32]map[model.KeyHash]bool{}
	for next := cellbind.Members(x, wc.set); len(next) > 0; {
		c := next[len(next)-1]
		next = next[:len(next)-1]
		if holds[c] == nil {
			holds[c] = map[model.KeyHash]bool{}
		}
		up := x.Objects.Parent[c]
		if x.Objects.Kind[c] != model.ObjInterior || up == model.SetID(model.NoIndex) || x.Sets.Reason[up] != model.ReasonInvalid {
			continue
		}
		for _, q := range cellbind.Members(x, up) {
			if x.Objects.KeyKind[c] != model.PartitionField {
				return false // an element or what a pointer names: not told from the others
			}
			if holds[q] == nil {
				holds[q] = map[model.KeyHash]bool{}
				next = append(next, q)
			}
			holds[q][x.Objects.Key[c]] = true
		}
	}
	next := cellbind.Members(x, read)
	if len(next) == 0 {
		return false
	}
	for seen := map[uint32]bool{}; len(next) > 0; {
		c := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[c] {
			continue
		}
		seen[c] = true
		up := x.Objects.Parent[c]
		if holds[c] != nil || x.Objects.Kind[c] != model.ObjInterior && x.Objects.Kind[c] != model.ObjRead ||
			up == model.SetID(model.NoIndex) || x.Sets.Reason[up] != model.ReasonInvalid {
			return false
		}
		for _, q := range cellbind.Members(x, up) {
			fields := holds[q]
			if fields == nil {
				next = append(next, q)
				continue
			}
			op := f.value(uint32(x.Objects.Op[c]))
			if acc, _ := gr.pathAccessOf(op); len(fields) == 0 || fields[x.Objects.Key[c]] || acc != accessMember ||
				x.Objects.KeyKind[c] != model.PartitionField || gr.inUnion(op) {
				return false
			}
		}
	}
	return true
}

// otherNamed reports whether field read m, of objects no stored row relates to written cell wc's, reads another field than
// the one the cell's path begins with: be the two one object or not, it is no read of the value. No for a field of a type
// declared as no struct (inUnion).
func (r *run) otherNamed(wc cellKey, m uint32) bool {
	gr := r.gr
	head, _, ok := pathHead(wc.path)
	if !ok || wc.lib != 0 || wc.path == pathUnknown || isKeyMember(head) || gr.Kinds[m] != KindValue || gr.Op[m] != model.OpFieldRead || gr.inUnion(m) {
		return false
	}
	acc, name := gr.accessOf(m)
	return acc == accessMember && name != head
}

// besideWithin reports whether every object of set read sits inside an object of written cell wc, or is what was read out of
// it, under named fields that part from wc's path: the value is in a field beside one of them. No where a way up is open, or a step names no member, or
// the field is of a type declared as no struct (inUnion: its members share their place), or the path leads to the object or
// into it.
func (r *run) besideWithin(wc cellKey, read model.SetID) bool {
	gr := r.gr
	if _, _, ok := pathHead(wc.path); !ok || wc.path == pathUnknown {
		return false
	}
	f := gr.fns[wc.owner]
	x := f.x
	if x.Sets.Reason[read] != model.ReasonInvalid || x.Sets.Reason[wc.set] != model.ReasonInvalid {
		return false
	}
	outer := cellbind.Members(x, wc.set)
	// parts reports whether every way from an object of wc's down to o, and on by the members below, parts from the path
	var parts func(o uint32, below []uint32) bool
	parts = func(o uint32, below []uint32) bool {
		up := x.Objects.Parent[o]
		if slices.Contains(outer, o) || slices.Contains(below, o) || x.Objects.Kind[o] != model.ObjInterior && x.Objects.Kind[o] != model.ObjRead ||
			up == model.SetID(model.NoIndex) || x.Sets.Reason[up] != model.ReasonInvalid {
			return false
		}
		way := append(slices.Clone(below), o)
		holders := cellbind.Members(x, up)
		for _, q := range holders {
			if slices.Contains(outer, q) && !r.partsFrom(f, wc.path, way) || !slices.Contains(outer, q) && !parts(q, way) {
				return false
			}
		}
		return len(holders) > 0
	}
	objs := cellbind.Members(x, read)
	for _, o := range objs {
		if !parts(o, nil) {
			return false
		}
	}
	return len(objs) > 0
}

// partsFrom reports whether the members the interior objects of way are reached by, its last one first, part from member
// path p at a named field.
func (r *run) partsFrom(f *fnInfo, p string, way []uint32) bool {
	gr := r.gr
	x := f.x
	for _, o := range slices.Backward(way) {
		head, rest, ok := pathHead(p)
		op := f.value(uint32(x.Objects.Op[o]))
		acc, name := gr.pathAccessOf(op)
		if !ok || p == pathUnknown || isKeyMember(head) || acc != accessMember || x.Objects.KeyKind[o] != model.PartitionField || gr.inUnion(op) {
			return false
		}
		if head != name {
			return true
		}
		p = rest
	}
	return false
}

// otherMember reports whether field read m, of the objects of set read, reads another field than the one written cell wc
// is in, by what the stored rows say of the two objects, on a variable that names no field:
//   - the write is of a part of the read's own objects, and the variable is the one of part writes, which every read of a
//     whole struct uses because the part's object may sit inside it by a path no row states. In one object nothing is left
//     open: a write of the field m reads, or of what holds it, is on that field's own variable too, and reaches m there;
//   - the write's object is inside the read's, by one path that starts at another field.
//
// A field written as one value and read as a struct in one function has two variables there that do not meet (a C
// union's members, which are one field): the part writes' variable is then the only way between them, and is taken. The
// members of a Rust union are fields of their own in one place: nothing is said of a field of a type declared as no
// struct (inUnion).
func (r *run) otherMember(o *objFn, wc cellKey, read model.SetID, m uint32) bool {
	gr := r.gr
	if wc.lib != 0 || wc.v.Kind == model.PartitionField || gr.Kinds[m] != KindValue || gr.Op[m] != model.OpFieldRead || gr.inUnion(m) {
		return false
	}
	bs, open := o.ix.Relate(read, cellbind.Cell{Var: wc.v, Set: wc.set})
	if open || len(bs) == 0 {
		return false
	}
	for _, b := range bs {
		switch b.Kind {
		case cellbind.BindSame:
			if wc.v.Kind != model.PartitionPartWrite || r.splitField(o, wc.owner, m) {
				return false
			}
		case cellbind.BindAbove:
			steps, one := b.Above.Steps()
			if !one || len(steps) == 0 || steps[0].Kind != model.PartitionField || !r.readsOther(o, wc.owner, m, steps[0].Key) {
				return false
			}
		case cellbind.BindExact, cellbind.BindBelow:
			return false
		}
	}
	return true
}

// inUnion reports whether field read m may be of a union that names each of its members: its owner is declared in the
// repository with fields and as no struct (a Rust union, which the model has no kind for).
func (gr *Graph) inUnion(m uint32) bool {
	t, ok := gr.typeByKey[gr.memberOwner(m)]
	return ok && t != noType && gr.typeKinds[t] == model.TypeDeclDefined
}

// splitField reports whether function owner has a variable of a field m reads that is no struct's: a write of the field
// as one value, which a read of it as a struct does not use.
func (r *run) splitField(o *objFn, owner, m uint32) bool {
	parts := &r.gr.fns[owner].x.Partitions
	for _, rc := range o.reads[m] {
		if parts.Kind[rc.part] != model.PartitionField {
			continue
		}
		for q, k := range parts.Kind {
			if k == model.PartitionField && parts.Key[q] == parts.Key[rc.part] && parts.Flavor[q] == model.FlavorCell {
				return true
			}
		}
	}
	return false
}

// readsOther reports whether field read m of function owner is on variables of fields, none of them key's.
func (r *run) readsOther(o *objFn, owner, m uint32, key model.KeyHash) bool {
	parts := &r.gr.fns[owner].x.Partitions
	fields := false
	for _, rc := range o.reads[m] {
		if parts.Kind[rc.part] != model.PartitionField {
			continue
		}
		if parts.Key[rc.part] == key {
			return false
		}
		fields = true
	}
	return fields
}

// memberArrival is the read the fact rule ru's step from fact f at node n reaches value node m with, the step's own
// read being read: the member fact of the path the step carries. A step onto a memory node keeps read. edge is the
// member a MemberEdge step's edge enters (a payload row's, keyMember).
func (r *run) memberArrival(ru *Rule, f fact, n, m, read uint32, edge string) uint32 {
	gr := r.gr
	if r.members && ru.Fam == FamElemsWrite && ru.Member == MemberKeep && gr.Kinds[m] == KindMemory && read == noRead {
		// an element's place in the collection the store at m writes (backWritten takes the store's value at it)
		if p := gr.memberPath(f.read); p != "" && p != pathUnknown && !inElements(p) {
			return gr.memberFact(pathEnter(elemMember, p))
		}
		return read
	}
	if !r.members || gr.Kinds[m] == KindMemory || read != noRead {
		return read
	}
	p := gr.memberPath(f.read)
	if ru.Fam == FamLibCell && edge != "" {
		return gr.memberFact(pathEnter(edge, "")) // the value written is in the source at the column alone (memcolumn.go)
	}
	if ru.Fam == FamLibCell {
		if p, ok := r.rearranged(f.read, n, m); ok {
			return gr.memberFact(r.backPath(p))
		}
	}
	switch ru.Member {
	case MemberKeep, MemberInside:
		if head, rest, ok := pathHead(p); ok && head == derefMember && ru.Fam == FamLocalDef {
			return gr.memberFact(rest) // what the address points at is what the local is given
		}
		return gr.memberFact(p)
	case MemberEnter:
		if q, ok := gr.appendedPath(n, m, p); ok && r.d.Direction == query.Backward {
			return gr.memberFact(r.backPath(q))
		}
		return gr.memberFact(r.backPath(gr.enteredPath(n, p)))
	case MemberWritten:
		_, rest := r.backWritten(f.read, n)
		return gr.memberFact(rest)
	case MemberEdge:
		// the data at a place not known lands at a place not known inside the edge's member (its body); a member
		// entered twice is a recursive position; an edge entering no member (AuxWhole: the receiving value is the
		// data) keeps the path
		if edge == "" {
			return gr.memberFact(p)
		}
		if pathNames(p, edge) {
			return gr.memberFact(pathUnknown)
		}
		return gr.memberFact(pathEnter(edge, p))
	case MemberRead:
		if gr.Kinds[n] == KindMemory {
			return gr.memberFact(r.forwardReadPath(f.read, n, m))
		}
		_, rest := gr.readPath(m, p)
		return gr.memberFact(r.backPath(rest))
	}
	return gr.memberFact(r.backPath(forget(p)))
}

// subsumers are the reads that follow all a fact carrying read on node n follows, in the order they are looked for:
// the place not known, then each proper prefix of read's path, shortest first (the value itself for a member fact
// and for a fact on a value node carrying none). Only reads some question made are listed: no fact carries another.
func (r *run) subsumers(n, read uint32) []uint32 {
	gr := r.gr
	if !r.members {
		return nil
	}
	if read == noRead {
		if gr.Kinds[n] == KindMemory {
			return nil
		}
		if id, ok := gr.cellMade(cellKey{role: cellMember, path: pathUnknown}); ok {
			return []uint32{id}
		}
		return nil
	}
	c, ok := gr.cellAt(read)
	if !ok || c.role != cellMember && c.role != cellWritten && c.role != cellOwn && c.role != cellCaller && c.role != cellEntered || c.path == pathUnknown {
		return nil
	}
	var out []uint32
	add := func(path string) {
		q := c
		q.path = path
		if q.role == cellMember && path == "" {
			out = append(out, noRead)
		} else if id, ok := gr.cellMade(q); ok {
			out = append(out, id)
		}
	}
	add(pathUnknown)
	for rest := c.path; rest != ""; {
		add(c.path[:len(c.path)-len(rest)])
		var ok bool
		if _, rest, ok = pathHead(rest); !ok {
			break
		}
	}
	return out
}

// ownPaths reports whether the run follows each fact with the path it carries, whatever was made before it. A tabulation does:
// its facts are any question's, and a fact made first would make an answer depend on the questions before. So does a backward
// question. Which of two facts is made first is chance there too, and told apart they are: some breaks stand at a
// member alone, and a callee entered for a member of what it returns, followed as one entered for the whole before, gave its
// caller the whole for the member (a list among the origins of a string in it).
func (r *run) ownPaths() bool { return r.log != nil || r.d.Direction == query.Backward }

// subsumed is the read a fact (e, n, lane, read) is followed with: the first of read's subsumers a fact of the same
// place and context is already made with, else read itself. Without it a value whose place is not known would be
// followed beside every path entered at the same nodes (measured on a large Go project: 5,062 distinct paths, 6.7M facts
// for one function value whose facts took under a second without paths). Only a forward question's own run
// subsumes (ownPaths).
func (r *run) subsumed(e entryKey, n uint32, lane uint8, read uint32) uint32 {
	if r.ownPaths() {
		return read
	}
	for _, id := range r.subsumers(n, read) {
		if r.factMade(factKey{e, n, lane, id, r.carry}) {
			return id
		}
	}
	return read
}

// entrySubsumed is the read a push into callee node m in lane carries: the first of read's subsumers the callee was
// already entered at m for, else read itself. Each entry stays one path's, so its summary is that path's alone.
func (r *run) entrySubsumed(m uint32, lane uint8, read uint32) uint32 {
	if r.ownPaths() {
		return read
	}
	for _, id := range r.subsumers(m, read) {
		cell := uint32(0)
		if id != noRead {
			cell = id
		}
		if _, entered := r.inc[entryKey{node: m, lane: lane, cell: cell, obj: r.carry}]; entered {
			return id
		}
	}
	return read
}

// factMade reports whether fact k is already made in the run (its tabulation's, or its own).
func (r *run) factMade(k factKey) bool {
	if r.tabulating() {
		_, ok := r.log.ids[k]
		return ok
	}
	return r.seen[k]
}

// memberHolds reports whether rule ru takes its edge from fact f at value node n to m: a read of another member than
// the head of the path f carries is not taken (a read through memory is the forward check's, forwardHolds), and a
// MemberInside step only by a fact whose path names a member.
func (r *run) memberHolds(ru *Rule, f fact, n, m uint32) bool {
	if ru.Pathed && (!r.members || r.gr.wholeValue(f.read)) {
		return false // a step into an aggregate's members, for a fact on the followed value itself
	}
	if ru.Pathed && ru.Fam == FamMade && ru.Member != MemberInside && !r.insideHolds(n, r.gr.memberPath(f.read)) {
		// an aggregate held in place, entered only where no other code writes the path's members behind a
		// reference (a query reading the aggregate whole names it instead: origins' allocation)
		return false
	}
	if ru.Member == MemberWhole {
		return !r.members || r.gr.wholeValue(f.read)
	}
	if ru.Member == MemberInside {
		// only a value held among an object's elements: a value held in a field is reached already through the
		// field's declaration (its read rows by any object), and following every reference to every object a field
		// was written into as well multiplied the reach run's facts (a large Go project: 3.6M to 8.3M) for no answer.
		// Backward, from an allocation's value at a known path into it to its own writes of the object: only
		// where no other code writes the members the path names behind a reference (insideHolds; else insideBreak
		// names the gap)
		p := r.gr.memberPath(f.read)
		if r.d.Direction == query.Backward {
			return r.members && p != "" && p != pathUnknown && r.insideHolds(n, p)
		}
		return r.members && inElements(p)
	}
	if r.members && ru.Fam == FamMemValue && ru.Adj == Out {
		return !r.gr.otherField(n, m, r.gr.memberPath(f.read))
	}
	if ru.Fam == graphaccess.FamOperand && ru.Adj == In && r.gr.Kinds[n] == KindValue && r.gr.Op[n] == model.OpCopyMembers {
		return r.gr.restCopied(n, r.gr.memberPath(f.read))
	}
	if ru.Member != MemberRead || r.gr.Kinds[n] == KindMemory {
		return true
	}
	take, _ := r.gr.readPath(m, r.gr.memberPath(f.read))
	return take
}

// restCopied reports whether member copy m (S{a: x, ..old}) gives the new object what the old one holds at path p: what is
// in the old one at a member the new one does not set itself, never the old one as a whole. A copy of all members is no
// such copy, as a write after it may replace one ({...old, a: x}).
func (gr *Graph) restCopied(m uint32, p string) bool {
	f, i, ok := gr.opOf(m)
	head, _, in := pathHead(p)
	return ok && in && model.CopyForm(f.b.Ops.Sub[i]) == model.CopyExcept && !gr.copyExcludes(m, head)
}

// derefMember is the whole of what a pointer points at, as a member of the pointer: a backward follow of `*q.Ptr` that
// goes on from the pointer's value (readObjectEntry) is at it, so no origin of the pointer is taken for one of what it
// points at. Only a plain value is asked for so (pointsAtPlain): what points at an object is followed at the object's
// members, each at its own name. It falls away at the address of a local, whose definitions are what the pointee is
// given.
const derefMember = "\x00pointee"

// addressOrMade are the ops whose value points at a cell that is no local's.
var addressOrMade = map[model.OpKind]bool{model.OpAddrField: true, model.OpAddrElem: true, model.OpAddrGlobal: true,
	model.OpConstructObject: true, model.OpConstructCollection: true}

// pointeeBreak records, for backward fact f at a pointer whose pointee it asks for, the gap where the follow does not
// name everything the pointee may be given: an address of anything but a local (a field, an element, a package variable,
// a made object), a value that no step leaves, and a local a closure writes. steps: the steps taken from f. It reports
// whether f is answered here: by the gap, or at a nil pointer, which points at nothing.
func (r *run) pointeeBreak(f fact, steps int) bool {
	gr, n := r.gr, f.node
	if !r.members || r.d.Direction != query.Backward || gr.Kinds[n] != KindValue {
		return false
	}
	if head, _, ok := pathHead(gr.memberPath(f.read)); !ok || head != derefMember {
		return false
	}
	h, op, ok := gr.opOf(n)
	if !ok {
		return false
	}
	k, a := h.b.Ops.Kind[op], h.b.Ops.A[op]
	if k == model.OpZero || k == model.OpLiteral && h.b.Lits.Kind[a] == model.LitNil {
		return true
	}
	detail := "what this pointer points at: its writes are not followed"
	if k == model.OpAddrLocal {
		if h.b.Locals.Flags[a]&model.LocalCapturedWritten == 0 {
			return false
		}
		detail = "a closure writes the variable this is the address of: that write is not followed"
	} else if steps > 0 && !addressOrMade[k] {
		return false
	}
	if r.subTabulation() {
		r.log.broke(f.id, model.ReasonNoPointsTo, "accessor_set")
		return true
	}
	r.brkKey("", ResBreak{At: n, Kind: "accessor_set", Reason: model.ReasonNoPointsTo, Detail: detail, Far: n, NoneStored: true})
	return true
}
