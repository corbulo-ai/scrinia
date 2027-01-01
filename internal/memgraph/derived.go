package memgraph

import (
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The value-flow families are joins of stored rows made once at load, so that a question is a traversal over edges
// and nothing else (each in the value's direction: source → the value it makes), numbered in this file's fixed
// range 30–39 (famCount bounds them) and registered in the init below:
//   - FamRet: a callee's result slot → each value of the caller's call taking that slot (the call op for slot 0, each
//     Extract of the slot); from the call's VResultCall rows and, through a dispatch node its call row
//     names, from every candidate of that node (the call layer's rows: those rows are no held row, the dispatch hubs
//     bind them when a reader steps the family, dispatch_hub.go). Slot is the call op's node (the site).
//   - FamArg: an argument value → the callee's parameter; from VArgParam / VReceiverParam rows (the operands they
//     name, placed by argRowBindings: the row's position under model.ArgIndexMask, its rest-element and from-spread
//     flags, an implicit call's ImplicitOperands, a method expression's receiver argument, a method value's Bound
//     operand) and, through a dispatch node, every candidate's parameter by position
//     (positionalBindings; bound by the dispatch hubs, as FamRet's); a KCallback row's operand (Aux) → the receiver of the method it names. An element
//     binding is marked in Aux (AuxArgRestElement, AuxArgSpreadElement, argrows.go). Slot is the site (the row's op).
//     The results of an implicit call (an accessor's getter) come back to its op as FamRet rows, as a call's do.
//   - FamLibFlow: a library call's operand → each value of the call taking the result slot its rule row names.
//   - FamMemValue: what a definition writes → its memory node M(MemDef, op, variable): the op's stored operand (at a
//     map element write's map-key node, its key operand); the
//     op's own value for a whole cell an op defines without one (a parameter or capture whose storage is a cell);
//     a library call's operand its memory row writes through.
//   - FamInBlock: an op's value → its block (Blocks.Ops), Slot its position there. FamGuardOf: a block → each branch block deciding it (the
//     derived guard chain), Aux the successor taken and Kind its side: the deciding block's Succs kind at that
//     position (CTrue, CFalse, CSelectArm, CDefault), so a Select's arm 0 is never a Branch's true side. It is a
//     view over the stored guard table, made when a question steps it (guard_view.go); no row of it is held.
//   - FamGuardSubject: a Branch block → each value its typed predicate tests (Preds: every row's Subject and Other,
//     through Not/And/Or children): what decides the condition. A comparison's constant is no value, so no row. A
//     row naming no tested value (PredUntyped, or a kind this reader does not know) → the condition value itself
//     (Blocks.Args). Aux guardIterTest on a PredIterMore row's edges (a range loop's own test; the description rule
//     decides what to do with it).
//   - FamLibLoad: a library load's memory node → each value taking the load row's result slot (libload.go, spec 8
//     §5.2): the call's hop nodes on the declared cell's variable and on its context variables. Slot is the call. An
//     await's: its read's memory nodes, or the values a library settles the promises it awaits to (their calls'
//     index objects, KindLibPassed: await.go) → the await. Slot is the await.
//   - FamElemsWrite: a store's memory node of its own variable → the elements node of the declaration holding the
//     collection or channel (its VElemStore/VChanSend link row re-shaped; elemswrite.go, spec 8 §3.2). Kind the row's.
//   - FamElemsCopy: the memory node of the elements a copy (OpCopyElems) writes → each memory node of the elements it
//     reads (the op's own hops): what the copied elements hold, which has no one value operand.
const (
	FamRet graphaccess.Family = 30 + iota
	FamArg
	FamLibFlow
	FamMemValue
	FamInBlock
	FamGuardOf
	FamGuardSubject
	FamLibLoad
	FamElemsWrite
	FamElemsCopy
)

// FamPackValue is a call's trailing argument → the element memory of the slice the call packs them into for a
// variadic parameter (an OpConstructCollection of form CollectionVariadic, its Elems operands): what an element of
// the packed slice holds, read backward (origins). Forward questions follow the arguments into the callee by the
// call's rest-element argument rows instead, so it is no FamMemValue row.
const FamPackValue graphaccess.Family = 123

func init() {
	Families = append(Families, FamPackValue)
	familyNames[FamPackValue] = "pack-value"
}

// The low bits of a library row's Aux (graphaccess.FamLibrary; its top byte is the row's model.LibraryEnd): the
// row's To (auxLibTo), AuxLibPart on a row writing the elements or keys of an object (model.PartStore), and
// AuxLibElement on a row whose source is an element or a key of its operand (PassElement, PassKey): the row reads
// those cells, never the operand's own value.
const (
	AuxLibPart    = uint32(1) << 23
	AuxLibElement = uint32(1) << 22
	auxLibTo      = AuxLibElement - 1
)

// The bits of a lib-flow row's Aux: its source's place in the text the call composes (AcrossLibrary.Part).
const (
	auxPlaced   = uint32(1) << 31 // the source is value part (Aux & auxPartMask) of the text
	auxTemplate = uint32(1) << 30 // the source is the text's format
	auxPartMask = auxTemplate - 1
	// auxMemberOpen marks a lib-flow edge into a member of an object a library made: what else the library puts there is not stated
	auxMemberOpen = uint32(1) << 29
)

func init() {
	Families = append(Families, FamRet, FamArg, FamLibFlow, FamMemValue, FamInBlock, FamGuardOf, FamGuardSubject, FamLibLoad, FamElemsWrite,
		FamElemsCopy)
	familyNames[FamRet] = "ret"
	familyNames[FamArg] = "arg"
	familyNames[FamLibFlow] = "lib-flow"
	familyNames[FamMemValue] = "mem-value"
	familyNames[FamInBlock] = "in-block"
	familyNames[FamGuardOf] = "guard-of"
	familyNames[FamGuardSubject] = "guard-subject"
	familyNames[FamLibLoad] = "lib-load"
	familyNames[FamElemsWrite] = "elems-write"
	familyNames[FamElemsCopy] = "elems-copy"
}

// callKinds are the call family's link edge kinds a call op's row to its callee has.
var callKinds = map[model.EdgeKind]bool{model.EdgeKStatic: true, model.EdgeKInterface: true, model.EdgeKFuncValue: true,
	model.EdgeKCallback: true, model.EdgeKReflect: true, model.EdgeKLinked: true}

// callFlags are a link row's call flags (model.AuxDefer, AuxSpawn, AuxCreation …), as link's layerAux gives them: none
// for a library's call of a repository callable (EdgeKCallback), whose aux is the operand slot it is passed at.
func callFlags(kind model.EdgeKind, aux uint32) uint32 {
	if kind == model.EdgeKCallback {
		return 0
	}
	return aux
}

// storedOperand is the operand slot an op stores (its RoleStored operand among A, B, C).
func storedOperand(k model.OpKind) (uint32, bool) {
	return roleOperand(k, model.RoleStored)
}

// keyOperand is the operand slot naming the element an op writes (its RoleKey operand among A, B, C): what a map
// element write puts in the map's keys (spec 8 §3.2).
func keyOperand(k model.OpKind) (uint32, bool) {
	return roleOperand(k, model.RoleKey)
}

// roleOperand is the slot of an op's operand of role r among A, B, C.
func roleOperand(k model.OpKind, r model.OperandRole) (uint32, bool) {
	sc, ok := model.OpSchemaOf(k)
	if !ok {
		return 0, false
	}
	for i, s := range []model.OperandSlot{sc.A, sc.B, sc.C} {
		if s.Role == r {
			return uint32(i), true
		}
	}
	return 0, false
}

// resultConsumers gives, for callable f, the nodes taking result slot of a call op of f: the call's own value (slot
// 0) and each OpExtract of that slot.
func resultConsumers(f *fnInfo) func(call, slot uint32) []uint32 {
	return consumersOf(f, callExtracts(f))
}

// callExtracts are callable f's OpExtract ops by the call op they take a result slot of, in op order.
func callExtracts(f *fnInfo) map[uint32][]uint32 {
	o := &f.b.Ops
	nops := uint32(len(o.Kind))
	extracts := map[uint32][]uint32{} // call op → its Extract ops
	for i, k := range o.Kind {
		if k == model.OpExtract && uint32(o.A[i]) < nops {
			extracts[uint32(o.A[i])] = append(extracts[uint32(o.A[i])], uint32(i))
		}
	}
	return extracts
}

// consumersOf is resultConsumers over f's Extract ops by call (callExtracts).
func consumersOf(f *fnInfo, extracts map[uint32][]uint32) func(call, slot uint32) []uint32 {
	o := &f.b.Ops
	return func(call, slot uint32) []uint32 {
		var cs []uint32
		if slot == 0 {
			cs = append(cs, f.value(call))
		}
		for _, e := range extracts[call] {
			if uint32(o.B[e]) == slot {
				cs = append(cs, f.value(e))
			}
		}
		return cs
	}
}

// fnFlowRows appends callable f's value-flow rows to out (the joins of each op charged to FamRet on clock).
func (gr *Graph) fnFlowRows(out []row, f *fnInfo, clock *famClock) []row {
	b := f.b
	o := &b.Ops
	nops := uint32(len(o.Kind))
	// placed are the stored places in a text (AcrossLibrary.Part) of the library rows into a result, by call op and
	// source slot: the lib-flow rows carry them (auxPlaced, auxTemplate)
	placed := map[[2]uint32]uint32{}
	if lb := &f.x.Library; len(lb.Part) == len(lb.Call) {
		for r, c := range lb.Call {
			if lb.End[r] == model.EndResult && lb.Part[r] != model.NoPart {
				placed[[2]uint32{uint32(c), lb.From[r]}] = lb.Part[r]
			}
		}
	}
	extracts := callExtracts(f)
	consumers := consumersOf(f, extracts)
	f.dispatch = nil
	operand := func(op, s uint32) (uint32, bool) {
		v, ok := b.CallOperand(model.OpIx(op), s)
		if !ok || uint32(v) >= nops {
			return 0, false
		}
		return f.value(uint32(v)), true
	}
	clock.mark(FamInBlock)
	for blk, sp := range b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			out = append(out, row{from: f.value(i), to: f.block(model.BlockIx(blk)), fam: FamInBlock, slot: i - sp.Off})
		}
	}
	clock.mark(FamGuardSubject)
	out = guardSubjectRows(out, f, nops)
	clock.mark(FamLibFlow)
	out = gr.libraryPartRows(out, f)
	clock.mark(FamRet)
	for i := uint32(0); i < nops; i++ {
		v := f.value(i)
		out = gr.elemsWriteRows(out, f, i, v)
		implicit := gr.implicitCall(v)
		var sh *callShape
		shape := func() *callShape {
			if sh == nil {
				s := shapeOf(b, i, implicit)
				sh = &s
			}
			return sh
		}
		if o.Kind[i] == model.OpCall || implicit {
			out = gr.callFlowRows(out, i, v, shape(), consumers, operand)
			if gr.isDispatchSite(v) {
				// its rows binding each candidate are the hubs' (dispatch_hub.go)
				f.dispatch = append(f.dispatch, &dispatchSite{f: f, i: i, sh: *shape(), ext: extracts[i]})
			}
		}
		if o.Kind[i] == model.OpCall {
			out = gr.libLoadRows(out, f, i, v, consumers)
			out = gr.libPassedRows(out, f, i, v)
		}
		if o.Kind[i] == model.OpAwait {
			out = gr.awaitLoadRows(out, f, i, v)
		}
		if o.Kind[i] == model.OpConstructObject {
			out = gr.constructedMembers(out, f, i, v)
		}
		if c, ok := gr.libPart(f, i); ok {
			// a field read of what a library call made, nothing written since: a part of the call's result
			out = append(out, row{from: f.value(c), to: v, fam: FamLibFlow, compl: model.CompletenessExact})
		}
		// the rows whose source is this op: arguments and receivers of calls (an implicit call's from its
		// ImplicitOperands) and of method values, placed by argRowBindings (argrows.go)
		gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
			kind, p := gr.Fwd.Kind[k], gr.Fwd.To[k]
			if kind != model.EdgeVArgParam && kind != model.EdgeVReceiverParam || gr.Kinds[p] != KindValue {
				return
			}
			if _, counted := gr.argCounts[v]; counted && kind == model.EdgeVArgParam && gr.Fwd.Aux[k]&model.AuxYield == 0 {
				out = gr.bindsRow(out, v, p, gr.Fwd.Aux[k], gr.Fwd.Compl[k]) // the parameter a call's argument binds (signatures.go)
			}
			// a row argRowError names binds nothing here and fails the load in argRowsCheck
			argRowBindings(shape(), kind, gr.Fwd.Aux[k], func(slot, elem uint32, candidate bool) {
				a, ok := operand(i, slot)
				if slot == noSlot {
					a, ok = f.value(uint32(sh.recvOp)), uint32(sh.recvOp) < nops
				}
				if ok {
					out = append(out, row{from: a, to: p, fam: FamArg, slot: v, kind: kind, aux: elem | openRowBit(gr.Fwd.Compl[k]),
						compl: candidateCompl(gr.Fwd.Compl[k], candidate), reason: gr.Fwd.Reason[k]})
				}
			})
		})
		if o.Kind[i] == model.OpCall {
			out = partStoreRows(out, f, i, v)
		}
		gr.Fwd.Edges(v, graphaccess.FamLibrary, func(k uint32) {
			end, to := model.LibraryEnd(gr.Fwd.Aux[k]>>24), gr.Fwd.Aux[k]&auxLibTo
			if gr.Fwd.Aux[k]&AuxLibPart != 0 {
				return // into the elements or keys of an object: the call's part store (partStoreRows)
			}
			switch end {
			case model.EndResult:
				if gr.Fwd.Aux[k]&AuxLibElement != 0 {
					return // an element or key of the operand: a library load (libLoadRows), never the operand itself
				}
				aux := uint32(0)
				if p, ok := placed[[2]uint32{i, gr.Fwd.Slot[k]}]; ok {
					aux = auxPlaced | p&auxPartMask
					if p == model.PartTemplate {
						aux = auxTemplate
					}
				}
				for _, c := range consumers(i, to) {
					out = append(out, row{from: gr.Fwd.To[k], to: c, fam: FamLibFlow, slot: to, aux: aux, compl: gr.Fwd.Compl[k]})
				}
			case model.EndMemory:
				// a declared-cell store lands on its cell, never on the call's other-code node or another cell's
				// (spec 8 §5.2): those are written by the call's other rows, or by none
				keep, cell := libCellParts(f.x, i, gr.Fwd.Slot[k], to)
				if !cell && writesBytes(f.b, i, to) {
					// bytes land on the variables of bytes; which other cells the call's other code may write them into, a
					// question asks at the cell, of the objects it may be of (libraryWrites)
					keep, cell = func(p uint32) bool {
						k := f.x.Partitions.Kind[p]
						return k == model.PartitionDeref || k == model.PartitionElem
					}, true
				}
				src := gr.Fwd.To[k]
				if p, ok := fieldFromSource(f, i, gr.Fwd.Slot[k], to); ok {
					src = p // the declared cell the row loads below the operand, not the operand
				}
				gr.Fwd.Edges(v, FamMemDef, func(d uint32) {
					if !cell || keep(gr.Fwd.Slot[d]) {
						out = append(out, row{from: src, to: gr.Fwd.To[d], fam: FamMemValue, kind: model.EdgeVCatalogueHop})
					}
				})
				for _, s := range libWrittenSets(f.x, i, to) {
					out = append(out, row{from: src, to: f.off[4] + uint32(s), fam: FamLibWritten, slot: v})
				}
				// a write through a package variable's address (flag.StringVar(&addr, …)): link's rows name the
				// address as the variable's writer, so what the call writes there comes back to the address
				if a, ok := operand(i, to); ok {
					if g, ok := gr.globalAddress(f, a); ok {
						out = append(out, row{from: src, to: g, fam: FamLibFlow, slot: to, compl: gr.Fwd.Compl[k]})
					}
					// a library's constructor whose rule makes the whole object of an argument (new URL(text), new File(name)): the
					// object is that argument in another form, so what it is made of is where the object comes from
					if !cell && to == 1 && gr.constructedOf(f, i, gr.Fwd.Slot[k], a) {
						out = append(out, row{from: src, to: a, fam: FamLibFlow, slot: to, compl: gr.Fwd.Compl[k]})
					}
				}
			case model.LibraryEndInvalid, model.EndCallback, model.EndCallbackParam, model.EndCallbackResult, model.EndMethod, model.EndIndex, model.EndRead:
			}
		})
		stored, hasStored := storedOperand(o.Kind[i])
		key, hasKey := keyOperand(o.Kind[i])
		call := o.Kind[i] == model.OpCall || o.Kind[i] == model.OpOpaqueCall
		if o.Kind[i] == model.OpCopyElems || o.Kind[i] == model.OpAppend && o.Flags[i]&model.OpSpread != 0 {
			// the elements a copy, or an append's spread last operand (append(xs, ys...)), copies: the cells it reads
			gr.Fwd.Edges(v, FamMemDef, func(k uint32) {
				gr.Fwd.Edges(v, graphaccess.FamHops, func(h uint32) {
					out = append(out, row{from: gr.Fwd.To[k], to: gr.Fwd.To[h], fam: FamElemsCopy})
				})
			})
		}
		gr.Fwd.Edges(v, FamMemDef, func(k uint32) {
			m := gr.Fwd.To[k]
			switch {
			case hasStored && hasKey && f.x.Partitions.Kind[gr.Fwd.Slot[k]] == model.PartitionMapKey:
				// a map element write puts its key, not its value, in the map's keys
				if a, ok := operand(i, key); ok {
					out = append(out, row{from: a, to: m, fam: FamMemValue})
				}
			case hasStored:
				if a, ok := operand(i, stored); ok {
					out = append(out, row{from: a, to: m, fam: FamMemValue})
				}
			case o.Kind[i] == model.OpConstructCollection && model.CollectionForm(o.Sub[i]) == model.CollectionVariadic &&
				f.x.Partitions.Kind[gr.Fwd.Slot[k]] == model.PartitionElem:
				// the slice a call packs its trailing arguments into: its elements are the Elems operands (Extra)
				for x := uint32(0); x < o.Extra[i].N; x++ {
					if a, ok := operand(i, 3+x); ok {
						out = append(out, row{from: a, to: m, fam: FamPackValue})
					}
				}
			case o.Kind[i] == model.OpAppend && f.x.Partitions.Kind[gr.Fwd.Slot[k]] == model.PartitionElem:
				// an append writes its element operands (Extra) into the array's elements; a spread last operand's
				// elements are copied (FamElemsCopy reads the array they come from), never the operand itself
				xs := o.Extra[i].N
				if o.Flags[i]&model.OpSpread != 0 && xs > 0 {
					xs--
				}
				for x := uint32(0); x < xs; x++ {
					if a, ok := operand(i, 3+x); ok {
						out = append(out, row{from: a, to: m, fam: FamMemValue})
					}
				}

			case !call && o.Kind[i] != model.OpConstructObject && f.x.Partitions.Kind[gr.Fwd.Slot[k]] == model.PartitionDeref:
				// (a creation's write holds the state it makes the object with, no value: its zero_value end)
				out = append(out, row{from: v, to: m, fam: FamMemValue})
			}
		})
	}
	return gr.localCallRows(out, f, consumers, operand)
}

