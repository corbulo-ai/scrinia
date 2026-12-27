package link

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// registeredMethods links the methods a library callee registers on its Handler operand (a WireRegister wiring with
// a catalog.MethodFilter), for each value the operand is (the elements of a variadic handler list):
//   - by reflection (a prefix: testify's suite.Run runs the suite's Test methods; a shape: net/rpc serves the
//     args/reply methods): for the operand's static type, seen through a conversion to an interface, a repository
//     type whose method set (the pointer set for a pointer, the value set otherwise) has selected methods gets one
//     EdgeKCallback row from the call to each, Open with ReasonReflection (no call in code names it, so who calls it
//     is not stated by calls), and the method's callee posting. The row is a call-layer row (layerRow) and opens the
//     method's caller set with its reason (calledBack). A type link cannot fix (an interface, an unstated type) writes no row: the
//     registration's entry row stays the object's, never every selected method of every type;
//   - through a library interface (named methods: cron calls a Job's Run): each named method as a callback of the
//     callee on the operand (callbackMethod: the repository method, the interface's dispatch node, or an Open break),
//     of completeness compl (Exact, or ClosedSet for a rule applied at an assumed version).
func (l *linker) registeredMethods(f *fn, i int, callee catalog.Callee, args []model.Operand, recv uint32, compl model.Completeness) {
	o := &f.body.Ops
	nops := uint32(len(o.Kind))
	for _, e := range l.rules(callee).Entries {
		prov := catalogued(e, compl)
		for n := range e.Wiring {
			wr := &e.Wiring[n]
			// a held route whose methods are named, or a middleware object whose methods are (a guard's canActivate)
			byMethods := wr.Methods != nil && (wr.Kind == catalog.WireRoute && wr.Held || wr.Kind == catalog.WireUse)
			if wr.Kind != catalog.WireRegister && !byMethods || wr.Handler == nil {
				continue
			}
			if wr.Methods == nil {
				l.registeredModule(f, i, *wr.Handler, args)
				continue
			}
			type operand struct{ x, slot uint32 }
			var ops []operand
			switch h := wr.Handler; h.Kind {
			case model.PositionReceiver:
				ops = append(ops, operand{recv, 1})
			case model.PositionArg:
				k := int(h.Index)
				if elems := f.body.PackedElems(model.OpIx(i)); wr.Rest && k == len(args)-1 && len(elems) > 0 {
					for j, x := range elems {
						ops = append(ops, operand{uint32(x), model.PackedSlot(uint32(len(args)), uint32(j))})
					}
				} else if k < len(args) {
					ops = append(ops, operand{uint32(args[k]), 3 + uint32(k)})
				}
			case model.PositionInvalid, model.PositionResult, model.PositionWhole:
			}
			for _, op := range ops {
				if op.x == uint32(model.NoOp) || op.x >= nops {
					continue
				}
				if mf := wr.Methods; mf.Form == catalog.MethodsNamed {
					for _, m := range mf.Calls {
						l.callbackMethod(f, i, op.x, op.slot, m, prov)
					}
					continue
				}
				l.registeredOn(f, i, op.x, op.slot, *wr.Methods)
			}
		}
	}
}

