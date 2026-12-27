package catalog

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Read is a stated read of label (Access).
func Read(label model.LabelKind) Access { return Access{Label: label, Dir: model.AccessRead} }

// Write is a stated write of label (Access).
func Write(label model.LabelKind) Access { return Access{Label: label, Dir: model.AccessWrite} }

// ByStatement is the direction of label decided by the SQL text the call passes at at (Access).
func ByStatement(label model.LabelKind, at Endpoint) Access {
	return Access{Label: label, Form: AccessByStatement, At: at}
}

// ByOpenMode is the direction of label decided by the open flags or mode the call passes at at; dflt is the
// direction when the call does not pass it (model.AccessInvalid: not known) (Access).
func ByOpenMode(label model.LabelKind, at Endpoint, dflt model.EffectAccess) Access {
	return Access{Label: label, Form: AccessByOpenMode, At: at, Dir: dflt}
}

// validateAccess checks a rule's access forms: each names a directional label once, a stated one states read or
// write, an operand form names an argument or the receiver.
func (e *Entry) validateAccess(fail func(format string, args ...any)) {
	seen := map[model.LabelKind]bool{}
	for i, a := range e.Access {
		if !model.DirectionalLabel(a.Label) {
			fail("access %d: label %s has no direction (Store and File have)", i, a.Label)
		}
		if seen[a.Label] {
			fail("access %d: a second access of label %s", i, a.Label)
		}
		seen[a.Label] = true
		switch a.Form {
		case AccessStated:
			if a.Dir != model.AccessRead && a.Dir != model.AccessWrite {
				fail("access %d: a stated access is a read or a write", i)
			}
		case AccessByStatement, AccessByOpenMode:
			if a.At.Kind != model.PositionArg && a.At.Kind != model.PositionReceiver || a.At.Below || a.At.Field != "" {
				fail("access %d: the operand deciding it is an argument or the receiver itself", i)
			}
			if a.At.Kind == model.PositionReceiver && e.Callee.Recv == "" {
				fail("access %d: the receiver of a function", i)
			}
			if a.Dir != model.AccessInvalid && a.Dir != model.AccessRead && a.Dir != model.AccessWrite {
				fail("access %d: the direction without the operand is a read, a write or not known", i)
			}
			if a.Form == AccessByStatement && a.Dir != model.AccessInvalid {
				fail("access %d: a statement the call does not pass decides nothing", i)
			}
		default:
			fail("access %d: undefined form %d", i, a.Form)
		}
	}
}

// accessLabelled refuses an access of a label no rule of the callee gives it: the direction would be of no effect
// the call has.
func accessLabelled(callee Callee, es []*Entry) error {
	labels := map[model.LabelKind]bool{}
	for _, e := range es {
		for _, k := range e.Labels {
			labels[k] = true
		}
	}
	for _, e := range es {
		for _, a := range e.Access {
			if !labels[a.Label] {
				return fmt.Errorf("%s rule %s: states the access of %s, which no rule of the callee labels it with", e.pkg.Name, callee, a.Label)
			}
		}
	}
	return nil
}

// validateTextLabels checks a rule's text labels: each names a label, a literal text and an argument or the receiver
// itself, and no label twice.
func (e *Entry) validateTextLabels(fail func(format string, args ...any)) {
	seen := map[model.LabelKind]bool{}
	for i, t := range e.TextLabels {
		if !t.Label.Valid() {
			fail("text label %d: no label", i)
		}
		if seen[t.Label] {
			fail("text label %d: a second text label %s", i, t.Label)
		}
		seen[t.Label] = true
		if t.Text == "" {
			fail("text label %d: no text", i)
		}
		if t.At.Kind != model.PositionArg && t.At.Kind != model.PositionReceiver || t.At.Below || t.At.Field != "" {
			fail("text label %d: the operand deciding it is an argument or the receiver itself", i)
		}
		if t.At.Kind == model.PositionReceiver && e.Callee.Recv == "" {
			fail("text label %d: the receiver of a function", i)
		}
	}
}