// callFlowRows appends the result rows and the library callback's receiver rows of call op i (node v, shape sh): a call
// op, or an op the language runs a callable for (an implicit call: its results come back to the op itself). Through a
// dispatch node it appends only the binding rows of each candidate: the argument and result rows are the dispatch
// hubs' (dispatch_hub.go), held once per site and once per candidate, not per site × candidate.
func (gr *Graph) callFlowRows(out []row, i, v uint32, sh *callShape, consumers func(call, slot uint32) []uint32,
	operand func(op, s uint32) (uint32, bool)) []row {
	gr.Rev.Edges(v, graphaccess.FamLink, func(k uint32) {
		s := gr.Rev.To[k]
		if gr.Rev.Kind[k] != model.EdgeVResultCall || gr.Kinds[s] != KindSlot {
			return
		}
		for _, c := range consumers(i, gr.Rev.Aux[k]) {
			out = append(out, row{from: s, to: c, fam: FamRet, slot: v, kind: model.EdgeKStatic, aux: openRowBit(gr.Rev.Compl[k]),
				compl: gr.Rev.Compl[k], reason: gr.Rev.Reason[k]})
		}
	})
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		x := gr.Fwd.To[k]
		if gr.Fwd.Kind[k] != model.EdgeKCallback || !gr.Fn(x) {
			return
		}
		// a library call that calls a method of its operand Aux (link's row names the method): that operand is
		// the method's receiver
		if tf := gr.fns[x]; tf.recv != model.NoIndex {
			if a, ok := operand(i, gr.Fwd.Aux[k]); ok {
				out = append(out, row{from: a, to: tf.value(tf.recv), fam: FamArg, slot: v, kind: model.EdgeKCallback,
					aux: openRowBit(gr.Fwd.Compl[k]), compl: gr.Fwd.Compl[k], reason: gr.Fwd.Reason[k]})
			}
		}
	})
	// the result and argument rows binding each candidate of a dispatch node are the hubs' (dispatch_hub.go); the
	// binding rows stay per candidate
	if _, counted := gr.argCounts[v]; !counted {
		return out
	}
	gr.dispatchCandidates(v, func(tf *fnInfo, _ model.EdgeKind, _ model.Completeness, _, _ model.Reason, reach uint8, back uint32) {
		row := rowShape(*sh, back)
		positionalBindings(&row, tf, 0, func(pos, slot, _ uint32, _ bool) {
			for j, s := range row.args {
				if s == slot { // the parameter the call's argument j binds (signatures.go)
					out = gr.bindsRowAt(out, v, tf.value(tf.params[pos]), uint32(j), true, reach)
				}
			}
		})
	})
	return out
}