// registeredModule links the callables a registration hands to its library as the members of a module's namespace
// object (a WireRegister wiring naming no method filter, whose handler — an argument, or a member of an object literal
// the call is passed: Worker.create({ activities }) — is a read of a repository module's namespace object, `import *
// as activities`): the library reads the object's members by their keys and keeps each function under its key, so
// every callable the module exports is registered. One EdgeKCallback row from the call to each, Open with
// ReasonReflection (the library enumerates the object; no call in code names the callable), and the callable's
// callee posting. The names it is registered under are its export names (model.AttributeExport), which the reader
// reads with the row. A handler of any other value writes no row here: a function value is the registration's own
// item (derive across), and an object the call does not state member by member is continued by hops.
func (l *linker) registeredModule(f *fn, i int, h catalog.Endpoint, args []model.Operand) {
	o := &f.body.Ops
	nops := uint32(len(o.Kind))
	if h.Kind != model.PositionArg || h.Keyword != "" || h.Below || h.Part != catalog.PartWhole || h.Inner != catalog.PartWhole ||
		strings.IndexByte(h.Field, '.') >= 0 || int(h.Index) >= len(args) {
		return
	}
	slot := 3 + uint32(h.Index)
	x := uint32(args[h.Index])
	if x >= nops {
		return
	}
	if h.Field != "" {
		// a member of an object literal the call is passed: its one field write of that name, when the literal
		// gives the member by no other form (a spread, a computed key)
		if o.Kind[x] != model.OpConstructObject {
			return
		}
		w := -1
		for j, k := range o.Kind {
			if uint32(o.A[j]) != x {
				continue
			}
			switch {
			case k == model.OpCopyMembers || k == model.OpElemWrite:
				return
			case k == model.OpFieldWrite && f.tab.sym(model.SymIx(o.B[j])).name == h.Field:
				if w >= 0 {
					return
				}
				w = j
			}
		}
		if w < 0 {
			return
		}
		x = uint32(o.C[w])
	}
	for steps := 0; steps < len(o.Kind) && x < nops && o.Kind[x] == model.OpConvert && uint32(o.A[x]) < nops; steps++ {
		x = uint32(o.A[x])
	}
	if x < nops && o.Kind[x] == model.OpConstructObject {
		l.registeredObject(f, i, x, slot)
		return
	}
	if x >= nops || o.Kind[x] != model.OpGlobalRead {
		return
	}
	s := f.tab.sym(model.SymIx(o.A[x]))
	if s.kind != model.SymPackage || s.pkg == "" || !l.lk.repo[s.pkg] {
		return
	}
	for _, t := range l.lk.moduleCallables(s.pkg) {
		l.add(edge{kind: model.EdgeKCallback, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: slot, prov: open, reason: model.ReasonReflection})
		l.post(t.key, model.IndexCallee, f, i)
	}
}

// registeredObject links the callables a registration hands to its library as the members of an object literal x
// (Temporal's Worker.create({ activities: { greet, farewell: bye } }), the SDK enumerating the object's entries):
// each function the literal writes under a key — a function's reference or a function expression — gets one
// EdgeKCallback row from the call, Open with ReasonReflection, as a module namespace's exports do. The key a member
// is registered under is the literal's field write naming it (memgraph objectMemberKeys); a member the literal gives
// by no key (a spread) is no row.
func (l *linker) registeredObject(f *fn, i int, x, slot uint32) {
	o := &f.body.Ops
	nops := uint32(len(o.Kind))
	for j, k := range o.Kind {
		if k != model.OpFieldWrite || uint32(o.A[j]) != x || uint32(o.C[j]) >= nops {
			continue
		}
		v := uint32(o.C[j])
		var ts []target
		if k := o.Kind[v]; k == model.OpFuncRef && model.FuncRefForm(o.Sub[v]) == model.FuncRefFunction {
			ts = l.lk.resolve(nil, f.tab.sym(model.SymIx(o.A[v])))
		} else if s := f.tab.sym(model.SymIx(o.A[v])); k == model.OpClosure && s.kind != model.SymMethod {
			// a function expression (an object literal's method is a member, which no closure's creation names)
			s.recv = l.closureOwner(f)
			ts = l.lk.resolve(nil, s)
		}
		for _, t := range ts {
			if !t.repo {
				continue
			}
			l.add(edge{kind: model.EdgeKCallback, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: slot, prov: open, reason: model.ReasonReflection})
			l.post(t.key, model.IndexCallee, f, i)
		}
	}
}

// registeredOn writes the reflection rows of registeredMethods for operand x (operand slot) of library call op i:
// the methods of x's static type that filter mf selects. A value's method set is its value set: a method with a
// pointer receiver is not the framework's to call on it.
func (l *linker) registeredOn(f *fn, i int, x, slot uint32, mf catalog.MethodFilter) {
	o := &f.body.Ops
	ty := &f.body.Types
	for steps := 0; steps < len(o.Kind) && o.Kind[x] == model.OpConvert && model.ConvertKind(o.Sub[x]) == model.ConvertToInterface &&
		uint32(o.A[x]) < uint32(len(o.Kind)); steps++ {
		x = uint32(o.A[x]) // the value the conversion boxes: its static type decides the methods
	}
	t := o.Type[x]
	pointer := false
	if t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t, pointer = ty.Elem[t], true
	}
	t = instanceOfClassObject(ty, t)
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance {
		return
	}
	s := f.tab.sym(ty.Sym[t])
	name := s.name
	if s.recv != "" {
		name = s.recv + "." + s.name
	}
	if mf.Form == catalog.MethodsNames {
		l.registeredNames(f, i, slot, s.pkg, name, mf.Names)
		return
	}
	row, ok := l.lk.typ(s.pkg, name)
	r := l.lk.r
	if !ok || r.Types.Flags[row]&model.SurfaceInterface != 0 {
		return
	}
	for mr := r.Types.MethFirst[row]; mr < r.Types.MethFirst[row]+r.Types.MethCount[row]; mr++ {
		m := l.lk.str(r.Methods.Method[mr])
		if r.Methods.Unit[mr] == model.NoIndex || r.Methods.Ptr[mr] != 0 && !pointer || !selected(mf, m, r.Methods.Shape[mr]) {
			continue
		}
		decl := sym{kind: model.SymMethod, pkg: l.lk.unitID(r.Methods.Unit[mr]).path, recv: l.lk.str(r.Methods.Recv[mr]), name: m}
		if !l.lk.repo[decl.pkg] {
			continue // promoted from an embedded library type: the library's own code
		}
		for _, target := range l.lk.resolve(nil, decl) {
			if !target.repo { // every alternative of a method declared once per build condition
				continue
			}
			l.add(edge{kind: model.EdgeKCallback, src: self(f, uint32(i)), dst: l.ref(target, 0), aux: slot, prov: open, reason: model.ReasonReflection})
			l.post(target.key, model.IndexCallee, f, i)
		}
	}
}

