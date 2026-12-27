package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// Open-use dataflow per local whose value can change other than by its own definitions. State bits, per program
// point: the address was taken implicitly (a pointer method) / explicitly, a capturing closure exists, and since
// then (and since the last direct definition) an op that may write through them ran.
const (
	bitAddrImplicit uint8 = 1 << iota
	bitAddrExplicit
	bitClosure
	bitWroteImplicit
	bitWroteExplicit
	bitWroteClosure
	bitWrotePartial
)

// mayWrite reports whether op i may write a local through a pointer to it or run a closure that writes it: a writer
// kind, or a suspension point (model.Suspends: other code — another goroutine, another task — may run there and
// run a closure or write through a pointer this function handed out).
func mayWrite(b *model.Body, i int) bool { return writers[b.Ops.Kind[i]] || model.Suspends(b, i) }

// writers are the ops that may write a local through a pointer or by running a closure: a field or element write
// writes the object its pointer operand points to, which may be the local; the cleanup op runs the callable's
// deferred calls, as a call does (a deferred closure writing a named result changes it after the return set it).
var writers = map[model.OpKind]bool{model.OpStore: true, model.OpCall: true, model.OpOpaqueCall: true,
	model.OpFieldWrite: true, model.OpElemWrite: true, model.OpCleanup: true}

// ownPart reports whether op i writes a field or element of local l through l's own address (s.n = v, a[i] = v,
// s.in.v = v): the object operand is an AddrLocal of l, through field and element addresses.
func ownPart(b *model.Body, i int, l model.LocalIx) bool {
	o := &b.Ops
	if k := o.Kind[i]; k != model.OpFieldWrite && k != model.OpElemWrite {
		return false
	}
	x := uint32(o.A[i])
	for steps := 0; x < uint32(len(o.Kind)) && steps < len(o.Kind); steps++ {
		k := o.Kind[x]
		if k == model.OpAddrLocal {
			return model.LocalIx(o.A[x]) == l
		}
		if k != model.OpAddrField && k != model.OpAddrElem {
			return false
		}
		x = uint32(o.A[x])
	}
	return false
}

// transfer applies op i to local l's state.
func transfer(b *model.Body, i int, l model.LocalIx, st uint8) uint8 {
	o := &b.Ops
	k, own := o.Kind[i], model.LocalIx(o.A[i]) == l
	switch {
	case k == model.OpAddrLocal && own && o.Flags[i]&model.OpImplicit != 0:
		st |= bitAddrImplicit
	case k == model.OpAddrLocal && own:
		st |= bitAddrExplicit
	case k == model.OpClosure:
		for _, c := range captures(b, i) {
			if model.LocalIx(c) == l {
				st |= bitClosure
			}
		}
	case (k == model.OpDefine || k == model.OpAssign) && own:
		st &^= bitWroteImplicit | bitWroteExplicit | bitWroteClosure | bitWrotePartial
	}
	if ownPart(b, i, l) {
		return st | bitWrotePartial // a write of part of the local, through its own address: nothing else
	}
	if mayWrite(b, i) {
		if st&bitAddrImplicit != 0 {
			st |= bitWroteImplicit
		}
		if st&bitAddrExplicit != 0 {
			st |= bitWroteExplicit
		}
		if st&bitClosure != 0 {
			st |= bitWroteClosure
		}
	}
	return st
}

func reasonOf(st uint8) model.DefUseReason {
	switch {
	case st&bitWroteExplicit != 0:
		return model.DefUseAddressEscaped
	case st&bitWroteImplicit != 0:
		return model.DefUsePointerReceiver
	case st&bitWroteClosure != 0:
		return model.DefUseClosureMayWrite
	case st&bitWrotePartial != 0:
		return model.DefUsePartialWrite
	}
	return model.DefUseExact
}

// useReasons decides, for every Use of every local whose value can change behind its definitions, why its
// reaching definitions are not exact: a forward dataflow over blocks per such local (states only grow: a fixed
// point in at most bits × blocks passes).
// exactCaps are the by-reference capture locals the parent body proves exact (see captures).
func useReasons(b *model.Body, g *graph, exactCaps map[model.LocalIx]uint32, w *work) map[model.OpIx]model.DefUseReason {
	out := map[model.OpIx]model.DefUseReason{}
	byRef := map[model.LocalIx]bool{}
	for i, k := range b.Ops.Kind {
		if k == model.OpCaptureIn && model.CaptureMode(b.Ops.Sub[i]) == model.CaptureByReference {
			if _, exact := exactCaps[model.LocalIx(b.Ops.A[i])]; !exact {
				byRef[model.LocalIx(b.Ops.A[i])] = true
			}
		}
	}
	if len(byRef) > 0 {
		for i, k := range b.Ops.Kind {
			if k == model.OpUse && byRef[model.LocalIx(b.Ops.A[i])] {
				out[model.OpIx(i)] = model.DefUseCapturedByReference
			}
		}
		w.Add(len(b.Ops.Kind))
	}
	for l := range b.Locals.Role {
		lx := model.LocalIx(l)
		f := b.Locals.Flags[l]
		if byRef[lx] {
			continue
		}
		if f&(model.LocalAddressTaken|model.LocalCapturedWritten) == 0 {
			continue
		}
		in := make([]uint8, g.n)
		changed := true
		for changed && !w.Over() {
			changed = false
			for _, v := range g.rpo {
				st := in[v]
				seen := st // every state the block passes through: a raise in it may come after any op
				lo, hi := opsOf(b, v)
				for i := lo; i < hi; i++ {
					st = transfer(b, i, lx, st)
					seen |= st
				}
				w.Add(hi - lo + 1 + len(g.catchersOf[v]))
				for _, s := range g.flow[v] {
					if in[s]|st != in[s] {
						in[s] |= st
						changed = true
					}
				}
				for _, ci := range g.catchersOf[v] {
					if c := g.catchers[ci]; in[c.Block]|seen != in[c.Block] {
						in[c.Block] |= seen
						changed = true
					}
				}
			}
		}
		for _, v := range g.rpo {
			st := in[v]
			lo, hi := opsOf(b, v)
			for i := lo; i < hi; i++ {
				if b.Ops.Kind[i] == model.OpUse && model.LocalIx(b.Ops.A[i]) == lx {
					if r := reasonOf(st); r != model.DefUseExact {
						out[model.OpIx(i)] = r
					}
				}
				st = transfer(b, i, lx, st)
			}
		}
	}
	return out
}
