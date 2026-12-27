package cellbind

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// WriteSet is W, the base set of write op w of body b (Q2): its Origins row of the access base, the place row of a
// place write, the own value of an append, a fresh conversion or a variadic call's packed slice (OperandSelf), the
// operand a library call stores below, the object a creation writes (OpConstructObject: its creation write).
func WriteSet(b *model.Body, x *model.AcrossFacts, w uint32) (model.SetID, bool) {
	k := b.Ops.Kind[w]
	if k == model.OpAppend || k == model.OpConvert || k == model.OpConstructCollection || k == model.OpConstructObject {
		return OriginSet(x, w, model.OperandSelf)
	}
	if k == model.OpCall {
		// a library call storing into a declared cell: the operand its row writes below
		if pr, ok := FirstPrev(x, w); ok {
			part := x.Prev.Partition[pr]
			if s, ok := LibStoreSet(x, w, x.Partitions.Key[part]); ok {
				return s, true
			}
			return callbackStoreSet(b, x, w, part)
		}
		return 0, false
	}
	if pr, ok := FirstPrev(x, w); ok && x.Partitions.Kind[x.Prev.Partition[pr]] == model.PartitionOtherCode {
		return 0, false // a point where other code runs (a channel's receive, a wait): it writes no cell itself
	}
	return OriginSet(x, w, 0)
}

// callbackStoreSet is the base set of library call w's write, on variable part, of a callback's result into memory
// (EndCallbackResult: derive across's callbackStores), or of a value into the elements or keys of an object
// (model.PartStore): the operand the row writes below (LibToMemory, EndMemory), or the
// result's own value — the call's, or the OpExtract's of the slot — below which it writes (LibBelowResult). A row
// naming a declared cell writes that cell's variable; one naming none, the variable below its base by type.
func callbackStoreSet(b *model.Body, x *model.AcrossFacts, w, part uint32) (model.SetID, bool) {
	l := &x.Library
	lo, hi := LibRows(x, w)
	for n := lo; n < hi; n++ {
		if l.End[n] != model.EndCallbackResult && !model.PartStore(l.End[n], l.Flags[n]) || l.To[n] == model.NoIndex {
			continue
		}
		kind := x.Partitions.Kind[part]
		if cell := CellRow(l, n); cell && l.Field[n] != x.Partitions.Key[part] ||
			!cell && kind != model.PartitionDeref && kind != model.PartitionElem && kind != model.PartitionMapVal && kind != model.PartitionMapKey {
			continue
		}
		switch {
		case l.Flags[n]&model.LibToMemory != 0 || l.End[n] == model.EndMemory:
			return LibBase(x, w, n, l.To[n])
		case l.Flags[n]&model.LibBelowResult != 0, l.End[n] == model.EndIndex:
			// below the result: what it points at, its parts, or the parts of the index object in its elements
			// (EndIndex), whose objects no set names apart from the result's
			return OriginSet(x, resultOp(b, w, l.To[n]), model.OperandSelf)
		}
	}
	return 0, false
}

// resultOp is the op whose value is result slot of call op c: the call itself when its value is no tuple, else the
// slot's OpExtract (the call when it has none).
func resultOp(b *model.Body, c, slot uint32) uint32 {
	o := &b.Ops
	if t := o.Type[c]; t == model.NoType || int(t) >= len(b.Types.Kind) || b.Types.Kind[t] != model.TypeTuple {
		return c
	}
	for j := int(c) + 1; j < len(o.Kind); j++ {
		if o.Kind[j] == model.OpExtract && uint32(o.A[j]) == c && uint32(o.B[j]) == slot {
			return uint32(j)
		}
	}
	return c
}

// BelowResult is how what result slot of call op c points at may be an object of cell set s, or hold or be held in one:
// the call's own result object stands for it, which the reads through the result name (no set of the call's need be
// stored). MeetNone when no value of the body refers to it.
func (ix *Index) BelowResult(b *model.Body, c, slot uint32, s model.SetID) Meet {
	m, ok := ix.resultObject(model.OpIx(resultOp(b, c, slot)))
	if !ok {
		return MeetNone
	}
	return ix.MeetAny([]uint32{m}, s)
}

// resultObject is the object the result of op points at (ObjResult), the objects read once.
func (ix *Index) resultObject(op model.OpIx) (uint32, bool) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if ix.results == nil {
		ix.results = map[model.OpIx]uint32{}
		ix.count(int64(len(ix.x.Objects.Kind)))
		for m, k := range ix.x.Objects.Kind {
			if k == model.ObjResult {
				ix.results[ix.x.Objects.Op[m]] = uint32(m)
				ix.grew(len(ix.results), capacity.SlotOf[model.OpIx, uint32]())
			}
		}
	}
	m, ok := ix.results[op]
	return m, ok
}

// FirstPrev is the first Prev row of write op w: its own variable's.
func FirstPrev(x *model.AcrossFacts, w uint32) (int, bool) {
	pr := &x.Prev
	n := sort.Search(len(pr.Def), func(i int) bool { return uint32(pr.Def[i]) >= w })
	return n, n < len(pr.Def) && uint32(pr.Def[n]) == w
}

// LibStoreSet is the base set of library call w's write of the declared cell whose key is key: the objects the
// row writes the cell under (LibBase).
func LibStoreSet(x *model.AcrossFacts, w uint32, key model.KeyHash) (model.SetID, bool) {
	l := &x.Library
	lo, hi := LibRows(x, w)
	for n := lo; n < hi; n++ {
		if l.End[n] == model.EndMemory && CellRow(l, n) && l.Field[n] == key {
			return LibBase(x, w, n, l.To[n])
		}
	}
	return 0, false
}

