package memgraph

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// globalKinds are the link kinds of a package variable's rows.
var globalKinds = map[model.EdgeKind]bool{model.EdgeVGlobalRead: true, model.EdgeVGlobalWrite: true, model.EdgeVGlobalInit: true}

// accessorFlags marks every held declaration whose accessor set's writers are open (link's FieldAccessorSets:
// outside code can write the field or package variable). The callee query reads it (callee-values.json's
// accessor_set break): a value a declaration holds closes a callee set only when every writer of the declaration is
// a stored row. It also marks
// the declarations whose reader set is closed (FlagReadersClosed: every read is a stored row), which is what lets
// a forward question end at a declaration no row reads.
//
// A unit whose accessor sets are absent (its accessor unit, or its link facts, failed alone) has writers no row
// states: each of its declarations is marked open (FlagWritersOpen), never closed, and the unit's absent break
// names the failure (structure.go).
func (gr *Graph) accessorFlags(ctx context.Context) error {
	gr.accessSets, gr.accessAbsent = map[uint32][2]uint32{}, map[uint32]model.Reason{}
	for u := uint32(0); u < uint32(gr.g.UnitCount()); u++ {
		fs, err := gr.g.FieldSets(ctx, u)
		if errors.Is(err, store.ErrAbsent) {
			var ae *store.AbsentError
			if !errors.As(err, &ae) {
				return fmt.Errorf("memgraph: accessor sets of unit %d: an absence with no reason: %w", u, err)
			}
			for i, k := range gr.decl {
				if n := gr.declBase + uint32(i); k.Unit == u && k.Plane == KindDecl {
					gr.Flags[n] |= FlagWritersOpen
					if gr.accessed(n) {
						gr.accessAbsent[n] = ae.Reason
					}
				}
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("memgraph: accessor sets of unit %d: %w", u, err)
		}
		for i, c := range fs.WritersCompl {
			n, ok := gr.Decls[DeclKey{Unit: u, Key: fs.Key[i], Plane: KindDecl}]
			if !ok {
				continue
			}
			if c == model.CompletenessOpen {
				gr.Flags[n] |= FlagWritersOpen
			}
			if c == model.CompletenessExact || c == model.CompletenessClosedSet {
				gr.Flags[n] |= FlagWritersClosed
			}
			if fs.ReadersCompl[i] == model.CompletenessClosedSet {
				gr.Flags[n] |= FlagReadersClosed
			}
			gr.accessSets[n] = [2]uint32{setValue(c, fs.WritersReason[i]), setValue(fs.ReadersCompl[i], fs.ReadersReason[i])}
		}
	}
	return nil
}

// edgeFlags sets the node flags read from edges: a cell read and one reaching the entry state, a call naming an
// open dispatch node (or one that may dispatch to a candidate without a body), a package variable's
// declaration.
func (gr *Graph) edgeFlags() error {
	for n, k := range gr.Kinds {
		v := uint32(n)
		switch k {
		case KindValue:
			gr.Fwd.Edges(v, graphaccess.FamHops, func(e uint32) {
				gr.Flags[v] |= FlagCellRead
				if mk, _, _, _ := gr.MemNode(gr.Fwd.To[e]); mk == model.MemEntry {
					gr.Flags[v] |= FlagEntryRead
				}
			})
			gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
				x := gr.Fwd.To[e]
				if callKinds[gr.Fwd.Kind[e]] && gr.Fwd.Aux[e]&model.AuxImplicit != 0 {
					gr.Flags[v] |= FlagImplicitCall
				}
				if callKinds[gr.Fwd.Kind[e]] && gr.Kinds[x] == KindCallable && !gr.Fn(x) && gr.openDispatch(x) {
					gr.Flags[v] |= FlagOpenDispatch
					if gr.Why[v] == model.ReasonInvalid {
						gr.Why[v] = gr.cl.Nodes.Reason[x]
					}
				}
			})
			if gr.directFallback(v) {
				// a method call that names the method only (its receiver has no established type, link's
				// namedMethodCall): its row is the name's fallback node, and which callable runs is not known
				gr.Flags[v] |= FlagOpenDispatch
				if gr.Why[v] == model.ReasonInvalid {
					gr.Why[v] = model.ReasonOpenDispatch
				}
			}
		case KindDecl:
			for _, a := range []*Adj{&gr.Fwd, &gr.Rev} {
				a.Edges(v, graphaccess.FamLink, func(e uint32) {
					if globalKinds[a.Kind[e]] {
						gr.Flags[v] |= FlagGlobal
					}
				})
			}
		}
	}
	gr.bodilessFlags()
	gr.behindFlags()
	for _, f := range gr.fns {
		if f != nil && !f.absent {
			gr.indirectFlags(f)
		}
	}
	gr.calledIndirectlyFlags()
	for _, f := range gr.fns {
		if f != nil && !f.absent {
			gr.callsBackFlags(f)
		}
	}
	if err := gr.controlFlags(); err != nil {
		return err
	}
	// an Extract of a call is open, or configuration, as its call is
	const asCall = FlagOpenDispatch | FlagConfigKey | FlagConfigDynamic
	for n, k := range gr.Kinds {
		if k != KindValue || gr.Op[n] != model.OpExtract {
			continue
		}
		gr.Rev.Edges(uint32(n), graphaccess.FamOperand, func(e uint32) {
			if c := gr.Rev.To[e]; gr.Rev.Slot[e] == 0 && gr.Flags[c]&asCall != 0 {
				gr.Flags[n] |= gr.Flags[c] & asCall
				gr.Why[n] = gr.Why[c]
			}
		})
	}
	return nil
}

