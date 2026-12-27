package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The memory follow's families outside its own files (memcall.go, memcaller.go, memforward_calls.go), numbered in
// the fixed range 60–69 (famCount bounds them) and registered below:
//   - FamCellBind is a part call's step (memdecl.go): the field declaration a part call changes ↔ a callee's part
//     write of it, made by the question (Slot: the call), stepped in as a push and out as a pop;
//   - FamLibCell is the memory follow's step at a library call (memlib.go): read out, from a cell's other-code node
//     at the call to what a memory row of its rule writes; read in, from a value a row writes to the call's
//     other-code node (memforward_calls.go). Made by the question (Slot: the call);
//   - FamInvoke is the source a library call passes the function it invokes (AcrossLibrary EndCallbackParam) → that
//     parameter of each callable the invoked operand can be (Slot: the call's node): joined at load from the call's
//     stored rule rows and the operand's stored origins (invokeRows, memlib.go), a pop;
//   - FamEntryInput is a parameter's value → an entry memory node: made by the question for a cell its follow
//     decides at the entry (the parameter objects the cell holds there), Aux AuxEntryNoCaller when the function's
//     known caller set is closed and holds no call; stepped from the entry node ("the entry's input"). Never stored.
//   - FamInvokeResult is a result slot of each callable a library call invokes → where the call puts it
//     (AcrossLibrary EndCallbackResult): the memory the call writes it into (below an operand, LibToMemory, or below
//     a result of the call, LibBelowResult; derive across's callbackStores), or the call's own result (a value node
//     taking that result slot: the call, or its OpExtract); joined at load (invokeRows, memlib.go), Slot the call's
//     node; stepped backward into the callable as a push, forward out of it as a pop.
const (
	FamCellBind     graphaccess.Family = 60
	FamInvokeResult graphaccess.Family = 61
	FamLibCell      graphaccess.Family = 62
	FamInvoke       graphaccess.Family = 63
	FamEntryInput   graphaccess.Family = FamDeclRead + 3
)

func init() {
	Families = append(Families, FamCellBind, FamInvokeResult, FamLibCell, FamInvoke, FamEntryInput)
	familyNames[FamCellBind] = "cell-bind"
	familyNames[FamInvokeResult] = "invoke-result"
	familyNames[FamLibCell] = "library-cell"
	familyNames[FamInvoke] = "invoke"
	familyNames[FamEntryInput] = "entry-input"
}

// AuxEntryNoCaller is the bit of a made FamEntryInput edge's Aux: the known caller set is closed and holds no call.
const AuxEntryNoCaller uint32 = 1 << 0

// otherCodeMarks marks, on the held graph, the memory nodes of the other-code variables (otherCode).
func (gr *Graph) otherCodeMarks() {
	gr.oc = make([]bool, len(gr.Kinds))
	for n, k := range gr.Kinds {
		if k == KindMemory {
			if _, _, pk, _ := gr.MemNode(uint32(n)); pk == model.PartitionOtherCode {
				gr.oc[n] = true
			}
		}
	}
}

// made reports whether a holds edges the question made (no stored row): its indirect edges and its memory follow's
// steps into callees, to callers and through part calls.
func (r *run) made(a *Adj) bool {
	return r.ind != nil && (a == &r.ind.fwd || a == &r.ind.rev) || r.cc != nil && a == &r.cc.adj ||
		r.ce != nil && (a == &r.ce.out || a == &r.ce.in) || r.pc != nil && (a == &r.pc.in || a == &r.pc.out) ||
		r.forwardMade(a) || r.du != nil && a == &r.du.adj
}

// eachMade takes fact f's edges the question makes for a rule of family fam read dir: its indirect edges, its memory
// follow's steps into callees, to callers, through library calls and part calls, and the forward follow's across calls.
func (r *run) eachMade(dir Adjacency, f fact, fam graphaccess.Family, take func(a *Adj, k uint32)) {
	r.eachIndirect(dir, f, fam, take)
	r.eachCellCall(dir, f, fam, take)
	r.eachCaller(dir, f, fam, take)
	r.eachPartCall(dir, f, fam, take)
	r.eachForward(dir, f, fam, take)
	r.eachGlobalReads(dir, f, fam, take)
}

// eachMadeAt is eachMade's edges through call site site alone (an edge's Slot), in eachMade's order: the forward
// follow's read off its index by site (eachForwardAt), the others filtered.
func (r *run) eachMadeAt(dir Adjacency, f fact, fam graphaccess.Family, site uint32, take func(a *Adj, k uint32)) {
	at := func(a *Adj, k uint32) {
		if a.Slot[k] == site {
			take(a, k)
		}
	}
	r.eachIndirect(dir, f, fam, at)
	r.eachCellCall(dir, f, fam, at)
	r.eachCaller(dir, f, fam, at)
	r.eachPartCall(dir, f, fam, at)
	r.eachForwardAt(dir, f, fam, site, take)
	r.eachGlobalReads(dir, f, fam, at)
}
