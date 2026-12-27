package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// The checks below read the declared types of a rule's positions: what the declarations confirm (V7 field paths,
// V8 invoked inputs and methods) and what they refute (V11).

// position is the declared type of an endpoint: of each argument from the variadic parameter's index its element
// type. ok is false when the endpoint is outside the declaration (reported by the range checks).
func position(d *declared, e record.Endpoint) (tref, bool) {
	var x ast.Expr
	switch ps, rs := d.params(), d.results(); {
	case e.Kind == "arg" && e.Index >= 0 && e.Index < len(ps):
		x = ps[e.Index]
		if el, ok := x.(*ast.Ellipsis); ok {
			x = el.Elt
		}
	case e.Kind == "recv" && d.recvType != nil:
		x = d.recvType
	case e.Kind == "res" && e.Index >= 0 && e.Index < len(rs):
		x = rs[e.Index]
	default:
		return tref{}, false
	}
	return tref{d.pkg, d.file, x}, true
}

// at names an endpoint for a finding.
func at(e record.Endpoint) string {
	if e.Kind == "recv" {
		return "the receiver"
	}
	k := "argument"
	if e.Kind == "res" {
		k = "result"
	}
	return fmt.Sprintf("%s %d", k, e.Index)
}

// invoked is the declared type of an invoked input: the position's type, or the type of the field the endpoint
// names below it. ok is false for a result, a position outside the signature or a field the fields check reports.
func invoked(d *declared, e record.Endpoint) (tref, bool) {
	t, ok := position(d, e)
	if !ok || e.Kind == "res" {
		return tref{}, false
	}
	if e.Field == "" {
		return t, true
	}
	ft, found := t.fieldType(e.Field)
	return ft, found == yes
}

// atField names an endpoint and the field it names, for a finding.
func atField(e record.Endpoint) string {
	if e.Field == "" {
		return at(e)
	}
	return fmt.Sprintf("%s field %s", at(e), e.Field)
}

// checkInvokes reports an invoked input whose declared type is not confirmed callable (a function, or an interface
// with a method; the empty interface names nothing to call: a method of it is a callback with method), a
// callback's function value whose type is not confirmed a function, a callback's method that is not confirmed an
// interface's method, and a non-optional method the operand's declared type is not confirmed to have.
func checkInvokes(r record.Record, d decl, lib library) []string {
	s := r.Summary
	if s == nil {
		return nil
	}
	var bad []string
	for _, in := range s.Invokes {
		t, ok := invokedSlot(d, in)
		if !ok {
			continue // reported by the range and field checks
		}
		if t.invocable() != yes {
			bad = append(bad, fmt.Sprintf("cannot confirm a callable type (%s)", atField(in)))
		}
	}
	for i, cb := range s.Callbacks {
		t, ok := invokedSlot(d, cb.Function)
		if !ok {
			continue
		}
		m := cb.Method
		if m == nil {
			switch _, _, fn := t.function(); fn {
			case unknown:
				bad = append(bad, fmt.Sprintf("callback %d: cannot confirm %s is a function", i, atField(cb.Function)))
			case no:
				bad = append(bad, fmt.Sprintf("callback %d: %s (%s) is not a function; a method of it is a callback with method",
					i, atField(cb.Function), t.text()))
			}
			continue
		}
		name := fmt.Sprintf("%s.%s#%s", m.Pkg, m.Recv, m.Name)
		switch _, _, is, known := lib.interfaceMethod(m.Pkg, m.Recv, m.Name); {
		case !known:
			bad = append(bad, fmt.Sprintf("callback %d: cannot confirm %s is an interface method", i, name))
		case !is:
			bad = append(bad, fmt.Sprintf("callback %d: %s is no interface method", i, name))
		}
		if cb.Optional {
			continue
		}
		switch t.hasMethod(m.Name) {
		case unknown:
			bad = append(bad, fmt.Sprintf("callback %d: cannot confirm %s has method %s", i, atField(cb.Function), m.Name))
		case no:
			bad = append(bad, fmt.Sprintf("callback %d: %s (%s) has no method %s; a method called only where the operand has it is optional",
				i, atField(cb.Function), t.text(), m.Name))
		}
	}
	return bad
}

// invokedSlot is the declared type of an invoked input: the position's, or (Go) the type of the field the endpoint
// names below it. ok is false for a result, a position outside the declaration or a field not confirmed.
func invokedSlot(d decl, e record.Endpoint) (slotType, bool) {
	if e.Kind == "res" {
		return nil, false
	}
	if e.Field == "" {
		return d.slot(e)
	}
	if g, ok := d.(*declared); ok {
		if t, ok := invoked(g, e); ok {
			return t, true
		}
	}
	return nil, false
}