// nodeColumns fills the per-node columns: kind, owner, op kind and flags. It fails on a creation op whose kind or
// form heldInPlace has no rule for.
func (gr *Graph) nodeColumns(ctx context.Context, lim *capacity.Limits) error {
	n := gr.similarityBases(int(gr.declBase) + len(gr.decl))
	n = gr.persistBases(uint32(gr.structureBases(uint32(n))))
	gr.Kinds = make([]Kind, n)
	gr.Owner = make([]uint32, n)
	gr.Op = make([]model.OpKind, n)
	gr.Flags = make([]Flag, n)
	gr.Why = make([]model.Reason, n)
	gr.Exit = make([]model.ExitKind, n)
	for c := range gr.cl.Nodes.Unit {
		gr.Kinds[c], gr.Owner[c] = KindCallable, uint32(c)
	}
	for c, f := range gr.fns {
		if f == nil {
			continue
		}
		for k, kind := range localKinds {
			for i := uint32(0); i < f.n[k]; i++ {
				gr.Kinds[f.off[k]+i], gr.Owner[f.off[k]+i] = kind, uint32(c)
			}
		}
		o := &f.b.Ops
		for i, k := range o.Kind {
			if err := knownOpKind(k); err != nil {
				return fmt.Errorf("memgraph: op %d of callable %d: %w", i, c, err)
			}
			gr.Op[f.value(uint32(i))] = k
			if a := model.ElemAccess(o.Sub[i]); k == model.OpElemRead && (a == model.ElemMapIndex || a == model.ElemMapIndexOk) {
				gr.Flags[f.value(uint32(i))] |= FlagMapMiss
			}
			if (k == model.OpOpaqueValue || k == model.OpOpaqueCall) && uint32(o.A[i]) < uint32(len(f.b.Opaques.Reason)) {
				gr.Why[f.value(uint32(i))] = f.b.Opaques.Reason[o.A[i]]
			}
		}
		for blk, e := range f.b.Blocks.Exit {
			gr.Exit[f.block(model.BlockIx(blk))] = e
		}
		if f.absent {
			for i := uint32(0); i < f.n[0]; i++ {
				gr.Flags[f.value(i)] |= FlagAbsent
			}
			continue
		}
		in := &f.d.In
		nops := uint32(len(o.Kind))
		for r := range f.d.Merges.Block {
			sp := f.d.Merges.In[r]
			for k := sp.Off; k < sp.Off+sp.N; k++ {
				if in.Value[k] == model.NoIndex {
					gr.Flags[f.value(nops+uint32(r))] |= FlagZeroIn
				}
			}
		}
		for r, op := range f.x.Gaps.Op {
			gr.Flags[f.value(uint32(op))] |= FlagGap
			gr.Why[f.value(uint32(op))] = f.x.Gaps.Reason[r]
		}
		gr.awaitFlags(f)
		for k := uint32(0); k < f.n[8]; k++ {
			if f.passed[k].pass == model.PassIndex {
				gr.Flags[f.off[8]+k] |= FlagLibMade // the index object the call makes in its result's elements
				continue
			}
			gr.Flags[f.off[8]+k] |= FlagLibBelow // a library's read below an operand it passes on (spec 8 §4.1a)
		}
		l := &f.x.Library
		var made map[[2]uint32]bool    // (call op, result slot) of a result row with no input
		absent := map[[2]uint32]bool{} // (call op, result slot) of a result row from an argument the call does not pass
		below := map[[2]uint32]bool{}  // (call op, result slot) of a result row passing what its operand points at
		for r := range l.Call {
			if resultLoad(l, r) {
				below[[2]uint32{uint32(l.Call[r]), l.To[r]}] = true
				if l.To[r] == 0 {
					gr.Flags[f.value(uint32(l.Call[r]))] |= FlagLibBelow
				}
			}
			if l.End[r] == model.EndResult && l.Pass[r] == model.PassAbsent {
				absent[[2]uint32{uint32(l.Call[r]), l.To[r]}] = true
				if l.To[r] == 0 {
					gr.Flags[f.value(uint32(l.Call[r]))] |= FlagLibAbsent
				}
			}
			if l.End[r] == model.EndResult && l.From[r] == model.NoIndex && l.Pass[r] != model.PassIndex && l.Pass[r] != model.PassSiteState {
				// a site state's value is no value the library makes: its initial value's rows and what its setter's
				// calls write (the site-state payloads) are its sources
				gr.Flags[f.value(uint32(l.Call[r]))] |= FlagLibMade
				if made == nil {
					made = map[[2]uint32]bool{}
				}
				made[[2]uint32{uint32(l.Call[r]), l.To[r]}] = true
			}
		}
		for r, k := range f.x.Objects.Kind {
			op := uint32(f.x.Objects.Op[r])
			if k != model.ObjAlloc || op >= nops {
				continue
			}
			held, err := heldInPlace(o.Kind[op], o.Sub[op])
			if err != nil {
				return fmt.Errorf("memgraph: callable %d, op %d: %w", c, op, err)
			}
			if held {
				gr.Flags[f.value(op)] |= FlagHeldInPlace
			}
		}
		// a multi-result call's result is its Extract of that slot (an op's value is its op index): the row's
		// end is stated there, not at the tuple, and only for the slot the row names
		if len(made) > 0 || len(below) > 0 || len(absent) > 0 {
			for i, k := range o.Kind {
				if k != model.OpExtract {
					continue
				}
				if made[[2]uint32{uint32(o.A[i]), uint32(o.B[i])}] {
					gr.Flags[f.value(uint32(i))] |= FlagLibMade
				}
				if below[[2]uint32{uint32(o.A[i]), uint32(o.B[i])}] {
					gr.Flags[f.value(uint32(i))] |= FlagLibBelow
				}
				if absent[[2]uint32{uint32(o.A[i]), uint32(o.B[i])}] {
					gr.Flags[f.value(uint32(i))] |= FlagLibAbsent
				}
			}
		}
	}
	for i, k := range gr.decl {
		gr.Kinds[gr.declBase+uint32(i)], gr.Owner[gr.declBase+uint32(i)] = k.Plane, model.NoIndex
		if k.Unit == model.NoIndex && k.Plane != KindFallback && k.Plane != KindValueSet { // neither is a declaration
			gr.Flags[gr.declBase+uint32(i)] |= FlagOutside
		}

		if gr.globals[gr.declBase+uint32(i)] {
			gr.Flags[gr.declBase+uint32(i)] |= FlagGlobal // a package variable no code reads or writes too (variables.go)
			// a read-only binding whose value is a literal holds no member a call could write; one holding an object
			// (const s = new Set(...)) still has contents any code reaching the object may change
			if _, lit := gr.declValues[gr.declBase+uint32(i)]; gr.readOnly[gr.declBase+uint32(i)] && lit {
				gr.Flags[gr.declBase+uint32(i)] |= FlagReadOnly
			}
		}
		if outside, ok := gr.constants[gr.declBase+uint32(i)]; ok {
			gr.Flags[gr.declBase+uint32(i)] |= FlagConstant | FlagReadOnly // every read of it is of its declared value, an object too
			if outside {
				gr.Flags[gr.declBase+uint32(i)] |= FlagConstOutside
			}
		}
	}
	gr.similarityColumns()
	gr.persistColumns()
	if err := gr.structureColumns(ctx); err != nil {
		return err
	}
	for _, k := range gr.Kinds {
		gr.Stats.Nodes[k]++
	}
	return gr.checkHeldAttrs(ctx, lim)
}

