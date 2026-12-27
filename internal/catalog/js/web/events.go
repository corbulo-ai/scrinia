package web

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// eventEntries: a listener is a W8 registration under its event type (called later, any number of times, with the
// event the dispatcher builds); dispatchEvent publishes an event to the target's listeners, now. They are keyed on
// EventTarget, which declares them: about 230 lib.dom interfaces (every HTML*Element, Window, Document, WebSocket…)
// redeclare addEventListener only to narrow the event map, and link resolves such a redeclaration to this rule
// through the interfaces the receiver inherits.
func eventEntries() []c.Entry {
	// the event type is each call's topic (invocation by name): a dispatch of an event whose type is a
	// constant reaches the listeners registered under it (the Event constructor writes its type)
	listen := []s.Row{
		s.R("addEventListener", func() *s.S { return s.Listener(3, 0, 1, c.WhenRepeated).Role(model.EffectTopic, s.A0) }),
		s.R("removeEventListener", func() *s.S { return s.Sig(3).Void() }),
		s.R("dispatchEvent", func() *s.S {
			return s.Publish(1).Role(model.EffectTopic, s.A0.At("type")).Role(model.EffectData, s.A0)
		}),
	}
	out := rules(listen, "EventTarget")
	// the receivers most listeners are added on redeclare the listener members with their own event maps (lib.dom.d.ts
	// Document, Window, Element, HTMLElement): a call on one is named on the redeclaring interface (link's
	// UncheckedType row), so each states the rows too
	out = append(out, rules(listen[:2], "Document", "Element", "HTMLElement")...)
	// the window's listener under "unhandledrejection" is the global rejection handler: the user agent dispatches the
	// event to the global object for each rejected promise no handler took (HTML §8.1.4.7, "unhandled promise
	// rejections"); a window's or the global's own listener only, never another target's
	global := []s.Row{s.R("addEventListener", func() *s.S {
		return s.Listener(3, 0, 1, c.WhenRepeated).Role(model.EffectTopic, s.A0).LabelIfText(model.LabelRejectionHandler, s.A0, "unhandledrejection")
	}), listen[1]}
	out = append(out, rules(global, "Window")...)
	for _, r := range append(global, listen[2]) {
		out = append(out, r.Rule(g(r.Name))) // window's, declared as global functions
	}
	// HTMLElement.click() dispatches a click event to the element's listeners (and those it bubbles to), now: the
	// event type is the constant "click" (HTML §6.4.5 click())
	click := s.Sig(0).Void().Label(model.LabelPublish).Entry()
	click.Roles = []c.OperandRole{{Role: model.EffectTopic, Text: "click"}}
	return append(out, c.Rule(m("HTMLElement", "click"), click),
		c.Rule(ctor("Event"), s.Sig(2).Void().Into(s.Self.At("type"), s.A0).Entry()),
		c.Rule(ctor("CustomEvent"), s.Sig(2).Void().Into(s.Self.At("type"), s.A0).Into(s.Self.At("detail"), s.A1.At("detail")).Entry()),
		c.Rule(m("Event", "preventDefault"), s.Sig(0).Void().Entry()),
		c.Rule(m("Event", "stopPropagation"), s.Sig(0).Void().Entry()),
		c.Rule(ctor("AbortController"), s.Sig(0).Void().Entry()),
		// abort(reason) writes signal.reason (an AbortError when absent) and dispatches abort to the signal's
		// listeners before it returns
		c.Rule(m("AbortController", "abort"), s.Cancel(1).Into(s.Self.At("signal.reason"), s.A0).Label(model.LabelPublish).Entry()),
		c.Rule(m("AbortSignal", "throwIfAborted"), s.Sig(0).Void().Throws().Entry()),
		// AbortSignal.timeout(ms) is a signal a timer aborts later
		c.Rule(m("typeof AbortSignal", "timeout"), s.Sig(1).Fresh().Label(model.LabelSchedule, model.LabelCancel).Entry()),
		c.Rule(m("typeof AbortSignal", "any"), s.Sig(1).Fresh().Derive(s.A0.Elem()).Entry()),
		c.Rule(m("Document", "getElementById"), s.Sig(1).Maybe().Entry()),
		c.Rule(m("NonElementParentNode", "getElementById"), s.Sig(1).Maybe().Entry()),
		c.Rule(m("ParentNode", "querySelector"), s.Sig(1).Maybe().Throws().Entry()),
		c.Rule(m("ParentNode", "querySelectorAll"), s.Sig(1).Fresh().Throws().Entry()),
		c.Rule(m("Document", "createElement"), s.Sig(2).Fresh().Throws().Entry()),
		c.Rule(m("Element", "getAttribute"), s.ReadElem(1).Entry()),
		c.Rule(m("Element", "setAttribute"), s.Sig(2).Convert(s.Self.Elem(), s.A1).Convert(s.Self.Keys(), s.A0).Void().Throws().Entry()),
		c.Rule(m("Element", "removeAttribute"), s.Sig(1).Void().Clears(s.Self.Elem()).Entry()),
	)
}