// checkFields reports a field path that is not a field of its endpoint's declared type, or that cannot be confirmed
// one. A cell name ("<package>.<Type>#<cell>") is confirmed when a cell line of the checked files declares it (cells)
// and the endpoint is below its position; any other is declared by the module's hand catalogue, which the checker
// does not load: it cannot be confirmed here. A result contract's cell is one the files declare.
func checkFields(r record.Record, dl decl, cells map[string]bool) []string {
	var bad []string
	d, isGo := dl.(*declared)
	if s := r.Summary; s != nil {
		for i, x := range s.Result {
			if x.Cell != "" && !cells[x.Cell] {
				bad = append(bad, fmt.Sprintf("result row %d: cell %q is declared by no cell line of the checked files", i, x.Cell))
			}
			if x.Shared != nil && !cells[x.Shared.Cell] {
				bad = append(bad, fmt.Sprintf("result row %d: shared cell %q is declared by no cell line of the checked files", i, x.Shared.Cell))
			}
		}
	}
	for _, e := range endpoints(r) {
		if e.ep.Depth > 1 && (e.ep.Field == "" || !strings.Contains(e.ep.Field, "#")) {
			bad = append(bad, fmt.Sprintf("%s: a depth names how far below its position a declared cell is", e.where))
		}
		if e.ep.Field == "" {
			continue
		}
		if strings.Contains(e.ep.Field, "#") {
			switch {
			case cells[e.ep.Field] && e.ep.Below:
			case cells[e.ep.Field]:
				bad = append(bad, fmt.Sprintf("%s: cell %q is the memory below its position: below must be set", e.where, e.ep.Field))
			default:
				bad = append(bad, fmt.Sprintf("%s: cannot confirm cell %q (no cell line of the checked files declares it)", e.where, e.ep.Field))
			}
			continue
		}
		if !isGo { // the field checks read Go struct declarations
			bad = append(bad, fmt.Sprintf("%s: cannot confirm field %q: fields are confirmed in Go declarations only", e.where, e.ep.Field))
			continue
		}
		t, ok := position(d, e.ep)
		if !ok {
			continue
		}
		switch _, found := t.fieldType(e.ep.Field); found {
		case unknown:
			bad = append(bad, fmt.Sprintf("%s: cannot confirm field %q of %s (%s)", e.where, e.ep.Field, at(e.ep), types.ExprString(t.e)))
		case no:
			bad = append(bad, fmt.Sprintf("%s: %s (%s) has no field %q", e.where, at(e.ep), types.ExprString(t.e), e.ep.Field))
		}
	}
	return bad
}

// checkTypes reports what the declared types refute: a write, or memory below, at a position whose type holds no
// pointer-like cell; a fresh result of such a type; a nil contract, or a nil fact, on a position that cannot be nil.
// An undecided type is no finding: these checks refute, they never need to confirm.
func checkTypes(r record.Record, d decl) []string {
	s := r.Summary
	if s == nil {
		return nil
	}
	var bad []string
	for _, e := range endpoints(r) {
		below := e.ep.Below || e.use == useWrite && e.ep.Kind != "res"
		if !below {
			continue
		}
		t, ok := d.slot(e.ep)
		if ok && t.pointerLike() == no {
			bad = append(bad, fmt.Sprintf("%s: memory below %s, whose type %s holds no pointer", e.where, at(e.ep), t.text()))
		}
	}
	contract := func(where string, x record.Result) {
		t, ok := d.slot(record.Endpoint{Kind: "res", Index: x.Slot})
		if !ok {
			return
		}
		if x.Fresh && t.pointerLike() == no {
			bad = append(bad, fmt.Sprintf("%s: fresh, and result %d (%s) holds no pointer", where, x.Slot, t.text()))
		}
		if x.Nil != "" && t.nilable() == no {
			bad = append(bad, fmt.Sprintf("%s: nil contract %q, and result %d (%s) cannot be nil", where, x.Nil, x.Slot, t.text()))
		}
	}
	for i, x := range s.Result {
		contract(fmt.Sprintf("result row %d", i), x)
	}
	for i, k := range s.Conditional {
		if k.Result != nil {
			contract(fmt.Sprintf("conditional %d result", i), *k.Result)
		}
	}
	nilFact := func(where string, of record.Endpoint, measure string, kind string) {
		if kind != "nil" || measure != "value" || of.Field != "" || of.Below {
			return
		}
		if t, ok := d.slot(of); ok && t.nilable() == no {
			bad = append(bad, fmt.Sprintf("%s: compared with nil, and %s (%s) cannot be nil", where, at(of), t.text()))
		}
	}
	for i, f := range s.Facts {
		if f.Of != nil && f.Lit != nil {
			nilFact(fmt.Sprintf("fact %d", i), *f.Of, f.Measure, f.Lit.Kind)
		}
		for j, w := range f.When {
			nilFact(fmt.Sprintf("fact %d condition %d", i, j), w.Of, w.Measure, w.Lit.Kind)
		}
	}
	return bad
}
