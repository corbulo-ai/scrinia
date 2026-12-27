// Package playwright is the catalogue of Playwright Test (npm:@playwright/test): test is a TestType object;
// calling it and its describe register test entries, its hooks are setup and teardown, expect and its matchers
// are assertions, a page's navigation reaches the network at its URL.
//
// Keys name the declarations: @playwright/test re-exports playwright/types/test, which
// declares test (export const test: TestType<…>; export default test — one declaration, homed at default), expect,
// TestType and the assertion interfaces; Page is playwright-core's (import type { Page } from 'playwright-core').
package playwright

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"playwright"}

const (
	pkg  = "npm:playwright/types/test"
	core = "npm:playwright-core"
)

// Package is the Playwright Test catalogue package.
var Package = &c.Package{ID: 44, Name: "playwright", Entries: entries()}

func entries() []c.Entry {
	members := []s.Row{
		s.R("describe", func() *s.S { return s.Case(3) }),
		s.R("only", func() *s.S { return s.Case(3) }),
		// skip, fixme and fail register a test only in the (title, body) forms; (condition, description) and
		// (callback, description) mark the current test or group
		s.R("skip", titled),
		s.R("fixme", titled),
		s.R("fail", titled),
		s.R("beforeEach", func() *s.S { return s.Hook(model.LabelTestSetup) }),
		s.R("beforeAll", func() *s.S { return s.Hook(model.LabelTestSetup) }),
		s.R("afterEach", func() *s.S { return s.Hook(model.LabelTestTeardown) }),
		s.R("afterAll", func() *s.S { return s.Hook(model.LabelTestTeardown) }),
		s.R("step", func() *s.S {
			return s.Sig(3).Fresh().Calls(c.Callback{Function: s.A1, When: c.WhenNow, Results: s.Ret(s.P(s.R0.Elem())), Awaited: true})
		}),
		s.R("extend", func() *s.S { return s.Sig(1).Fresh().Open() }),
	}
	page := []s.Row{
		s.R("goto", func() *s.S { return s.AsyncMade(2).Label(model.LabelNetwork).Role(model.EffectURL, s.A0) }),
		s.R("click", func() *s.S { return s.AsyncMade(2).Label(model.LabelPublish) }),
		s.R("fill", func() *s.S { return s.AsyncMade(3).Label(model.LabelPublish) }),
		s.R("waitForURL", func() *s.S { return s.AsyncMade(2) }),
		// route resolves a promise once the handler is registered
		s.R("route", func() *s.S { return s.Listener(3, 0, 1, c.WhenRepeated).Fresh().Label(model.LabelTestDouble) }),
	}
	out := []c.Entry{
		c.Rule(c.Fn(pkg, "default"), s.Case(3).Entry()),
		c.Rule(c.Fn(pkg, "expect"), s.Expect().Entry()),
	}
	for _, r := range members {
		out = append(out, r.Rule(c.M(pkg, "TestType", r.Name)))
	}
	for _, r := range page {
		out = append(out, r.Rule(c.M(core, "Page", r.Name)))
	}
	for _, name := range []string{"toBeVisible", "toHaveText", "toHaveURL", "toHaveTitle", "toBeEnabled", "toHaveCount",
		"toContainText", "toHaveValue", "toBeHidden", "toHaveAttribute"} {
		out = append(out, c.Rule(c.M(pkg, "LocatorAssertions", name), s.Sig(2).Fresh().Label(model.LabelAssert).Entry()))
	}
	for _, name := range s.Matchers {
		out = append(out, c.Rule(c.M(pkg, "GenericAssertions", name), s.Assert(1).Entry()))
	}
	for _, name := range s.ThrowMatchers {
		out = append(out, c.Rule(c.M(pkg, "GenericAssertions", name), s.ThrowAssert().Entry()))
	}
	return out
}

// titled is a registration whose argument 0 is the title (never a function): Case, applied only then.
func titled() *s.S { return s.Case(3).WireIf(c.Arity(c.Arg(0), c.FormNotFunction)) }
