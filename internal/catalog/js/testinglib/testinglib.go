// Package testinglib is the catalogue of Testing Library (npm:@testing-library/react, npm:@testing-library/dom,
// npm:@testing-library/user-event): render renders an element now (its component is called with the element's
// props), renderHook calls its callback in a test component, act and waitFor run callbacks, fireEvent and
// userEvent dispatch events to the element's listeners.
package testinglib

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	rtl  = "npm:@testing-library/react"
	dom  = "npm:@testing-library/dom"
	user = "npm:@testing-library/user-event"
)

// Package is the Testing Library catalogue package.
var Package = &c.Package{ID: 43, Name: "testing-library", Entries: entries()}

// events are the event kinds of fireEvent's members.
var events = []string{"click", "change", "input", "submit", "keyDown", "keyUp", "focus", "blur", "mouseOver", "scroll"}

func entries() []c.Entry {
	rows := []s.Row{
		s.R("render", func() *s.S {
			return s.Sig(2).Fresh().Calls(c.Callback{Function: s.A0.At("type"), When: c.WhenNow, Params: []c.Passed{c.Pass(s.A0.At("props"))}})
		}),
		s.R("renderHook", func() *s.S {
			return s.Sig(2).Fresh().Calls(c.Callback{Function: s.A0, When: c.WhenRepeated, Params: []c.Passed{c.Pass(s.A1.At("initialProps"))},
				Results: s.Ret(s.P(s.R0.At("result.current")))})
		}),
		s.R("act", func() *s.S {
			return s.Sig(1).Fresh().Calls(c.Callback{Function: s.A0, When: c.WhenNow, Results: s.Ret(s.P(s.R0.Elem())), Awaited: true})
		}),
		s.R("cleanup", func() *s.S { return s.Sig(0).Void().Label(model.LabelTestTeardown) }),
	}
	waits := []s.Row{
		// waitFor runs its callback now and again until it stops throwing or the timeout passes
		s.R("waitFor", func() *s.S {
			return s.Sig(2).Fresh().Calls(c.Callback{Function: s.A0, When: c.WhenRepeated, Results: s.Ret(s.P(s.R0.Elem())), Awaited: true}).
				Label(model.LabelAssert)
		}),
		s.R("waitForElementToBeRemoved", func() *s.S { return s.AsyncMade(2).Label(model.LabelAssert) }),
		s.R("fireEvent", func() *s.S { return s.Publish(2) }),
	}
	var out []c.Entry
	for _, r := range rows {
		out = append(out, r.Rule(c.Fn(rtl, r.Name)))
	}
	// @testing-library/react re-exports @testing-library/dom's waits and fireEvent (export *): they are keyed on
	// the declaring package
	for _, r := range waits {
		out = append(out, r.Rule(c.Fn(dom, r.Name)))
	}
	for _, ev := range events {
		out = append(out, c.Rule(c.M(dom, "FireObject", ev), s.Publish(2).Entry()))
	}
	// userEvent is `declare const userEvent: {…}`: its direct API is keyed on `typeof userEvent`; setup()'s
	// result is the exported alias UserEvent, whose mapped members mirror it
	for _, recv := range []string{"typeof userEvent", "UserEvent"} {
		for _, name := range []string{"click", "dblClick", "tripleClick", "type", "clear", "keyboard", "pointer", "hover", "unhover",
			"selectOptions", "deselectOptions", "upload", "tab", "paste", "copy", "cut"} {
			out = append(out, ruleAt(c.M(user, recv, name), s.AsyncMade(3).Label(model.LabelPublish)))
		}
		out = append(out, ruleAt(c.M(user, recv, "setup"), s.Sig(1).Fresh()))
	}
	return out
}

// ruleAt is a rule for callee from a contract built in a loop (its source is the loop's line).
//
//go:noinline
func ruleAt(callee c.Callee, sh *s.S) c.Entry {
	e := sh.Entry()
	e.Callee, e.Source = callee, c.Here()
	return e
}
