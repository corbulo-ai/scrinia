package memgraph

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// endMode is how a link ref is numbered: the meaning the edge kind gives its sub-index on that side.
type endMode uint8

const (
	modeDecl     endMode = iota // a declaration node (a field, a package variable, any other key)
	modeOp                      // a value of the callable the key names: Sub is the op
	modeParam                   // a parameter of the callable: Sub is its position, SubReceiver the receiver
	modeSlot                    // a result slot of the callable: Sub is the slot
	modeCallable                // the call-layer node of the key
	modeElems                   // the elements of the collection or channel the ref names
	modeFallback                // the fallback node the ref's key names (fallback.go)
)

// linkModes are the source and destination modes of the link edge kinds whose sub-indexes name a callable's value,
// parameter or slot (link/unit.go, link/call.go, link/capture.go); every other kind's ends are declarations.
var linkModes = map[model.EdgeKind][2]endMode{
	model.EdgeVArgParam: {modeOp, modeParam}, model.EdgeVReceiverParam: {modeOp, modeParam},
	model.EdgeVResultCall: {modeSlot, modeOp},
	model.EdgeVFieldWrite: {modeOp, modeDecl}, model.EdgeVGlobalWrite: {modeOp, modeDecl}, model.EdgeVGlobalInit: {modeOp, modeDecl},
	model.EdgeVFieldRead: {modeDecl, modeOp}, model.EdgeVGlobalRead: {modeDecl, modeOp},
	model.EdgeVElemStore: {modeOp, modeElems}, model.EdgeVChanSend: {modeOp, modeElems},
	model.EdgeVElemLoad: {modeElems, modeOp}, model.EdgeVChanRecv: {modeElems, modeOp},
	model.EdgeVCaptureIn: {modeOp, modeOp},
	model.EdgeKStatic:    {modeOp, modeCallable}, model.EdgeKInterface: {modeOp, modeCallable}, model.EdgeKFuncValue: {modeOp, modeCallable},
	model.EdgeKCallback: {modeOp, modeCallable}, model.EdgeKReflect: {modeOp, modeCallable}, model.EdgeKLinked: {modeOp, modeCallable},
	model.EdgeKFallback:   {modeOp, modeFallback},
	model.EdgeTConstructs: {modeOp, modeDecl}, // the op making the value → the type's declaration
}

func modes(k model.EdgeKind) (src, dst endMode) {
	m := linkModes[k] // absent: {modeDecl, modeDecl}
	return m[0], m[1]
}

