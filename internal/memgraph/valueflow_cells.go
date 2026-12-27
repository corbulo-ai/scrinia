package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Cells of the value-flow run: a local some closure captures is one cell shared by the
// function declaring it and every closure capturing it by reference, nested closures included (a closure's capture is
// the parent's variable itself: link's EdgeVCaptureIn rows, from the parent's Closure op at the capture's position to
// the closure's CaptureIn op). Each is one var of the system: it holds what any sharer writes to the local (a
// definition or assignment; in the declaring function also its parameter or by-value capture), in any order, and a
// read of the local that derive across places on the cell (an ObjRead at a Use) or a by-reference capture reads it.
// Open by construction: a cell whose address a sharer takes is written through pointers the run does not follow, and
// a cell captured by a closure whose capture op no stored row names (a body with no facts) has writers not stated.
// A by-reference capture whose row does not decide its parent (ReasonClosureParentNotDecided) is no sharer: its reads
// stay open.

// vfCellIndex is one function's locals as the cells read them: per local the ops that give it a value, the by-reference
// capture op defining it, and the Closure ops capturing it with the capture's position.
type vfCellIndex struct {
	defs    map[model.LocalIx][]uint32    // Define, Assign, Param and CaptureIn ops of the local
	byRef   map[model.LocalIx]uint32      // the by-reference CaptureIn op defining the local
	capture map[model.LocalIx][][2]uint32 // the Closure ops capturing the local: (op, position)
	addr    map[model.LocalIx]bool        // locals an AddrLocal op takes the address of
	stated  map[model.LocalIx]bool        // locals an AddrLocal op the source states takes the address of (not OpImplicit)
}

// cellIndex is f's cell index, made once.
func (vf *valueFlow) cellIndex(f *fnInfo) *vfCellIndex {
	if ix, ok := vf.cellIx[f]; ok {
		return ix
	}
	ix := &vfCellIndex{defs: map[model.LocalIx][]uint32{}, byRef: map[model.LocalIx]uint32{}, capture: map[model.LocalIx][][2]uint32{},
		addr: map[model.LocalIx]bool{}, stated: map[model.LocalIx]bool{}}
	b := f.b
	o := &b.Ops
	for i, k := range o.Kind {
		if k == model.OpDefine || k == model.OpAssign || k == model.OpParam || k == model.OpCaptureIn {
			l := model.LocalIx(o.A[i])
			ix.defs[l] = append(ix.defs[l], uint32(i))
			vf.bytes += 8
			if k == model.OpCaptureIn && model.CaptureMode(o.Sub[i]) == model.CaptureByReference {
				ix.byRef[l] = uint32(i)
				vf.bytes += 8
			}
		}
		if k == model.OpAddrLocal {
			ix.addr[model.LocalIx(o.A[i])] = true
			vf.bytes += 8
			if o.Flags[i]&model.OpImplicit == 0 {
				ix.stated[model.LocalIx(o.A[i])] = true
				vf.bytes += 8
			}
		}
		if k == model.OpClosure {
			sp := o.Extra[i]
			for p := uint32(0); p < sp.N; p++ {
				l := model.LocalIx(b.Operands[sp.Off+p])
				ix.capture[l] = append(ix.capture[l], [2]uint32{uint32(i), p})
				vf.bytes += 16
			}
		}
	}
	vf.cellIx[f] = ix
	vf.bytes += 4 * 48
	return ix
}

// cellOf is the var of the cell local l of f is, and whether it is one: a by-reference capture's parent's cell, or a
// local of f some closure captures. A capture whose parent no exact row decides is none.
func (vf *valueFlow) cellOf(f *fnInfo, l model.LocalIx) (int32, bool) {
	k := [2]uint32{f.value(0), uint32(l)}
	if x, ok := vf.cellAt[k]; ok {
		return x, x >= 0
	}
	vf.cellAt[k] = -1 // a cycle of captures names no cell
	vf.bytes += 16
	ix := vf.cellIndex(f)
	x := int32(-1)
	if op, ok := ix.byRef[l]; ok {
		x = vf.parentCell(f, op)
	} else if len(ix.capture[l]) > 0 {
		x = vf.anon()
		vf.cellAt[k] = x
		vf.cellSharers(x, f, l, true, map[[2]uint32]bool{})
	}
	vf.cellAt[k] = x
	return x, x >= 0
}

