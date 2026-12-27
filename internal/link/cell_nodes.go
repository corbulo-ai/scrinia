package link

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// cellNodes are the identities of a collection or channel operand: the field or package variable it was read from — one
// per declaration, a field or variable declared once per build condition naming each — or (a channel) the make that
// created it. What a local holds is derive across's points-to (link reads no derive output): a collection read from a
// local has none here. A channel value is a reference: a copy of it is the same channel (ch := q.in), so a channel
// read from a local has the identities of every value the local is given (localChanNodes).
func (l *linker) cellNodes(f *fn, v uint32, ch bool) []model.FullRef {
	return l.cellNodesSeen(f, v, ch, map[model.LocalIx]bool{})
}

func (l *linker) cellNodesSeen(f *fn, v uint32, ch bool, seen map[model.LocalIx]bool) []model.FullRef {
	o := &f.body.Ops
	if v >= uint32(len(o.Kind)) {
		return nil
	}
	var ts []target
	switch k := o.Kind[v]; {
	case k == model.OpFieldRead:
		if s := f.tab.sym(model.SymIx(o.B[v])); s.recv != "" {
			ts = l.fieldTargets(s)
		}
	case k == model.OpGlobalRead:
		ts = l.lk.resolve(nil, f.tab.sym(model.SymIx(o.A[v])))
	case ch && k == model.OpChanMake:
		return []model.FullRef{self(f, v)}
	case ch && k == model.OpUse:
		return l.localChanNodes(f, model.LocalIx(o.A[v]), seen)
	}
	out := make([]model.FullRef, 0, len(ts))
	for _, t := range ts {
		out = append(out, l.ref(t, 0))
	}
	return out
}

// localChanNodes are the channel identities of local lc of body f: the union of the identities of every value a
// definition or assignment gives it, each once. None (the receive or send is counted, never stored) when one of them
// has none, or when the local may hold a channel no definition of this body names: a parameter, a captured
// variable of the enclosing callable, a local whose address is taken or that a closure captures (either may assign
// it).
func (l *linker) localChanNodes(f *fn, lc model.LocalIx, seen map[model.LocalIx]bool) []model.FullRef {
	if seen[lc] {
		return nil // a cycle of definitions (ch = other; other = ch): conservatively no identity
	}
	seen[lc] = true
	defer delete(seen, lc) // in progress only: a local two definitions reach is asked of each
	b := f.body
	o := &b.Ops
	var out []model.FullRef
	defs := 0
	for k, kind := range o.Kind {
		switch kind {
		case model.OpParam, model.OpCaptureIn, model.OpAddrLocal:
			if model.LocalIx(o.A[k]) == lc {
				return nil
			}
		case model.OpClosure:
			sp := o.Extra[k]
			for _, x := range b.Operands[sp.Off : sp.Off+sp.N] {
				if model.LocalIx(x) == lc {
					return nil
				}
			}
		case model.OpDefine, model.OpAssign:
			if model.LocalIx(o.A[k]) != lc {
				continue
			}
			defs++
			nodes := l.cellNodesSeen(f, uint32(o.B[k]), true, seen)
			if len(nodes) == 0 {
				return nil
			}
			for _, n := range nodes {
				if !slices.Contains(out, n) {
					out = append(out, n)
				}
			}
		case model.OpAddrElem, model.OpAddrField, model.OpAddrGlobal, model.OpAppend, model.OpAwait, model.OpCall,
			model.OpCatch, model.OpChanClose, model.OpChanMake, model.OpChanRecv, model.OpChanSend, model.OpCleanup,
			model.OpConstructCollection, model.OpConstructObject, model.OpConvert, model.OpCopyElems,
			model.OpCopyMembers, model.OpElemRead, model.OpElemWrite, model.OpExtract, model.OpFieldRead,
			model.OpFieldWrite, model.OpFuncRef, model.OpGlobalRead, model.OpGlobalWrite, model.OpInvalidate,
			model.OpIterDerived, model.OpIterElem, model.OpIterKey, model.OpIterNext, model.OpLiteral, model.OpLoad,
			model.OpMerge, model.OpOpaqueCall, model.OpOpaqueStmt, model.OpOpaqueValue, model.OpOperator,
			model.OpRecover, model.OpSlice, model.OpStore, model.OpTypeAssert, model.OpUse, model.OpYield,
			model.OpZero:
			// neither defines the local nor lets another body assign it
		}
	}
	if defs == 0 {
		return nil
	}
	return out
}