// LibBase is the base set of library row n of call c, whose declared cell is below operand slot: the row's stored
// Base when the cell is more than one level below the operand (model.AcrossLibrary.Base: what the call's loads
// below the operand give, never the operand's own objects), else the operand's Origins row.
func LibBase(x *model.AcrossFacts, c uint32, n int, slot uint32) (model.SetID, bool) {
	if l := &x.Library; n < len(l.Base) && l.Base[n] != model.SetID(model.NoIndex) {
		return l.Base[n], true
	}
	return OriginSet(x, c, slot)
}

// LibRows are the AcrossLibrary rows of call op c (the rows are in call order): [lo, hi).
func LibRows(x *model.AcrossFacts, c uint32) (lo, hi int) {
	l := &x.Library
	lo = sort.Search(len(l.Call), func(i int) bool { return uint32(l.Call[i]) >= c })
	for hi = lo; hi < len(l.Call) && uint32(l.Call[hi]) == c; hi++ {
	}
	return lo, hi
}

// CellRow reports whether library row n names a declared cell below an operand: its Field is the cell's key. A
// memory row whose field is its source's (LibFieldFrom: it loads the cell and writes its target whole) names no cell
// of the operand it writes.
func CellRow(l *model.AcrossLibrary, n int) bool {
	return l.Flags[n]&model.LibFieldPath != 0 && l.Flags[n]&model.LibFieldFrom == 0
}

// SingleSet is a stored set holding exactly object m.
func SingleSet(x *model.AcrossFacts, m uint32) (model.SetID, bool) {
	for s, root := range x.Sets.Root {
		if x.Sets.Reason[s] == model.ReasonInvalid && root != model.NoIndex && x.Sets.Left[root] == model.NoIndex && x.Sets.Key[root] == m {
			return model.SetID(s), true
		}
	}
	return 0, false
}

// ReadBase is the op and operand through which read op r reaches its cell (the Origins row of its base): an
// iteration's element or key through its IterNext; a copy's source, operand B; a spread append's spread operand;
// any other operand A (a place read's row names its storage).
func ReadBase(b *model.Body, r uint32) (op, slot uint32) {
	o := &b.Ops
	k := o.Kind[r]
	if k == model.OpIterElem || k == model.OpIterKey {
		return uint32(o.A[r]), 0
	}
	if k == model.OpCopyElems {
		return r, 1
	}
	if k == model.OpAppend {
		return r, 2 + o.Extra[r].N
	}
	return r, 0
}

// ResultCall is the call whose result object op names (the call, or the call of an OpExtract).
func ResultCall(b *model.Body, op model.OpIx) uint32 {
	if o := &b.Ops; o.Kind[op] == model.OpExtract {
		return uint32(o.A[op])
	}
	return uint32(op)
}

// Capture is one way the callee of a call shares the caller's cell without a parameter operand: the closure
// its callee value is, the creation op, and the capture position whose operand holds the cell, with the way
// that operand holds it. The closure's own facts name the captured cell (an ObjCapture object at its
// OpCaptureIn of that position); the caller's facts alone decide the tie (spec 8 §1.1 A).
type Capture struct {
	Create uint32 // the caller's op creating the closure (an OpClosure)
	Pos    uint32 // the capture position in the creation op's capture list
	Bind   Binding
	Open   model.Reason // the capture operand's binding is undecided (Relate open): why (RelateOpen); ReasonInvalid otherwise
}

// Captures are the ways the callee value of call op c shares cell: each ObjClosure member of the callee
// operand's origin set, its creation op's capture operands that relate to the cell. An open operand set
// binds as BindSame, never definite (as Relate does for an argument), beside the bindings found, each capture of
// that operand carrying why it is open.
func (ix *Index) Captures(c uint32, cell Cell) []Capture {
	x := ix.x
	set, ok := OriginSet(x, c, 0) // operand 0 of a call is its callee value
	if !ok {
		return nil
	}
	var out []Capture
	for _, m := range Members(x, set) {
		if x.Objects.Kind[m] != model.ObjClosure {
			continue
		}
		k := uint32(x.Objects.Op[m])
		o := &x.Origins
		lo, hi := OriginRows(x, k)
		for r := lo; r < hi; r++ {
			if o.Operand[r] < SlotExtra {
				continue // the creation op's capture operands (a closure's captures are its Extra)
			}
			bs, open := ix.Relate(o.Set[r], cell)
			why := model.ReasonInvalid
			if open {
				bs = append(bs, Binding{Kind: BindSame}) // an undecided operand may be the cell's object
				why = ix.RelateOpen(o.Set[r], cell)
			}
			for _, b := range bs {
				cp := Capture{Create: k, Pos: o.Operand[r] - SlotExtra, Bind: b, Open: why}
				dup := false
				for i, y := range out {
					if y.Create == cp.Create && y.Pos == cp.Pos && y.Bind.Kind == cp.Bind.Kind && SameDescent(y.Bind.Above, cp.Bind.Above) {
						dup = true
						if y.Open == model.ReasonInvalid {
							out[i].Open = why
						}
					}
				}
				if !dup {
					out = append(out, cp)
				}
			}
		}
	}
	return out
}