// linkRows are the rows of build unit u's outgoing link shards (each link row is stored once there).
func (gr *Graph) linkRows(ctx context.Context, ur *unitRows, u uint32) error {
	if gr.g.LinkAbsent(u) != model.ReasonInvalid {
		return nil
	}
	tabs, err := gr.g.Links(ctx, u)
	if err != nil {
		return err
	}
	m := &gr.g.Manifest
	nout := uint32(0)
	for k := m.Units.PartFirst[u]; k < m.Units.PartFirst[u]+m.Units.PartCount[u]; k++ {
		nout += m.Parts.LinkCount[k]
	}
	if int(nout) > len(tabs) {
		return fmt.Errorf("memgraph: unit %d has %d outgoing link shards of %d", u, nout, len(tabs))
	}
	for _, t := range tabs[:nout] {
		ur.tables++
		units := make([]uint32, len(t.Units.Path))
		s := &t.Strings
		for r := range t.Units.Path {
			units[r] = model.NoIndex
			if t.Units.Kind[r] != model.LinkUnitRepo {
				continue
			}
			gu, ok := gr.g.UnitOfDir(s.At(t.Units.Path[r]), s.At(t.Units.Config[r]), s.At(t.Units.Variant[r]), s.At(t.Units.Dir[r]))
			if !ok {
				return fmt.Errorf("memgraph: a link table of unit %d names a unit the generation does not hold", u)
			}
			units[r] = gu
		}
		for i, r := range t.Published.Unit {
			c, ok := gr.repo[unitKey{units[r], t.Keys[t.Published.Key[i]]}]
			if units[r] == model.NoIndex {
				c, ok = gr.ext[extKey{kind: t.Units.Kind[r], key: t.Keys[t.Published.Key[i]]}]
			}
			if ok {
				if ur.published == nil {
					ur.published = map[uint32]string{}
				}
				ur.published[c] = s.At(t.Published.Name[i])
			}
		}
		for i, r := range t.Names.Unit {
			if units[r] == model.NoIndex && (t.Names.Tier[i] == model.TierBuiltin || t.Names.Tier[i] == model.TierStandard) {
				if c, ok := gr.ext[extKey{kind: t.Units.Kind[r], key: t.Keys[t.Names.Key[i]]}]; ok {
					if ur.standard == nil {
						ur.standard = map[uint32]bool{}
					}
					ur.standard[c] = true
				}
			}
			if t.Names.Overload[i] == model.NoStr {
				continue
			}
			c, ok := gr.repo[unitKey{units[r], t.Keys[t.Names.Key[i]]}]
			if units[r] == model.NoIndex {
				c, ok = gr.ext[extKey{kind: t.Units.Kind[r], key: t.Keys[t.Names.Key[i]]}]
			}
			if ok {
				if ur.overloads == nil {
					ur.overloads = map[uint32]overload{}
				}
				ur.overloads[c] = overload{name: s.At(t.Names.Name[i]), key: s.At(t.Names.Overload[i])}
			}
		}
		var bad error
		var names map[[2]uint32][2]string // the table's external declaration names, read at its first external end
		var kind model.EdgeKind           // the row whose end is being numbered
		noSlot := false                   // the row names the result of a callee that never returns: no row
		end := func(ref model.LinkRef, mode endMode) uint32 {
			key := t.Keys[ref.Key]
			unit := units[ref.Unit]
			if unit != model.NoIndex {
				if c, ok := gr.repo[unitKey{unit, key}]; ok {
					f := gr.fns[c]
					switch {
					case mode == modeCallable:
						return c
					case f == nil:
					case mode == modeOp && ref.Sub < f.n[0]:
						return f.value(ref.Sub)
					case mode == modeSlot && f.n[7] == 0:
						// a callee with no return exit gives no result (it never returns normally): its result row
						// binds nothing and names no slot node
						noSlot = true
						return 0
					case mode == modeOp || mode == modeSlot && ref.Sub >= f.n[7]:
						if bad == nil {
							bad = fmt.Errorf("memgraph: a link row of unit %d (kind %v) names index %d of a held callable outside its range", u, kind, ref.Sub)
						}
					case mode == modeParam && ref.Sub == model.SubReceiver && f.recv != model.NoIndex:
						return f.value(f.recv)
					case mode == modeParam:
						if p, ok := f.params[ref.Sub]; ok {
							return f.value(p)
						}
					case mode == modeSlot && ref.Sub < f.n[7]:
						return f.off[7] + ref.Sub
					}
				}
			} else if mode == modeCallable {
				if c, ok := gr.ext[extKey{kind: t.Units.Kind[ref.Unit], key: key}]; ok {
					return c
				}
			}
			if mode == modeFallback {
				return ur.pend(fallbackKey(key))
			}
			k := DeclKey{Unit: unit, Key: key, Sub: ref.Sub, Plane: KindDecl}
			if unit == model.NoIndex {
				k.Ext, k.Path = t.Units.Kind[ref.Unit], s.At(t.Units.Path[ref.Unit])
			}
			if mode == modeElems {
				k.Plane = KindElems
			}
			if mode == modeOp || mode == modeParam || mode == modeSlot || mode == modeCallable {
				k.Sub = ref.Sub // an end the callable's facts do not hold: the key and sub-index as stored
			}
			if unit == model.NoIndex && mode == modeDecl {
				if names == nil {
					names = linkNames(t)
				}
				if nm, ok := names[[2]uint32{ref.Unit, ref.Key}]; ok && nm[1] != "" {
					if ur.extKeys == nil {
						ur.extKeys = map[DeclKey]string{}
					}
					ur.extKeys[k] = externalDeclKey(k.Path, nm[0], nm[1])
				}
			}
			return ur.pend(k)
		}
		e := &t.Edges
		for i := range e.Kind {
			kind, noSlot = e.Kind[i], false
			sm, dm := modes(e.Kind[i])
			from, to := end(e.Src[i], sm), end(e.Dst[i], dm)
			if noSlot {
				continue
			}
			fam := graphaccess.FamLink
			if e.Kind[i] == model.EdgeKFallback {
				fam = FamFallbackOf // never followed (fallback.go)
			}
			ur.add(row{from: from, to: to, fam: fam, kind: e.Kind[i], aux: e.Aux[i], compl: e.Prov[i].Compl, reason: e.Reason[i]})
			// an Open capture row (link/capture.go: which body makes the closure is not decided) stands at the
			// capture op alone: no parent variable is bound to it
			if e.Kind[i] == model.EdgeVCaptureIn && e.Prov[i].Compl == model.CompletenessExact && from&pendingBit == 0 && to&pendingBit == 0 {
				if err := gr.captureRows(ur, from, to, e.Aux[i]); err != nil {
					return err
				}
			}
		}
		if bad != nil {
			return bad
		}
	}
	return nil
}