// guardIterTest is the Aux bit of a FamGuardSubject edge built from a PredIterMore row.
const guardIterTest uint32 = 1

// guardSubjectRows appends f's FamGuardSubject rows: each Branch block → the values its predicate rows test. A row
// that names no tested value — PredUntyped, or a kind whose row fills no Subject, Other or Children (a form this
// reader does not know) — is decided by the condition value itself: that row is never dropped.
func guardSubjectRows(out []row, f *fnInfo, nops uint32) []row {
	b, pr := f.b, &f.d.Preds
	for blk, root := range pr.Root {
		if root == model.NoIndex || b.Blocks.Exit[blk] != model.ExitBranch {
			continue
		}
		from := f.block(model.BlockIx(blk))
		var visit func(r uint32)
		visit = func(r uint32) {
			var aux uint32
			if pr.Kind[r] == model.PredIterMore {
				aux = guardIterTest
			}
			to := func(x uint32) bool {
				if x == model.NoIndex || x >= nops {
					return false
				}
				out = append(out, row{from: from, to: f.value(x), fam: FamGuardSubject, aux: aux})
				return true
			}
			named := false
			if pr.Kind[r] != model.PredUntyped {
				named = to(pr.Subject[r])
				named = to(pr.Other[r]) || named
				sp := pr.Children[r]
				for _, c := range pr.Child[sp.Off : sp.Off+sp.N] {
					named = true
					visit(c)
				}
			}
			if !named {
				if args := b.Blocks.Args[blk]; args.N > 0 {
					to(uint32(b.Operands[args.Off]))
				}
			}
		}
		visit(root)
	}
	return out
}

