// Package jest is the catalogue of Jest (npm:@jest/globals, and the globals @types/jest declares): test and suite
// registrations are test entries, hooks are setup and teardown, expect and its matchers are assertions, jest.fn and
// jest.mock are test doubles.
//
// Keys: an import of npm:@jest/globals is an exact identity (basis Catalogue). The injected globals (test, it,
// describe, expect, jest, beforeEach…, also Vitest's globals mode) are keyed under the environment-globals module
// and rest on a convention: the runner injects them only into its test files, the language resolves them to the
// ambient declaration in scope — so those rules carry basis Convention, never Exact. Members of the jest namespace
// name it as their receiver (globalThis, jest, fn); the imported jest object's are keyed on its interface
// (npm:@jest/environment, Jest, fn); the matchers are jest.Matchers' members.
package jest

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"jest"}

// globals is the module of the explicit imports; environment declares the Jest interface of its jest object.
const (
	globals     = "npm:@jest/globals"
	environment = "npm:@jest/environment"
)

// Package is the Jest catalogue package.
var Package = &c.Package{ID: 42, Name: "jest", Entries: entries()}

var cases = []s.Row{
	s.R("test", func() *s.S { return s.Case(3) }),
	s.R("it", func() *s.S { return s.Case(3) }),
	s.R("describe", func() *s.S { return s.Suite(2) }),
	s.R("beforeEach", func() *s.S { return s.Hook(model.LabelTestSetup) }),
	s.R("beforeAll", func() *s.S { return s.Hook(model.LabelTestSetup) }),
	s.R("afterEach", func() *s.S { return s.Hook(model.LabelTestTeardown) }),
	s.R("afterAll", func() *s.S { return s.Hook(model.LabelTestTeardown) }),
	s.R("expect", s.Expect),
}

// modifiers are the members of test, it and describe (jest.It, jest.Describe).
var modifiers = []s.Row{
	// skip registers a test the runner reports and never runs: its body is not called. describe.skip's factory runs:
	// jest-circus's _dispatchDescribe calls blockFn() in every mode, so the tests it registers are reported skipped
	s.R("skip", func() *s.S { return s.Sig(3).Void() }),
	s.R("only", func() *s.S { return s.Case(3) }),
	s.R("concurrent", func() *s.S { return s.Case(3) }),
	s.R("failing", func() *s.S { return s.Case(3) }),
	s.R("todo", func() *s.S { return s.Sig(1).Void() }),
	s.R("each", func() *s.S { return s.Sig(1).Variadic().Fresh().Open() }),
}

// doubles are the jest object's mock makers.
var doubles = []s.Row{
	s.R("fn", s.MockFn),
	s.R("spyOn", func() *s.S { return s.Spy(3) }),
	// jest.mock and jest.doMock return the jest object (Jest: `): Jest`)
	s.R("mock", func() *s.S { return s.MockModule(3).Alias(s.Self) }),
	s.R("doMock", func() *s.S { return s.MockModule(3).Alias(s.Self) }),
	s.R("createMockFromModule", func() *s.S { return s.Sig(1).Fresh().Label(model.LabelTestDouble) }),
	s.R("mocked", func() *s.S { return s.Sig(2).Copy(s.A0).Label(model.LabelTestDouble) }),
	// useFakeTimers replaces the timer globals and returns jest
	s.R("useFakeTimers", func() *s.S { return s.GlobalStub(1) }),
}

func entries() []c.Entry {
	var out []c.Entry
	convention := func(e c.Entry) c.Entry { e.Basis = model.BasisConvention; return e }
	for _, r := range cases {
		out = append(out, r.Rule(c.Fn(globals, r.Name)), convention(r.Rule(c.Fn(s.Global, r.Name))))
	}
	for _, r := range modifiers {
		for _, recv := range []string{"jest.It", "jest.Describe"} {
			row := r
			if recv == "jest.Describe" && (r.Name == "only" || r.Name == "concurrent" || r.Name == "skip") {
				row = s.R(r.Name, func() *s.S { return s.Suite(3) }) // a suite's modifier: its factory is no test
			}
			out = append(out, convention(row.Rule(c.M(s.Global, recv, r.Name))))
		}
	}
	for _, r := range doubles {
		out = append(out, convention(r.Rule(c.M(s.Global, "jest", r.Name))), r.Rule(c.M(environment, "Jest", r.Name)))
	}
	for _, name := range s.Matchers {
		out = append(out, convention(c.Rule(c.M(s.Global, "jest.Matchers", name), s.Matcher(name).Entry())))
	}
	for _, name := range s.ThrowMatchers {
		out = append(out, convention(c.Rule(c.M(s.Global, "jest.Matchers", name), s.ThrowAssert().Entry())))
	}
	return out
}