// linkNames are link table t's external declaration names (receiver, name) by unit and key row.
func linkNames(t *model.LinkTable) map[[2]uint32][2]string {
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return t.Strings.At(x)
	}
	out := make(map[[2]uint32][2]string, len(t.Names.Key))
	for i := range t.Names.Key {
		out[[2]uint32{t.Names.Unit[i], t.Names.Key[i]}] = [2]string{at(t.Names.Recv[i]), at(t.Names.Name[i])}
	}
	return out
}

// externalDeclKey is the identity key of a declaration outside the repository that a link row names, as an external
// callee is keyed (holdKeys): its package, its receiver type when it is a member, and its name — a library module's
// variable read (Python's ssl.CERT_NONE, flask.request.json; Go's os.Args) is py:ssl.CERT_NONE,
// py:flask.request.json, os.Args. A Python library's dotted path is split at its last name, as the catalogue keys it
// (catalog/flask): the index cannot tell a module from an object in it.
func externalDeclKey(pkg, recv, name string) string {
	k := name
	if recv != "" {
		k = recv + "." + k
	}
	if pkg != "" {
		k = pkg + "." + k
	}
	return k
}

// captureRows: the closure's capture op (node to) at position pos of its creation op (node from, in the parent) →
// rows from each op of the parent giving the captured local a value (Define, Assign, its Param or CaptureIn) to the
// capture op.
func (gr *Graph) captureRows(ur *unitRows, from, to, pos uint32) error {
	pf := gr.fns[gr.ownerOf(from)]
	if pf == nil {
		return fmt.Errorf("memgraph: a capture row's creation node %d has no held parent body", from)
	}
	b := pf.b
	op := from - pf.off[0]
	if op >= uint32(len(b.Ops.Kind)) || b.Ops.Kind[op] != model.OpClosure {
		return fmt.Errorf("memgraph: a capture row's creation node %d is no closure op of its parent", from)
	}
	sp := b.Ops.Extra[op]
	if pos >= sp.N {
		return fmt.Errorf("memgraph: a capture row names position %d of a closure with %d captures", pos, sp.N)
	}
	local := b.Operands[sp.Off+pos]
	for i, k := range b.Ops.Kind {
		if (k == model.OpDefine || k == model.OpAssign || k == model.OpParam || k == model.OpCaptureIn) && b.Ops.A[i] == local {
			ur.add(row{from: pf.value(uint32(i)), to: to, fam: FamCapture, slot: pos})
		}
	}
	return nil
}

// ownerOf is the callable whose range holds local node n (before the node columns exist).
func (gr *Graph) ownerOf(n uint32) uint32 {
	lo, hi := 0, len(gr.fns)
	// fns are numbered in call-layer order, so their ranges ascend: the last callable starting at or before n
	for lo < hi {
		mid := (lo + hi) / 2
		f := gr.firstAtOrAfter(mid)
		if f == nil || f.off[0] > n {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	for c := lo - 1; c >= 0; c-- {
		if gr.fns[c] != nil {
			return uint32(c)
		}
	}
	return model.NoIndex
}

// firstAtOrAfter is the first callable with facts at or after call-layer node c.
func (gr *Graph) firstAtOrAfter(c int) *fnInfo {
	for ; c < len(gr.fns); c++ {
		if gr.fns[c] != nil {
			return gr.fns[c]
		}
	}
	return nil
}

// layoutRows are the generation's layout postings: a type → each type it holds in place. A part whose range unit
// failed holds no rows: its absence is the generation's break (generationAbsence).
func (gr *Graph) layoutRows(ctx context.Context, rows *[]row) error {
	ur := &unitRows{}
	for i := range gr.g.Manifest.Layouts.Addr {
		p, err := gr.g.LayoutShard(ctx, i)
		var absent *store.AbsentError
		if errors.As(err, &absent) {
			continue
		}
		if err != nil {
			return err
		}
		var zero model.KeyHash
		for r := range p.Type {
			if p.Member[r] == zero {
				continue
			}
			ur.add(row{from: ur.pend(DeclKey{Unit: model.NoIndex, Key: p.Type[r], Plane: KindType}),
				to: ur.pend(DeclKey{Unit: model.NoIndex, Key: p.Member[r], Plane: KindType}), fam: graphaccess.FamLayout, reason: p.Reason[r]})
		}
	}
	ids := make([]uint32, len(ur.pending))
	for i, k := range ur.pending {
		ids[i] = gr.intern(k)
	}
	for _, r := range ur.rows {
		r.from, r.to = ids[r.from&^pendingBit], ids[r.to&^pendingBit]
		*rows = append(*rows, r)
	}
	return nil
}