// heldInPlace reports whether the value of a creation op of kind k and form sub IS the object it creates, held in
// place (spec 8 §8): an aggregate — a struct literal's value, an array literal, a zero or literal aggregate, a slice
// copied into an array, an aggregate boxed into an interface (a copy of the operand's cells, which the operand's own
// origins already state). The address of a fresh object (&T{…}, new), a slice, map or channel, an append's array and
// a fresh string conversion are references: the value's origin is the allocation itself, and what the object holds
// is reached by its memory rows. An op that creates no object, or a form with no rule here, is an error (lane rule
// 1): a creation never defaults to either side.
func heldInPlace(k model.OpKind, sub uint8) (bool, error) {
	switch k {
	case model.OpConstructObject:
		switch model.ObjectForm(sub) {
		case model.ObjectValue:
			return true, nil
		case model.ObjectPointer, model.ObjectNew:
			return false, nil
		case model.ObjectInvalid:
		}
	case model.OpConstructCollection:
		switch model.CollectionForm(sub) {
		case model.CollectionArrayLiteral:
			return true, nil
		case model.CollectionSliceLiteral, model.CollectionMapLiteral, model.CollectionMakeSlice, model.CollectionMakeMap,
			model.CollectionVariadic:
			return false, nil
		case model.CollectionInvalid:
		}
	case model.OpLiteral, model.OpZero:
		return true, nil // an aggregate constant or zero value created in place
	case model.OpChanMake, model.OpAppend:
		return false, nil
	case model.OpConvert:
		switch model.ConvertKind(sub) {
		case model.ConvertSliceToArray, model.ConvertToInterface:
			return true, nil
		case model.ConvertStringToBytes, model.ConvertStringToRunes:
			return false, nil
		case model.ConvertInvalid, model.ConvertValue, model.ConvertReinterpret, model.ConvertBytesToString,
			model.ConvertRunesToString, model.ConvertIntToString, model.ConvertSliceToArrayPointer, model.ConvertTypeOnly,
			model.ConvertCoerce:
		}
	case model.OpInvalid, model.OpParam, model.OpCaptureIn, model.OpDefine, model.OpAssign, model.OpUse,
		model.OpGlobalRead, model.OpGlobalWrite, model.OpFieldRead, model.OpFieldWrite, model.OpElemRead, model.OpElemWrite,
		model.OpCopyElems, model.OpInvalidate, model.OpCall, model.OpExtract, model.OpOperator, model.OpSlice,
		model.OpTypeAssert, model.OpClosure, model.OpFuncRef, model.OpAddrLocal, model.OpAddrGlobal, model.OpAddrField,
		model.OpAddrElem, model.OpLoad, model.OpStore, model.OpIterNext, model.OpIterKey, model.OpIterElem, model.OpRecover,
		model.OpChanSend, model.OpChanRecv, model.OpChanClose, model.OpMerge, model.OpOpaqueValue, model.OpOpaqueStmt,
		model.OpCleanup, model.OpAwait, model.OpYield, model.OpCatch, model.OpOpaqueCall, model.OpCopyMembers,
		model.OpIterDerived:
	}
	return false, fmt.Errorf("an allocation's op %v (sub %d) has no rule for whether its value holds the object in place", k, sub)
}