// instanceOfClassObject is the type whose methods a registration of a value of type t runs: a class object's
// (model.TypeMeta) is its instances' type, which the framework builds and calls the methods of; any other type is
// itself. The scan's operand rows read an operand's type the same way (callOperandTypes), so the packages of the
// class's chain of bases that registeredNames reads are among the link unit's touches (memberPackages).
func instanceOfClassObject(ty *model.Types, t model.TypeIx) model.TypeIx {
	if t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypeMeta {
		return ty.Elem[t]
	}
	return t
}

// registeredNames writes the rows of a names filter (catalog.MethodsNames) on operand slot of library call op i whose
// static type is class (pkg, typ): per name, the method the class's chain of bases reaches by it (memberChain), its
// row's callable end carrying the name's ordinal and whether the chain was read to its end.
func (l *linker) registeredNames(f *fn, i int, slot uint32, pkg, typ string, names []string) {
	type found struct {
		k       int
		targets []target
	}
	var hits []found
	chainOpen := false
	for k, n := range names {
		ts, known := l.memberChain(pkg, typ, n)
		if len(ts) == 0 && !known {
			chainOpen = true
		}
		if len(ts) > 0 {
			hits = append(hits, found{k, ts})
		}
	}
	for _, h := range hits {
		sub := uint32(h.k) + 1
		if chainOpen {
			sub |= model.CallbackChainOpen
		}
		for _, t := range h.targets {
			if !t.repo {
				continue
			}
			l.add(edge{kind: model.EdgeKCallback, src: self(f, uint32(i)), dst: l.ref(t, sub), aux: slot, prov: open, reason: model.ReasonReflection})
			l.post(t.key, model.IndexCallee, f, i)
		}
	}
}

// selected reports whether a reflective filter selects method name of the given shapes: a prefix by its name, a
// shape by an exported name and the shape.
func selected(mf catalog.MethodFilter, name string, shape model.MethodShape) bool {
	switch mf.Form {
	case catalog.MethodsPrefix:
		return strings.HasPrefix(name, mf.Prefix)
	case catalog.MethodsShape:
		return exported(name) && shape&mf.Shape == mf.Shape
	case catalog.MethodsExported:
		return exported(name)
	case catalog.MethodsInvalid, catalog.MethodsNamed:
	}
	return false
}

// exported reports whether a Go method name is exported (its first letter is upper case): reflection lists only
// those.
func exported(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

// layerRow reports whether a links row is a call-layer row: a call, or a library's call of a repository callable —
// a method a registration names, by reflection (registeredMethods), or a callback a rule states (callbackMethods) —,
// which also opens the callable's caller set (calledBack).
func layerRow(kind model.EdgeKind) bool {
	return callKinds[kind] || kind == model.EdgeKCallback
}

// layerAux is a call-layer row's aux from its links row's: a call's flags (defer, go, creation …); none for a
// library's call (EdgeKCallback), whose links aux is the operand slot, no flag.
func layerAux(kind model.EdgeKind, aux uint32) uint32 {
	if kind == model.EdgeKCallback {
		return 0
	}
	return aux
}

// calledBack is why a callable a library calls (a call-layer EdgeKCallback row of reason r into it) has callers no
// call in code states: by reflection, the methods a registration names; otherwise the library holds the value and
// may call it again at other calls the rules do not state (outside code).
func calledBack(r model.Reason) model.Reason {
	if r == model.ReasonReflection {
		return r
	}
	return model.ReasonOutsideCode
}