// constructedOf reports whether library call i of f is made on object a where a is made (a constructor's call, or a method's on a new
// object), and its rule derives the whole of a from the value in operand slot from.
func (gr *Graph) constructedOf(f *fnInfo, i, from, a uint32) bool {
	if op := a - f.off[0]; int(op) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[op] != model.OpConstructObject {
		return false
	}
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, i)
	for n := lo; n < hi; n++ {
		if l.End[n] == model.EndMemory && l.From[n] == from && l.To[n] == 1 && l.How[n] == model.HowDerived && l.Pass[n] == model.PassValue &&
			l.Flags[n]&(model.LibPartElem|model.LibPartKey|model.LibFieldPath|model.LibFieldFrom) == 0 {
			return true
		}
	}
	return false
}

// constructedMembers appends the rows of the members of the object that op c of f makes (value v), where a library's constructor is called on it
// and no constructor of the repository: a member that the program never sets is then not unset, the constructor made it. The row goes to each
// read of a member, and to the member's cell as the creation leaves it: from the argument that the rule puts into the member of that name
// (new Error(text).message), else from the object, whose own rows say what it is made of (new URL(text).href).
func (gr *Graph) constructedMembers(out []row, f *fnInfo, c, v uint32) []row {
	ctor, made := gr.libraryConstructor(f, c)
	if !made {
		return out
	}
	open := gr.constructedOpen(f, c, ctor)
	add := func(name string, to uint32) {
		if put, told := memberArgs(f, ctor, name); len(put) > 0 {
			for _, a := range put {
				r := row{from: f.value(a), to: to, fam: FamLibFlow, compl: model.CompletenessExact}
				if !told {
					r.aux, r.compl, r.reason = auxMemberOpen, model.CompletenessOpen, model.ReasonOutsideCode
				}
				out = append(out, r)
			}
			return
		}
		r := row{from: v, to: to, fam: FamLibFlow, compl: model.CompletenessExact}
		if open {
			r.aux, r.compl, r.reason = auxMemberOpen, model.CompletenessOpen, model.ReasonOutsideCode
		}
		out = append(out, r)
	}
	names := map[uint32]string{} // by the variable of a member's cells
	for i, k := range f.b.Ops.Kind {
		if k != model.OpFieldRead || !objectOf(f, uint32(i), 0, c) {
			continue
		}
		name := memberName(f, uint32(i))
		add(name, f.value(uint32(i)))
		if rd, ok := cellbind.ReadRow(f.x, uint32(i)); ok {
			sp := f.x.Reads.Hops[rd]
			for h := sp.Off; h < sp.Off+sp.N; h++ {
				names[f.x.Hops.Partition[h]] = name
			}
		}
	}
	gr.Fwd.Edges(v, FamMemDef, func(d uint32) { add(names[gr.Fwd.Slot[d]], gr.Fwd.To[d]) })
	return out
}