// directFallback reports value v a call whose callee is a function reference (not a value: no indirect call) and
// whose row is a fallback node: a method call naming the method only.
func (gr *Graph) directFallback(v uint32) bool {
	f, i, ok := gr.opOf(v)
	if !ok || f.b.Ops.Kind[i] != model.OpCall {
		return false
	}
	if c := uint32(f.b.Ops.A[i]); c >= uint32(len(f.b.Ops.Kind)) || f.b.Ops.Kind[c] != model.OpFuncRef {
		return false
	}
	return gr.hasFallback(v)
}

// openDispatch reports whether call-layer node x is a dispatch node whose candidate set is open, or
// names no repository callable (every implementation is outside the repository).
func (gr *Graph) openDispatch(x uint32) bool {
	if !gr.candidateNode(x) {
		return false
	}
	if gr.cl.Nodes.Compl[x] == model.CompletenessOpen {
		return true
	}
	some := false
	// whether the node names any repository candidate at all: its own fact, every candidate
	gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) { some = some || gr.Fn(gr.Fwd.To[r]) })
	return !some
}

// knownOpKind fails on an op kind the model states no schema for (OpInvalid, or a kind past the model this reader is
// built with): every rule and table of the reader reads an op through its kind's schema, so an op whose kind it does
// not know would match no rule, silently. A kind the model adds is listed in the reader's op-kind switches by the
// conformance check (R3, exhaustive switches over model enums).
func knownOpKind(k model.OpKind) error {
	if _, ok := model.OpSchemaOf(k); !ok {
		return fmt.Errorf("an op of kind %d, which the model states no schema for", k)
	}
	return nil
}
