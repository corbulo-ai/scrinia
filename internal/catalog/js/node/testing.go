package node

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// assertions are node:assert's functions (also of node:assert/strict): each throws when its condition fails.
var assertions = []string{"default", "ok", "equal", "notEqual", "strictEqual", "notStrictEqual", "deepEqual",
	"notDeepEqual", "deepStrictEqual", "notDeepStrictEqual", "throws", "doesNotThrow", "match", "doesNotMatch", "ifError",
	"partialDeepStrictEqual"}

// assertEntries: an assertion is LabelAssert and may throw; fail always throws (never returns, a panic: finally
// and catch run). throws calls its function now; rejects and doesNotReject await it.
func assertEntries() []c.Entry {
	var out []c.Entry
	for _, m := range []mod{"node:assert", "node:assert/strict"} {
		for _, name := range assertions {
			e := s.Sig(3).Void().Label(model.LabelAssert).Throws()
			if name == "throws" || name == "doesNotThrow" {
				e.Calls(c.Callback{Function: s.A0, When: c.WhenNow})
			}
			out = append(out, ruleAt(m.fn(name), e))
		}
		out = append(out,
			c.Rule(m.fn("fail"), s.Sig(1).Void().Label(model.LabelAssert).Throws().Exit(model.LeavePanic).Entry()),
			c.Rule(m.fn("rejects"), s.AsyncMade(3).Calls(c.Callback{Function: s.A0, When: c.WhenNow, Awaited: true}).Catches().Label(model.LabelAssert).Entry()),
			c.Rule(m.fn("doesNotReject"), s.AsyncMade(3).Calls(c.Callback{Function: s.A0, When: c.WhenNow, Awaited: true}).Catches().Label(model.LabelAssert).Entry()),
		)
	}
	return out
}

// testEntries: node:test registers tests and suites with the runner (EntryTest, W8: the callback, the last
// argument after the name and options, is a test entry the runner calls later) and hooks (setup and teardown).
func testEntries() []c.Entry {
	t := mod("node:test")
	last := c.LastFunc()
	register := func() *s.S {
		return s.Sig(3).Fresh().Calls(c.Callback{Function: last, When: c.WhenLater, Params: []c.Passed{c.Made(), c.Made()}}).
			Wire(c.Wiring{Kind: c.WireRegister, Path: s.P(s.A0), Handler: &last, Entry: model.EntryTest})
	}
	// a hook runs once (before, after) or once per test (beforeEach, afterEach)
	hook := func(l model.LabelKind, when c.When) *s.S {
		return s.Sig(2).Void().Calls(c.Callback{Function: s.A0, When: when, Params: []c.Passed{c.Made()}}).Label(l).
			Wire(c.Wiring{Kind: c.WireRegister, Handler: s.P(s.A0), Entry: model.EntryTest})
	}
	rows := []s.Row{
		s.R("default", register), s.R("test", register), s.R("it", register), s.R("describe", register), s.R("suite", register),
		s.R("before", func() *s.S { return hook(model.LabelTestSetup, c.WhenLater) }),
		s.R("beforeEach", func() *s.S { return hook(model.LabelTestSetup, c.WhenRepeated) }),
		s.R("after", func() *s.S { return hook(model.LabelTestTeardown, c.WhenLater) }),
		s.R("afterEach", func() *s.S { return hook(model.LabelTestTeardown, c.WhenRepeated) }),
	}
	out := t.rows(rows)
	out = append(out, t.methods([]s.Row{s.R("test", register)}, "TestContext", "SuiteContext")...)
	// a MockTracker's mocks call the implementation given when they are called (a contract of the result function,
	// Open); method, getter and setter replace obj[name] with the mock (timers is a property, not a call)
	for _, name := range []string{"fn", "module"} {
		out = append(out, ruleAt(t.cls("MockTracker", name), s.Sig(3).Fresh().Label(model.LabelTestDouble).Open()))
	}
	for _, name := range []string{"method", "getter", "setter"} {
		out = append(out, ruleAt(t.cls("MockTracker", name), s.Sig(4).Fresh().Clears(s.A0.Elem()).Label(model.LabelTestDouble).Open()))
	}
	return out
}
