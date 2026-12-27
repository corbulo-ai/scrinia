// Package vitest is the catalogue of Vitest (npm:vitest): test and suite registrations are test entries
// (RoleTestEntry, EntryTest), hooks are setup and teardown, expect and its matchers are assertions, vi's mocks are
// test doubles.
//
// Keys: the functions are exports of npm:vitest; the members of test and describe (skip, only, concurrent…) come
// from a mapped type inside the unexported alias ChainableFunction, so they are keyed on the exported alias the
// receiver is declared with in npm:@vitest/runner (TestAPI, SuiteAPI), the matchers on
// npm:@vitest/expect's JestAssertion, vi's members on VitestUtils of npm:vitest. Vitest's globals mode injects
// the same names as globals: those are the convention-keyed rules of package jest.
package vitest

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"vitest"}

const (
	pkg    = "npm:vitest"
	runner = "npm:@vitest/runner"
	expect = "npm:@vitest/expect"
)

// suiteForms are the suite modifiers that run their factory (SuiteAPI's only, concurrent, sequential, skip): suites,
// not tests. A skipped suite's factory runs too: @vitest/runner collects a suite whatever its mode (createSuiteCollector
// calls the factory in collectTask; mode "skip" only marks the tests it registers skipped), so its body is called.
var suiteForms = map[string]s.Row{
	"skip":       s.R("skip", func() *s.S { return s.Suite(3) }),
	"only":       s.R("only", func() *s.S { return s.Suite(3) }),
	"concurrent": s.R("concurrent", func() *s.S { return s.Suite(3) }),
	"sequential": s.R("sequential", func() *s.S { return s.Suite(3) }),
}

// Package is the Vitest catalogue package.
var Package = &c.Package{ID: 41, Name: "vitest", Entries: entries()}

func entries() []c.Entry {
	cases := []s.Row{
		s.R("test", func() *s.S { return s.Case(3) }),
		s.R("it", func() *s.S { return s.Case(3) }),
		s.R("describe", func() *s.S { return s.Suite(3) }),
		s.R("suite", func() *s.S { return s.Suite(3) }),
		s.R("beforeEach", func() *s.S { return s.Hook(model.LabelTestSetup) }),
		s.R("beforeAll", func() *s.S { return s.Hook(model.LabelTestSetup) }),
		s.R("afterEach", func() *s.S { return s.Hook(model.LabelTestTeardown) }),
		s.R("afterAll", func() *s.S { return s.Hook(model.LabelTestTeardown) }),
		s.R("onTestFinished", func() *s.S { return s.Hook(model.LabelTestTeardown) }),
		s.R("expect", s.Expect),
		s.R("assert", func() *s.S { return s.Assert(2) }),
	}
	// the modifiers both chains declare (ChainableFunction's keys, keyed on the exported alias TestAPI or SuiteAPI)
	shared := []s.Row{
		// skip registers a test the runner reports and never runs: its body is not called (a suite's: suiteForms)
		s.R("skip", func() *s.S { return s.Sig(3).Void() }),
		s.R("only", func() *s.S { return s.Case(3) }),
		s.R("concurrent", func() *s.S { return s.Case(3) }),
		s.R("sequential", func() *s.S { return s.Case(3) }),
		// todo registers a test that is not run
		s.R("todo", func() *s.S { return s.Sig(1).Void() }),
		// each(table) returns the registration called with (name, fn): a function value (Open)
		s.R("each", func() *s.S { return s.Sig(1).Variadic().Fresh().Open() }),
	}
	testOnly := []s.Row{s.R("fails", func() *s.S { return s.Case(3) })}
	suiteOnly := []s.Row{s.R("shuffle", func() *s.S { return s.Suite(3) })}
	doubles := []s.Row{
		s.R("fn", s.MockFn),
		s.R("spyOn", func() *s.S { return s.Spy(3) }),
		// vi.mock and vi.doMock return undefined (VitestUtils: `): void`)
		s.R("mock", func() *s.S { return s.MockModule(2) }),
		s.R("doMock", func() *s.S { return s.MockModule(2) }),
		s.R("mocked", func() *s.S { return s.Sig(2).Copy(s.A0).Label(model.LabelTestDouble) }),
		// stubGlobal writes globalThis[name], stubEnv process.env and import.meta.env; both return vi
		s.R("stubGlobal", func() *s.S { return s.GlobalStub(2) }),
		s.R("stubEnv", func() *s.S { return s.GlobalStub(2) }),
		s.R("hoisted", func() *s.S {
			return s.Sig(1).Calls(c.Callback{Function: s.A0, When: c.WhenNow, Results: s.Ret(s.P(s.R0))})
		}),
		s.R("useFakeTimers", func() *s.S { return s.GlobalStub(1) }),
	}
	var out []c.Entry
	for _, r := range cases {
		// vitest re-exports @vitest/runner's registrations and hooks: they are keyed on their declaring package; expect and assert are vitest's own
		home := runner
		if r.Name == "expect" || r.Name == "assert" {
			home = pkg
		}
		out = append(out, r.Rule(c.Fn(home, r.Name)))
	}
	for _, r := range shared {
		out = append(out, r.Rule(c.M(runner, "TestAPI", r.Name)))
		if suiteRow, ok := suiteForms[r.Name]; ok {
			r = suiteRow // a suite's modifier registers a suite: its factory is no test
		}
		out = append(out, r.Rule(c.M(runner, "SuiteAPI", r.Name)))
	}
	for _, r := range testOnly {
		out = append(out, r.Rule(c.M(runner, "TestAPI", r.Name)))
	}
	for _, r := range suiteOnly {
		out = append(out, r.Rule(c.M(runner, "SuiteAPI", r.Name)))
	}
	for _, r := range doubles {
		out = append(out, r.Rule(c.M(pkg, "VitestUtils", r.Name)))
	}
	for _, name := range s.Matchers {
		// vitest's declare module '@vitest/expect' adds the snapshot matchers to Assertion, not JestAssertion
		recv := "JestAssertion"
		if name == "toMatchSnapshot" || name == "toMatchInlineSnapshot" {
			recv = "Assertion"
		}
		out = append(out, c.Rule(c.M(expect, recv, name), s.Matcher(name).Entry()))
	}
	for _, name := range s.ThrowMatchers {
		out = append(out, c.Rule(c.M(expect, "JestAssertion", name), s.ThrowAssert().Entry()))
	}
	return out
}
