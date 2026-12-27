package model

import "fmt"

// AllowOpenWithoutReason lets the body's ops and blocks be Open without Provenance.Why. Only the Go translation
// calls it: it emits Open facts without a reason. Every other translator leaves it unset, so an Open fact it
// builds without a reason fails Finish.
func (b *BodyBuilder) AllowOpenWithoutReason() { b.openWithoutReason = true }

// unexplainedOps checks that every Open op and block exit of b says why: in its Provenance.Why, or, for an op
// standing for a not-modeled record (operand A an Opaques row), in that record's Reason. It runs on a valid body.
func unexplainedOps(b *Body) []error {
	var errs []error
	for i, p := range b.Ops.Prov {
		if s, _ := OpSchemaOf(b.Ops.Kind[i]); s.A.Kind == OperandOpaque {
			continue
		}
		if !p.Explained() && p.Basis != BasisDerived {
			errs = append(errs, fmt.Errorf("op %d (%v): Open without a reason (set Provenance.Why)", i, b.Ops.Kind[i]))
		}
	}
	for i, p := range b.Blocks.Prov {
		if !p.Explained() && p.Basis != BasisDerived {
			errs = append(errs, fmt.Errorf("block %d exit: Open without a reason (set Provenance.Why)", i))
		}
	}
	return errs
}

// unexplainedDecls checks that every Open declaration of f says why in its Provenance.Why.
func unexplainedDecls(f *FileFragment) []error {
	var errs []error
	for i, p := range f.Decls.Prov {
		if !p.Explained() && p.Basis != BasisDerived {
			errs = append(errs, fmt.Errorf("decl %d (%v): Open without a reason (set Provenance.Why)", i, f.Decls.Kind[i]))
		}
	}
	return errs
}