// parentCell is the cell by-reference capture op ci of closure f reads: its parent's local's at the creation op the
// capture rows name; -1 when no row decides the parent (or none names a cell). Two creation ops naming one closure
// body (none in Go) share one var holding both cells.
func (vf *valueFlow) parentCell(f *fnInfo, ci uint32) int32 {
	gr := vf.gr
	n := f.value(ci)
	var cells []int32
	decided := true
	gr.Rev.Edges(n, graphaccess.FamLink, func(k uint32) {
		if gr.Rev.Kind[k] != model.EdgeVCaptureIn {
			return
		}
		from := gr.Rev.To[k]
		pf, pi, ok := gr.opOf(from)
		if from == n || !ok || pf.b.Ops.Kind[pi] != model.OpClosure {
			decided = false // the row stands at the capture itself: its parent is not decided
			return
		}
		sp := pf.b.Ops.Extra[pi]
		pos := gr.Rev.Aux[k]
		if pos >= sp.N {
			decided = false
			return
		}
		x, ok := vf.cellOf(pf, model.LocalIx(pf.b.Operands[sp.Off+pos]))
		if !ok {
			decided = false
			return
		}
		cells = append(cells, x)
	})
	if !decided || len(cells) == 0 {
		return -1
	}
	if len(cells) == 1 {
		return cells[0]
	}
	x := vf.anon()
	for _, c := range cells {
		vf.flow(c, x)
		vf.flow(x, c) // a write through either capture is a write of each cell
	}
	return x
}

// cellSharers makes cell x hold what local l of f writes (root: f declares the local, so its parameter or by-value
// capture gives it a value too), then the same for each closure capturing l by reference. A sharer that takes the
// local's address, or a closure capturing it whose capture op no stored row names, opens the cell.
func (vf *valueFlow) cellSharers(x int32, f *fnInfo, l model.LocalIx, root bool, seen map[[2]uint32]bool) {
	gr := vf.gr
	k := [2]uint32{f.value(0), uint32(l)}
	if seen[k] {
		return
	}
	seen[k] = true
	if f.absent || f.x == nil {
		vf.setOpen(x, model.ReasonNotBuilt)
		return
	}
	b := f.b
	ix := vf.cellIndex(f)
	if int(l) >= len(b.Locals.Flags) || b.Locals.Flags[l]&model.LocalAddressTaken != 0 || ix.addr[l] {
		vf.setOpen(x, model.ReasonNotBuilt) // written through pointers the run does not follow
	}
	for _, i := range ix.defs[l] {
		if k := b.Ops.Kind[i]; k == model.OpDefine || k == model.OpAssign {
			vf.into(vf.operand(f, i, 1), x)
		} else if root {
			vf.into(vf.valueExprMemo(f, i), x) // the declaring function's parameter or by-value capture
		}
	}
	if !root {
		vf.cellAt[k] = x // a sharer's reads read the root's cell (cellOf finds it here)
	}
	for _, cp := range ix.capture[l] {
		found := false
		gr.Fwd.Edges(f.value(cp[0]), graphaccess.FamLink, func(e uint32) {
			if gr.Fwd.Kind[e] != model.EdgeVCaptureIn || gr.Fwd.Aux[e] != cp[1] {
				return
			}
			g, ci, ok := gr.opOf(gr.Fwd.To[e])
			if !ok || g.b.Ops.Kind[ci] != model.OpCaptureIn {
				return
			}
			found = true
			if model.CaptureMode(g.b.Ops.Sub[ci]) == model.CaptureByReference {
				vf.cellSharers(x, g, model.LocalIx(g.b.Ops.A[ci]), false, seen)
			}
		})
		if !found {
			vf.setOpen(x, model.ReasonNotBuilt) // a closure whose writes of the local no row states
		}
	}
}

// cellRead is the var a read of local l of f reads when l is a cell; -1 when it is none.
func (vf *valueFlow) cellRead(f *fnInfo, l model.LocalIx) int32 {
	if x, ok := vf.cellOf(f, l); ok {
		return x
	}
	return -1
}
