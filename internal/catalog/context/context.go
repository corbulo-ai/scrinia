// Package context is the catalogue of context: a context's cancellation is the cell context#done of the context
// object. Making a child carries the parent's cell to the child's; the cancel function is bound to the child and
// its call writes the cell; a deadline's timer writes it too; Done, Err and Cause read it. AfterFunc runs its
// function once the context is done. WithValue and the Cause variants of the deadline functions are not stated here.
package context

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	pkg  = "context"
	done = c.ContextDone
)

// Package is the context catalogue package.
var Package = &c.Package{ID: 31, Name: "context", Entries: entries(), Cells: []c.Cell{
	{Name: done, Source: "context@go1.25.7 src/context/context.go:431-439: cancelCtx{Context; mu; done atomic.Value; children; err atomic.Value; cause error}; 549-579 cancel sets them once"},
}}

func entries() []c.Entry {
	recv, a0, r0 := c.Recv(), c.Arg(0), c.Res(0)
	at := func(e c.Entry, s *c.Summary) c.Entry {
		e.Summary, e.Module, e.Versions = s, c.StandardModule, c.Versions{Min: "go1.25.7", Max: "go1.25.7"}
		return e
	}
	child := c.CellOf(r0, done)
	zero := uint8(0)
	// derived is the making of a child: the child holds its parent (its values and deadline are the parent's unless
	// it sets its own), the parent's cancellation reaches the child's, and result 1 is the cancel function bound to
	// the child. A timer (params > 1: a deadline or a timeout) cancels the child too. A nil parent panics. Making
	// the child calls methods of the parent (catalog.ContextParentMethods). Neither result is nil: context.go:240-243 and 260-263
	// return the new *cancelCtx and a function literal, 632-656 a new *timerCtx or WithCancel's two, and a literal.
	derived := func(params uint8, timer bool) *c.Summary {
		s := &c.Summary{Params: params, NResults: 2, Complete: true, Panics: true,
			Results:   []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}, {Slot: 1, Fresh: true, Nil: c.NilNever, Bound: &zero}},
			Flows:     c.ContextFromParent(r0),
			Facts:     []c.Fact{c.NotNil(0), c.NotNil(1)},
			Callbacks: c.ContextParentMethods(r0, timer)}
		if timer {
			s.Flows = append(s.Flows, c.Flow{From: c.Arg(1), To: r0, How: c.HowDerived})
			s.Externals = []c.External{{To: child, Source: model.InputClock}}
		}
		return s
	}
	labels := []model.LabelKind{model.LabelCancel}
	fresh := &c.Summary{NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	read := func(how c.How) *c.Summary {
		return &c.Summary{NResults: 1, Complete: true, Flows: []c.Flow{{From: c.CellOf(recv, done), To: r0, How: how}}}
	}
	timed := c.Entry{Labels: []model.LabelKind{model.LabelSchedule}}
	return []c.Entry{
		at(c.Rule(c.Fn(pkg, "WithCancel"), c.Entry{}), derived(1, false)),
		at(c.Rule(c.Fn(pkg, "WithCancelCause"), c.Entry{}), derived(1, false)),
		at(c.Rule(c.Fn(pkg, "WithDeadline"), timed), derived(2, true)),
		at(c.Rule(c.Fn(pkg, "WithTimeout"), timed), derived(2, true)),
		// The cancel functions: a call of a value of the type cancels the context the value is bound to — it writes
		// the cell, stated below the function value (the rule's receiver is the value called).
		at(c.Rule(c.Fn(pkg, "CancelFunc"), c.Entry{Labels: labels}), &c.Summary{Complete: true, Writes: []c.Endpoint{c.CellOf(recv, done)}}),
		at(c.Rule(c.Fn(pkg, "CancelCauseFunc"), c.Entry{Labels: labels}), &c.Summary{Params: 1, Complete: true,
			Flows: []c.Flow{{From: a0, To: c.CellOf(recv, done), How: c.HowCopy}}}),
		at(c.Rule(c.Fn(pkg, "Background"), c.Entry{}), fresh),
		at(c.Rule(c.Fn(pkg, "TODO"), c.Entry{}), fresh),
		// AfterFunc: f runs in its own goroutine once the context is cancelled, after the call returns; result 0 is the stop
		// function (context.go:308-325)
		at(c.Rule(c.Fn(pkg, "AfterFunc"), c.Entry{Events: []c.Event{{Kind: c.EventSchedule, Object: c.Arg(1)}}, Labels: []model.LabelKind{model.LabelSchedule}}),
			&c.Summary{Params: 2, NResults: 1, Callbacks: []c.Callback{{Function: c.Arg(1), When: c.WhenLater}}}),
		// WithoutCancel: the child holds its parent for its values; no cancellation reaches it.
		at(c.Rule(c.Fn(pkg, "WithoutCancel"), c.Entry{}), &c.Summary{Params: 1, NResults: 1, Complete: true, Panics: true,
			Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}, Flows: []c.Flow{{From: a0, To: r0, How: c.HowDerived}}}),
		// Done and Err are the interface's contract (context.go:71-163: the interface, whose doc states what every Context does;
		// 448-471 cancelCtx's): stated at a call through the interface.
		at(c.Rule(c.M(pkg, "Context", "Done"), c.Entry{Labels: labels, Contract: true}), read(c.HowCopy)),
		at(c.Rule(c.M(pkg, "Context", "Err"), c.Entry{Labels: labels, Contract: true}), read(c.HowDerived)),
		// Cause looks up the nearest *cancelCtx by c.Value(&cancelCtxKey) (context.go:288-289): a method of its operand.
		at(c.Rule(c.Fn(pkg, "Cause"), c.Entry{}), &c.Summary{Params: 1, NResults: 1, Complete: true,
			PanicsOnly: "a nil context, or a context type of the program whose Value or Err panics (context.go:288-306)",
			Flows:      []c.Flow{{From: c.CellOf(a0, done), To: r0, How: c.HowDerived}},
			Callbacks:  []c.Callback{c.ContextMethod("Value", c.WhenNow, []c.Passed{c.Made()}, nil)}}),
	}
}
