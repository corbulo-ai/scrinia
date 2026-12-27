package link

import (
	"cmp"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// operandRow is one row of a scan's operand callees (model.ScanRefs.OperandCalleePkg…): a callee of the unit's calls
// and the named type of another package one of those calls hands it.
type operandRow struct {
	calleePkg, calleeRecv, calleeName string
	pkg, typ                          string // the operand's type: import path, owner-qualified name
}

func (a operandRow) less(b operandRow) bool {
	return cmp.Or(cmp.Compare(a.calleePkg, b.calleePkg), cmp.Compare(a.calleeRecv, b.calleeRecv), cmp.Compare(a.calleeName, b.calleeName),
		cmp.Compare(a.pkg, b.pkg), cmp.Compare(a.typ, b.typ)) < 0
}

// callOperandTypes adds to rows, for direct call op i of body f, its callee (the symbol its function reference
// names, by its catalogue name) with each named type of a package other than path that an operand of the call has:
// its receiver (a method value's or a method expression's too), its arguments and the elements packed into its
// variadic parameter, each the static type a library call runs a method on (staticOperandType: through its
// conversions to an interface and its pointers; a class object's instances' type, whose methods a registration of
// the class runs: instanceOfClassObject). The operands link may run a catalogue rule's method on
// (callbackMethods, registeredMethods) are among them.
func callOperandTypes(f *fn, i int, path string, rows map[operandRow]bool) {
	b := f.body
	o := &b.Ops
	ref := uint32(o.A[i])
	if ref >= uint32(len(o.Kind)) || o.Kind[ref] != model.OpFuncRef {
		return
	}
	s := f.tab.sym(model.SymIx(o.A[ref]))
	if s.pkg == "" {
		return
	}
	var xs []uint32
	if o.B[i] != model.NoOperand {
		xs = append(xs, uint32(o.B[i]))
	}
	if model.FuncRefForm(o.Sub[ref]) == model.FuncRefMethodValue && o.B[ref] != model.NoOperand {
		xs = append(xs, uint32(o.B[ref]))
	}
	sp := o.Extra[i]
	for _, a := range b.Operands[sp.Off : sp.Off+sp.N] {
		xs = append(xs, uint32(a))
	}
	for _, a := range b.PackedElems(model.OpIx(i)) {
		xs = append(xs, uint32(a))
	}
	ty := &b.Types
	for _, x := range xs {
		t := instanceOfClassObject(ty, staticOperandType(f, x))
		if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance {
			continue
		}
		ts := f.tab.sym(ty.Sym[t])
		if ts.pkg == "" || ts.pkg == path {
			continue // the unit's own types' method sets are its scan's, their declaring packages its touches
		}
		rows[operandRow{calleePkg: s.pkg, calleeRecv: s.recv, calleeName: s.catalogueName(), pkg: ts.pkg, typ: joinOwner(ts.recv, ts.name)}] = true
	}
}

// operandMembers adds to members, per operand callee row of scan sc, the (type, method) pairs of the methods a
// catalogue rule of the callee (any version: catalog.InputMethods) has the library call on an input, on the row's
// operand type: link may resolve each through that type's method set (callbackOn, dispatchRow), in the package
// declaring it, which memberPackages then touches.
func operandMembers(sc *model.LinkScan, cat *catalog.Catalog, members map[string]map[[2]string]bool) {
	if cat == nil {
		return
	}
	r := &sc.Refs
	str := func(x model.StrIx) string { return sc.Strings.At(x) }
	for k := range r.OperandCalleePkg {
		callee := catalog.Callee{Pkg: str(r.OperandCalleePkg[k]), Recv: str(r.OperandCalleeRecv[k]), Name: str(r.OperandCalleeName[k])}
		ms := cat.InputMethods(callee)
		if len(ms) == 0 {
			continue
		}
		p, typ := str(r.OperandPkg[k]), str(r.OperandType[k])
		if members[p] == nil {
			members[p] = map[[2]string]bool{}
		}
		for _, m := range ms {
			members[p][[2]string{typ, m.Name}] = true
		}
	}
}