// constructedByLibrary reports whether op c of f makes an object that a library's constructor is called on (constructedMembers), and whether
// what the member that read reads holds is then not all told.
func (gr *Graph) constructedByLibrary(f *fnInfo, c, read uint32) (open, made bool) {
	ctor, made := gr.libraryConstructor(f, c)
	if !made {
		return false, false
	}
	if g, i, ok := gr.opOf(read); ok && g == f && f.b.Ops.Kind[i] == model.OpFieldRead {
		if put, told := memberArgs(f, ctor, memberName(f, i)); len(put) > 0 {
			return !told, true
		}
	}
	return gr.constructedOpen(f, c, ctor), true
}

// constructedOpen reports whether what a member of the object op c makes holds is not all told by what the object is made of: the rule of its
// constructor's call ctor does not derive the whole object from every argument, or f sets another member or calls a method of the object,
// from which the library may compute this one.
func (gr *Graph) constructedOpen(f *fnInfo, c, ctor uint32) bool {
	sh := shapeOf(f.b, ctor, false)
	return slices.ContainsFunc(sh.args, func(s uint32) bool { return !gr.constructedOf(f, ctor, s, f.value(c)) }) || changedSince(f, c, ctor)
}

// memberArgs are the values that the rule of constructor call ctor puts into the object's member name: an argument, or what an argument that is
// a literal of f has in its member of that name (new Error(text, {cause})). told is false where such an argument is no literal, or sets no such
// member by name: then the argument itself stands for what is in it.
func memberArgs(f *fnInfo, ctor uint32, name string) (out []uint32, told bool) {
	if name == "" {
		return nil, true
	}
	told = true
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, ctor)
	for n := lo; n < hi; n++ {
		if l.End[n] != model.EndMemory || l.To[n] != 1 || l.From[n] == model.NoIndex || l.Field[n] != fieldKey(name) ||
			l.Flags[n]&(model.LibFieldPath|model.LibFieldFrom|model.LibPartElem|model.LibPartKey) != model.LibFieldPath {
			continue
		}
		a, ok := f.b.CallOperand(model.OpIx(ctor), l.From[n])
		if !ok {
			continue
		}
		if l.Flags[n]&model.LibFieldBoth != 0 {
			if set := literalMember(f, uint32(a), name); len(set) > 0 {
				out = append(out, set...)
				continue
			}
			told = false
		}
		out = append(out, uint32(a))
	}
	return out, told
}