// timerEntries (inventory S15): a timer calls its callback after the call returns (an interval any number of
// times) with the arguments after the delay; an animation or idle callback likewise.
func timerEntries() []c.Entry {
	timers := []s.Row{
		s.R("setTimeout", func() *s.S { return s.Timer(3, 0, 2, c.WhenLater) }),
		s.R("setInterval", func() *s.S { return s.Timer(3, 0, 2, c.WhenRepeated) }),
		s.R("clearTimeout", func() *s.S { return s.Cancel(1) }),
		s.R("clearInterval", func() *s.S { return s.Cancel(1) }),
		s.R("queueMicrotask", func() *s.S { return s.Timer(1, 0, 1, c.WhenLater) }),
		// structuredClone(v) is a deep copy of an object, null for null and the value itself for a primitive
		s.R("structuredClone", func() *s.S {
			return s.Sig(2).Maybe().Derive(s.A0).DeriveInto(s.R0.Elem(), s.A0.Elem()).DeriveInto(s.R0.Keys(), s.A0.Keys()).Throws()
		}),
		s.R("reportError", func() *s.S { return s.Log(1) }),
	}
	frames := []s.Row{
		s.R("requestAnimationFrame", func() *s.S { return s.Timer(1, 0, 1, c.WhenLater) }),
		s.R("cancelAnimationFrame", func() *s.S { return s.Cancel(1) }),
		s.R("requestIdleCallback", func() *s.S { return s.Timer(2, 0, 2, c.WhenLater) }),
		s.R("cancelIdleCallback", func() *s.S { return s.Cancel(1) }),
	}
	// setImmediate is a global of Node's (the browsers never shipped it): stated with the other timer globals
	immediate := []s.Row{
		s.R("setImmediate", func() *s.S { return s.Timer(2, 0, 1, c.WhenLater) }),
		s.R("clearImmediate", func() *s.S { return s.Cancel(1) }),
	}
	out := globals(timers)
	for _, r := range immediate {
		out = append(out, r.Rule(g(r.Name)))
	}
	for _, r := range frames[:2] {
		out = append(out, r.Rule(g(r.Name)), r.Rule(m("AnimationFrameProvider", r.Name)))
	}
	for _, r := range frames[2:] {
		out = append(out, r.Rule(g(r.Name)), r.Rule(m("Window", r.Name)))
	}
	return append(out,
		c.Rule(m("Performance", "now"), s.Sig(0).External(s.R0, model.InputClock).Label(model.LabelTimeRead).Entry()),
		c.Rule(m("Performance", "mark"), s.Sig(2).Fresh().Label(model.LabelTimeRead).Entry()),
	)
}

// consoleEntries: every console method writes a log (inventory gap: the old vocabulary had no log effect).
func consoleEntries() []c.Entry {
	var out []c.Entry
	for _, name := range []string{"log", "info", "warn", "error", "debug", "trace", "dir", "dirxml", "table", "group",
		"groupCollapsed", "groupEnd", "time", "timeEnd", "timeLog", "timeStamp", "count", "countReset", "assert", "clear"} {
		out = append(out, c.Rule(m("Console", name), s.Log(1).Entry()))
	}
	return out
}
