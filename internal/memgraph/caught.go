package memgraph

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamCaught is what a catch receives (derive across's caught, as stored rows of the function): each raise the region
// routes to the OpCatch's block (raisesTo) → the OpCatch: an explicit raise's value (the panic exit's value); the
// memory nodes of an await's read of its promise's rejection cell (derive across's awaitReads; its read of the
// promise's elements is what it gives, await.go), the rejection it raises; and what a function a library call there invokes raises out of the call
// (model.LibRaised, To NoIndex: a forEach callback's throw), as that function's raise set. What else the catch
// receives — a callee's, the runtime's raise — no row states (the origins query's break at a Catch).
const FamCaught graphaccess.Family = 125

func init() {
	Families = append(Families, FamCaught)
	familyNames[FamCaught] = "caught"
	familyDecls[FamCaught] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}, {KindMemory, KindValue}, {KindBlock, KindValue}}}
	Families = append(Families, FamRaisesOut)
	familyNames[FamRaisesOut] = "raises-out"
	familyDecls[FamRaisesOut] = famDecl{Fanout: PerNode, Pairs: []pair{{KindValue, KindBlock}, {KindMemory, KindBlock}, {KindBlock, KindBlock}}}
}

// FamRaisesOut is a callable's raise set → the callable's exit block (the virtual exit, f.block(NoBlock)): each node
// raisesTo(f, -1) visits, what leaves f by a raise. The exit block of a function a library call of f invokes whose
// raise leaves the call is itself one of them, so what a chain of such callbacks raises is the trajectory over these
// rows, never a set gathered at load. FamCaught and FamRaised rows from an invoked callable start at its exit block.
const FamRaisesOut graphaccess.Family = 129

// raisesOutRows appends f's FamRaisesOut rows.
func (gr *Graph) raisesOutRows(out []row, f *fnInfo) []row {
	if f == nil || f.absent || f.b == nil {
		return out
	}
	exit := f.block(model.NoBlock)
	gr.raisesTo(f, -1, func(n uint32) {
		if n != exit {
			out = append(out, row{from: n, to: exit, fam: FamRaisesOut})
		}
	})
	return out
}

// caughtRows appends the FamCaught rows of every OpCatch of f.
func (gr *Graph) caughtRows(out []row, f *fnInfo) []row {
	for i, k := range f.b.Ops.Kind {
		if k != model.OpCatch {
			continue
		}
		cv := f.value(uint32(i))
		blk, ok := blockOf(f.b, uint32(i))
		if !ok {
			continue
		}
		gr.raisesTo(f, blk, func(n uint32) { out = append(out, row{from: n, to: cv, fam: FamCaught}) })
	}
	return out
}

// rejectsWith calls visit with each node of what callable f's promise rejects with when it is an async callable: the
// value its body's implicit catch receives (model.RegionImplicit: the handler that rejects its promise, whose caught
// rows are every raise of the body nothing else catches), and f's raise set besides (raisesTo, -1).
func (gr *Graph) rejectsWith(f *fnInfo, visit func(n uint32)) {
	gr.raisesTo(f, -1, visit)
	if f == nil || f.absent || f.b == nil {
		return
	}
	b := f.b
	rg := &b.Regions
	for r, k := range rg.Kind {
		h := rg.Handler[r]
		if k != model.RegionTry || rg.Flags[r]&model.RegionImplicit == 0 || h == model.NoBlock || int(h) >= len(b.Blocks.Ops) {
			continue
		}
		if sp := b.Blocks.Ops[h]; sp.N > 0 && b.Ops.Kind[sp.Off] == model.OpCatch {
			visit(f.value(sp.Off))
		}
	}
}