// literalMember are the values that object literal op c of f sets its member name to (nil: c is no literal, or sets none by that name).
func literalMember(f *fnInfo, c uint32, name string) []uint32 {
	o := &f.b.Ops
	if int(c) >= len(o.Kind) || o.Kind[c] != model.OpConstructObject {
		return nil
	}
	var out []uint32
	for i, k := range o.Kind {
		if k == model.OpFieldWrite && uint32(o.A[i]) == c && memberName(f, uint32(i)) == name {
			out = append(out, uint32(o.C[i]))
		}
	}
	return out
}

// memberName is the name of the member that field read i of f reads ("": none).
func memberName(f *fnInfo, i uint32) string {
	s := f.b.Ops.B[i]
	if int(s) >= len(f.b.Syms.Name) || f.b.Syms.Name[s] == model.NoStr {
		return ""
	}
	return f.b.Strings.At(f.b.Syms.Name[s])
}

// objectOf reports whether the value in operand slot of op i of f may be the object op c makes.
func objectOf(f *fnInfo, i, slot, c uint32) bool {
	set, ok := cellbind.OriginSet(f.x, i, slot)
	return ok && cellbind.AnyMember(f.x, set, func(m uint32) bool {
		return f.x.Objects.Kind[m] == model.ObjAlloc && uint32(f.x.Objects.Op[m]) == c
	})
}

