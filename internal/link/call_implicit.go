package link

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// implicit links op i of body f, marked OpOverloadable, as a call of the callable the language runs for it: its operand's named type's protocol row for the op's kind, sub-kind and member (an accessor's) names the
// callable. The rows are a call's, from the op, the call row marked AuxImplicit: to the callable, its receiver (the
// op's first value operand), its arguments (the further value operands: a setter's stored value) and its results
// back to the op. On a value of a class type the callable is chosen by the value's class at run time (a subclass's
// method or accessor replaces its base's: the override rows): the row goes to the virtual node of the callable the
// receiver's class has, whose candidates the node's range unit finds, and the value rows are the node
// call's, joined by the reader over the same operands. A type with no such row runs no code of the program for the
// op: no row. An operand whose type is no
// named type of the surfaces (unknown, a union, a library type no surface lists) may run any: one Open row
// (ReasonOpenDispatch) to the opaque sink.
func (l *linker) implicit(f *fn, i int) {
	b := f.body
	o := &b.Ops
	recv, args, ok := b.ImplicitOperands(model.OpIx(i))
	if !ok {
		return
	}
	t, ok := l.namedTypeOf(f, uint32(recv))
	if !ok {
		l.counts.Add(run.CountImplicitOpen, "", 1)
		l.add(edge{kind: model.EdgeKStatic, src: self(f, uint32(i)), dst: model.FullRef{Unit: l.unitRow(unitID{kind: model.LinkUnitOpaque})},
			aux: model.AuxImplicit, prov: open, reason: model.ReasonOpenDispatch})
		return
	}
	member := ""
	if k := o.Kind[i]; k == model.OpFieldRead || k == model.OpFieldWrite {
		member = f.tab.sym(model.SymIx(o.B[i])).name
	}
	r := l.lk.r
	rp := &r.Protocols
	for p := r.Types.ProtFirst[t]; p < r.Types.ProtFirst[t]+r.Types.ProtCount[t]; p++ {
		if rp.Op[p] != o.Kind[i] || rp.Sub[p] != o.Sub[i] || l.lk.str(rp.Member[p]) != member || rp.To[p] != (model.KeyHash{}) {
			continue
		}
		s := sym{kind: model.SymMethod, pkg: l.lk.str(rp.Pkg[p]), recv: l.lk.str(rp.Recv[p]), name: l.lk.str(rp.Name[p]), ord: rp.Ord[p]}
		var ts []target
		for _, x := range l.lk.resolve(nil, s) {
			if !x.repo || r.Exports.Ord[x.row] == s.ord && r.Exports.Kind[x.row] == model.DeclCallable {
				ts = append(ts, x)
			}
		}
		if len(ts) == 0 {
			l.noDeclaration(f, i, uint32(i), s, model.EdgeKStatic, model.AuxImplicit)
		}
		cls := r.Types.Decl[t]
		class := r.Types.Flags[t]&model.SurfaceClass != 0
		for _, x := range ts {
			if class && cls != (model.KeyHash{}) && x.repo && replaceable(r.Exports.Kind[x.row], r.Exports.Sub[x.row]) {
				node := sym{pkg: l.lk.str(r.Types.Pkg[t]), recv: l.lk.str(r.Types.Name[t]), name: s.name}
				if member != "" {
					node.name = member
				}
				l.virtualCall(f, i, uint32(i), node, cls, x, model.AuxImplicit)
				continue
			}
			prov, reason := l.targetProv(x)
			prov, reason = throughRef(o.Prov[i], prov, reason)
			if class && prov.Compl == model.CompletenessExact {
				// a subclass may replace a callable of a class this unit cannot read the override rows of: never exact
				prov, reason = open, model.ReasonOpenDispatch
			}
			l.add(edge{kind: model.EdgeKStatic, src: self(f, uint32(i)), dst: l.ref(x, 0), aux: model.AuxImplicit, prov: prov, reason: reason})
			l.post(x.key, model.IndexCallee, f, i)
			if o.Kind[i] == model.OpIterNext {
				// an iteration step: the method gets the iterated value as its receiver; what it returns (the iterator)
				// is not the step's value, and what each step hands out is the iterator's
				if x.repo {
					l.add(edge{kind: model.EdgeVReceiverParam, src: self(f, uint32(i)), dst: l.ref(x, model.SubReceiver), prov: prov, reason: reason})
				}
				continue
			}
			l.values(f, i, x, args, uint32(recv), prov, reason)
		}
		return
	}
}

// replaceable reports a callable a subclass's member of the same name and kind replaces: a method or an accessor, never a constructor.
func replaceable(k model.DeclKind, sub uint8) bool {
	return k == model.DeclCallable && replaceableKinds[model.CallableKind(sub)]
}

var replaceableKinds = map[model.CallableKind]bool{model.CallableMethod: true, model.CallableGetter: true, model.CallableSetter: true}

// namedTypeOf is the row of the named type of value v of body f, when the surfaces list it.
func (l *linker) namedTypeOf(f *fn, v uint32) (int, bool) {
	o := &f.body.Ops
	ty := &f.body.Types
	if v >= uint32(len(o.Kind)) {
		return 0, false
	}
	t := o.Type[v]
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed {
		return 0, false
	}
	s := f.tab.sym(ty.Sym[t])
	name := s.name
	if s.recv != "" {
		name = s.recv + "." + s.name
	}
	return l.lk.typ(s.pkg, name)
}