// raisesTo calls visit with each node of what f raises into its catcher block blk (derive.CatcherOf, the one routing
// rule; -1: nothing of f catches it, it leaves f — f's raise set): the value of each explicit raise (a panic exit),
// the memory nodes of each await's read of its promise's rejection cell (derive across's awaitReads), and, for each
// library call whose row says what a function it invokes raises leaves the call (model.LibRaised, To NoIndex), the
// exit block of each callable it invokes (its raise set arrives there by FamRaisesOut rows). What f's direct callees
// and the runtime raise is not among them: no row states it.
func (gr *Graph) raisesTo(f *fnInfo, blk int, visit func(n uint32)) {
	if f == nil || f.absent || f.b == nil {
		return
	}
	b, x := f.b, f.x
	o := &b.Ops
	for from, ex := range b.Blocks.Exit {
		if ex != model.ExitPanic || derive.CatcherOf(b, from) != blk {
			continue
		}
		if sp := b.Blocks.Args[from]; sp.N > 0 {
			if v := uint32(b.Operands[sp.Off]); v < uint32(len(o.Kind)) {
				visit(f.value(v))
			}
		}
	}
	if x == nil {
		return
	}
	for blkOf, sp := range b.Blocks.Ops {
		if derive.CatcherOf(b, blkOf) != blk {
			continue
		}
		for j := sp.Off; j < sp.Off+sp.N && j < uint32(len(o.Kind)); j++ {
			switch o.Kind[j] {
			case model.OpAwait:
				rd, ok := cellbind.ReadRow(x, j)
				if !ok {
					continue // no read of a rejection cell: the await is no promise's
				}
				hs := x.Reads.Hops[rd]
				for h := hs.Off; h < hs.Off+hs.N; h++ {
					if x.Partitions.Kind[x.Hops.Partition[h]] == model.PartitionElem {
						continue // the promise's fulfilled value, what the await gives (await.go), never what it raises
					}
					if m, ok := f.mem[memKey{x.Hops.Kind[h], x.Hops.Ref[h], x.Hops.Partition[h]}]; ok {
						visit(f.off[2] + m)
					}
				}
			case model.OpCall, model.OpOpaqueCall:
				gr.unwoundBy(f, j, func(g *fnInfo) {
					if g != nil && !g.absent && g.b != nil {
						visit(g.block(model.NoBlock))
					}
				})
			case model.OpAddrElem, model.OpAddrField, model.OpAddrGlobal, model.OpAddrLocal, model.OpAppend,
				model.OpAssign, model.OpCaptureIn, model.OpCatch, model.OpChanClose, model.OpChanMake, model.OpChanRecv,
				model.OpChanSend, model.OpCleanup, model.OpClosure, model.OpConstructCollection,
				model.OpConstructObject, model.OpConvert, model.OpCopyElems, model.OpCopyMembers, model.OpDefine,
				model.OpElemRead, model.OpElemWrite, model.OpExtract, model.OpFieldRead, model.OpFieldWrite,
				model.OpFuncRef, model.OpGlobalRead, model.OpGlobalWrite, model.OpInvalidate, model.OpIterDerived,
				model.OpIterElem, model.OpIterKey, model.OpIterNext, model.OpLiteral, model.OpLoad, model.OpMerge,
				model.OpOpaqueStmt, model.OpOpaqueValue, model.OpOperator, model.OpParam, model.OpRecover,
				model.OpSlice, model.OpStore, model.OpTypeAssert, model.OpUse, model.OpYield, model.OpZero:
				// raises nothing a library row states: its own raises are the raise rows derive records
			}
		}
	}
}

// unwoundBy calls visit with each callable library call op c of f invokes whose raise leaves the call (a LibRaised row
// with To NoIndex: catalog.Callback.Unwinds).
func (gr *Graph) unwoundBy(f *fnInfo, c uint32, visit func(g *fnInfo)) {
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, c)
	for n := lo; n < hi; n++ {
		if unwindRow(l, n) {
			gr.invokedRowCallables(f, n, visit)
		}
	}
}

// unwindRow reports whether library row n of l says what the function it invokes raises leaves the call.
func unwindRow(l *model.AcrossLibrary, n int) bool {
	return l.End[n] == model.EndCallbackResult && l.Flags[n]&model.LibRaised != 0 && l.To[n] == model.NoIndex
}

// notUnwinding are the call-layer nodes no call of callable f into which lets their raise unwind into f: a spawn (the
// call row's AuxSpawn), and a function value or method a library call invokes whose raise derive across states does
// not leave the call (model.AcrossNoUnwind: the callback operand's row, or every use of the function value). A
// callee some other call of f lets unwind is not among them.
func (gr *Graph) notUnwinding(f *fnInfo) map[uint32]bool {
	var rows *model.AcrossNoUnwind
	if f.x != nil {
		rows = &f.x.NoUnwind
	}
	stays := func(op, slot uint32) bool {
		if rows == nil {
			return false
		}
		for i := sort.Search(len(rows.Op), func(i int) bool { return uint32(rows.Op[i]) >= op }); i < len(rows.Op) && uint32(rows.Op[i]) == op; i++ {
			if rows.Slot[i] == slot {
				return true
			}
		}
		return false
	}
	not, does := map[uint32]bool{}, map[uint32]bool{}
	for i := range f.b.Ops.Kind {
		gr.Fwd.Edges(f.value(uint32(i)), graphaccess.FamLink, func(k uint32) {
			t, kind := gr.Fwd.To[k], gr.Fwd.Kind[k]
			if !callKinds[kind] || gr.Kinds[t] != KindCallable {
				return
			}
			aux, st := callFlags(kind, gr.Fwd.Aux[k]), false
			switch {
			case aux&model.AuxSpawn != 0:
				st = true
			case kind == model.EdgeKCallback:
				st = stays(uint32(i), gr.Fwd.Aux[k])
			case aux&model.AuxCreation != 0:
				st = stays(uint32(i), model.NoIndex)
			}
			if st {
				not[t] = true
			} else {
				does[t] = true
			}
		})
	}
	for t := range does {
		delete(not, t)
	}
	return not
}

// blockOf is the block whose ops hold op i of b.
func blockOf(b *model.Body, i uint32) (int, bool) {
	for blk, sp := range b.Blocks.Ops {
		if i >= sp.Off && i < sp.Off+sp.N {
			return blk, true
		}
	}
	return 0, false
}