// libraryConstructor is the call, on the object op c of f makes, of a library's constructor that a rule describes.
func (gr *Graph) libraryConstructor(f *fnInfo, c uint32) (uint32, bool) {
	ctor, ok := gr.outsideConstructor(f, c)
	if !ok {
		return 0, false
	}
	lo, hi := cellbind.LibRows(f.x, ctor)
	return ctor, lo != hi
}

// changedSince reports whether f may change the object op c makes after the constructor's call ctor: it sets a member, calls a method of it or of
// what a member holds (url.searchParams.set), or hands it to a call that no library's rule describes.
func changedSince(f *fnInfo, c, ctor uint32) bool {
	o := &f.b.Ops
	of := func(i, slot uint32) bool {
		if objectOf(f, i, slot, c) {
			return true
		}
		v, ok := f.b.CallOperand(model.OpIx(i), slot)
		return ok && int(v) < len(o.Kind) && o.Kind[v] == model.OpFieldRead && objectOf(f, uint32(v), 0, c)
	}
	for n, k := range o.Kind {
		i := uint32(n)
		switch {
		case i == ctor:
		case k == model.OpFieldWrite || k == model.OpElemWrite || k == model.OpCopyMembers:
			if of(i, 0) {
				return true
			}
		case k == model.OpCall || k == model.OpOpaqueCall:
			if of(i, 1) {
				return true
			}
			if lo, hi := cellbind.LibRows(f.x, i); lo == hi && slices.ContainsFunc(shapeOf(f.b, i, false).args, func(s uint32) bool { return objectOf(f, i, s, c) }) {
				return true
			}
		}
	}
	return false
}

// libraryPartRows appends, for each read by f of a member or an element of an object that f itself read out of an object of a library
// (req.params.id, r.URL.Path), the row from that object to what is read: no declaration of the program says what is stored there, and no write
// of it is the program's, so it comes from where the object does.
func (gr *Graph) libraryPartRows(out []row, f *fnInfo) []row {
	o := &f.b.Ops
	part := map[uint32]bool{}   // the reads that give a part of a library's object
	inside := map[uint32]bool{} // those among them that read it out of another part
	for n, k := range o.Kind {
		i := uint32(n)
		if k != model.OpFieldRead && k != model.OpElemRead {
			continue
		}
		if set, ok := cellbind.OriginSet(f.x, i, 0); ok && uint32(o.A[i]) < uint32(len(o.Kind)) &&
			cellbind.AllMembers(f.x, set, func(m uint32) bool { return f.x.Objects.Kind[m] == model.ObjRead }) {
			part[i], inside[i] = true, true
		}
		if k == model.OpFieldRead && gr.readsOutside(f.value(i)) {
			part[i] = true
		}
	}
	// a loop may read a part out of what it read itself (node = node.child): each is a part until one of what it may be read out of is none
	for again := true; again; {
		again = false
		for i := range inside {
			set, _ := cellbind.OriginSet(f.x, i, 0)
			if cellbind.AllMembers(f.x, set, func(m uint32) bool { return part[uint32(f.x.Objects.Op[m])] }) {
				continue
			}
			delete(inside, i)
			if o.Kind[i] != model.OpFieldRead || !gr.readsOutside(f.value(i)) {
				delete(part, i)
				again = true
			}
		}
	}
	for _, i := range slices.Sorted(maps.Keys(inside)) {
		out = append(out, row{from: f.value(uint32(o.A[i])), to: f.value(i), fam: FamLibFlow, compl: model.CompletenessExact})
	}
	return out
}

// readsOutside reports whether field read n names a member that is declared outside the repository.
func (gr *Graph) readsOutside(n uint32) bool {
	if outside, ok := gr.fieldOutside(n); ok {
		return outside
	}
	found := false
	gr.Rev.Edges(n, graphaccess.FamLink, func(k uint32) {
		if gr.Rev.Kind[k] == model.EdgeVFieldRead && gr.Kinds[gr.Rev.To[k]] == KindDecl {
			found = gr.Flags[gr.Rev.To[k]]&FlagOutside != 0
		}
	})
	return found
}
